# 视频超分（VSR）实测记录

> 状态：2026-12-02 首轮完成（T4 兼容档，2×）。
> 用户入口：`h3ctl upscale`；本文件只记数据，不记命令用法（用法见 `h3-vsr` skill）。

## 样片

| 项 | 值 |
|---|---|
| 源文件 | `~/Downloads/test.mov` |
| 编码 | ProRes 4444 (`yuva444p12le`)，带 alpha |
| 分辨率 | 768×448（横屏） |
| 帧率 / 帧数 | 24fps / 124 帧（5.17s） |
| 音轨 | PCM f32le 32kHz 立体声 |
| 体积 | 53.56 MB |
| 上传前处理 | 转 H.264 yuv420p + AAC 192k → `inputs/test_h264.mp4`（822KB，音轨保留） |

## 平台与参数

| 项 | 值 |
|---|---|
| Colab L4 / A100 | `POST /tun/m/assign` 连续多次 `503 Service Unavailable`；CPU 会话可分配 → GPU 容量问题，非账号权限 |
| 实际机型 | Tesla T4，14.6 GiB VRAM |
| 引擎 | `numz/ComfyUI-SeedVR2_VideoUpscaler` CLI v2.5.24 |
| 模型 | `seedvr2_ema_3b-Q4_K_M.gguf`（AInVFX repo）+ `ema_vae_fp16.safetensors` |
| 首轮失败配置 | 短边 1080 / batch 9 / 512 tile → VAE encode OOM（需 8.44GiB，上限 14.56GiB） |
| 最终配置 | 短边 896（2× → 1536×896）/ batch 5 / chunk 25 / temporal overlap 2 / 512 tile overlap 64 / BlockSwap 16 / SDPA / wavelet |
| 资源占用 | GPU 10–13 GiB / 15.4 GiB，利用率 ~98–100% |

## 耗时与成本

| 项 | 值 |
|---|---|
| 总耗时 | 8637s（约 2h 24min，06:21 → 08:45 UTC） |
| 平均吞吐 | 0.014 fps（约 71 秒/帧） |
| chunk 节奏 | 5 个 chunk，每个约 26 分钟：VAE encode ~6min → DiT ~4min → VAE decode ~16min |
| CU 消耗 | 约 3.37（余额 115.97 → 112.60） |
| 峰值显存 | ~13 GiB / 15.4 GiB |

## 产物校验

| 项 | 值 |
|---|---|
| 文件 | `outputs/vsr_t4_20261202/test_h264_upscaled_2x.mp4`（11.6 MB） |
| 视频 | H.264，1536×896（2×），24fps，124 帧，5.17s |
| 音轨 | AAC 192k 48kHz 立体声，从原片 `-c:v copy` 回混（244 帧 / 5.18s） |
| 备用 | `test_h264_upscaled_noaudio.mp4` 为 CLI 原始输出（无音轨），核对用 |

## 结论

- T4 能跑通 SeedVR2 3B GGUF Q4，但 VAE 解码极慢（2× 全片 2h24min），**不适合生产**；仅作兼容性验证。
- 短边 1080 在 T4 上不可行（OOM）；L4/A100 恢复后需用 FP8 重测。
- 生成式超分输出帧数/时长与原片一致，音轨回混链路已验证。
- 生产路径已按此结论固化为 `h3ctl upscale` + `vsr` 档案（L4/A100 默认，T4 为兼容档）。
- 待补：L4/A100 恢复后 FP8 画质/耗时对照、FlashVSR 同帧盲测。
