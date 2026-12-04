# 文档索引（分类版）

> 根目录入口：[README.md](../README.md)（英文）/ [README.zh-CN.md](../README.zh-CN.md)（中文）。

## guides/ — 上手指南
- `guides/agent-manual.md` — **agent 契约速查**（h3ctl 命令表 / 生成契约 / 排查顺序）← 接手先读
- `guides/cookbook.md` — `h3ctl gen` 全场景命令食谱（视频三模式 / 竖屏长镜头 / 生图便宜档 / 配方 / 脚本流兜底）
- `guides/manual.md` — 详细手册（架构原则/坑排查/成本仍有效；v0.1.0 工作流章节为旧语法，文内有横幅说明）

## 根
- `CAPABILITIES.md` — **能力矩阵**（Colab/Kaggle × 生图/生视频/超分；已实现/规划中/入口命令）

## data/ — 运维与实测数据
- `data/test-log.md` — 实测数据册（三模式路由终表 / 生图 / 提示词工程 / 成本模型）
- `data/cost-analysis.md` — 自托管 vs API 成本分析 + **热跑速查（§六，v0.2.1 口径）**
- `data/credits.md` — 订阅与 CU 说明 + 上游依赖致谢
- `data/setup-log.md` — 搭建坑实录（①-㉘）
- `data/vsr-benchmark.md` — 视频超分实测：样片、参数、耗时/显存/CU 与画质结论

## research/ — 预研与方案设计
- `research/video-super-resolution.md` — **视频超分（VSR）技术调研与落地方案**（SeedVR2 Colab L4 双档为正式方案 / Kaggle T4 约束与零 CU 备用线 / FlashVSR 已判定不测；**所有超分推荐 Colab L4**）
- `research/kaggle-image.md` — **Kaggle 生图线技术方案**（Go `h3ctl kaggle image` + ComfyUI 无头批处理，覆盖 `zimage` / `qwen21t` 与 Web Dashboard）

## prototypes/ & assets/ — 原型与图片素材
- `prototypes/h3-dashboard.html` — `h3ctl dashboard` 设计原型与样式 token 基准（生产前端源码在 `web/`，构建产物嵌入 `h3ctl/internal/dashboard/dist/`）
- `assets/dashboard-main.png` / `assets/dashboard-history.png` — `h3ctl dashboard` 看板截图（根 README 嵌图用）

## 仓库核心目录（非 docs/）
- `../AGENTS.md` — 面向开发与贡献 Agent 的项目工程规范
- `../h3ctl/` — Go 控制端工程（`cmd/h3ctl` + `internal/{logx,cliutil,jsonx,config,clean,stations,boardstate,colab,kaggle,dashboard}`）
- `../web/` — 看板前端工程（Vite + Vue 3 + TypeScript + Tailwind CSS → 构建静态文件至 `h3ctl/internal/dashboard/dist/`）
- `../runtime/` — 云端运行时负载（`colab/`、`kaggle/`、`workflows/`）+ `embed.go`，经 `go:embed` 内嵌进 `h3ctl` 单二进制（开发期可设 `H3CTL_RUNTIME_DIR=./runtime` 覆盖）
- `../skills/README.md` & `../skills/h3-colab/SKILL.md` — **唯一开源 Agent Skill**（实体位于 `skills/h3-colab/`，`.workbuddy/skills/h3-colab` 为本地软链）
- `../samples/README.md` — 精选实测样片库（含 `kaggle-zimage/` 与 `vsr/`）
- `../archive/README.md` — 退役脚本与旧版工作流统一归档（原 `scripts/`、`colab/archived/`、`workflows/archived/`）

## 路线与变更
- `TODO.md` — 待办路线图（视频超分线 / Kaggle 生图线 / 视频线遗留）
- `CHANGELOG.md` — 版本变更（0.1.1 = v0.3/v0.4 开发线合入；0.1.2 = 生图便宜档 zimage/qwen21t 复活；0.2.1 = 看板历史页；0.3.0 = VSR 超分主力 + Kaggle 生图双卡/LoRA + 统一产物目录 config/clean + Go/前端工程化 + AGENTS.md；0.3.1 = 根目录 `go.mod` + `runtime/` `go:embed` 真·单二进制直装；0.3.2 = `skills/h3-colab` 支持 `npx skills` 自包含安装与规范固化；0.3.4 = Kaggle 视频超分改 SeedVR2 原生多卡 frame-level 并行、3B 短样本实测、7B 不测）

## archive/ — 历史文档归档
- `archive/test-report-qwen21t.md` — qwen21t 生图线专项报告（2026-11-21 存档；该线后于 v0.1.2 复活并现役，现行数据见 `data/test-log.md`）
