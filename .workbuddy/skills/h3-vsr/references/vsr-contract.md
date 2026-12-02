# VSR 契约与引擎细节

## 用户命令

```
h3ctl upscale --input <文件|目录> [--session vsr] [--machine L4|A100|T4]
  [--resolution 1080] [--batch-size 17] [--model <registry key>]
  [--color wavelet|lab|...] [--blocks N] [--tile-size N] [--tile-overlap N]
  [--chunk-size N] [--temporal-overlap N] [--tiled] [--uniform-batch]
  [--no-audio] [--out outputs] [--poll 10] [--timeout 10800]
  [--force] [--dry-run]
```

目录输入只处理扩展名 `.mp4 .mov .m4v .mkv .webm`，逐条串行。

## HTTP 契约（外壳 8188）

1. `GET /health` → `phase=ready`
2. `POST /upload?name=<basename>`（octet-stream）→ `{"path":"<basename>"}`，文件落在 `/content/ComfyUI/input`
3. `POST /generate`：
   ```json
   {"mode":"upscale","name":"test","references":[{"path":"test.mp4","type":"video"}],
    "vsr":{"resolution":"1080","batch_size":17,"dit_model":"...","tiled":false,...}}
   ```
4. `GET /status?job_id=…` → `state` + `progress.stage/pct_est`
5. `GET /result?job_id=…` → `files[]`（name/subfolder/type）
6. `GET /files?…` → mp4 字节流

`upscale` 任务不经过 ComfyUI `/prompt`；外壳用 `colab/vsr_engine.py` 后台子进程执行，轮询 `vsr_work/<job_id>/progress.json` 与 `result.json`。

## VM 侧文件布局

- 权重：`/content/models/vsr/{ema_vae_fp16.safetensors, seedvr2_ema_3b_fp8_e4m3fn.safetensors, seedvr2_ema_3b-Q4_K_M.gguf}`
- CLI：`/content/vsr_cli/inference_cli.py`（来自 numz/ComfyUI-SeedVR2_VideoUpscaler）
- 引擎：`/content/h3/vsr_engine.py`
- 任务工作目录：`/content/h3/vsr_work/<job_id>/`，含 `engine.log`、`progress.json`、`result.json`、`upscaled_silent.mp4`
- 最终产物：`/content/ComfyUI/output/H3/<name>/<name>.mp4`，因此 `/files` 原样可用

## result.json

```json
{"ok": true, "outputs": [{"filename":"x.mp4","subfolder":"H3/x","type":"output"}],
 "elapsed_s": 123.4, "probe": {"format": {"duration":"5.17","size":"..."}}}
```

失败时 `ok=false` 且带 `error`，外壳把 job 标 failed。

## 实测记录（2026-12-02，样片 test.mov）

- 源片：ProRes 4444 + alpha、768×448、24fps、124 帧、PCM 32kHz 立体声、53MB；本地先转 H.264/AAC（822KB）再上传。
- Colab L4/A100 连续返回 `POST /tun/m/assign … 503 Service Unavailable`；T4 可分配。CPU 会话可分配，证明是 GPU 容量问题。
- T4 短边 1080 + batch 9 + GGUF Q4 + 512 tile：VAE encode 阶段 OOM（需求 8.44GiB / 限额 14.56GiB）。
- 降为短边 896 + batch 5 + 25 帧分块 + 512 tile + 16 blockswap：跑通，GPU 10–13GiB、利用率 ~100%；每 chunk 约 26 分钟（VAE decode 最慢）。
- 结论：T4 只适合兼容性冒烟；生产必须 L4/A100。

## 设计取舍

- 不用 ComfyUI 原生 SeedVR2 节点模板：CLI 对 batch/chunk/tile/blockswap 的控制更直接，且便于 ffmpeg 音轨回混与 ffprobe 校验；节点图留给后续需要可视化编排时使用。
- 外壳仍把产物写进 ComfyUI/output，是为了复用 `/result` + `/files` + 看板预览，避免新增下载端点。
- `vsr` 档案权重同时包含 3B FP8 与 GGUF Q4，L4 与 T4 共用一套 station 定义，靠 `--model` 与低显存参数切换。
