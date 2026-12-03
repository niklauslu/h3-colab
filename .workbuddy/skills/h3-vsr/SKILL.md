---
name: h3-vsr
description: 用 h3ctl upscale 在 Colab 上对 H3/Kaggle 低清视频做 SeedVR2 超分（480p/540p→1080p、人脸保真、音轨回混、T4 低显存档）。当用户要求"视频超分/放大到1080p/VSR/SeedVR2/把 Kaggle 草稿升成成片"时使用；不要在未确认机型与 CU 成本时直接开跑。
agent_created: true
---

# H3 视频超分（h3ctl upscale）

## 目的

把 `h3-colab` 产出的低清草稿（Kaggle 480p/540p、Colab 384×704）经 SeedVR2 单步扩散超分到 1080p/2K，自动回混原音轨，并让结果进入现有 `outputs/<name>_<时间戳>/` 交付约定。

## 铁律

- **唯一用户入口是 `h3ctl upscale`**。`scripts/vsr_seedvr2_colab.py` 只是历史验证脚本，不要在新流程里调用它；VM 侧正式引擎是 `colab/vsr_engine.py`，由外壳自动拉起。
- 不要直接操作 ComfyUI 节点或 Node 图；超分不走 `/prompt`，走 `mode=upscale` 契约。
- 默认回混原音轨；只有用户明确不要声音时才加 `--no-audio`。
- 不要擅自 `h3ctl down`；会话销毁只听用户显式指令。
- 开跑前查余额：`colab usage`。默认机型 L4；L4/A100 分配失败时再考虑 T4，且必须告知速度/CU 代价。
- `--batch-size` 必须是 `4n+1`（1/5/9/13/17/21/25/…）。

## 标准工作流

1. **探测素材**：`python3 scripts/probe_input.py <文件或目录>`，确认分辨率、帧率、帧数、音轨存在。
2. **预检计划**：`h3ctl upscale --dry-run --input <路径>`，确认档案 `vsr`、机型、端口。
3. **正式执行**：
   ```bash
   h3ctl upscale --input <文件或目录> --session vsr \
     --resolution 1080 --batch-size 17
   ```
   目录输入会逐条提交、逐条下载；不要并发提交多条，避免显存争抢。
4. **观察**：`h3ctl status vsr` 看外壳 phase 与队列；`h3ctl logs vsr -n 30` 看引擎日志。
5. **交付**：产物在 `outputs/<name>_<时间戳>/`，已回混音轨；按 6 维表（人脸保真/纹理/时序/色偏/耗时/CU）记录到 `docs/data/vsr-benchmark.md`。

## 机型与参数速查

| 机型 | 显存 | 推荐命令增量 | 说明 |
|---|---|---|---|
| L4 | 22GB | `--resolution 896 --batch-size 9 --tiled --tile-size 512 --blocks 16`（3B FP8） | **✅ 已定案的视频超分主力方案**：124 帧全片 2× 全链路 589s（9m53s，CU≈0.52，帧数无损）；25 帧短样本 137s。**必须开 tiling+BlockSwap**，否则 VAE decode OOM（19.6/22GiB）。勿用短样本外推全片 |
| A100 | 40GB | `--machine A100` | 更快但 CU 更贵；可后续加 7B 档 |
| T4 | 15GB | `--machine T4 --tiled --blocks 16 --batch-size 5 --tile-size 512 --chunk-size 25 --model seedvr2_ema_3b-Q4_K_M.gguf --resolution 896` | 仅兼容验证：124 帧 2× 耗时 8637s（≈2h24min，0.014fps） |

档案已用 `h3ctl load vsr <会话>` 加载过时，加 `--skip-load` 跳过 5 分钟加载阶段（避免隧道空闲断链）。隧道必须在 `h3ctl upscale` 同一命令内启动（`h3ctl tunnel --background <会话>`），否则本地 8188 无监听。

目标分辨率：`--resolution` 是**短边像素**。768×448 的横屏样片，`1080` 得 1851×1080；`896` 才是 2×（1536×896）。竖屏 1080×1920 需先裁切/补边，不属于纯超分，先向用户确认。

## 失败排查

- `L4/A100 Service Unavailable`：Colab 容量问题，不是账号权限。`colab sessions` 确认无僵尸；改用 T4 或稍后重试，不要无限重试。
- `prompt 不能为空` / `seconds 超出范围`：说明走到了生成分支，检查 mode 是否为 `upscale`、外壳是否为最新版。
- `VAE OOM`：优先 `--tiled --tile-size 512 --tile-overlap 64` 并降 `--batch-size`；仍失败则降 `--resolution`。
- 输出无声：确认源片有音轨、未加 `--no-audio`；用 `ffprobe` 核对输出是否有 audio stream。
- 全黑帧：把 `--color` 改 `lab`，或换 `--model seedvr2_ema_3b_fp8_e4m3fn.safetensors`；INT8/GGUF 在部分驱动下会输出黑帧。

## 更多细节

参数契约、引擎内部产物布局与实测记录见 `references/vsr-contract.md`。
