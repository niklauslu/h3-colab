---
name: h3-colab
description: "Use h3ctl to run MiniMax H3 video/image generation, SeedVR2 video upscaling, and audio-driven talking avatars (HunyuanVideo-Avatar / LongCat on Colab, InfiniteTalk on Kaggle T4x2) on Google Colab and Kaggle, plus local web dashboard and output management. Triggers on h3ctl, H3, Colab, Kaggle, SeedVR2, video upscale, 1080p, t2v/fl2v/ref2v/t2i/edit, avatar, 口播, 数字人, 生图, 生视频, 视频超分, or 看板."
license: Apache-2.0
compatibility: "Requires h3ctl (Go single binary) and google-colab-cli or kaggle CLI"
---

# h3-colab — `h3ctl` 操作代理 Skill

> 本 skill 遵循 Agent Skills 开放规范，支持 `npx skills add niklauslu/h3-colab` 独立安装到任意工作区。

## 定位：skill 与 `h3ctl` 的关系

- **本 skill 是 `h3ctl` 的操作代理层**：指导 agent 何时调用哪条 `h3ctl` 命令、如何选平台×档案与参数、遵守哪些铁律；所有执行由 `h3ctl` 单二进制完成。
- **唯一用户入口始终是 `h3ctl`**：生图/生视频/口播数字人走 `h3ctl gen`（`--mode t2i|t2v|…|avatar`），超分走 `h3ctl upscale`，Kaggle 走 `h3ctl kaggle gen|image|avatar`，产物目录与清理走 `h3ctl config` / `h3ctl clean`。
- 不直接手改 ComfyUI 节点图、不绕开契约外壳直连底层接口；看板 `h3ctl dashboard` 严格只读。

## 铁律（先读，避免烧 CU）

- **不擅自 `h3ctl down`**：VM 销毁只听用户显式指令；闲置时提醒，不自行收工。
- **开跑前查余额与前检**：`colab usage` 是 Colab 余额唯一权威口径；`h3ctl kaggle quota` 查 Kaggle 每周 45h 配额；`h3ctl stations` 确认机型×档案 gate，选错止步。
- **flag 必须在位置参数之前**：Go `flag` 包遇首个位置参数即停解析（如 `h3ctl logs -n 30 vsr`，不可写成 `h3ctl logs vsr -n 30`）。
- **按平台×能力路由，不凭记忆选档案**：Colab 视频默认 A100，超分默认 L4，便宜生图走 L4/T4，Kaggle 零 CU 走 T4×2。
- **产物统一落 `h3ctl config get output_dir`**（默认 `~/.h3ctl/outputs/<name>_<时间戳>/`，优先级 `--out` > `H3CTL_OUTPUT_DIR` > `~/.h3ctl/config.json` > 默认值）；取走归档到业务目录后可用 `h3ctl clean --outputs` 清理中转副本。
- **超分默认回混原音轨**：只有用户明确不要声音才加 `--no-audio`；`--batch-size` 必须满足 `4n+1`。

## 能力路由（平台 × 能力）

| 平台 | 能力 | 状态 | 档案 / 机型 | 入口命令 |
|---|---|---|---|---|
| Colab | 生视频 | ✅ | `h3pika` / `h3turbo` / `h3omni` × A100 | `h3ctl up <档案> h3` → `h3ctl gen --mode t2v\|fl2v\|ref2v …` |
| Colab | 生图 | ✅ | `qwen21t` × L4（中文/RGBA/编辑，~0.01 CU）/ `zimage` × T4 / `h3image` × A100 | `h3ctl load <档案> h3` → `h3ctl gen --mode t2i\|edit …` |
| Colab | 视频超分 | ✅ 主力已定 | `vsr` × **L4**（SeedVR2 3B FP8，124 帧 9m53s / CU≈0.52）；T4 仅兼容兜底 | `h3ctl upscale --input <文件\|目录> --session vsr --resolution 896 --batch-size 9 --tiled --tile-size 512 --blocks 16` |
| Colab | 口播数字人 | ⚠️ L4 实测不可生产 | `havatar` × **L4** 实测 4h/条无产物；`longcat` × L4 实测出片但 1h/条、只首个滑窗（样片 `samples/avatar/longcat_l4_probe.mp4`）。要分钟级需 A100（未测） | `h3ctl gen --mode avatar --ref 人像.jpg --audio 旁白.wav --seconds 12 [--profile havatar\|longcat]` |
| Kaggle | 生视频 | ✅ | Wan2GP H3 × T4×2，零 CU（45h/周），480p/720p | `h3ctl kaggle gen --name X --prompt-file F.txt …` |
| Kaggle | 生图 | ✅ | `zimage`（单卡 32s / 双卡 ~25s / LoRA 36–40s）/ `qwen21t` × T4×2，ComfyUI 无头批处理 | `h3ctl kaggle image --profile zimage\|qwen21t [--workers auto\|1\|2] [--lora …] --name X --prompt "…"` |
| Kaggle | 口播数字人 | 🟢 真机出片（10s/48min，非分钟级） | `infinitetalk` I2V（WanGP headless + lightx2v 4 步，INT8 换出，零 CU；一图+音频→480p ≤~40s；猫脸形象稳定、口型驱动弱） | `h3ctl kaggle avatar --ref 人像.jpg --audio 旁白.wav [--seconds 12] [--jobs jobs.avatar.json]` |
| Kaggle | 视频超分 | 🟡 短样本实测通过（3B；7B 不测） | **原生多卡**：SeedVR2 CLI `--cuda_device 0,1` frame-level 并行（`temporal_overlap=3` 边界混合），GGUF Q4 + BlockSwap + VAE tiling，零 CU；3B 25 帧 944s/0.21h 零 OOM，两卡全程参与已坐实。1s 素材端到端 17m21s，比 Colab L4 同 25 帧慢 7.6×（GPU 代差+FP8 为主，非多卡问题）；不宜按秒切碎片。7B 预计耗时过长已决定不测；单卡基线卡队列未取得 | `h3ctl kaggle upscale --input <文件\|目录> --profile 3b --gpus 2 --resolution 896 --batch-size 9 --temporal-overlap 3` |

路由默认值：t2v → `h3pika` · fl2v → `h3turbo` 4 步 · ref2v → `h3pika` · 生图/中文/编辑 → `qwen21t` × L4（或 Kaggle `zimage` 0 CU）· 超分 → `vsr` × L4 · 口播数字人 → **Kaggle `infinitetalk` 0 CU 优先**（Colab 三路径均不可生产；要分钟级需 A100，未测）· Kaggle 视频草稿 → T4×2 零 CU。

## 通用工作流

0. **环境前检（首次使用）**：先执行 `which h3ctl`。若未安装，提示用户一行安装单二进制（已内嵌看板与全部远端负载，无需克隆仓库）：
   ```bash
   go install github.com/niklauslu/h3-colab/h3ctl/cmd/h3ctl@latest
   ```
   按所选平台确认 `colab`（`uv tool install google-colab-cli`）或 `kaggle`（`uv tool install kaggle --with six && kaggle auth login`）已就绪。
1. **读状态**：`h3ctl stations`（档案×机型）、`colab usage` 或 `h3ctl kaggle quota`（配额）、`h3ctl status <会话>`（VM/外壳/队列/隧道）。
2. **选能力**：按上表定位平台与档案；不确定就先问用户，不要猜机型。
3. **拉起/加载**（Colab 线）：`h3ctl up <档案> <会话>`（裸 VM + 按需加载）或 `h3ctl load <档案> <会话>`（热切换）。
4. **执行**：视频 `h3ctl gen --mode t2v --prompt "…" --seed 42 --name demo`；生图 `h3ctl gen --mode t2i --prompt "…" [--lora hf:repo:file[@0.8] | /local.safetensors[@0.8]]`；口播数字人优先 Kaggle `h3ctl kaggle avatar --ref 人像.jpg --audio 旁白.wav`（见专项）；超分见下节；Kaggle 用 `h3ctl kaggle gen|image|avatar`。
5. **观测/交付**：`h3ctl status <会话>` / `h3ctl logs -n 30 <会话>` / `h3ctl dashboard`；产物落在 `h3ctl config get output_dir` 下的 `<name>_<时间戳>/`（支持 `--out` 覆盖），取走后按需 `h3ctl clean --outputs`。
6. **仓库记录（仅在维护 `h3-colab` 本仓库时适用）**：实测数据回写 `docs/data/test-log.md` / `docs/data/vsr-benchmark.md` / `docs/data/avatar-benchmark.md`，精选样片归档 `samples/`，能力变化同步 `docs/CAPABILITIES.md`。

## 口播数字人专项（`h3ctl gen --mode avatar` / `h3ctl kaggle avatar`）

一张人像 + 一段音频 → 口播视频。两条线都走 WanGP headless API（单进程单卡，**不做双卡合跑**）：
- **Colab**（`h3ctl gen --mode avatar`）：`havatar`/`longcat` 两档案实测均不可生产（见下）。
- **Kaggle**（`h3ctl kaggle avatar`，零 CU，优先）：`infinitetalk` I2V + lightx2v 4 步 LoRA，480p ≤~40s。

### Kaggle InfiniteTalk 路径（推荐）
1. 前检：`h3ctl kaggle quota`（45h/周配额）；无需 CU。
2. 生成：`h3ctl kaggle avatar --name X --ref 人像.jpg --audio 旁白.wav(10~15s) --seconds 12 --resolution 480p`；批量 `--jobs jobs.avatar.json`（schema 见 `runtime/kaggle/jobs.avatar.example.json`）；`--dry-run` 只组 notebook。
3. 观测：`h3ctl kaggle status` / `h3ctl kaggle logs --follow`；产物由 kernel 逐条外推 Dataset，COMPLETE 后自动拉回统一 outputs；看板 `/api/state` 的 `kaggle/avatar` 格可观测。
4. 契约：一图 `image_refs`（I2V 首帧）+ 音频 `audio_guide`，`video_prompt_type=KI`、`audio_prompt_type=A`，滑窗 81/9，4n+1@25fps。INT8 + mmgp `--profile 4` 换出，T4 不传 attention（无 sage）。
5. 选档：目标 480p；**已真机验证**（2026-12-05）：闪电猫形象全程稳定无崩坏、口型有细微张合但幅度弱（猫脸非真人训练分布）；仍建议先出小样目检再决定量产，48min/条非分钟级。
6. 许可：InfiniteTalk = **Apache-2.0**（干净，可商用）；权重经 WanGP 重打包（DeepBeepMeep/Wan2.1）。

### Colab 路径（实测不可生产，仅供追溯）

1. 前检：`colab usage`（CU 余额；口播实测单条 havatar≈3.1 CU / longcat≈4.31 CU，无硬上限但先看余额）、`h3ctl stations`（`havatar` gate ≥24G / `longcat` gate ≥14G，默认 L4；gate 本质是能力门槛不是显存，见下）。
2. 建站：`h3ctl up havatar havatar`（或 `h3ctl up longcat longcat`）——拉 WanGP + 预取官方 INT8 权重（HF CDN 直连）；已就绪可 `--skip-load`。
3. 生成：`h3ctl gen --mode avatar --ref 人像.jpg --audio 旁白.wav --seconds 12 --name demo [--profile havatar|longcat] [--kv-cache Q4_RAM] [--resolution 720p]`。参考图与音频分别用 `--ref`（图片）与 `--audio`（音频）传入，二者必填；`--seconds` 建议 3–300（HunyuanAvatar 单条 ~13s 最佳）。
4. 观测：`h3ctl status havatar` / `h3ctl logs -n 30 havatar`；vpt=KI、apt=A，产物落统一 outputs 目录、看板 `avatar` 能力可观测。
5. 选档（**L4 两档案均实测不可生产，2026-12-04 结题**）：`havatar` 实测 4h/条主动终止无产物；`longcat` 实测出片但 1h/条且只首个 93 帧滑窗（3.72s），口型/造型目检通过。要完整 10s 口播 + 分钟级交付需 A100（未测）。技术备注：avatar 引擎只用 WanGP `shared.api`、不需 ComfyUI；隧道 403 时可 `colab exec` + `subprocess.Popen(start_new_session=True)` 直拉引擎绕开 h3api 的 phase gate（见 `docs/data/avatar-benchmark.md`）。
6. 许可：HunyuanAvatar = Tencent Hunyuan Community License（月活 >1 亿需单独授权、排除 EU/UK/韩国、禁蒸馏改进他模）；LongCat 权重 = MIT。商用前核对 credits（见仓库 `docs/data/avatar-benchmark.md`）。
7. 坑：官方 INT8 预量化文件即天然落盘缓存，**不要再传** `--save-quantized`（对 avatar 反而关量化）或在线量化 flag；Colab T4 不支持（sm_75 有 INT8 但**无 BF16**，`quanto_bf16_int8` 反量化后需 BF16 → T4 加载阶段 AssertionError，实测 2026-12-05；`havatar` gate 24G / `longcat` gate 14G）。注意区分：**Kaggle T4 上 InfiniteTalk 走的是另一套 INT8 换出路径、可加载**（`h3ctl kaggle avatar`），与 Colab T4 跑 havatar/longcat 失败不矛盾。

## 视频超分专项（`h3ctl upscale`）

目标：把 Kaggle 480p/540p 或 Colab 384×704 草稿经 SeedVR2 单步扩散超分到 1080p/2K，自动回混原音轨。

**标准步骤**
1. 探测素材：运行本 skill 目录下的 `scripts/probe_input.py`（如 `python3 <skill-dir>/scripts/probe_input.py <文件或目录>`）获取分辨率/帧率/帧数/音轨。
2. 预检：`h3ctl upscale --dry-run --input <路径>`，确认档案 `vsr`、机型、端口与目标目录。
3. 执行：见下方 L4 标准参数。目录输入逐条串行，不并发提交。
4. 观察：`h3ctl status vsr`（外壳 phase/队列）、`h3ctl logs -n 30 vsr`。
5. 交付：产物落统一产物目录（默认 `~/.h3ctl/outputs/<name>_<时间戳>/`，支持 `--out` 覆盖）。

**机型与参数**

| 机型/档 | 显存 | 命令增量 | 结论 |
|---|---|---|---|
| **L4 · 3B** | 22GB | `--resolution 896 --batch-size 9 --tiled --tile-size 512 --blocks 16`（3B FP8，默认） | **吞吐主力**：124 帧全片 2× 全链路 589s（9m53s，CU≈0.52，帧数无损）+ AAC；25 帧短样本 137s。**必须开 tiling+BlockSwap**，否则 VAE decode OOM（19.6/22GiB）。勿用短样本外推全片 |
| **L4 · 7B** | 22GB | 3B 参数基础上改 `--blocks 32 --model seedvr2_ema_7b_fp8_e4m3fn_mixed_block35_fp16.safetensors` | **画质优选档**：同片端到端 690s（11m30s，仅慢 14%），CU≈0.46，毛发/皮肤/眼镜反光质感可辨提升，成本反降。人脸特写/成片交付用；首次需 load 拉 8.47GB 权重 |
| A100 | 40GB | `--machine A100` | 更快但 CU 更贵；未实测超分 |
| T4 | 15GB | `--machine T4 --tiled --blocks 16 --batch-size 5 --tile-size 512 --chunk-size 25 --model seedvr2_ema_3b-Q4_K_M.gguf --resolution 896` | 仅兼容验证：124 帧 2× 耗时 8637s（≈2h24min），只作兜底 |

**选档规则**：**所有超分推荐使用 Colab L4**（T4 实测 124 帧 2h24min vs L4 同片 9m53s，慢约 14.7×，仅兜底；本机 M4 / MLX、FlashVSR 均不属本项目）。确定用 L4 后：批量/时效优先 → 3B；人脸特写/毛发织物/成片交付 → 7B。两档同为 L4、同分辨率、同 batch/tiling，仅模型与 blocks 不同。

**Kaggle 原生多卡（零 CU，3B 已实测）**：不再是“3B 占 GPU0、7B 占 GPU1 两条独立任务”，而是**单任务单进程** `h3ctl kaggle upscale --input X.mp4 --profile 3b --gpus 2`：SeedVR2 CLI `--cuda_device 0,1` 做 frame-level 并行（视频按帧分段、每卡完整模型副本独立跑 encode→upscale→decode、CLI 在边界用 `--temporal-overlap 3` 混合）。多条视频串行；`--gpus 1` 可退化单卡做基线。

- **两卡全程参与已坐实**（实验 E 日志）：两 worker 近同时领帧（差 0.2s）、各自跑完整四阶段、两份模型副本；GPU0 领 `frames 0-16`、GPU1 领 `frames 13-25`（`13-16` 是 `overlap=3` 重叠区），产出 16+12 帧混合回 25 帧。不是只用一卡，也不是两条独立视频。
- **性能预期**：25 帧短样本负载不均（16/12，收尾差 31s）+ 权重加载占 `68~300s`，并行收益被加载成本吃掉。**1s 素材端到端 17m21s / GPU 0.21h**，同 25 帧比 Colab L4（137s）慢 **7.6×**——四变量（GPU 代差/精度/卡数/参数）不可严格比，差距主因是 GPU 代差 + FP8 而非多卡；CU 与 GPU 小时不可换算。**Kaggle 线不做按秒碎片化，长片单次才划算**；全片外推 1~1.5h 为非实测估计。
- 每卡都要放完整 DiT/VAE，VRAM/RAM ≈ 2×；长视频可加 `--chunk-size` 控内存，片头 artifacts 可加 `--prepend-frames 4`。
- **7B 不测**：用户 12-03 决定 Kaggle 侧 7B GGUF Q4 不再实测（预计耗时过长，3B 已 17m21s/25帧）。Colab L4 的 7B FP8 已实测为画质优选档，Kaggle 侧无 7B 数据即沿用该结论，不另行验证。

`--resolution` 是**短边像素**：768×448 横屏 `1080` 得 1851×1080，`896` 才是 2×（1536×896）。竖屏 1080×1920 需先裁切/补边，不属纯超分，先问用户。

**超分专属坑**
- **7B 权重名必须精确**：只能用 `seedvr2_ema_7b_fp8_e4m3fn_mixed_block35_fp16.safetensors`（AInVFX 混合精度版）。numz 仓库的 `seedvr2_ema_7b_fp8_e4m3fn.safetensors` 会被 CLI argparse choices 拒收（退出码 2）。不要凭 HF 网页直觉猜名字，以 CLI `model_registry.py` 为准。
- 档案已 `h3ctl load vsr <会话>` 过时加 `--skip-load`，跳过加载阶段，避免隧道空闲断链。
- 隧道必须在 `h3ctl upscale` **同一个后台 task** 内启动并 **`sleep 8` 等握手**：`tunnel --background` 是 `cmd.Start()` 异步启动 SSH，隔 2s 检查 health 会 connection refused；且每个 Bash 调用结束会回收其进程组，隧道必须和 upscale 同 task 才能活到跑完。正确范式：`tunnel --background <s> && sleep 8 && curl health && upscale ...`（整体 run_in_background）。
- `L4/A100 Service Unavailable` 是 Colab 容量问题不是权限；`colab ls` 确认无僵尸后改 T4 或稍后重试（内部有 3 次重试，第 2 次常成功），不要无限重试。
- `prompt 不能为空` / `seconds 超出范围`：说明走到了生成分支，检查 mode 是否为 `upscale`、外壳是否最新版。
- `VAE OOM`：优先 `--tiled --tile-size 512 --tile-overlap 64` 并降 `--batch-size`；仍失败降 `--resolution`。
- **Kaggle kernel 卡 `QUEUED`**：可能长时间无日志且不消耗 GPU 配额；CLI/REST 没有 stop 接口。对**无日志无产物**的探路 kernel 用 `kaggle kernels delete <owner>/<slug> -y` 删除后重新 `h3ctl kaggle upscale` 推送——本次重推后立即 `RUNNING`；不要复用旧 slug（曾卡 3h）。单卡基线曾连续 3 次卡队列，未取得加速比数据。
- **Kaggle OAuth token 到期后 CLI 误报"wrong slug/无权访问"**：access token 12h 过期（如 13:00→01:00 UTC+8），过 30min 宽限后 CLI 仍拿旧 token 请求 → 所有 `kernels status/logs`、`datasets files` 全报 403/权限拒绝，**极易误判为 kernel 被删**。`kaggle auth print-access-token` 不会刷新（只回缓存）。正解：用 CLI 自带 python 主动续期（refresh token 有效）：`<uv-kaggle-python> -c "from kagglesdk.kaggle_creds import KaggleCredentials; from kagglesdk.kaggle_client import KaggleClient; c=KaggleClient(); cr=KaggleCredentials.load(client=c); cr.refresh_access_token()"` → 写回 `~/.kaggle/credentials.json`，立即恢复。kernel 在 QUEUED 期不受影响，继续排队。**别为这个错误删 kernel 重推**。
- **InfiniteTalk Kaggle 依赖三连坑（2026-12-05 真机逐个踩出，step1 已修）**：WanGP v20.41 headless 在 Kaggle 必须显式装全，否则排队 1.5h 后进 Step2 秒失败：①`ffmpeg-python`（`utils.py` 顶层 `import ffmpeg`，不是 `imageio-ffmpeg` 二进制）；②`gitpython`（`plugins.py` 顶层 `import git`）；③**`gradio==5.29.0` 必须钉版**（WanGP `gradio_frontend_patch` 硬读 5.29 asset 名如 `Dropdown-DSZkNuau.js`，Kaggle 预装 gradio 哈希不符 → `FileNotFoundError`）。**别装 `gradio_rangeslider`**（触发 gradio 读不存在 js）。冒烟测试只探 `import ffmpeg, git, cv2`，**不要 `import wgp`**（会触发 gradio patch 误报）。
- **InfiniteTalk "You must provide a Start Image"**：headless 直传 settings 必须给**首帧三件套** `image_prompt_type="S"` + `image_start=[图]` + `image_refs=[图]`，缺一即报此错（probe7 只给 S+refs 仍失败，probe8 补 image_start 才过）。WanGP handler 的 `image_start→image_refs` 映射只在 deepy 工具层，headless 不走。
- **InfiniteTalk 后续懒加载缺包 `ftfy`**（probe8 175s 走到模型加载才报）：transformers tokenizer 依赖，已补进 step1 pip；同类纯 Python 包（regex/tiktoken/piexif/omegaconf/timm 等）一并补齐，避免每次排队 15-30min 逐层试错。
- **InfiniteTalk 只产出 81 帧 3.24s 片段**：滑窗续写会落多段 mp4（81/153/225/249 帧），`generated_files[0]` 是首个滑窗。`pick_generated` 必须按 **ffprobe 帧数最多**（兜底文件大小最大）挑完整片（probe9 曾交付 81 帧而非 249 帧）。
- 输出无声：确认源片有音轨且未加 `--no-audio`，用 `ffprobe` 核对。全黑帧：换 `--model seedvr2_ema_3b_fp8_e4m3fn.safetensors` 或把 `--color` 改 `lab`。

## 关键契约速查

- `h3ctl gen --mode t2v|fl2v|ref2v|t2i|edit|iupscale|avatar`；视频时长自动对齐官方帧格点 `17k+5`（3–15s）；`ref2v` 1–3 张参考、`edit` 1–2 张；`avatar` 用 `--ref 人像.jpg --audio 旁白.wav`（二者必填），时长 4n+1 格点；生图模式（`t2i|edit`）支持可重复 `--lora`（`hf:` / `https://` / 本地 `.safetensors` 按 SHA1 去重上传 / 远端已有文件名）与内联超分 `--upscale 2x|4x`（默认 `4x-UltraSharp`），已有图片独立超分用 `--mode iupscale --ref 原图.png=image --upscale 2x|4x`，与 `h3ctl kaggle image --lora/--upscale/--mode upscale` 语法对齐；提示词推荐 `subject_definitions:` + `<Picture N>`。
- `h3ctl upscale` 走 `mode=upscale` 独立引擎（已内嵌于 `h3ctl` 的 `vsr_engine.py`），`h3ctl gen --mode avatar` 走 `mode=avatar` 独立引擎（`avatar_engine.py`），二者均**不经 ComfyUI `/prompt`**；产物复用 `/result` + `/files` 下载链路。
- 看板 `/api/state.capabilities` colab: video/image/vsr/avatar + kaggle: video/image/vsr；`capability` 由 `mode` 推导（`avatar→avatar`），前端只读筛选。
- 参考图顺序即 `<Picture 1..3>`，人物板在前、场景板在后是实测稳定写法。

## 安全与成本

- 凭据 `~/.h3ctl/hf_token.txt`、Colab/Kaggle OAuth JSON **绝不入库**（也绝不会内嵌进 `h3ctl` 二进制）；ComfyUI 只绑 `127.0.0.1`，经 SSH 隧道访问，无公网暴露。
- A100 返回 `503 Service Unavailable` 属于 Colab 容量高峰：先 `colab sessions` 确认无僵尸会话，稍后重试或改走 Kaggle T4×2 / 其他机型，不要无限循环重试。
- 模型权重遵循上游社区许可，本项目不分发权重。

## 参考文件

- 本 skill 内附：
  - `references/vsr-contract.md` — 超分完整 CLI 旗标、HTTP 契约、VM 侧布局、`result.json` 与实测数据。
  - `scripts/probe_input.py` — 本地素材探测（分辨率/帧率/帧数/音轨与参数建议）。
- 上游仓库在线文档：
  - 能力与站点矩阵：https://github.com/niklauslu/h3-colab/blob/main/docs/CAPABILITIES.md
  - Agent 速查手册：https://github.com/niklauslu/h3-colab/blob/main/docs/guides/agent-manual.md
  - 全场景命令食谱：https://github.com/niklauslu/h3-colab/blob/main/docs/guides/cookbook.md
  - 口播数字人实测与许可：https://github.com/niklauslu/h3-colab/blob/main/docs/data/avatar-benchmark.md
  - Kaggle 批量线说明：https://github.com/niklauslu/h3-colab/blob/main/runtime/kaggle/README.md
