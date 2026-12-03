#!/usr/bin/env python3
"""Kaggle T4 视频超分引擎 — SeedVR2 inference_cli.py wrapper.

NOT a user-facing script. The only user entry point is `h3ctl kaggle upscale`.
每个进程处理一条视频；多卡由 SeedVR2 CLI 的 --cuda_device 0,1 原生调度
(frame-level 并行 + temporal_overlap 边界混合)，不是两条视频各占一卡。
产物落 /kaggle/working/outputs/，逐条打 BATCH_RESULT 行供 notebook 外推 Dataset。

权重策略(Kaggle T4 sm_75 无 FP8/BF16):
  3B → seedvr2_ema_3b-Q4_K_M.gguf       (cmeka/SeedVR2-GGUF, 2GB)
  7B → seedvr2_ema_7b-Q4_K_M.gguf       (cmeka/SeedVR2-GGUF, 4.76GB)
  VAE → ema_vae_fp16.safetensors         (numz/SeedVR2_comfyUI, 501MB)
必须开 BlockSwap + VAE tiling, 否则 T4 15GB OOM。
"""

import argparse
import json
import os
import subprocess
import sys
import time

CLI_DIR = "/kaggle/tmp/vsr_cli"
MODEL_DIR = "/kaggle/tmp/vsr_models"
OUT_DIR = "/kaggle/working/outputs"


def log(msg):
    print(f"[vsr] {msg}", flush=True)


def probe(path):
    try:
        raw = subprocess.check_output([
            "ffprobe", "-v", "error",
            "-show_entries", "stream=codec_type,codec_name,width,height,nb_frames,r_frame_rate",
            "-show_entries", "format=duration,size",
            "-of", "json", path,
        ], text=True)
        return json.loads(raw)
    except Exception as e:  # noqa: BLE001
        return {"error": str(e)}


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--video", required=True, help="输入视频绝对路径")
    ap.add_argument("--output", required=True, help="最终 mp4 绝对路径")
    ap.add_argument("--name", default="", help="产物逻辑名(用于 BATCH_RESULT name)")
    ap.add_argument("--dit-model", required=True, help="DiT 权重文件名(在 MODEL_DIR)")
    ap.add_argument("--cuda-device", default="0", help="SeedVR2 原生多卡: 0 或 0,1 (frame-level 并行)")
    ap.add_argument("--resolution", type=int, default=896, help="短边目标像素")
    ap.add_argument("--batch-size", type=int, default=9, help="必须 4n+1")
    ap.add_argument("--color", default="wavelet")
    ap.add_argument("--attention", default="sdpa")
    ap.add_argument("--blocks", type=int, default=32, help="BlockSwap 数(3B≤32, 7B≤36)")
    ap.add_argument("--tile-size", type=int, default=512)
    ap.add_argument("--tile-overlap", type=int, default=64)
    ap.add_argument("--chunk-size", type=int, default=0)
    ap.add_argument("--load-cap", type=int, default=0, help="只处理前 N 帧(探路用, 0=全片)")
    ap.add_argument("--temporal-overlap", type=int, default=3, help="GPU/批次边界混合帧数(0-16, 推荐 2-4)")
    ap.add_argument("--prepend-frames", type=int, default=0, help="片头补反转帧数(多卡官方示例用 4)")
    ap.add_argument("--uniform-batch", action="store_true")
    ap.add_argument("--skip-audio", action="store_true")
    ap.add_argument("--seed", type=int, default=42)
    a = ap.parse_args()

    os.makedirs(os.path.dirname(a.output) or ".", exist_ok=True)
    os.makedirs(OUT_DIR, exist_ok=True)
    t0 = time.time()
    rec = {"name": a.name or os.path.basename(a.video), "ok": False, "error": None,
           "model": a.dit_model, "path": a.output}

    try:
        src = a.video
        if not os.path.isfile(src):
            raise FileNotFoundError(src)
        if not os.path.isfile(os.path.join(CLI_DIR, "inference_cli.py")):
            raise RuntimeError("SeedVR2 CLI 未安装: 检查 notebook cell 1")
        dit = os.path.join(MODEL_DIR, a.dit_model)
        if not os.path.isfile(dit):
            raise FileNotFoundError(f"DiT 权重缺失: {dit}")
        vae = os.path.join(MODEL_DIR, "ema_vae_fp16.safetensors")
        if not os.path.isfile(vae):
            raise FileNotFoundError(f"VAE 权重缺失: {vae}")

        intermediate = a.output.replace(".mp4", "_silent.mp4")
        cmd = [
            sys.executable, "inference_cli.py", src,
            "--output", intermediate,
            "--resolution", str(a.resolution),
            "--batch_size", str(a.batch_size),
            "--temporal_overlap", str(a.temporal_overlap),
            "--video_backend", "ffmpeg",
            "--color_correction", a.color,
            "--attention_mode", a.attention,
            "--dit_model", a.dit_model,
            "--model_dir", MODEL_DIR,
            "--cuda_device", a.cuda_device,
            "--seed", str(a.seed),
        ]
        if a.chunk_size > 0:
            cmd += ["--chunk_size", str(a.chunk_size)]
        if a.load_cap > 0:
            cmd += ["--load_cap", str(a.load_cap)]
        if a.prepend_frames > 0:
            cmd += ["--prepend_frames", str(a.prepend_frames)]
        if a.uniform_batch:
            cmd += ["--uniform_batch_size"]
        if a.blocks > 0:
            cmd += ["--blocks_to_swap", str(a.blocks), "--dit_offload_device", "cpu"]
        # T4 15GB 必开 VAE tiling, 否则 decode OOM(与 Colab L4 实测同坑)
        cmd += [
            "--vae_encode_tiled", "--vae_decode_tiled",
            "--vae_offload_device", "cpu",
            "--vae_encode_tile_size", str(a.tile_size),
            "--vae_encode_tile_overlap", str(a.tile_overlap),
            "--vae_decode_tile_size", str(a.tile_size),
            "--vae_decode_tile_overlap", str(a.tile_overlap),
        ]
        log(f"CUDA devices: {a.cuda_device} (temporal_overlap={a.temporal_overlap})")
        log(f"$ {' '.join(cmd)}")
        rc = subprocess.call(cmd, cwd=CLI_DIR)
        if rc != 0:
            raise RuntimeError(f"SeedVR2 CLI 退出码 {rc}")
        if not os.path.isfile(intermediate):
            raise RuntimeError(f"CLI 未产出文件: {intermediate}")

        if a.skip_audio:
            os.replace(intermediate, a.output)
        else:
            # SeedVR2 CLI 不保留音轨: 从原片无损回混(-c:v copy)。
            mux = [
                "ffmpeg", "-y", "-v", "error",
                "-i", intermediate, "-i", src,
                "-map", "0:v:0", "-map", "1:a:0?",
                "-c:v", "copy", "-c:a", "aac", "-b:a", "192k", "-shortest",
                a.output,
            ]
            mp = subprocess.run(mux, capture_output=True, text=True)
            if mp.returncode != 0:
                raise RuntimeError(f"音轨回混失败: {mp.stderr[-400:]}")

        rec.update(ok=True, elapsed_s=round(time.time() - t0, 1),
                   probe=probe(a.output), size_bytes=os.path.getsize(a.output))
        log(f"完成 {a.name}: {rec['elapsed_s']}s")
    except Exception as e:  # noqa: BLE001
        rec["error"] = str(e)
        rec["elapsed_s"] = round(time.time() - t0, 1)
        log(f"ERROR: {e}")

    print("BATCH_RESULT " + json.dumps(rec, ensure_ascii=False), flush=True)
    with open(os.path.join(OUT_DIR, "batch_results.json"), "a", encoding="utf-8") as f:
        f.write(json.dumps(rec, ensure_ascii=False) + "\n")


if __name__ == "__main__":
    main()
