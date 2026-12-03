# Agent Skill（项目级，随仓库开源）

本目录是仓库对外公开的 skill 入口。整个仓库**只有一个 skill**：`h3-colab`，配合 Go 二进制 `h3ctl` 使用。

| Skill | 实体文件（GitHub 可点开） | 覆盖范围 |
|---|---|---|
| `h3-colab` | [`skills/h3-colab/SKILL.md`](h3-colab/SKILL.md) | **唯一 agent skill**：Colab/Kaggle × 生图/生视频/超分的能力路由、铁律、命令速查；内含 SeedVR2 超分专项（L4 主力参数、机型 gate、失败排查）；安全与成本 |

## 复用方式

1. 把本仓库 `skills/h3-colab/` 整个目录复制到目标工作区的 `.workbuddy/skills/`（或在目标工作区建软链指回本目录）。
2. 按 [`README.md`](../README.md) 准备 `h3ctl`、Colab CLI 与授权；余额以 `colab usage` 为准。
3. skill 是 **`h3ctl` 的操作代理层**：只决定何时调用哪条命令、用什么参数；执行全部由 `h3ctl` 完成，不要改用 `archive/scripts/` 历史验证脚本或直连 ComfyUI 节点。

## 约定

- 单一事实源：skill 实体文件就位于本目录 `skills/h3-colab/`（随仓库开源受 Git 管理），本地 WorkBuddy 通过 `.workbuddy/skills/h3-colab` 软链加载。
- 同步维护：skill 内容随仓库代码与 `docs/CAPABILITIES.md` 同步更新，不在会话里另存副本；超分数据写回 `docs/data/vsr-benchmark.md`。
- 许可：Apache-2.0（见 [`LICENSE`](../LICENSE)）。模型权重与上游组件不随仓库分发，见 [`docs/data/credits.md`](../docs/data/credits.md)。
- 跨平台说明：Windows / macOS / Linux 克隆仓库后均直接获得 `skills/h3-colab/` 实体目录，按上文复制或建软链即可，不依赖 Git 符号链接检出。
