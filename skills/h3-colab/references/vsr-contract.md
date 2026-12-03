# VSR 契约与引擎细节

## 用户命令

```
h3ctl upscale --input <文件|目录> [--session vsr] [--machine L4|A100|T4]
  [--port 8188] [--comfy-port 8189]
  [--resolution 1080] [--batch-size 17] [--model <registry key>]
  [--color wavelet|lab|...] [--blocks N] [--tile-size N] [--tile-overlap 64]
  [--chunk-size N] [--temporal-overlap 3] [--tiled] [--uniform-batch]
  [--no-audio] [--out <dir>] [--poll 10] [--timeout 10800]
  [--skip-load] [--force] [--dry-run]
```

目录输入只处理扩展名 `.mp4 .mov .m4v .mkv .webm`，逐条串行。

## HTTP 契约（外壳 8188）

1. `GET /health` → `phase=ready`
2. `POST /upload?name=<basename>`（octet-stream）→ `{"path":"<basename>"}`，文件落在 `/content/ComfyUI/input`
3. `POST /generate`：
   ```json
   {"mode":"upscale","name":"test","references":[{"path":"test.mp4","type":"video"}],
    "vsr":{"resolution":1080,"batch_size":17,"dit_model":"...","tiled":false,"tile_overlap":64,...}}
   ```
4. `GET /status?job_id=…` → `state` + `progress.stage/pct_est`
5. `GET /result?job_id=…` → `files[]`（name/subfolder/type）
6. `GET /files?…` → mp4 字节流

`upscale` 任务不经过 ComfyUI `/prompt`；外壳用 `runtime/colab/vsr_engine.py` 后台子进程执行，轮询 `vsr_work/<job_id>/progress.json` 与 `result.json`。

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

## 实测记录（2026-12-02 ~ 12-03 定案，样片 `inputs/test_h264.mp4`）

- 源片：ProRes 4444 + alpha、768×448、24fps、124 帧、PCM 32kHz 立体声、53MB；本地先转 H.264/AAC（`inputs/test_h264.mp4`，822KB）再上传。
- **L4 主力方案（2026-12-03 定案）**：3B FP8 + `--resolution 896 --batch-size 9 --tiled --tile-size 512 --blocks 16`；124 帧全片 2× 全链路 **589s（9m53s）**、**CU≈0.52**、峰值显存 ~19.6/22 GiB；产物 1536×896 / 24fps / 124 帧无损 + AAC 回混（样片已入库 `samples/vsr/test_h264_l4_full_2x.mp4`）。**L4 必须开 `--tiled --blocks 16`**，否则 VAE decode OOM。
- **T4 兼容兜底**：GGUF Q4 + `--resolution 896 --batch-size 5 --chunk-size 25 --tiled --tile-size 512 --blocks 16` 跑通全片，但耗时 **8637s（2h24min，CU≈3.37）**，仅作 L4 分配不到时的兜底。
- 完整对比方法论与数据见 `docs/data/vsr-benchmark.md`。

## 设计取舍

- 不用 ComfyUI 原生 SeedVR2 节点模板：CLI 对 batch/chunk/tile/blockswap 的控制更直接，且便于 ffmpeg 音轨回混与 ffprobe 校验；节点图留给后续需要可视化编排时使用。
- 外壳仍把产物写进 ComfyUI/output，是为了复用 `/result` + `/files` + 看板预览，避免新增下载端点。
- `vsr` 档案权重同时包含 3B FP8 与 GGUF Q4，L4 与 T4 共用一套 station 定义，靠 `--model` 与低显存参数切换。
