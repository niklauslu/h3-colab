---
name: h3-colab
description: "h3-colab 项目唯一 Agent Skill，配合 Go 二进制 h3ctl 使用：在 Google Colab / Kaggle 上做生图、生视频、视频超分（SeedVR2 / 放大到 1080p / VSR）、权重加载与只读看板。当用户提到 h3ctl、H3、Colab、Kaggle、SeedVR2、视频超分、1080p 放大、生图、生视频、档案/站点/权重加载时使用；先按平台×能力路由，开跑前查余额与机型 gate，绝不擅自销毁 VM。"
agent_created: true
---

# h3-colab — 唯一 Skill（配合 `h3ctl` 使用）

## 定位：skill 与 h3ctl 的关系

- **本 skill 是 `h3ctl` 的操作代理层**：告诉 agent 什么时候用哪条 `h3ctl` 命令、什么参数、什么铁律；它不替代 `h3ctl`，也不提供第二套执行路径。
- **唯一用户入口始终是 `h3ctl`**：生图/生视频走 `h3ctl gen`，超分走 `h3ctl upscale`，Kaggle 走 `h3ctl kaggle gen|image`。`archive/scripts/`（含历史 `vsr_seedvr2_colab.py` 与旧 Shell 兜底脚本）只是归档记录，**不要在新流程里调用**。
- 不直接操作 ComfyUI 节点或 Node 图；不绕开外壳直连 HTTP 契约。看板 `h3ctl dashboard` 只读。
- 整个仓库只有这一个 skill；超分细节在本文件「视频超分专项」和 `references/vsr-contract.md`，不再拆分子 skill。

## 铁律（先读，避免烧 CU）

- **不擅自 `h3ctl down`**：VM 销毁只听用户显式指令；闲置时提醒，不自行收工。
- **开跑前查余额**：`colab usage` 是唯一权威口径；`h3ctl stations` 确认机型×档案 gate，选错止步。
- **按平台×能力路由，不凭记忆选档案**：Colab 视频默认 A100，超分默认 L4，便宜生图走 L4/T4，Kaggle 零 CU 走 T4×2。
- **产物统一落 `h3ctl config get output_dir`（默认 `~/.h3ctl/outputs/<name>_<时间戳>/`）**：优先级 `--out` > `H3CTL_OUTPUT_DIR` > `~/.h3ctl/config.json` > 默认值；取走归档到业务目录后可用 `h3ctl clean --outputs` 清理中转副本。实测数据写回 `docs/data/`，精选样片入 `samples/`，能力状态写回 `docs/CAPABILITIES.md` 与看板 `/api/state.capabilities`，不靠口头约定。
- 超分默认回混原音轨，只有用户明确不要声音才加 `--no-audio`；`--batch-size` 必须是 `4n+1`。

## 能力路由（平台 × 能力）

| 平台 | 能力 | 状态 | 档案 / 机型 | 入口命令 |
|---|---|---|---|---|
| Colab | 生视频 | ✅ | `h3pika` / `h3turbo` / `h3omni` × A100 | `h3ctl up <档案> h3` → `h3ctl gen --mode t2v\|fl2v\|ref2v …` |
| Colab | 生图 | ✅ | `qwen21t` × L4（中文/RGBA/编辑，~0.01 CU）/ `zimage` × T4 / `h3image` × A100 | `h3ctl load <档案> h3` → `h3ctl gen --mode t2i\|edit …` |
| Colab | 视频超分 | ✅ 主力已定 | `vsr` × **L4**（SeedVR2 3B FP8，124 帧 9m53s / CU≈0.52）；T4 仅兼容兜底 | `h3ctl upscale --input <文件\|目录> --session vsr --resolution 896 --batch-size 9 --tiled --tile-size 512 --blocks 16` |
| Kaggle | 生视频 | ✅ | Wan2GP H3 × T4×2，零 CU（45h/周），480p/720p | `h3ctl kaggle gen --name X --prompt-file F.txt …` |
| Kaggle | 生图 | ✅ | `zimage`（单卡 32s / 双卡 ~25s / LoRA 36–40s）/ `qwen21t` × T4×2，ComfyUI 无头批处理 | `h3ctl kaggle image --profile zimage\|qwen21t [--workers auto\|1\|2] [--lora …] --name X --prompt "…"` |
| Kaggle | 视频超分 | 🟡 未评估 | T4 `sm_75` 兼容与配额代价未知 | — |

路由默认值：t2v → `h3pika` · fl2v → `h3turbo` 4 步 · ref2v → `h3pika` · 生图/中文/编辑 → `qwen21t` × L4（批量最省）· 超分 → `vsr` × L4 · Kaggle 草稿 → T4×2 零 CU。

## 通用工作流

1. **读状态**：`h3ctl stations`（档案×机型）、`colab usage`（余额）、`h3ctl status <会话>`（VM/外壳/队列/隧道）。
2. **选能力**：按上表定位平台与档案；不确定就先问用户，不要猜机型。
3. **拉起/加载**：`h3ctl up <档案> <会话>`（裸 VM + 按需加载）或 `h3ctl load <档案> <会话>`（热切换）。
4. **执行**：视频 `h3ctl gen --mode t2v --prompt "…" --seed 42 --name demo`；生图 `h3ctl gen --mode t2i --prompt "…"`；超分见下节；Kaggle 用 `h3ctl kaggle gen|image`。
5. **观测/交付**：`h3ctl status <会话>` / `h3ctl logs -n 30 <会话>` / `h3ctl dashboard`；产物落在 `h3ctl config get output_dir` 下的 `<name>_<时间戳>/`（默认 `~/.h3ctl/outputs/`），取走后按需 `h3ctl clean --outputs`。
6. **记录**：数据写 `docs/data/test-log.md` 或 `docs/data/vsr-benchmark.md`，能力变化同步 `docs/CAPABILITIES.md`。

## 视频超分专项（`h3ctl upscale`）

目标：把 Kaggle 480p/540p 或 Colab 384×704 草稿经 SeedVR2 单步扩散超分到 1080p/2K，自动回混原音轨。

**标准步骤**
1. 探测素材：`python3 skills/h3-colab/scripts/probe_input.py <文件或目录>`（分辨率/帧率/帧数/音轨）。
2. 预检：`h3ctl upscale --dry-run --input <路径>`，确认档案 `vsr`、机型、端口。
3. 执行：见下方 L4 标准参数。目录输入逐条串行，不并发提交。
4. 观察：`h3ctl status vsr`（外壳 phase/队列）、`h3ctl logs -n 30 vsr`。
5. 交付：产物在统一产物目录（默认 `~/.h3ctl/outputs/<name>_<时间戳>/`，支持 `--out` 覆盖），记录实测数据（输入/帧数/分辨率/模型/参数/耗时/CU）到 `docs/data/vsr-benchmark.md`。

**机型与参数**

| 机型 | 显存 | 命令增量 | 结论 |
|---|---|---|---|
| L4 | 22GB | `--resolution 896 --batch-size 9 --tiled --tile-size 512 --blocks 16`（3B FP8） | **主力方案**：124 帧全片 2× 全链路 589s（9m53s，CU≈0.52，帧数无损）+ AAC；25 帧短样本 137s。**必须开 tiling+BlockSwap**，否则 VAE decode OOM（19.6/22GiB）。勿用短样本外推全片 |
| A100 | 40GB | `--machine A100` | 更快但 CU 更贵；7B 档留作未来可选 |
| T4 | 15GB | `--machine T4 --tiled --blocks 16 --batch-size 5 --tile-size 512 --chunk-size 25 --model seedvr2_ema_3b-Q4_K_M.gguf --resolution 896` | 仅兼容验证：124 帧 2× 耗时 8637s（≈2h24min），只作兜底 |

`--resolution` 是**短边像素**：768×448 横屏 `1080` 得 1851×1080，`896` 才是 2×（1536×896）。竖屏 1080×1920 需先裁切/补边，不属纯超分，先问用户。

**超分专属坑**
- 档案已 `h3ctl load vsr <会话>` 过时加 `--skip-load`，跳过 5 分钟加载，避免隧道空闲断链。
- 隧道必须在 `h3ctl upscale` 同一条命令内启动（`h3ctl tunnel --background <会话>`），否则本地 8188 无监听。
- `L4/A100 Service Unavailable` 是 Colab 容量问题不是权限；`colab sessions` 确认无僵尸后改 T4 或稍后重试，不要无限重试。
- `prompt 不能为空` / `seconds 超出范围`：说明走到了生成分支，检查 mode 是否为 `upscale`、外壳是否最新版。
- `VAE OOM`：优先 `--tiled --tile-size 512 --tile-overlap 64` 并降 `--batch-size`；仍失败降 `--resolution`。
- 输出无声：确认源片有音轨且未加 `--no-audio`，用 `ffprobe` 核对。全黑帧：换 `--model seedvr2_ema_3b_fp8_e4m3fn.safetensors` 或把 `--color` 改 `lab`。

## 关键契约速查

- `h3ctl gen --mode t2v|fl2v|ref2v|t2i|edit`；时长自动对齐官方帧格点 `17k+5`（3–15s）；`ref2v` 1–3 张参考、`edit` 1–2 张；提示词推荐 `subject_definitions:` + `<Picture N>`。
- `h3ctl upscale` 走 `mode=upscale` 独立引擎（`runtime/colab/vsr_engine.py`），**不经 ComfyUI `/prompt`**；产物复用 `/result` + `/files` 下载链路。
- 看板 `/api/state.capabilities` 六格：colab/kaggle × video/image/vsr；`capability` 由 `mode` 推导，前端只读筛选。
- 参考图顺序即 `<Picture 1..3>`，人物板在前、场景板在后是实测稳定写法。

## 安全与成本

- 凭据 `~/.h3ctl/hf_token.txt`、`runtime/colab/hf_token.txt`、OAuth JSON **绝不入库**；ComfyUI 只绑 `127.0.0.1`，经 SSH 隧道访问，无公网暴露。
- A100 返回 `503 Service Unavailable` 属于 Colab 容量高峰：先 `colab sessions` 确认无僵尸会话，稍后重试或改走 Kaggle T4×2 / 其他机型，不要无限循环重试。
- 模型权重遵循上游社区许可（见 `docs/data/credits.md`），本项目不分发权重。

## 开源与复用

本 skill 随 `h3-colab` 仓库以 **Apache-2.0** 开源，是配合 `h3ctl` 使用的唯一 agent 入口：

- 权威路径 `skills/h3-colab/`（随仓库开源）；本地 WorkBuddy 通过 `.workbuddy/skills/h3-colab` 软链加载，`.workbuddy/` 整体不入库。
- 复用：把整个 `skills/h3-colab/` 目录复制到目标工作区的 `.workbuddy/skills/`（或建软链）即可；执行端只需 `go install github.com/niklauslu/h3-colab/h3ctl/cmd/h3ctl@latest`（单二进制已内嵌看板与全部远端负载，无需保留仓库目录）并完成 Colab CLI 授权。
- 实测结论来自 `docs/data/vsr-benchmark.md`，新增数据请回写该文件，不要只留在会话里。

## 参考文件

- `references/vsr-contract.md` — 超分 HTTP 契约、VM 侧文件布局、result.json、实测记录与设计取舍。
- `scripts/probe_input.py` — 素材探测（分辨率/帧率/帧数/音轨）。
- `docs/CAPABILITIES.md`（能力矩阵单一事实源）、`docs/guides/agent-manual.md`（一句话指令→命令表）、`docs/guides/cookbook.md`（`h3ctl gen` 全场景食谱）、`runtime/kaggle/README.md`（Kaggle 双线）。
