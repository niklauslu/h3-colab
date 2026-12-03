#!/usr/bin/env python3
"""VSR station-side engine — SeedVR2 CLI wrapper used by h3api upscale jobs.

NOT a user-facing script. The only user entry point is `h3ctl upscale`.
h3api submits a job by launching this process; it writes progress.json and
result.json into --workdir, then exits. Output video lands in ComfyUI/output
so the existing /result + /files contract can serve it unchanged.
"""

import argparse
import json
import os
import subprocess
import sys
import time

CLI_DIR = "/content/vsr_cli"
CUI_INPUT = os.environ.get("H3_CUI_INPUT", "/content/ComfyUI/input")
CUI_OUTPUT = os.environ.get("H3_CUI_OUTPUT", "/content/ComfyUI/output")


def write_json(path, obj):
    tmp = f"{path}.tmp"
    with open(tmp, "w") as f:
        json.dump(obj, f, ensure_ascii=False)
    os.replace(tmp, path)


def progress(workdir, stage, pct):
    write_json(os.path.join(workdir, "progress.json"),
               {"stage": stage, "pct": round(float(pct), 1), "ts": time.time()})


def run_logged(cmd, log, cwd=None, workdir=None):
    # 坑(2026-12-02 L4 实测): workdir 必须由 main() 显式传入 —— 曾在这里引用裸
    # workdir(只在 main 局部定义), CLI 一输出 "Phase 1: VAE encoding" 就抛
    # NameError 杀死引擎, result.json 落 {"error": "name 'workdir' is not defined"}。
    log.write(f"$ {' '.join(cmd)}\n")
    log.flush()
    p = subprocess.Popen(cmd, cwd=cwd, stdout=subprocess.PIPE,
                         stderr=subprocess.STDOUT, text=True, bufsize=1)
    for line in p.stdout:
        log.write(line)
        log.flush()
        low = line.lower()
        if workdir and "phase 1: vae encoding" in low:
            progress(workdir, "vae_encode", 10)
        elif workdir and "phase 2: dit upscaling" in low:
            progress(workdir, "dit", 40)
        elif workdir and "decoding batch" in low:
            progress(workdir, "vae_decode", 70)
    return p.wait()


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--video", required=True, help="basename of uploaded video in ComfyUI/input")
    ap.add_argument("--output", required=True, help="final mp4 absolute path")
    ap.add_argument("--subfolder", required=True, help="ComfyUI output subfolder for /files")
    ap.add_argument("--filename", required=True, help="output filename for /files")
    ap.add_argument("--workdir", required=True)
    ap.add_argument("--model-dir", default="/content/models/vsr")
    ap.add_argument("--resolution", default="1080", help="short-edge target")
    ap.add_argument("--batch-size", default="17", help="must be 4n+1")
    ap.add_argument("--dit-model", default="seedvr2_ema_3b_fp8_e4m3fn.safetensors")
    ap.add_argument("--color", default="wavelet")
    ap.add_argument("--attention", default="sdpa")
    ap.add_argument("--blocks", type=int, default=0)
    ap.add_argument("--tile-size", type=int, default=1024)
    ap.add_argument("--tile-overlap", type=int, default=128)
    ap.add_argument("--chunk-size", type=int, default=0)
    ap.add_argument("--temporal-overlap", type=int, default=3)
    ap.add_argument("--uniform-batch", action="store_true")
    ap.add_argument("--tiled", action="store_true")
    ap.add_argument("--skip-audio", action="store_true")
    a = ap.parse_args()

    os.makedirs(a.workdir, exist_ok=True)
    os.makedirs(os.path.dirname(a.output), exist_ok=True)
    progress(a.workdir, "start", 0)
    t0 = time.time()
    result = {"ok": False, "outputs": [], "error": None}
    log = open(os.path.join(a.workdir, "engine.log"), "w")

    try:
        src = os.path.join(CUI_INPUT, os.path.basename(a.video))
        if not os.path.isfile(src):
            raise FileNotFoundError(src)
        if not os.path.isfile(os.path.join(CLI_DIR, "inference_cli.py")):
            raise RuntimeError("SeedVR2 CLI 未安装: 检查 vsr 档案 stage_install")

        intermediate = os.path.join(a.workdir, "upscaled_silent.mp4")
        cmd = [
            sys.executable, "inference_cli.py", src,
            "--output", intermediate,
            "--resolution", a.resolution,
            "--batch_size", a.batch_size,
            "--temporal_overlap", str(a.temporal_overlap),
            "--video_backend", "ffmpeg",
            "--color_correction", a.color,
            "--attention_mode", a.attention,
            "--dit_model", a.dit_model,
            "--model_dir", a.model_dir,
        ]
        if a.chunk_size > 0:
            cmd += ["--chunk_size", str(a.chunk_size)]
        if a.uniform_batch:
            cmd += ["--uniform_batch_size"]
        if a.blocks > 0:
            cmd += ["--blocks_to_swap", str(a.blocks), "--dit_offload_device", "cpu"]
        if a.tiled:
            cmd += [
                "--vae_encode_tiled", "--vae_decode_tiled",
                "--vae_offload_device", "cpu",
                "--vae_encode_tile_size", str(a.tile_size),
                "--vae_encode_tile_overlap", str(a.tile_overlap),
                "--vae_decode_tile_size", str(a.tile_size),
                "--vae_decode_tile_overlap", str(a.tile_overlap),
            ]
        rc = run_logged(cmd, log, cwd=CLI_DIR, workdir=a.workdir)
        if rc != 0:
            raise RuntimeError(f"SeedVR2 CLI 退出码 {rc}, 见 engine.log")
        progress(a.workdir, "mux_audio", 96)

        if a.skip_audio:
            os.replace(intermediate, a.output)
        else:
            # SeedVR2 CLI 不保留音轨: 从原片无损回混(-c:v copy), 用 ? 兼容无音轨输入。
            mux = [
                "ffmpeg", "-y", "-v", "error",
                "-i", intermediate, "-i", src,
                "-map", "0:v:0", "-map", "1:a:0?",
                "-c:v", "copy", "-c:a", "aac", "-b:a", "192k", "-shortest",
                a.output,
            ]
            mp = subprocess.run(mux, capture_output=True, text=True)
            if mp.returncode != 0:
                raise RuntimeError(f"音轨回混失败: {mp.stderr[-500:]}")

        probe = subprocess.check_output([
            "ffprobe", "-v", "error",
            "-show_entries", "stream=codec_type,codec_name,width,height,nb_frames,r_frame_rate",
            "-show_entries", "format=duration,size",
            "-of", "json", a.output,
        ], text=True)
        progress(a.workdir, "done", 100)
        result.update(ok=True, elapsed_s=round(time.time() - t0, 1),
                      outputs=[{"filename": a.filename, "subfolder": a.subfolder,
                                "type": "output"}],
                      probe=json.loads(probe))
    except Exception as e:  # noqa: BLE001
        result["error"] = str(e)
        result["elapsed_s"] = round(time.time() - t0, 1)
        log.write(f"ERROR: {e}\n")
        log.flush()
    finally:
        log.close()
        write_json(os.path.join(a.workdir, "result.json"), result)


if __name__ == "__main__":
    main()
