#!/usr/bin/env python3
"""口播数字人站端引擎 — WanGP headless API 包装，供 h3api 的 mode=avatar 调用。

NOT a user-facing script. 唯一用户入口是 `h3ctl gen --mode avatar`。

设计（与 vsr_engine.py 同构）：
  h3api 提交任务时拉起本进程；本进程把 WanGP 的 shared.api 作为库调用，
  产出 mp4 落到 ComfyUI/output（复用 /result + /files 契约），
  并在 --workdir 下写 progress.json / result.json 供外壳轮询。

WanGP 主线单进程单卡：不尝试任何多卡切分。权重由 bootstrap 预取到
/content/models/{havatar,longcat} 后软链到 /content/WanGP/ckpts/，
WanGP 自己负责其余小件（text encoder/VAE/LoRA）的 HF CDN 直连补全。
"""

import argparse
import glob
import json
import os
import re
import shutil
import subprocess
import sys
import threading
import traceback
import time

CUI_INPUT = os.environ.get("H3_CUI_INPUT", "/content/ComfyUI/input")
CUI_OUTPUT = os.environ.get("H3_CUI_OUTPUT", "/content/ComfyUI/output")

# WanGP 内置模型定义 ID（defaults/hunyuan_avatar.json / defaults/longcat_avatar_v1_6.json）
MODEL_TYPES = {"havatar": "hunyuan_avatar", "longcat": "longcat_avatar_v1_6"}
DEFAULT_PROMPT = {
    "havatar": "A person speaking naturally to the camera, subtle facial expressions and gentle head movement, steady framing, natural lighting.",
    "longcat": "A person speaking naturally with expressive eye contact and relaxed gestures, steady framing and consistent lighting.",
}
# L4 INT8 路径：WanGP 默认 transformer_quantization=int8，get_model_filename()
# 自动选中官方预量化文件（见 defaults/*_avatar*.json 的 URLs）；bootstrap 已预取
# 并软链到 ckpts/，无需在线量化，也无 --save-quantized（对 avatar 反而关量化）。
# 这里只做「文件是否就位」的探测与可观测记录，不改写 settings.model_filename。
QUANT_GLOB = {
    "havatar": ["hunyuan_video_avatar_720_quanto_bf16_int8.safetensors"],
    "longcat": ["longcat_avatar_v1_6_int8_convrot.safetensors"],
}


def write_json(path, obj):
    tmp = f"{path}.tmp"
    with open(tmp, "w") as f:
        json.dump(obj, f, ensure_ascii=False)
    os.replace(tmp, path)


def progress(workdir, stage, pct):
    write_json(os.path.join(workdir, "progress.json"),
               {"stage": stage, "pct": round(float(pct), 1), "ts": time.time()})


def find_quantized(wan_root, profile):
    """探测官方预量化 INT8 权重是否已就位（仅用于可观测，不改写加载路径）。"""
    for pat in QUANT_GLOB.get(profile, []):
        hits = sorted(glob.glob(os.path.join(wan_root, "ckpts", pat)))
        if hits:
            return hits[0]
    return None


# WanGP shared.api 的 parse_resolution 只认 "WIDTHxHEIGHT"（parse_resolution 校验
# 正则 [1-9]\d*x[1-9]\d*）；"720p" 是 CLI 显示标签，不是 API 值。
# 真机实测 2026-12-04 抓到此坑（mock 未覆盖）：resolution="720p" 直接被拒。
_RESOLUTION_LABELS = {
    "480p": "854x480",
    "720p": "1280x720",
    "1080p": "1920x1080",
}


def normalize_resolution(value):
    v = str(value or "").strip().lower()
    if re.fullmatch(r"[1-9]\d*x[1-9]\d*", v):
        return v
    if v in _RESOLUTION_LABELS:
        return _RESOLUTION_LABELS[v]
    raise ValueError(f"无法识别的 resolution={value!r}（用 720p/1080p 或 WIDTHxHEIGHT）")


def build_settings(profile, image, audio, prompt, seconds, seed, resolution,
                   steps, kv_cache):
    """WanGP settings dict：媒体键名以 shared/api.py apply_media_flag_defaults 为准
    （image_refs / audio_guide），模式旗标显式给出以免自动推断选错分支。
    不写 model_filename —— 让 WanGP 默认 int8 自动选中官方预量化权重。"""
    settings = {
        "model_type": MODEL_TYPES[profile],
        "prompt": prompt or DEFAULT_PROMPT[profile],
        "image_refs": [image],
        "audio_guide": audio,
        "video_length": f"{float(seconds):g}s",  # WanGP 自动对齐 4n+1 帧格点
        "seed": int(seed),
        "resolution": normalize_resolution(resolution),
        "video_prompt_type": "KI",  # hunyuan_avatar 官方默认（Start Image）
        "audio_prompt_type": "A",   # A = Audio Source（驱动音频）
        "settings_version": 2.83,
    }
    if steps > 0:
        settings["num_inference_steps"] = int(steps)
    if profile == "longcat":
        # 官方 8 步蒸馏配方（defaults/longcat_avatar_v1_6.json）：改步数会炸
        settings.update({
            "num_inference_steps": 8,
            "guidance_scale": 1,
            "audio_guidance_scale": 1,
            "sample_solver": "distill",
            "sliding_window_size": 93,
            "sliding_window_overlap": 13,
            "sliding_window_discard_last_frames": 0,
            "custom_settings": {"longcat_kv_cache": kv_cache},
        })
    return settings


def cli_args_for(profile):
    """WanGP 启动旗标。profile 4 = 按需分块装载（24G 友好）。
    量化走 WanGP 默认 transformer_quantization=int8 + 官方预量化权重，无需额外 flag
    （--quantize-transformer 对 avatar 无效：defaults 无 auto_quantize；
     --save-quantized 反而会把 quantizeTransformer 置 False）。

    ⚠ 真机坑（2026-12-04）：sageattention 默认未装（WanGP requirements 不含）。
    硬传 --attention sage 时 WanGP 只 print "not installed" 警告，随后
    GenerationResult(success=True, generated_files=[]) 静默零产物 —— 极难排查。
    故先探测，装了才用 sage（L4 sm_89 内核更快），否则降级 sdpa（WanGP 默认）。"""
    args = ["--profile", "4"]
    try:
        import importlib.util
        if importlib.util.find_spec("sageattention") is not None:
            args = ["--attention", "sage"] + args
    except (ImportError, ValueError):
        pass
    return args


def watch_events(job, workdir, stop):
    """把 WanGP 的 progress 事件转成外壳可读的 progress.json。"""
    while not stop.is_set():
        try:
            for ev in job.events.iter(timeout=0.5):
                if getattr(ev, "kind", "") == "progress":
                    d = ev.data
                    pct = getattr(d, "progress", 0) or 0
                    stage = getattr(d, "phase", "") or "generating"
                    progress(workdir, stage, max(0, min(100, float(pct) * 100 if pct <= 1 else float(pct))))
        except Exception:  # noqa: BLE001 - 事件流关闭属正常收尾
            return


def pick_generated(result, workdir):
    """GenerationResult.generated_files 是 list[str]（纯路径），也兼容 dict/对象形态。"""
    for p in (result.generated_files or []):
        if isinstance(p, str):
            path = p
        elif isinstance(p, dict):
            path = p.get("path")
        else:
            path = getattr(p, "path", None)
        if path and os.path.isfile(path) and path.lower().endswith((".mp4", ".mov", ".webm")):
            return path
    # 兜底：按修改时间从 WanGP 输出目录里挑最新成片
    hits = [p for p in glob.glob(os.path.join(workdir, "wan_out", "**", "*.mp4"), recursive=True)]
    if hits:
        return max(hits, key=os.path.getmtime)
    return None


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--profile", choices=sorted(MODEL_TYPES), required=True)
    ap.add_argument("--image", required=True, help="ComfyUI/input 里的参考图文件名")
    ap.add_argument("--audio", required=True, help="ComfyUI/input 里的驱动音频文件名")
    ap.add_argument("--prompt", default="")
    ap.add_argument("--seconds", type=float, default=12.0)
    ap.add_argument("--seed", type=int, default=42)
    ap.add_argument("--resolution", default="720p")
    ap.add_argument("--steps", type=int, default=0, help="0=模型默认")
    ap.add_argument("--kv-cache", default="Q4_RAM",
                    choices=["Disabled", "INT8", "Q4", "INT8_RAM", "Q4_RAM"])
    ap.add_argument("--output", required=True, help="最终 mp4 绝对路径")
    ap.add_argument("--subfolder", required=True)
    ap.add_argument("--filename", required=True)
    ap.add_argument("--workdir", required=True)
    ap.add_argument("--wan-root", default="/content/WanGP")
    ap.add_argument("--no-save-quantized", action="store_true",
                    help="兼容旧调用，已废弃：avatar 走官方预量化 INT8，无在线量化/落盘")
    ap.add_argument("--dry-run", action="store_true", help="只落 settings.json，不加载模型")
    a = ap.parse_args()

    os.makedirs(a.workdir, exist_ok=True)
    os.makedirs(os.path.dirname(a.output), exist_ok=True)
    progress(a.workdir, "start", 0)
    t0 = time.time()
    result = {"ok": False, "outputs": [], "error": None}
    log = open(os.path.join(a.workdir, "engine.log"), "w")

    try:
        image = os.path.join(CUI_INPUT, os.path.basename(a.image))
        audio = os.path.join(CUI_INPUT, os.path.basename(a.audio))
        for p in (image, audio):
            if not os.path.isfile(p):
                raise FileNotFoundError(p)

        prequantized = None if a.dry_run else find_quantized(a.wan_root, a.profile)
        settings = build_settings(a.profile, image, audio, a.prompt, a.seconds,
                                  a.seed, a.resolution, a.steps, a.kv_cache)
        write_json(os.path.join(a.workdir, "settings.json"), settings)
        log.write(f"profile={a.profile} prequantized={prequantized or 'none'}\n")
        log.write(json.dumps(settings, ensure_ascii=False) + "\n")
        log.flush()

        if a.dry_run:
            result.update(ok=True, dry_run=True, elapsed_s=round(time.time() - t0, 2),
                          outputs=[{"filename": a.filename, "subfolder": a.subfolder, "type": "output"}])
            progress(a.workdir, "done", 100)
            return

        if not os.path.isfile(os.path.join(a.wan_root, "wgp.py")):
            raise RuntimeError(f"WanGP 未安装: {a.wan_root}/wgp.py 不存在（检查 havatar/longcat stage_install）")
        if a.wan_root not in sys.path:
            sys.path.insert(0, a.wan_root)
        from shared.api import init  # noqa: PLC0415 - 依赖 WanGP root 先入 sys.path

        args = cli_args_for(a.profile)
        log.write(f"$ WanGP cli_args={args}\n")
        log.flush()
        progress(a.workdir, "wangp_init", 5)
        session = init(root=a.wan_root,
                       output_dir=os.path.join(a.workdir, "wan_out"),
                       cli_args=args, console_output=False, console_isatty=False)

        progress(a.workdir, "generate", 10)
        job = session.submit_task(settings)
        stop = threading.Event()
        wt = threading.Thread(target=watch_events, args=(job, a.workdir, stop), daemon=True)
        wt.start()
        gen = job.result()
        stop.set()
        if not gen.success:
            errs = "; ".join((getattr(e, "message", None) or str(e)) for e in (gen.errors or []))
            raise RuntimeError(f"WanGP 生成失败: {errs[:1000]}")

        src = pick_generated(gen, a.workdir)
        if not src:
            raise RuntimeError("WanGP 未产出 mp4，见 engine.log / settings.json")
        shutil.copyfile(src, a.output)

        probe = {}
        try:
            probe = json.loads(subprocess.check_output([
                "ffprobe", "-v", "error",
                "-show_entries", "stream=codec_type,codec_name,width,height,nb_frames,r_frame_rate",
                "-show_entries", "format=duration,size", "-of", "json", a.output,
            ], text=True))
        except Exception as e:  # noqa: BLE001 - 探测失败不阻断交付
            log.write(f"ffprobe failed: {e}\n")

        progress(a.workdir, "done", 100)
        result.update(ok=True, elapsed_s=round(time.time() - t0, 1),
                      outputs=[{"filename": a.filename, "subfolder": a.subfolder, "type": "output"}],
                      probe=probe, prequantized=prequantized, cli_args=args)
    except Exception as e:  # noqa: BLE001
        result["error"] = str(e)
        result["elapsed_s"] = round(time.time() - t0, 1)
        log.write(f"ERROR: {e}\n")
        log.write(traceback.format_exc() + "\n")
    finally:
        log.flush()
        log.close()
        write_json(os.path.join(a.workdir, "result.json"), result)


if __name__ == "__main__":
    main()
