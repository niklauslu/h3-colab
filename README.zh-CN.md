# MiniMax H3 Colab/Kaggle 生产管线

![version](https://img.shields.io/badge/version-0.4.0-blue) ![license](https://img.shields.io/badge/license-Apache--2.0-green) ![platform](https://img.shields.io/badge/platform-Google%20Colab%20%7C%20Kaggle-lightgrey) ![deps](https://img.shields.io/badge/deps-stdlib--only%20%2B%20ComfyUI-orange)

**v0.4.0**（2026-12-03）· 变更记录见 [docs/CHANGELOG.md](docs/CHANGELOG.md) · English: [README.md](README.md)

一个 Go 二进制驱动全部：站点拉起、权重按需加载、生成、批量任务、实时看板——把开源的
**MiniMax H3** 视频/图像生成模型在 Google Colab（A100）与 Kaggle（T4×2，每周免费配额）上跑成生产线。

| | |
|---|---|
| 🎬 **视频** | t2v / fl2v / ref2v 三模式，热跑 **~100s/条**，竖屏 9:16 最长 15s 自动对齐官方帧格点 |
| 🖼️ **生图** | t2i / 编辑 / 多参考合成 / 透明抠图 / 中文文字，L4/T4 便宜档 **~0.01-0.02 CU/条** |
| 🆓 **Kaggle 线** | T4×2 批量出片 **零 CU**（45h GPU/周），草稿 480p→720p |
| 📊 **看板** | 双线只读本地 Web 看板：实时进度、逐条抽帧预览、run 历史；按能力（生图/生视频/超分）筛选与产出统计 |

| ![实时看板 — EP08 批量 9/9 完成](docs/assets/dashboard-main.png) | ![/history 历史页](docs/assets/dashboard-history.png) |
|---|---|
| **实时看板** — Kaggle 阶段卡+分镜网格、Colab 会话、事件流 | **`/history`** — 全部历史 run，可展开逐条明细 |

## 架构（三层）

```
层1 VM 生命周期   h3ctl vm <会话>            裸 VM: 建站+引导+ComfyUI+契约外壳(不装权重)
层2 方案按需加载  h3ctl load <档案> [会话]   差异增量下载(HF 只拉缺的)→symlink→重扫→换模板表
层3 生成          h3ctl gen …                统一契约: t2v / fl2v / ref2v / t2i / edit
糖  h3ctl up <档案> [会话]                   = vm + load 一键流
```

- **控制层（本机）**：`h3ctl` — Go 单二进制（`h3ctl/cmd/h3ctl` + `h3ctl/internal/...`），纯 stdlib；编排 colab-cli / ssh / HTTP，agent 也可直连隧道+HTTP 契约
- **运行层（Colab A100 / Kaggle T4×2）**：`runtime/{colab,kaggle,workflows}` — ComfyUI + 共享底座（TE+双VAE）+ 双底模 + LoRA 抽屉 + 守护循环
- **权重**：HF CDN 直连（52~156MB/s）按档案增量；ComfyUI 原生界面透传在 `127.0.0.1:8189`

## 站点矩阵（机型×档案）

| 档案 | 机型 | 用途 | 热跑 |
|---|---|---|---|
| `h3pika` | A100 | 视频·ref2v 主力（Pika 6步，1-3 张参考） | ref2v 107s ⭐ / t2v 102s ⭐ |
| `h3turbo` | A100 | 视频·官方 turbo 抽屉 + Pika 双 LoRA | fl2v 92s ⭐ |
| `h3omni` | A100 | 视频·全能单 DiT（OmniRef） | ref2v 139s |
| `h3image` | A100 | 生图·H3 全模态（编辑 + 16 参考） | edit 16s ⭐ |
| `qwen21t` | L4 | 生图便宜档·Qwen2.1-Turbo int8 + 中文文字 | t2i/edit 21s ⭐ ~0.01 CU |
| `zimage` | T4 | 生图最便宜档·Z-Image-Turbo 6B | t2i 热 53s |
| `h3core` | A100 | 共享底座预载 | — |
| `h3tao` | A100 | fl2v 实验（挂起） | — |
| `vsr` | L4 | 视频超分·SeedVR2 3B FP8（480p→1080p，自动回混音轨；**L4 选定主力**：124帧全片9m53s/CU≈0.52；T4 兜底） | `h3ctl upscale` |

**任务路由**：t2v → pika · fl2v → turbo 4步 · ref2v → pika · 生图/中文文字/编辑 → qwen21t × L4（批量最省）· 备选 h3image × A100 / zimage × T4

## 快速开始

```bash
# 0) 一次性准备
uv tool install google-colab-cli && export PATH="$HOME/.local/bin:$PATH"
colab status -s h3            # 首次触发 OAuth（授权页权限全勾）；余额随时 `colab usage`
brew install go && make install   # 或: cd h3ctl && go build -o /usr/local/bin/h3ctl ./cmd/h3ctl

# 1) 开站（一键流: 裸 VM + 按需加载; 全冷 ~13min, 热切换配方 ~1-2min）
h3ctl up h3turbo h3

# 2) 出片（经隧道 8188; ComfyUI 原生界面在 8189）
h3ctl gen --mode t2v  --prompt "一只橘猫在雪地里奔跑，电影感" --seed 42 --name demo
h3ctl gen --mode fl2v --keyframe first.jpg=0 --keyframe last.jpg=-1 --prompt "…"
h3ctl gen --mode ref2v --ref person.jpg=image --ref scene.jpg=image --prompt "subject_definitions: …"

# 3) 观察 / 收工（销毁只听显式指令）
h3ctl status h3 && h3ctl dashboard && h3ctl down h3
```

👉 完整命令目录（竖屏长镜头 / 生图便宜档 / 多参考合成 / 配方变体 / 产物配置与清理）：
**[docs/guides/cookbook.md](docs/guides/cookbook.md)** · Kaggle 批量线：**[runtime/kaggle/README.md](runtime/kaggle/README.md)**

## 文档索引

| 路径 | 内容 |
|---|---|
| [`docs/guides/agent-manual.md`](docs/guides/agent-manual.md) | 📖 接手必读 — 一句话指令 → `h3ctl` 命令表、生成契约、排查 |
| [`docs/guides/cookbook.md`](docs/guides/cookbook.md) | `h3ctl gen` 全场景命令食谱（人类视角完整目录） |
| [`docs/guides/manual.md`](docs/guides/manual.md) | 详细手册 — 架构原则与故障排查（⚠️ v0.1.0 时代工作流章节已陈旧，文内有横幅标注） |
| [`docs/data/test-log.md`](docs/data/test-log.md) | 实测数据：视频三模式、生图档案、提示词工程沉淀、路由终表 |
| [`docs/data/cost-analysis.md`](docs/data/cost-analysis.md) | 自托管 vs API 成本模型（视频 ~1/12 价、生图 ~1/7）+ 热跑速查 |
| [`docs/data/setup-log.md`](docs/data/setup-log.md) | 坑实录 ①-㉘（OAuth、机型决策、权重源、挂载延迟） |
| [`docs/data/credits.md`](docs/data/credits.md) | 上游依赖致谢与出处 |
| [`docs/CAPABILITIES.md`](docs/CAPABILITIES.md) | **能力矩阵**：Colab/Kaggle × 生图/生视频/超分 的现状与入口 |
| [`docs/research/video-super-resolution.md`](docs/research/video-super-resolution.md) | 视频超分（VSR）调研与分阶段路线图（FlashVSR MLX / SeedVR2 L4） |
| [`docs/data/vsr-benchmark.md`](docs/data/vsr-benchmark.md) | VSR 实测与定案（L4 主力 124帧全片9m53s/CU≈0.52、T4 兜底、对比契约） |
| [`skills/README.md`](skills/README.md) | **项目级 Agent Skill（Apache-2.0，可复用）**：复制到自己工作区的方法 |
| [`skills/h3-colab/SKILL.md`](skills/h3-colab/SKILL.md) | **唯一 agent skill，配合 `h3ctl` 使用**：Colab/Kaggle × 生图/生视频/超分 路由、铁律、命令速查、超分参数与排查 |
| [`docs/TODO.md`](docs/TODO.md) | 待办路线图 |
| [`docs/CHANGELOG.md`](docs/CHANGELOG.md) | 版本变更 |
| [`runtime/kaggle/README.md`](runtime/kaggle/README.md) | Kaggle T4×2 批量线：notebook 引擎、jobs.json 字段、坑清单 |
| [`runtime/workflows/README.md`](runtime/workflows/README.md) | Colab 与 Kaggle 共享的 13 个现役 ComfyUI API 工作流模板 |
| [`archive/README.md`](archive/README.md) | 历史兜底脚本与退役代码归档（不再参与现行流程） |

## 成本（实测）

自托管视频 ≈ **¥0.2/条 — 约官方 API 的 1/12**；生图 ≈ ¥0.015/张（约 API 的 1/7）。
余额唯一权威口径：`colab usage`。完整模型与热跑速查见 [docs/data/cost-analysis.md](docs/data/cost-analysis.md)。

## 设计原则

fire-and-poll（exec 只提交/轮询）、HF 直连不用 Drive/GCS、ComfyUI 只绑 127.0.0.1 零公网暴露、
A100 INT8（NVFP4 仅 Blackwell）、机型×档案 gate 硬校验（选错止步省 CU）、VM 销毁只听显式指令。

## License

Apache-2.0 — 见 [LICENSE](LICENSE)。模型权重与上游组件：[docs/data/credits.md](docs/data/credits.md)。
