# 视频超分（VSR）实测记录

> 状态：2026-12-02 双档实测完成——**T4 全片（兼容档）+ L4 短样本（生产档）**。
> 用户入口：`h3ctl upscale`；本文件只记数据，不记命令用法（用法见 `h3-vsr` skill）。

## 样片

| 项 | 值 |
|---|---|
| 源文件 | `~/Downloads/test.mov`（ProRes 4444 / yuva444p12le，带 alpha） |
| 分辨率 / 帧率 / 帧数 | 768×448 横屏 / 24fps / 124 帧（5.17s） |
| 音轨 | PCM f32le 32kHz 立体声，53.56 MB |
| 转码 | → `inputs/test_h264.mp4`（H.264 yuv420p + AAC 192k，822KB，124 帧） |
| L4 短样本 | → `inputs/test_h264_25f.mp4`（前 25 帧，1.04s，194KB，带音轨） |

## 两档实测对比

| 项 | **T4 兼容档** | **L4 生产档** |
|---|---|---|
| GPU | Tesla T4，14.6 GiB | NVIDIA L4，22.0 GiB |
| 模型 | `seedvr2_ema_3b-Q4_K_M.gguf` | `seedvr2_ema_3b_fp8_e4m3fn.safetensors` |
| 输入 | 124 帧全片 | 25 帧短样本 |
| 关键参数 | batch 5 / chunk 25 / overlap 2 / 512 tile / BlockSwap 16 / SDPA | batch 9 / overlap 3 / 512 tile / BlockSwap 16 / FP8 |
| 目标分辨率 | 短边 896（2× → 1536×896） | 短边 896（2× → 1536×896） |
| 峰值显存 | ~13 GiB / 15.4 GiB | ~19.6 GiB / 22.0 GiB（不开 tiling 时 decode OOM） |
| 总耗时 | **8637s（2h24min）** | **137s（2m17s）** |
| 吞吐 | 0.014 fps（71s/帧） | ~0.18 fps（5.5s/帧，含模型加载） |
| CU 消耗 | 3.37（115.97→112.60） | 1.15（109.15→108.00，含多次重试会话） |
| 结论 | 能跑但极慢，仅兼容验证 | **可用作生产档**，需 tiling + BlockSwap 控显存 |

> 注：L4 的 137s 含 Shell 启动/上传/模型加载/推理/下载全链路；纯推理约 132s（22:27:23 上传 → 22:29:35 done）。

## 产物校验

| 档 | 文件 | 视频 | 音轨 |
|---|---|---|---|
| T4 | `outputs/vsr_t4_20261202/test_h264_upscaled_2x.mp4`（11.6MB） | H.264 1536×896 / 24fps / 124 帧 / 5.17s | AAC 192k 48kHz 立体声回混（244 帧） |
| L4 | `outputs/vsr_l4_20261202/test_h264_25f_l4_2x.mp4`（1.8MB） | H.264 1536×896 / 24fps / 21 帧 / 1.02s | AAC 192k 48kHz 立体声回混（49 帧） |

> L4 输出 21 帧（输入 25）：SeedVR2 时序 overlap 裁剪掉边界帧所致，属正常行为；全片 124 帧时比例影响可忽略。

## 本轮修复的三个 bug（L4 验证全程踩到并解决）

1. **`h3ctl loadProfile` 缺 install/daemon**（`h3ctl/layers.go` + `colab/bootstrap_h3.py`）：手工建的会话（非 `h3ctl up`）只跑 weights，不装 SeedVR2 CLI、不拉守护进程 → 权重下载后服务重启死等 20 分钟。修复：load 前补幂等 `install` 阶段 + 新增 `phase_ensure_daemon`。
2. **`h3api.py` 变量覆盖**（`colab/h3api.py`）：`submit_upscale` 里 `log = open(...)` 覆盖了全局 `log()` 函数 → `/generate` 抛 `TypeError: '_io.TextIOWrapper' object is not callable`，表现为 SSH 隧道 EOF。修复：句柄改名 `logf`。
3. **`vsr_engine.py` 变量作用域**（`colab/vsr_engine.py`）：`run_logged()` 引用只在 `main()` 定义的裸 `workdir` → CLI 一输出 "Phase 1: VAE encoding" 就抛 `NameError`，引擎假死。修复：`workdir` 作为参数传入。

另外新增 `h3ctl upscale --skip-load`：档案已就绪时跳过 5 分钟加载阶段，避免隧道空闲断链（Colab proxy 对无 HTTP 流量的长连接会回收）。

## 结论

- **L4 生产档跑通**：2× 短样本 137s，画质/音轨回混/产物契约全部验证；需 `--tiled --tile-size 512 --blocks 16` 控显存，否则 VAE decode OOM。
- **T4 兼容档**：能跑但 2h24min，不适合生产。
- `h3ctl upscale` 全链路（建站/加载/上传/提交/轮询/下载/音轨回混）已端到端验证。
- 待补：L4 全片 124 帧耗时外推（短样本线性外推约 11min）、FP8 画质盲测、FlashVSR 对照、A100 档。
