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
- `research/video-super-resolution.md` — **视频超分（VSR）技术调研与落地方案**（FlashVSR v1.1 MLX 本机线 / SeedVR2 Colab L4 线 / Kaggle T4 约束与分阶段路线图）
- `research/kaggle-image.md` — **Kaggle 生图线技术方案**（Go `h3ctl kaggle image` + ComfyUI 无头批处理，覆盖 `zimage` / `qwen21t` 与 Web Dashboard）
- `skills/README.md` — **项目级 Agent Skills 入口**（Apache-2.0，可复制到其他工作区复用；实体在 `.workbuddy/skills/`）
- `skills/h3-colab/SKILL.md` — **唯一 skill，配合 `h3ctl` 使用**：Colab/Kaggle × 生图/生视频/超分路由、铁律、命令速查，内含 SeedVR2 超分专项（`scripts/vsr_seedvr2_colab.py` 仅为验证脚本）

## assets/ — 图片素材
- `assets/dashboard-main.png` / `assets/dashboard-history.png` — `h3ctl dashboard` 看板截图（根 README 嵌图用）

## 路线与变更
- `TODO.md` — 待办路线图（视频超分线 / Kaggle 生图线 / 视频线遗留）
- `CHANGELOG.md` — 版本变更（0.1.1 = v0.3/v0.4 开发线合入；0.1.2 = 生图便宜档 zimage/qwen21t 复活；0.2.1 = 看板历史页；0.3.0 = VSR 超分主力定案 + Kaggle 生图双卡/LoRA + 单一开源 skill + 统一产物目录 config/clean）

## archive/ — 历史归档
- `archive/test-report-qwen21t.md` — qwen21t 生图线专项报告（2026-11-21 存档；该线后于 v0.1.2 复活并现役，现行数据见 `data/test-log.md`）

退役代码归档在 `colab/archived/`、`scripts/archived/`、`workflows/archived/`（各自带说明）。
