# Agent Skill（支持 `npx skills` 一键安装）

本目录是仓库对外公开的 skill 入口（Apache-2.0）。整个仓库**只有一个 skill**：`h3-colab`，配合 Go 单二进制 `h3ctl` 使用，完全自包含，脱离本仓库后即可在任意工作区独立运行。

| Skill | 实体文件 | 覆盖范围 |
|---|---|---|
| `h3-colab` | [`skills/h3-colab/SKILL.md`](h3-colab/SKILL.md) | **唯一 agent skill**：Colab/Kaggle × 生图/生视频/超分的能力路由、铁律、命令速查；内含 SeedVR2 超分专项（L4 主力参数、机型 gate、失败排查）；安全与成本 |

## 安装与复用

### 方式一：`npx skills` 一键安装（推荐）

支持 Claude Code、Cursor、Codex、Windsurf、ZCode、WorkBuddy 等主流 Agent 工具：

```bash
# 1) 安装 skill（自动识别 skills/h3-colab/SKILL.md）
npx skills add niklauslu/h3-colab

# 2) 安装执行端单二进制（含内嵌看板与云端负载，无需克隆仓库）
go install github.com/niklauslu/h3-colab/h3ctl/cmd/h3ctl@latest
```

### 方式二：手动复制 / 软链

1. 把本仓库 `skills/h3-colab/` 整个目录复制到目标工作区的 `.agents/skills/` 或 `.workbuddy/skills/`（或在目标工作区建软链指回本目录）。
2. 按 [`README.md`](../README.md) 准备 `h3ctl` 及 Colab / Kaggle CLI 授权。

## 开发维护约定（`npx skills` 兼容红线）

- **标准目录与 Frontmatter**：保持 `skills/<name>/SKILL.md` 结构，frontmatter 仅使用 Agent Skills 开放标准字段（`name`、`description`、`license`、`compatibility`、`metadata`），且 `name` 与目录名完全一致。
- **必须自包含**：`npx skills add` 只会分发 `skills/h3-colab/` 目录，**不会**拷贝仓库根目录的 `docs/`；内部脚本与参考引用一律相对本 skill 目录（如 `scripts/probe_input.py`、`references/vsr-contract.md`），指向仓库其他文档时使用完整 GitHub URL。
- **改动后必检**：在仓库根目录运行 `npx skills add . --list` 确认能正常发现并解析 `h3-colab`。
- **许可**：Apache-2.0（见 [`LICENSE`](../LICENSE)）。模型权重与上游组件不随仓库分发，见 [`docs/data/credits.md`](../docs/data/credits.md)。
