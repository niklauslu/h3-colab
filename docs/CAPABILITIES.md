# 能力矩阵（平台 × 能力）

> 最后更新：2026-12-05 · 对应 h3ctl v0.3.10（Kaggle `infinitetalk` 口播线 `h3ctl kaggle avatar` **真机出片**：10s/48min/≈1.09h GPU/0 CU，样片 `samples/avatar/infinitetalk_kaggle_probe.mp4`）。v0.3.9：新增该线（WanGP headless I2V + lightx2v 4 步，0 CU）。v0.3.8：口播数字人真机全部结题：`havatar`×L4 实测 4h/条无产物、`longcat`×L4 出片但 1h/条只覆盖首个滑窗、`longcat`×T4 加载阶段 AssertionError，**三条路径均不可生产**，要分钟级交付需 A100；样片 `samples/avatar/longcat_l4_probe.mp4`。v0.3.6：havatar 真机实测 + resolution/sage 两坑修复。v0.3.5：新增口播数字人 `h3ctl gen --mode avatar`、gate ≥24G、看板新增 `avatar` 能力。v0.3.4：Kaggle 视频超分改 SeedVR2 原生多卡 frame-level 并行；v0.3.3：生图全链路收官。
> 单一事实源：本文件 + `h3ctl stations` + 看板 `/api/state.capabilities`。

## 总览（功能 × 平台）

| 功能 | Google Colab | Kaggle T4×2（0 CU · 45h/周） |
|---|---|---|
| **生视频** | ✅ `h3pika` / `h3turbo` / `h3omni` × A100<br>入口 `h3ctl gen --mode t2v\|fl2v\|ref2v` | ✅ Wan2GP H3 批处理，480p/720p<br>入口 `h3ctl kaggle gen` |
| **生图** | ✅ `qwen21t` × L4 / `zimage` × T4 / `h3image` × A100（**多 `--lora` + `--upscale 2x\|4x` 均已实机通过**）<br>入口 `h3ctl gen --mode t2i\|edit\|iupscale` | ✅ 无头 ComfyUI：**`qwen21t` T4×2 跨卡常驻（t2i 热态 26s/张 ⭐ · 中文/RGBA/单双图编辑全通）** / `zimage`（单卡 32s · 双卡 ~25s · LoRA 36–40s）<br>入口 `h3ctl kaggle image` |
| **视频超分** | ✅ **主力方案已定**：`vsr` × **L4 双档**（3B FP8 9m53s/CU≈0.52 吞吐主力 · 7B FP8 11m30s/CU≈0.46 画质优选）；T4 仅兼容兜底<br>入口 `h3ctl upscale` | 🟡 **原生多卡短样本实测通过**：SeedVR2 `--cuda_device 0,1` 单任务 frame-level 并行 + `temporal_overlap=3` 边界混合，3B GGUF Q4 25 帧零 OOM、两卡全程参与已坐实。1s 素材端到端 17m21s / GPU 0.21h，比 Colab L4 同 25 帧慢 7.6×（GPU 代差+FP8 为主，非多卡）；不宜按秒碎片跑。**7B 预计耗时过长已决定不测**；全片/单卡基线待做<br>入口 `h3ctl kaggle upscale` |
| **口播数字人** | ⚠️ `havatar` × **L4** 实测 4h/条无产物、`longcat` × L4 实测出片但 1h/条、`longcat` × T4 加载阶段即失败，**三条 Colab 路径均不可生产**（要分钟级需 A100，未测）<br>入口 `h3ctl gen --mode avatar --ref 人像 --audio 音频` | 🟢 **`infinitetalk` I2V 真机出片**（WanGP headless + lightx2v 4 步，0 CU；10s/48min/≈1.09h GPU，样片 `samples/avatar/infinitetalk_kaggle_probe.mp4`）<br>入口 `h3ctl kaggle avatar --ref 人像 --audio 音频`；非分钟级生产 |

图例：✅ 可用 · 🟡 规划/未评估 · ⛔ 不可用。

## Colab 站点矩阵明细（与 `h3ctl stations` 同源）

| 档案 | 默认机型 | 显存下限 | 类别 | 用途与热跑实测 | 冷启动增量 | 单条成本参考 |
|---|---|---|---|---|---|---|
| `h3pika` | A100 | ≥34G | video | 视频·ref2v 主力 Pika 6 步（ref2v 107s ⭐ / t2v 102s ⭐） | DiT+LoRA ~53GB | ~0.2 CU/条 |
| `h3turbo` | A100 | ≥34G | video | 视频·官方 turbo 抽屉 + Pika 双 LoRA（fl2v 4 步 92s ⭐） | 双底模+LoRA ~81GB | ~0.2 CU/条 |
| `h3omni` | A100 | ≥34G | video | 视频·全能单 DiT（OmniRef，ref2v 139s） | Omni DiT ~52GB | ~0.26 CU/条 |
| `h3image` | A100 | ≥34G | image | 生图·H3 全模态（6 步 CFG-free，编辑 16s ⭐ / 16 参考） | image DiT+VAE ~49GB | ~0.04–0.14 CU |
| `qwen21t` | L4 | ≥14G | image | 生图便宜档·Qwen2.1-Turbo 20B INT8（t2i/编辑/中文/RGBA 21s ⭐） | ~30GB | ~0.01 CU/张 |
| `zimage` | T4 | ≥14G | image | 生图最便宜档·Z-Image-Turbo 6B（8 步热跑 53s） | ~21GB | ~0.02 CU/张 |
| `vsr` | L4 | ≥14G | vsr | 视频超分·SeedVR2 双档（3B FP8 9m53s/CU≈0.52 主力 · 7B FP8 11m30s/CU≈0.46 画质优选；124 帧 / 音轨回混）；T4 兜底 | DiT+VAE：3B ~4.5GB / 7B ~9GB | L4 0.46–0.52 CU |
| `havatar` | L4 | ≥24G | avatar | 口播·HunyuanVideo-Avatar（WanGP 官方 INT8 预量化 + sdpa；单条 13s/12.25s 格点） | INT8 权重 ~14GB + TE/VAE | 实测 4h/条无产物·L4 不可用（CU≈3.1） |
| `longcat` | L4 | ≥14G | avatar | 口播探针·LongCat Avatar 1.6（8 步蒸馏 + KV Q4_RAM；93 帧滑窗） | INT8 ~14GB + 双 LoRA | 实测出片 1h/条·不可生产（CU≈4.31；T4 加载失败） |
| `h3core` | A100 | ≥34G | video | 共享底座预载（TE + 双 VAE） | ~30.5GB | — |
| `h3tao` | A100 | ≥34G | video | fl2v 实验·TaoMate 3 步（已挂起） | DiT+LoRA ~24GB | — |

**默认路由**：t2v → `h3pika` · fl2v → `h3turbo` 4 步 · ref2v → `h3pika` · 生图/中文/编辑 → `qwen21t` × L4（或 Kaggle `zimage` 0 CU）· 超分 → `vsr` × L4 · 口播数字人 → **Kaggle `infinitetalk` 0 CU 优先**（Colab 三路径均不可生产：`havatar`/`longcat`）。

## 各能力详情

### Colab · 生图

- 档案：`zimage`（T4，最便宜，~53s/张）、`qwen21t`（L4，中文文字/透明 RGBA/多参考/局部编辑，~21s/张）、`h3image`（A100，H3 全模态，~16s/张）。
- 命令：`h3ctl up <档案> [会话]` → `h3ctl gen --mode t2i|edit [--lora hf:repo:file[@0.8] | https://...[@0.8] | /local/file.safetensors[@0.8]] [--upscale 2x|4x] …`（支持可重复多 LoRA 叠加与 2×/4× 内联超分；已有图片独立超分用 `--mode iupscale --ref 原图.png=image --upscale 2x|4x`，默认 `4x-UltraSharp`，T4 实测 1024→2048 仅 **28s**）。
- 成本：~0.01–0.02 CU/张（qwen21t/zimage），L4 性价比最高。

### Colab · 生视频

- 档案：`h3pika`（ref2v 主力 ~107s）、`h3turbo`（fl2v ~92s）、`h3omni`（全能单 DiT 139s）；默认 A100。
- 命令：`h3ctl up h3pika h3` → `h3ctl gen --mode t2v|fl2v|ref2v …`。
- 分辨率：384×704 抽卡档 / 768×1344 HD 档，9:16 自动对齐官方帧格点；HD 294 帧 ≈ 0.6 CU。

### Colab · 视频超分（✅ 主力方案已定：L4 × SeedVR2 双档）

- **选定方案（2026-12-03 定案）**：**所有超分推荐使用 Colab L4**。`vsr` × **L4** 为视频超分默认主力平台，模型分双档——**3B FP8 吞吐主力** / **7B FP8 画质优选**；T4 实测效率过慢（124 帧 2h24min vs L4 同片 9m53s，慢约 14.7×），仅兼容兜底（GGUF Q4 + BlockSwap + VAE tiling）；A100 未实测超分。本机 M4 / MLX、FlashVSR 均不属于本项目方案。
- 命令（3B 主力，默认）：`h3ctl upscale --input <文件|目录> --session vsr --resolution 896 --batch-size 9 --tiled --tile-size 512 --blocks 16`；档案已加载过可加 `--skip-load`。
- 命令（7B 优选）：同上改 `--blocks 32 --model seedvr2_ema_7b_fp8_e4m3fn_mixed_block35_fp16.safetensors`（**文件名必须精确**，CLI registry 只认 AInVFX 混合精度版，numz 纯 fp8 名会被 argparse 拒收）。
- 引擎：`runtime/colab/vsr_engine.py` 调 SeedVR2 单步 DiT CLI，ffmpeg 无损回混原音轨，产物落统一产物目录（默认 `~/.h3ctl/outputs/<name>_<时间戳>/`，支持 `h3ctl config set output_dir` / `--out`）。
- 契约：`mode=upscale`，不经 ComfyUI `/prompt`；看板可观测。
- **四组实测（2026-12-02/03）**：L4 3B FP8 25 帧短样本 137s（CU≈1.15）；**L4 3B 124 帧全片 589s（9m53s，CU≈0.52，1536×896+124帧+AAC 无损）**；**L4 7B 124 帧全片 690s（11m30s，引擎净 670.81s，CU≈0.46，画质可辨提升）**；T4 GGUF Q4 124 帧全片 8637s（2h24min，CU≈3.37）。同为 124 帧输入时 L4/T4 ≈ 14.7×（整档方案差，非纯 GPU 差）。L4 不开 tiling 时 VAE decode OOM（19.6/22GiB），需 `--tiled --blocks 16`（7B 用 `--blocks 32`）。
- **选档**：批量/时效优先 → 3B；人脸特写/毛发织物/成片交付 → 7B（仅慢 14%、成本更低、质感更优）。
- **实验 B/C 已取消（12-03）**：L4 方案已满足生产需要，无需进一步拆解 GPU 单项差异或做画质盲测。实验 D（3B vs 7B 同卡单变量对比）已完成。对比契约与结论见 `data/vsr-benchmark.md`。
- 早期验证脚本 `archive/scripts/vsr_seedvr2_colab.py` **不是用户入口**，已归档。

### Colab · 口播数字人（`h3ctl gen --mode avatar`）

- **主力 `havatar` × L4**：HunyuanVideo-Avatar（`hunyuan_avatar` 架构），经 WanGP headless API 加载官方 `hunyuan_video_avatar_720_quanto_bf16_int8`（~14GB，WanGP 默认 `transformer_quantization=int8` 自动选中）+ `sage-attention`（L4 sm_89 内核）+ `--profile 4` 分块装载；gate ≥24G（**不复用 vsr 的 14G**）。L4 24G 是社区实测最低门槛，INT8 后宽松。
- **探针 `longcat` × L4**：LongCat Avatar 1.6（`longcat_avatar_v1_6`），官方 8 步蒸馏配方（DMD+OPSD 双 LoRA，`guidance=1`、`sample_solver=distill`） + KV Cache `Q4_RAM` 流式（`--kv-cache Q4_RAM`，五档 Disabled/INT8/Q4/INT8_RAM/Q4_RAM）；全精度需 32G VRAM+60G RAM；**实测已结题**：L4 峰值仅 9.8GB、gate 降至 ≥14G，但 T4 因 `sm_75` 无 BF16 在加载阶段断言失败（非显存门槛），L4 出片 1h/条仅首滑窗、均不可生产。滑动窗分钟级，40~80s 窗后面部漂移为已知限制。
- 命令：`h3ctl up havatar havatar`（或 `longcat`）→ `h3ctl gen --mode avatar --ref 人像.jpg --audio 旁白.wav --seconds 12 --name demo [--profile havatar|longcat] [--kv-cache Q4_RAM] [--resolution 720p]`。产物落统一目录（默认 `~/.h3ctl/outputs/<name>_<时间戳>/`），看板可观测、CU 记账。
- 引擎：`runtime/colab/avatar_engine.py`（WanGP `shared.api` 作为库调用，非用户脚本）；契约 `mode=avatar` 不经 ComfyUI `/prompt`，复用 `/result`+`/files`。**WanGP 单进程单卡，不做双卡合跑**。
- 冷启动：HF CDN 直连预取 INT8 权重；官方预量化文件即天然落盘缓存，会话内二次起直接命中（无需 `--save-quantized`，该 flag 对 avatar 反而关量化）。
- 许可：HunyuanAvatar = **Tencent Hunyuan Community License**（非 Apache：月活 >1 亿需单独授权、地域排除 EU/UK/韩国、不得蒸馏改进他模、须标 "Powered by Tencent Hunyuan"）；LongCat 1.6 权重 = **MIT**（不授予美团商标/专利）。详见 `data/avatar-benchmark.md` credits。
- 实测数据与 A/B 结论见 `data/avatar-benchmark.md`。**2026-12-04 L4 真机两档案均已实测结题：`havatar` 13B 单条约 4h（主动终止、无产物、CU≈3.1），`longcat` 8 步蒸馏约 1h 出片（93 帧/3.72s、CU≈4.31、样片 `samples/avatar/longcat_l4_probe.mp4`）；两者 L4 均不可生产，要分钟级交付需 A100（未测）。**

### Kaggle · 生视频

- 引擎：Wan2GP 张量并行 H3 路径，T4×2，零 CU（45h GPU/周）。
- 命令：`h3ctl kaggle gen --name X --prompt-file F.txt --ref 设定.jpg --resolution 480p --seconds 5`。
- 分辨率：352×640 / 480×832 / 544×960 / 704×1280（上限 720p）。
- 批量：`--jobs jobs.json`，一个 kernel 连跑多条，逐条外推 Dataset。

### Kaggle · 口播数字人（`infinitetalk`，WanGP headless，0 CU）

- **模型**：InfiniteTalk（MeiGen-AI，Apache-2.0）I2V 单说话人 480p 14B，经 WanGP `shared.api` headless 调用（**不走 ComfyUI/隧道**）；官方 INT8 预量化权重 `wan2.1_infinitetalk_single_14B_quanto_mbf16_int8.safetensors` + **lightx2v 4 步蒸馏 LoRA**（`Wan21_I2V_14B_lightx2v_cfg_step_distill_lora_rank64`）。
- **契约**：一图（`--ref`，I2V 首帧 `image_refs` **+ 必须显式 `image_prompt_type="S"` 与 `image_start` 三件套**，headless 直传不走 deepy 工具层映射）+ 一段音频（`--audio`，`audio_guide`）→ 口播 mp4；`video_prompt_type=KI`、`audio_prompt_type=A`，滑窗 81/overlap 9（逐段续写 81→153→225→249），帧数 4n+1@25fps，上限 ~40s（官方 `--max_frame_num` 1000 帧）。任务模板按 10~15s 切（剪辑粒度）。
- **🟢 真机（2026-12-05）**：闪电猫图 + 10.13s 音频 + 10s + 480p 出片 `samples/avatar/infinitetalk_kaggle_probe.mp4`（249 帧/9.96s/848×464/H.264+AAC），引擎 48.4min、GPU 配额 ≈1.09h、0 CU；猫脸形象稳定但口型驱动弱（非真人分布）。**是唯一跑通的口播路径，但 48min/条仍非分钟级生产**。详见 `data/avatar-benchmark.md`。
- **命令**：`h3ctl kaggle avatar --name X --ref 人像.jpg --audio 旁白.wav --seconds 12 --resolution 480p`；批量 `--jobs jobs.avatar.json`（逐条外推 Dataset 增量拉回）；`--dry-run` 只组 notebook。
- **引擎**：`runtime/kaggle/engine/run_infinitetalk.py`（仿 `run_h3_batch.py` 的 `BATCH_RESULT` 逐条契约，但走 WanGP `shared.api`）；notebook 模板 `step1_infinitetalk.py`（装依赖 + 预取 INT8/LoRA）+ `step2_infinitetalk.py`（注入 jobs/refs/audio + 跑批 + 外推）。
- **显存**：T4 `sm_75` 无 BF16/FP8，INT8 + WanGP mmgp `--profile 4` 分块换出；不传 attention（T4 无 sage，硬传静默零产物 — 2026-12-04 avatar 实测坑）。WanGP 主线单进程单卡，`T4×2` 当前按单卡跑；官方 torchrun+FSDP/Ulysses 双卡合跑一条是可选后续项（sm_75 未验证，失败即记录停）。
- **成本**：0 CU，占 Kaggle 45h/周配额。实测数据与目检见 `data/avatar-benchmark.md`。

### Kaggle · 生图（`zimage` 实机已验证，0 CU）

- 栈：ComfyUI 无头批处理（本地 `127.0.0.1:8188/8189`，装在 `/kaggle/tmp/ComfyUI`），由 Go `h3ctl kaggle image` 组装 notebook 并推送/轮询/拉产物/自动补做。
- 档案：`zimage`（`Comfy-Org/z_image_turbo`，t2i，**实测冷启动 2m44s，单卡热态 32.0s/张 ≈ 112 张/h；T4×2 双卡并行有效 ~25s/张 ≈ 144 张/h，peak RAM 27.1GB，`--workers auto` 在 N ≥ 8 时自动启双卡；已支持单/多 LoRA 叠加，热态 36.1–40.0s/张，peak RAM 22.6GB**）与 **`qwen21t`（`Comfy-Org/Qwen-Image-2.1` INT8，17.29 GB，T4×2 经 `ComfyUI-MultiGPU` 跨卡全常驻，零 offload，实测 t2i 热态 26.0s/张 ≈ 138 张/h、单图编辑 52.4s、双图多参考合成 96.1s、原生 RGBA 透明图 74.4% Alpha，peak RAM 25.3GB，0 CU）**，直接复用仓库 `runtime/workflows/*_api.json` 并支持 `--upscale 2x|4x` 与 `--mode upscale`。
- 命令：`h3ctl kaggle image --profile zimage|qwen21t [--workers auto|1|2] [--lora hf:...|ds:...|url|/local.safetensors[@0.8]] --name X --prompt "..."` 或 `--jobs runtime/kaggle/jobs.image.example.json`。
- 看板：`/api/state.capabilities` 中 Kaggle 生图已启 `ready`，支持能力筛选、PNG 静帧预览直出与一键复制命令。
- 详情与实测数据见 `research/kaggle-image.md`。

### Kaggle · 超分（原生多卡 3B 短样本实测通过，全片/基线待做；7B 不测）

- T4 `sm_75` 无 BF16/FP8，走 GGUF Q4_K_M + BlockSwap + VAE tiling；Colab T4 已验证可行但不代表 Kaggle notebook 环境可行。
- **多卡语义**：`h3ctl kaggle upscale --input X.mp4 --profile 3b --gpus 2` 是**同一任务原生双卡**——SeedVR2 CLI 的 `--cuda_device 0,1` 把视频按帧分段，两张卡各加载完整模型副本独立跑 encode→upscale→decode，再由 CLI 在 GPU 边界做 `temporal_overlap`（默认 3 帧，官方推荐 2–4）混合。**不是**“3B 占 GPU0 / 7B 占 GPU1 两条独立视频”，也不是张量/流水线切分。
- **实测（2026-12-03，实验 E）**：`inputs/test_h264.mp4` 前 25 帧、3B Q4、`--gpus 2`，引擎净 944s / runner 982s / 端到端 17m21s，GPU 配额约 0.21h，产物 1536×896 / 24fps / 25 帧 / AAC，零 OOM；日志确认两 worker 分别产 16/12 帧并在 3 帧 overlap 边界混合。样片 `samples/vsr/test_h264_kaggle_t4x2_3b_g2_25f.mp4`。
- 多条视频输入时逐条串行；`--gpus 1` 可退化为单卡基线，但本次基线 kernel 三次卡 `QUEUED` 已清理，**暂无双卡加速比结论**。可选 `--chunk-size`（长视频控内存）、`--prepend-frames 4`（抑制片头 artifacts）、`--uniform-batch`（补齐末批）。
- 代价：每卡完整模型副本，显存/主机 RAM 约占 2×；重叠边界有冗余帧，短片（<100 帧）加载开销可能抵消收益。Kaggle kernel 卡 `QUEUED` 时可删无产物 kernel 后重推（见 benchmark 实验 E）。
- **7B 不测（2026-12-03 决定）**：3B 短样本已 17m21s/25帧，7B GGUF Q4 预计耗时过长，**不再实测**。画质结论沿用 Colab L4 7B FP8 实测（画质优选档），Kaggle 侧无 7B 数据，不另行验证。

## 看板如何对应

`h3ctl dashboard` 在 `/api/state` 暴露 `capabilities` 目录：

```json
[
  {"platform":"colab","capability":"video","status":"ready","label":"生视频"},
  {"platform":"colab","capability":"image","status":"ready","label":"生图"},
  {"platform":"colab","capability":"vsr","status":"ready","label":"视频超分"},
  {"platform":"colab","capability":"avatar","status":"ready","label":"口播数字人"},
  {"platform":"kaggle","capability":"video","status":"ready","label":"生视频"},
  {"platform":"kaggle","capability":"image","status":"ready","label":"生图"},
  {"platform":"kaggle","capability":"avatar","status":"ready","label":"口播数字人"},
  {"platform":"kaggle","capability":"vsr","status":"planned","label":"视频超分"}
]
```

前端按平台 Tab + 能力筛选条组织；`planned` 项渲染为禁用态并注明"规划中"，不造数据。Colab job 的 `capability` 由 `mode` 推导：`t2v/fl2v/ref2v→video`、`t2i/edit→image`、`upscale→vsr`、`avatar→avatar`。

看板按能力区分观测方式：

- **生图**：产物 png/jpg/webp 直出为缩略图（不经 ffmpeg）；任务卡显示 `尺寸 · 1 张`，不套视频帧格点。
- **生视频**：mp4 抽中段帧预览，任务卡显示帧数与时长。
- **视频超分**：job 带源/目标分辨率，任务卡渲染 `源尺寸 → 目标尺寸 · 音轨已回混`。
- **右栏**：每平台一张「能力产出」卡（按 `capability` 聚合完成/失败）；筛选条末「复制命令」按平台×能力复制对应 `h3ctl` 命令（只读，不执行）。

## 入口速查

| 想做的事 | 命令 |
|---|---|
| 看可用档案/机型 | `h3ctl stations` |
| Colab 生图 | `h3ctl gen --mode t2i …` |
| Colab 生视频 | `h3ctl gen --mode t2v\|fl2v\|ref2v …` |
| Colab 超分 | `h3ctl upscale --input X.mp4` |
| Colab 口播数字人 | `h3ctl gen --mode avatar --ref 人像.jpg --audio 旁白.wav [--profile havatar\|longcat]` |
| Kaggle 生视频 | `h3ctl kaggle gen …` |
| Kaggle 生图 | `h3ctl kaggle image --profile zimage\|qwen21t …` |
| Kaggle 口播数字人 | `h3ctl kaggle avatar --ref 人像.jpg --audio 旁白.wav [--seconds 12] [--jobs jobs.avatar.json]` |
| Kaggle 超分（原生多卡） | `h3ctl kaggle upscale --input X.mp4 --profile 3b --gpus 2` |
| 看板 | `h3ctl dashboard` |
| 产物目录配置 / 清理 | `h3ctl config [set output_dir <目录>]` / `h3ctl clean [--outputs\|--preview]` |
| agent 能力说明 | `skills/h3-colab/SKILL.md`（**唯一 skill，配合 `h3ctl`**，含超分专项）、`docs/guides/agent-manual.md`（全量） |
