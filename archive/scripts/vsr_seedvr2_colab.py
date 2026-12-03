#!/usr/bin/env python3
"""SeedVR2 one-shot upscale benchmark, designed to run inside a Colab L4/A100 VM.

Local driver (from the repo root):
    colab new -s vsr --gpu L4
    colab upload -s vsr inputs/test_h264.mp4 /content/test_h264.mp4
    colab exec -s vsr -f scripts/vsr_seedvr2_colab.py --timeout 0
    colab download -s vsr /content/vsr_out/test_h264_seedvr2_audio.mp4 outputs/

Environment overrides (set with colab exec --env KEY=VALUE):
    VSR_RESOLUTION   short-side target, default 1080 (896 = 2x for the 768x448 test clip)
    VSR_BATCH        frames per batch, must be 4n+1, default 17
    VSR_COLOR        lab|wavelet|wavelet_adaptive|hsv|adain|none, default wavelet
    VSR_DIT_MODEL    registry key, default 3B FP8; T4 needs seedvr2_ema_3b-Q4_K_M.gguf
    VSR_BLOCKS       BlockSwap blocks, default 0 (set 16 with GGUF on 15GB cards)
    VSR_TILED        1 enables VAE encode+decode tiling, default 0
    VSR_TILE_SIZE    VAE tile size, default 1024 (512 for 15GB cards)
    VSR_TILE_OVERLAP VAE tile overlap, default 128
    VSR_TEMPORAL     temporal_overlap between batches, default 3
    VSR_INPUT        remote input path, default /content/test_h264.mp4
    VSR_OUT          remote output dir, default /content/vsr_out
"""

import json
import os
import subprocess
import sys
import time

REPO = "/content/seedvr2_cli"
INPUT = os.environ.get("VSR_INPUT", "/content/test_h264.mp4")
OUT_DIR = os.environ.get("VSR_OUT", "/content/vsr_out")
RESOLUTION = os.environ.get("VSR_RESOLUTION", "1080")
BATCH = os.environ.get("VSR_BATCH", "17")
COLOR = os.environ.get("VSR_COLOR", "wavelet")
DIT_MODEL = os.environ.get("VSR_DIT_MODEL", "seedvr2_ema_3b_fp8_e4m3fn.safetensors")
BLOCKS = int(os.environ.get("VSR_BLOCKS", "0"))
TILED = os.environ.get("VSR_TILED", "0") == "1"
TILE_SIZE = os.environ.get("VSR_TILE_SIZE", "1024")
TILE_OVERLAP = os.environ.get("VSR_TILE_OVERLAP", "128")
TEMPORAL = os.environ.get("VSR_TEMPORAL", "3")


def run(cmd, cwd=None):
    print("$ " + " ".join(cmd), flush=True)
    subprocess.run(cmd, check=True, cwd=cwd)


def main():
    import torch

    if not torch.cuda.is_available():
        raise RuntimeError("No CUDA GPU in this Colab session")

    gpu = torch.cuda.get_device_name(0)
    vram_gib = round(torch.cuda.get_device_properties(0).total_memory / 1024**3, 1)
    print(f"GPU: {gpu} | VRAM: {vram_gib} GiB", flush=True)
    if not os.path.isfile(INPUT):
        raise FileNotFoundError(INPUT)

    t0 = time.time()
    run([
        sys.executable, "-m", "pip", "install", "-q",
        "omegaconf>=2.3.0", "diffusers>=0.33.1", "peft>=0.17.0",
        "rotary_embedding_torch>=0.5.3", "opencv-python", "gguf",
        "einops", "safetensors", "tqdm", "psutil", "matplotlib",
    ])
    if not os.path.isdir(REPO):
        run([
            "git", "clone", "--depth", "1",
            "https://github.com/numz/ComfyUI-SeedVR2_VideoUpscaler.git", REPO,
        ])
    os.makedirs(OUT_DIR, exist_ok=True)
    setup_s = round(time.time() - t0, 1)
    print(f"setup_s: {setup_s}", flush=True)

    upscaled = os.path.join(OUT_DIR, "test_h264_upscaled.mp4")
    cmd = [
        sys.executable, "inference_cli.py", INPUT,
        "--output", upscaled,
        "--resolution", RESOLUTION,
        "--batch_size", BATCH,
        "--temporal_overlap", TEMPORAL,
        "--uniform_batch_size",
        "--video_backend", "ffmpeg",
        "--color_correction", COLOR,
        "--attention_mode", "sdpa",
        "--dit_model", DIT_MODEL,
    ]
    if BLOCKS > 0:
        cmd += ["--blocks_to_swap", str(BLOCKS), "--dit_offload_device", "cpu"]
    if TILED:
        cmd += [
            "--vae_encode_tiled", "--vae_decode_tiled", "--vae_offload_device", "cpu",
            "--vae_encode_tile_size", TILE_SIZE,
            "--vae_encode_tile_overlap", TILE_OVERLAP,
            "--vae_decode_tile_size", TILE_SIZE,
            "--vae_decode_tile_overlap", TILE_OVERLAP,
        ]
    print("Upscale (includes first-run weight download):", flush=True)
    print("$ " + " ".join(cmd), flush=True)
    t_infer = time.time()
    subprocess.run(cmd, check=True, cwd=REPO)
    infer_s = round(time.time() - t_infer, 1)

    final = os.path.join(OUT_DIR, "test_h264_seedvr2_audio.mp4")
    run([
        "ffmpeg", "-y", "-v", "error",
        "-i", upscaled, "-i", INPUT,
        "-map", "0:v:0", "-map", "1:a:0",
        "-c:v", "copy", "-c:a", "aac", "-b:a", "192k", "-shortest",
        final,
    ])
    probe = subprocess.check_output([
        "ffprobe", "-v", "error",
        "-show_entries", "stream=codec_type,codec_name,width,height,nb_frames,r_frame_rate",
        "-show_entries", "format=duration,size",
        "-of", "json", final,
    ], text=True)

    result = {
        "gpu": gpu,
        "vram_gib": vram_gib,
        "resolution": RESOLUTION,
        "batch_size": BATCH,
        "color_correction": COLOR,
        "dit_model": DIT_MODEL,
        "blocks_to_swap": BLOCKS,
        "vae_tiled": TILED,
        "tile_size": TILE_SIZE,
        "setup_s": setup_s,
        "upscale_s": infer_s,
        "total_s": round(time.time() - t0, 1),
        "peak_vram_gib": round(torch.cuda.max_memory_allocated() / 1024**3, 2),
        "output": final,
        "probe": json.loads(probe),
    }
    print("BENCHMARK " + json.dumps(result, ensure_ascii=False), flush=True)


if __name__ == "__main__":
    main()
