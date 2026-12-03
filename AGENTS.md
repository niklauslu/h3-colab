# AGENTS.md — h3-colab 项目开发规范

> 本文档面向**开发与贡献 Agent**，定义代码结构、单一事实源、构建测试与安全底线。
> 若你的任务是**使用 `h3ctl` 执行出片 / 生图 / 视频超分**，请加载操作代理层 [`skills/h3-colab/SKILL.md`](skills/h3-colab/SKILL.md)。

---

## 1. 仓库地图与目录边界

| 目录 | 职责 | 修改约束 |
|---|---|---|
| `go.mod` | 根目录 Go 模块（`github.com/niklauslu/h3-colab`） | 支持直接 `go install github.com/niklauslu/h3-colab/h3ctl/cmd/h3ctl@latest` 与根目录 `go test/build` |
| `h3ctl/` | Go 控制端工程（`cmd/h3ctl` + `internal/*`） | **纯 Go stdlib，零第三方依赖**；禁止引入外部 Go 模块 |
| `web/` | 看板前端工程（Vite + Vue 3 + TypeScript + Tailwind CSS v4） | `npm run build` 产出静态文件到 `h3ctl/internal/dashboard/dist/`；`dist/` 随仓库提交以保证纯 Go 用户无需 Node 即可 `go build` / `go install` |
| `runtime/` | 云端 GPU 执行负载（`colab/`、`kaggle/`、`workflows/`）+ `embed.go` | 经 `runtime/embed.go` 显式 `//go:embed` 编进 `h3ctl` 单二进制（开发期可用 `H3CTL_RUNTIME_DIR=./runtime` 覆盖）；**严禁对 `colab/*` 用通配符**以防误嵌入 `hf_token.txt`；改动文件名必须同步检查 `embed.go` 与 `internal/config/config_test.go` |
| `skills/` | 开源 Agent 操作 Skill 实体（`skills/h3-colab/`，Apache-2.0，兼容 `npx skills`） | 权威实体在此（`.workbuddy/skills/h3-colab` 仅本地软链）；**必须保持自包含与 `npx skills` 规范兼容**（见 §4） |
| `docs/` | 架构、指南、实测数据、调研、看板设计原型（`docs/prototypes/`） | 详细文档下沉至此，根目录 README 保持精简 |
| `samples/` | 受 Git 管理的精选实测样片库 | 只收录代表性样片，注意控制体积；临时运行产物绝不入库 |
| `inputs/` | 本地验证用轻量输入素材 | 保持轻量化 |
| `archive/` | 历史退役脚本与旧版工作流归档 | **只读归档**：禁止往里加新功能，禁止在新流程调用 |

---

## 2. 单一事实源（改一处必须对齐另一处）

1. **站点矩阵（机型 × 档案 × 显存下限）**：`h3ctl/internal/stations/stations.go` ↔ `runtime/colab/bootstrap_h3.py`（`MACHINE_RULES` / `MODEL_PROFILES`）↔ `docs/CAPABILITIES.md`。
2. **能力矩阵（平台 × 生图/生视频/超分）**：`docs/CAPABILITIES.md` ↔ `h3ctl/internal/dashboard/dashboard.go`（`/api/state.capabilities`）↔ `skills/h3-colab/SKILL.md`。
3. **ComfyUI 工作流模板**：`runtime/workflows/*_api.json` 由 `runtime/colab/h3api.py`（`TEMPLATES`）与 `h3ctl/internal/kaggle/kaggle_image.go` 共享；新增或重命名必须同步更新 `runtime/workflows/README.md`。
4. **本地状态与统一产物目录**：固定于 `~/.h3ctl/`（`config.json`、`dashboard_state.json`、`dashboard_runs.json`、`dashboard_cache/`、`dashboard_preview/`、默认产物目录 `~/.h3ctl/outputs`），与执行命令时的当前工作目录无关。解析优先级：`--out` > `H3CTL_OUTPUT_DIR` > `~/.h3ctl/config.json` > 默认值。
5. **看板视觉基准**：`docs/prototypes/h3-dashboard.html` 的暗色 token（`#07080a` / `#101111` / `#f5b544` / `#5fc992` 等）在 `web/src/style.css` 中维护，不要随意偏离设计系统。

---

## 3. 构建与验证命令

```bash
# 仅改 Go 代码
make vet && make test && make build

# 改了 web/ 前端源码（同时执行 vue-tsc 类型检查 + Vite 构建 dist + 重编 h3ctl）
make all

# 前端热更新开发（/api 与 /preview 自动反代到 127.0.0.1:18080）
make web-dev

# 安装到全局 PATH（macOS Homebrew 示例）
make install PREFIX=/opt/homebrew/bin
```

- 改动 `h3ctl/` 代码后：必跑 `make vet && make test && make build`；若涉及 `runtime/` 路径或 CLI 旗标，补跑对应 `--dry-run` 冒烟。
- 改动 `web/` 前端后：必跑 `make all`（保证 `h3ctl/internal/dashboard/dist/` 与源码同步）并启动 `h3ctl dashboard --no-open --port 18099` 核验 `/`、`/history`、`/assets/*`、`/api/state` 均返回 HTTP 200。
- 改动 `runtime/` Python/JSON 后：必跑 `python3 -m py_compile` 与 JSON 解析校验。
- 改动 `skills/` 后：必跑 `npx skills add . --list` 确认符合 `npx skills` 发现与解析规范，并核验无写死仓库根路径的相对引用。

---

## 4. 开发铁律与安全底线

- **`skills/` 开源自包含铁律（长期生效）**：`skills/h3-colab/` 面向 `npx skills add niklauslu/h3-colab` 独立分发——`npx skills` 只会复制该目录本身，**不会**带走仓库的 `docs/`。后续每次更新 skill 必须遵守：
  1. 目录保持 `skills/<name>/SKILL.md`，frontmatter 仅使用 Agent Skills 开放标准字段（`name` / `description` / `license` / `compatibility` / `metadata`），不加非标准私有顶层字段；
  2. 引用内部脚本与参考文档必须使用相对 skill 目录路径（`scripts/...`、`references/...`），禁止硬写 `skills/h3-colab/...`；
  3. 禁止强依赖仓库内其他本地文件（如 `docs/*.md`），需要引用的仓库文档一律给完整 GitHub URL；
  4. 新增 `h3ctl` 能力或关键参数变化时，必须同步更新 `skills/h3-colab/SKILL.md`（必要时同步 `references/` 与 `scripts/`）。
- **CLI 旗标规范**：Go `flag` 包遇首个位置参数即停解析，所有新子命令在 `fs.Parse` 后**必须**调用 `cliutil.GuardPositional`，文档与帮助示例一律把 flag 写在位置参数之前（例如 `h3ctl logs -n 30 <会话>`）。
- **包依赖方向（DAG，严禁循环依赖）**：
  - `cmd/h3ctl` → `internal/{clean,colab,config,dashboard,kaggle,logx,stations}`
  - `internal/dashboard` 可依赖 `internal/{boardstate,cliutil,colab,config,jsonx,kaggle,logx}`
  - `internal/kaggle` 写看板快照一律走 `internal/boardstate`，禁止反向依赖 `internal/dashboard`
  - 禁止新增包级可变全局配置（参考 `kaggle` 的 `refImgOpts` 参数结构体模式）
- **凭据与隐私零容忍**：`hf_token.txt`（`~/.h3ctl/hf_token.txt` 或 `runtime/colab/hf_token.txt`）、Colab/Kaggle OAuth 凭据、个人绝对路径（如 `/Users/...`）、`outputs/`、`web/node_modules/` 绝不入库。
- **不擅自销毁算力**：开发验证中禁止未经用户明确同意执行 `h3ctl down` 或触发消耗 CU / GPU 配额的远端任务；本地冒烟统一使用 `--dry-run`。
- **数据诚实原则**：`docs/data/` 与 README 中的耗时、显存、CU 成本只写实测值并标注口径（输入、帧数、分辨率、模型、参数），不得凭推算伪造实测结论。

---

## 5. 文档与发版纪律

- **双语 README 对称**：`README.md`（英文主文档）与 `README.zh-CN.md`（中文版）同步更新；首页只保留核心能力矩阵、快速开始与高频导航，细节下沉到 `docs/`。
- **发版与打 tag**：先查 `docs/CHANGELOG.md` 确认版本号与日期，保持 `h3ctl/cmd/h3ctl/main.go`、`web/package.json`、`README*.md`、`docs/CAPABILITIES.md`、`docs/CHANGELOG.md` 一致后再显式指定 commit 打附注 tag，不凭空编造历史版本号。
- **提交前自查**：确认 `git status` 无多余临时文件、无 `" 2"` 重复文件、`.workbuddy/skills/h3-colab` 软链有效、核心 Markdown 相对链接无断链。
