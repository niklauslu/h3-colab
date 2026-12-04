# MiniMax H3 Colab/Kaggle 生产管线

[English](README.md) · [能力矩阵](docs/CAPABILITIES.md) · [样片库](samples/README.md)

一个纯 Go 单二进制（`h3ctl`）驱动全链路：在 **Google Colab** 与 **Kaggle（免费 45h/周 T4×2 配额）** 上将开源 **MiniMax H3** 视频生成、便宜档生图与 **SeedVR2** 视频超分跑成生产线，并内置离线可用的本地实时 Web 看板。

![license](https://img.shields.io/badge/license-Apache--2.0-green) ![platform](https://img.shields.io/badge/platform-Google%20Colab%20%7C%20Kaggle-lightgrey) ![stack](https://img.shields.io/badge/stack-Go%20%2B%20Vite%2FVue%20%2B%20ComfyUI-orange)

| ![实时看板 — Kaggle 批量进度](docs/assets/dashboard-main.png) | ![/history 历史页](docs/assets/dashboard-history.png) |
|---|---|
| **实时看板** — Kaggle 阶段卡+分镜网格、Colab 会话、事件流 | **`/history`** — 全部历史 run 分页，可展开逐条明细 |

## 能力矩阵（功能 × 平台）

| 功能 | Google Colab | Kaggle T4×2（0 CU · 45h/周） |
|---|---|---|
| 🎬 **生视频** | **A100**：`h3pika` ref2v 主力（~107s ⭐）· `h3turbo` fl2v 4 步（~92s ⭐）· `h3omni`（~139s）；9:16 最长 15s 自动对齐 `17k+5` 帧格点；**≈¥0.2/条（约 API 的 1/12）**<br>入口：`h3ctl up h3pika h3 && h3ctl gen --mode t2v\|fl2v\|ref2v …` | **Wan2GP H3** 批处理线：480p–720p 草稿与量产 **零 CU**，支持逐条 Dataset 外推与超时自动补做<br>入口：`h3ctl kaggle gen --jobs tasks.json …` |
| 🖼️ **生图** | **`qwen21t` × L4**（~21s，~0.01 CU；中文文字/编辑/RGBA/多参考）· **`zimage` × T4**（~53s）· **`h3image` × A100**（~16s 编辑）；**支持多 `--lora` + `--upscale 2x\|4x` + 独立 2× 超分（28s）**<br>入口：`h3ctl up qwen21t h3img && h3ctl gen --mode t2i\|edit\|iupscale …` | **无头 ComfyUI（0 CU）**：**`qwen21t` T4×2 跨卡常驻**（热态 **26s/张 ⭐**，中文海报/原生透明 RGBA/单双图多参考编辑全通）· **`zimage`**（单卡 32s / 双卡 ~25s / LoRA 36–40s）；支持 `--upscale 2x\|4x` 与 `--mode upscale`<br>入口：`h3ctl kaggle image --profile qwen21t\|zimage …` |
| 🔍 **视频超分** | **`vsr` × L4**（SeedVR2 3B FP8，**选定主力**）：124 帧 2× 全片 **9m53s / CU≈0.52**，无损回混原音轨；T4 兜底<br>入口：`h3ctl upscale --input clip.mp4 --resolution 896 --batch-size 9 --tiled --tile-size 512 --blocks 16` | 🟡 规划中（未评估） |
| 🗣️ **口播数字人** | ⚠️ **L4 实测不可生产**：`havatar` 约 4h/条无产物；`longcat` 出片但约 1h/条、仅首个 93 帧滑窗（样片 `samples/avatar/longcat_l4_probe.mp4`）。分钟级交付需 A100（未测）。一张人像 + 一段音频 → 口播视频<br>入口：`h3ctl gen --mode avatar --ref 人像.jpg --audio 旁白.wav --seconds 12` | 🟢 **InfiniteTalk I2V**（WanGP headless + lightx2v 4 步，零 CU）：一图+音频→480p 口播（≤~40s），真机 10s/48min/≈1.09h GPU 出片（样片 `samples/avatar/infinitetalk_kaggle_probe.mp4`），非分钟级生产<br>入口：`h3ctl kaggle avatar --ref 人像.jpg --audio 旁白.wav` |

> 完整 9 档 Colab 站点参数表（显存下限、冷启动增量、单条成本等）见 **[docs/CAPABILITIES.md](docs/CAPABILITIES.md)** 或直接运行 `h3ctl stations`。

## 快速开始

```bash
# 0) 一次性准备（真·单二进制分发，无需克隆仓库、无需安装 Node.js）
uv tool install google-colab-cli && export PATH="$HOME/.local/bin:$PATH"
colab status -s h3                       # 首次触发 OAuth；余额随时 `colab usage`
go install github.com/niklauslu/h3-colab/h3ctl/cmd/h3ctl@latest
# 可选 — 一键把 Agent Skill 装进任意工作区（支持 Claude Code / Cursor / Codex / ZCode 等）:
npx skills add niklauslu/h3-colab
# 或在本地克隆仓库根目录执行: make install

# 1) 开站（裸 VM + HF 差异增量加载权重）
h3ctl up h3turbo h3

# 2) 出片 / 超分（默认统一落 ~/.h3ctl/outputs，可用 `h3ctl config` 自定义）
h3ctl gen --mode t2v --prompt "一只橘猫在雪地里奔跑，电影感" --seed 42 --name demo
h3ctl upscale --input clip.mp4 --resolution 896 --batch-size 9 --tiled --tile-size 512 --blocks 16

# 3) 观察 / 清理 / 收工（VM 销毁只听显式指令）
h3ctl dashboard                          # 只读本地 Web 看板（Vite + Vue 3 + Tailwind 内嵌）
h3ctl clean --outputs --older-than 7d    # 取走产物后按需清理中转目录
h3ctl down h3
```

## 项目结构

```text
go.mod     根目录 Go 模块（github.com/niklauslu/h3-colab），原生支持 `go install .../h3ctl/cmd/h3ctl`
h3ctl/     Go 本地控制端工程（cmd/h3ctl + internal/*，纯 stdlib）
web/       Web 看板前端工程（Vite + Vue 3 + Tailwind CSS → 静态内嵌进 h3ctl/internal/dashboard/dist）
runtime/   云端 GPU 执行负载（colab/、kaggle/、workflows/）— 经 runtime/embed.go 编译内嵌进 h3ctl
skills/    开源 Agent 操作 Skill（skills/h3-colab/，Apache-2.0）
docs/      指南、实测数据、调研方案、设计原型
samples/   精选实测样片库（视频、生图、Kaggle zimage + LoRA、VSR 超分）
```

**为什么本地用 Go、云端用 Python？** 本地控制面（CLI、SSH 隧道、并发轮询、配置与清理、Web 看板）适合用纯 Go 打包成零依赖单二进制；云端 GPU 执行面必须贴近 PyTorch/CUDA、ComfyUI、HuggingFace Hub 与 Kaggle Jupyter Kernel 生态，保留 Python 是最稳妥、易调试的选择。通过 `go:embed`，`web/` 前端静态资源与 `runtime/` Python/JSON 负载（共 ~200 KB）全部编进同一个 `h3ctl` 二进制——**装完即走、脱离仓库任意目录独立运行**；开发者本地调试 `runtime/` 时可设 `H3CTL_RUNTIME_DIR=./runtime` 实时覆盖（敏感凭据绝不内嵌，可选 HF token 放 `~/.h3ctl/hf_token.txt`）。

设计原则：fire-and-poll（exec 只提交/轮询）· HF CDN 直连（不用 Drive/GCS）· ComfyUI 仅绑 `127.0.0.1` 经 SSH 隧道访问 · 机型×档案 gate 硬校验 · 统一可配置产物目录（`~/.h3ctl/outputs`）· VM 销毁只听显式指令。

## 核心文档

| 入口 | 内容 |
|---|---|
| [`docs/CAPABILITIES.md`](docs/CAPABILITIES.md) | 完整能力矩阵与 9 档站点参数明细（单一事实源） |
| [`docs/guides/agent-manual.md`](docs/guides/agent-manual.md) | 一句话指令 → 命令速查、HTTP 契约与排查 |
| [`docs/guides/cookbook.md`](docs/guides/cookbook.md) | `h3ctl` 全场景命令食谱（视频/生图/超分/`config`/`clean`） |
| [`runtime/kaggle/README.md`](runtime/kaggle/README.md) | Kaggle T4×2 批量线（视频 + 生图 + LoRA）、`jobs.json` 与坑清单 |
| [`skills/README.md`](skills/README.md) | 开源 Agent Skill 一键安装（`npx skills add niklauslu/h3-colab`） |
| [`AGENTS.md`](AGENTS.md) | 面向开发与贡献 Agent 的工程规范 |

📚 完整文档索引（实测数据册、成本模型、踩坑实录、调研报告）：**[docs/README.md](docs/README.md)** · 变更记录：**[docs/CHANGELOG.md](docs/CHANGELOG.md)** · 精选样片库：**[samples/README.md](samples/README.md)**。

## 开源许可

Apache-2.0 — 见 [LICENSE](LICENSE)。模型权重与上游组件致谢：[docs/data/credits.md](docs/data/credits.md)。
