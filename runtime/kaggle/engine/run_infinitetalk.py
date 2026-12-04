#!/usr/bin/env python3
"""InfiniteTalk 口播批处理引擎（Kaggle T4，WanGP headless）— h3ctl kaggle avatar 专用。

NOT a user-facing script. 唯一用户入口是 `h3ctl kaggle avatar`。

设计（与 run_h3_batch.py 的批处理契约同构，但走 WanGP shared.api 而非 ComfyUI 图）：
  - notebook Step 2 把本文件写盘为 run_infinitetalk.py，传入 jobs.json；
  - 每条 job: {"name", "image", "audio", "prompt", "seconds", "seed", "resolution",
                "out_dir"} —— image/audio 是 kernel 内绝对路径；
  - 逐条调用 WanGP shared.api（model_type=infinitetalk，官方 I2V 参数 +
    lightx2v 4 步 LoRA），产物 mp4 落到 out_dir；
  - 每条完事打印 `BATCH_RESULT {json}` 并写 batch_results.json，供 step2 逐条外推 Dataset。

源码级事实（WanGP v20，2026-12-05 核实，不重新调研）：
  - defaults/infinitetalk.json: architecture=infinitetalk，官方 INT8 权重
    wan2.1_infinitetalk_single_14B_quanto_mbf16_int8.safetensors；
  - shared/deepy/settings/gen_video_with_speech/Infinitalk.json（官方预设）:
    video_prompt_type=KI / audio_prompt_type=A / image_refs=首帧 / audio_guide=音频 /
    num_inference_steps=4 / guidance_scale=1 / audio_guidance_scale=1 / flow_shift=7 /
    sample_solver=euler / sliding_window_size=81 / sliding_window_overlap=9 /
    activated_loras=[Wan21_I2V_14B_lightx2v_cfg_step_distill_lora_rank64.safetensors]；
  - wan_handler.py: deepy_tools.gen_video_with_speech.image_start=image_refs（I2V 首帧）。

显存（T4 sm_75 15GB，无 BF16/FP8）：INT8 主权重 ~14GB 紧，走 WanGP mmgp 换出
（--profile 4 分块装载）；不传 attention（T4 无 sage，硬传静默零产物 — 2026-12-04 avatar 实测坑）。
"""

import argparse
import glob
import json
import os
import re
import shutil
import sys
import time
import traceback

# 官方预设常量（Infinitalk.json）
MODEL_TYPE = "infinitetalk"
DEFAULT_PROMPT = "A person speaking to the camera, lip-synced, natural expression, steady framing."
LIGHTX2V_LORA = "Wan21_I2V_14B_lightx2v_cfg_step_distill_lora_rank64.safetensors"
MAX_FRAMES = 1000  # InfiniteTalk 官方上限 ~40s@25fps
FPS = 25

_RES_LABELS = {"480p": "832x480", "720p": "1280x720"}  # 官方预设 832x480


def normalize_resolution(v):
    s = str(v or "").strip().lower()
    if re.fullmatch(r"[1-9]\d*x[1-9]\d*", s):
        return s
    if s in _RES_LABELS:
        return _RES_LABELS[s]
    raise ValueError(f"无法识别 resolution={v!r}（用 480p/720p 或 WIDTHxHEIGHT）")


def frames_of(seconds):
    """秒 → InfiniteTalk 帧数（4n+1 格点，25fps），封顶官方 1000 帧。"""
    n = int(round(float(seconds) * FPS))
    n = max(5, min(MAX_FRAMES, n))
    return n - ((n - 1) % 4)  # 对齐 4n+1


def build_settings(job, wan_root):
    """按官方预设构造 settings；model_filename 不写，让 WanGP 默认 int8 自动选预量化权重。"""
    image = job["image"]
    audio = job["audio"]
    for p in (image, audio):
        if not os.path.isfile(p):
            raise FileNotFoundError(p)
    frames = frames_of(job.get("seconds", 12))
    settings = {
        "model_type": MODEL_TYPE,
        "prompt": job.get("prompt") or DEFAULT_PROMPT,
        # InfiniteTalk I2V: 图放 image_refs, 但必须显式 image_prompt_type="S" 声明它是首帧。
        # WanGP handler deepy_tools.gen_video_with_speech 把 image_start 映射到 image_refs;
        # 只给 image_refs 不声明 S -> "You must provide a Start Image"(2026-12-05 真机)。
        "image_prompt_type": "S",
        "image_refs": [image],
        "audio_guide": audio,
        "video_length": frames,          # InfiniteTalk 预设用帧数，不是 "Ns"
        "resolution": normalize_resolution(job.get("resolution", "480p")),
        "seed": int(job.get("seed", 42)),
        "num_inference_steps": 4,        # lightx2v 4 步蒸馏
        "guidance_scale": 1,
        "guidance_phases": 1,
        "audio_guidance_scale": 1,
        "flow_shift": 7,
        "sample_solver": "euler",
        "video_prompt_type": "KI",       # KI = 参考图首帧，每张开一个新滑窗
        "audio_prompt_type": "A",        # A = 驱动音频
        "speakers_locations": "0:45 55:100",
        "sliding_window_size": 81,       # 官方：81 帧滑窗才平滑
        "sliding_window_overlap": 9,
        "sliding_window_discard_last_frames": 0,
        "image_refs_relative_size": 50,
        "settings_version": 2.55,
    }
    # lightx2v 4 步 LoRA：优先用 WanGP ckpts 已软链的本地文件，否则给 HF URL 让 WanGP 拉
    lora_local = os.path.join(wan_root, "ckpts", LIGHTX2V_LORA)
    settings["activated_loras"] = [lora_local if os.path.isfile(lora_local)
                                   else "https://huggingface.co/DeepBeepMeep/Wan2.1/resolve/main/loras_accelerators/" + LIGHTX2V_LORA]
    return settings


def pick_generated(result, workdir):
    for p in (result.generated_files or []):
        path = p if isinstance(p, str) else (p.get("path") if isinstance(p, dict) else getattr(p, "path", None))
        if path and os.path.isfile(path) and path.lower().endswith((".mp4", ".mov", ".webm")):
            return path
    hits = [p for p in glob.glob(os.path.join(workdir, "wan_out", "**", "*.mp4"), recursive=True)]
    return max(hits, key=os.path.getmtime) if hits else None


def run_one(session, job, wan_root, out_dir, idx):
    name = job.get("name") or f"job{idx}"
    t0 = time.time()
    workdir = os.path.join(out_dir, "_work", name)
    os.makedirs(workdir, exist_ok=True)
    try:
        settings = build_settings(job, wan_root)
        with open(os.path.join(workdir, "settings.json"), "w") as f:
            json.dump(settings, f, ensure_ascii=False, indent=1)
        job_handle = session.submit_task(settings)
        gen = job_handle.result()
        if not gen.success:
            errs = "; ".join((getattr(e, "message", None) or str(e)) for e in (gen.errors or []))
            raise RuntimeError(f"WanGP 生成失败: {errs[:1000]}")
        src = pick_generated(gen, workdir)
        if not src:
            raise RuntimeError("WanGP 未产出 mp4，见 workdir/settings.json")
        out = os.path.join(out_dir, f"{name}.mp4")
        shutil.copyfile(src, out)
        rec = {"name": name, "ok": True, "path": out,
               "status": "OK", "elapsed_s": round(time.time() - t0, 1),
               "frames": frames_of(job.get("seconds", 12)), "fps": FPS,
               "resolution": normalize_resolution(job.get("resolution", "480p")),
               "steps": 4, "seed": int(job.get("seed", 42))}
    except Exception as e:  # noqa: BLE001
        traceback.print_exc()
        rec = {"name": name, "ok": False, "path": None,
               "status": f"EXC: {e}", "elapsed_s": round(time.time() - t0, 1)}
    print(f"\nBATCH_RESULT {json.dumps(rec, ensure_ascii=False)}", flush=True)
    return rec


def run_batch(job_file, wan_root):
    jobs = json.load(open(job_file))
    out_dir = jobs[0].get("out_dir", "/kaggle/working/outputs") if jobs else "/kaggle/working/outputs"
    os.makedirs(out_dir, exist_ok=True)
    if wan_root not in sys.path:
        sys.path.insert(0, wan_root)
    from shared.api import init  # noqa: PLC0415 - WanGP root 先入 sys.path

    print(f"🚀 InfiniteTalk batch: {len(jobs)} job(s), WanGP={wan_root}", flush=True)
    # --profile 4 = 按需分块装载（T4 15G 友好）；不传 attention（T4 无 sage）。
    session = init(root=wan_root, output_dir=os.path.join(out_dir, "_wan"),
                   cli_args=["--profile", "4"], console_output=False, console_isatty=False)
    results = []
    for idx, job in enumerate(jobs):
        print(f"\n{'#' * 70}\n# BATCH {idx + 1}/{len(jobs)}: {job.get('name')} | "
              f"{job.get('seconds')}s | {job.get('resolution', '480p')} | 4 steps", flush=True)
        results.append(run_one(session, job, wan_root, out_dir, idx))
        json.dump(results, open(os.path.join(out_dir, "batch_results.json"), "w"),
                  ensure_ascii=False, indent=1)
    print(f"\nBATCH_DONE {len(jobs)} jobs | ok={sum(r['ok'] for r in results)} "
          f"fail={sum(not r['ok'] for r in results)}", flush=True)
    return results


if __name__ == "__main__":
    ap = argparse.ArgumentParser()
    ap.add_argument("jobs_file")
    ap.add_argument("--wan-root", default="/kaggle/tmp/WanGP")
    a = ap.parse_args()
    run_batch(a.jobs_file, a.wan_root)
