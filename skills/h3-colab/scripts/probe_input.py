#!/usr/bin/env python3
"""Probe local video inputs and suggest safe h3ctl upscale flags.

Usage: python3 skills/h3-colab/scripts/probe_input.py <file|directory>
"""

import json
import os
import subprocess
import sys


def probe(path):
    out = subprocess.check_output([
        "ffprobe", "-v", "error",
        "-show_entries", "stream=codec_type,codec_name,width,height,r_frame_rate,nb_frames",
        "-show_entries", "format=duration,size",
        "-of", "json", path,
    ], text=True)
    data = json.loads(out)
    video = next((s for s in data.get("streams", []) if s.get("codec_type") == "video"), {})
    audio = next((s for s in data.get("streams", []) if s.get("codec_type") == "audio"), None)
    return {
        "path": path,
        "size_mb": round(int(data.get("format", {}).get("size", 0)) / 1024**2, 1),
        "width": video.get("width"), "height": video.get("height"),
        "fps": video.get("r_frame_rate"), "frames": video.get("nb_frames"),
        "duration_s": data.get("format", {}).get("duration"),
        "audio": audio.get("codec_name") if audio else None,
        "codec": video.get("codec_name"),
    }


def main():
    if len(sys.argv) < 2:
        raise SystemExit("Usage: probe_input.py <file|directory>")
    target = sys.argv[1]
    items = []
    if os.path.isdir(target):
        for name in sorted(os.listdir(target)):
            if os.path.splitext(name)[1].lower() in (".mp4", ".mov", ".m4v", ".mkv", ".webm"):
                items.append(os.path.join(target, name))
    else:
        items.append(target)
    for path in items:
        info = probe(path)
        short = min(info["width"] or 0, info["height"] or 0)
        print(json.dumps(info, ensure_ascii=False))
        if short and short < 540:
            print("  hint: 低清草稿, L4 主力推荐 --resolution 896 --batch-size 9 --tiled --tile-size 512 --blocks 16; T4 兜底另加 --machine T4 --batch-size 5 --chunk-size 25 --model seedvr2_ema_3b-Q4_K_M.gguf")
        if not info["audio"]:
            print("  hint: 源片无音轨, 可加 --no-audio")
        if (info["codec"] or "").lower() in ("prores", "prores_ks", "prores_4444"):
            print("  hint: ProRes 建议先转 H.264/AAC 再上传, 避免 alpha/12bit 解码问题")


if __name__ == "__main__":
    main()
