# TODO — H3 工具线

> 最后更新：2026-12-02 · 状态：`[ ]` 待办 · `[~]` 进行中 · `[x]` 完成

---

## 🧭 看板能力化（2026-12-02 立项）

> 目标：能力口径「平台（Colab/Kaggle）× 能力（生图/生视频/超分）」在看板上一以贯之。
> 单一事实源：`docs/CAPABILITIES.md` + `h3ctl stations` + `/api/state.capabilities`。
> 设计铁律不变：只读、纯 stdlib 单 HTML、外部 API 只在后台 goroutine。

**已完成（本轮之前，未提交）**

- `[x]` 能力矩阵文档 `docs/CAPABILITIES.md`（平台×能力×状态×入口）
- `[x]` P0 数据模型：`dashJob`/`colabJob`/`colabView` 加 `capability`，`dashCapabilityOfMode()` 由 mode 推导；`dash.caps` 六格目录经 `/api/state.capabilities` 下发
- `[x]` 前端能力筛选条（每平台 capbar + planned 禁用态）、Kaggle 侧规划中引导、Colab 会话/队列能力标签与过滤

**本轮新增**

| # | 阶段 | 内容 | 状态 |
|---|---|---|---|
| 1 | P1 生图预览 | Colab 生图产物（png/jpg/webp）直出缩略图，不再走 mp4 抽帧链路 | `[x]` |
| 2 | P1 超分对比 | upscale job 暴露源/目标分辨率，前端渲染 before→after | `[x]` |
| 3 | P1 帧数口径 | 生图/超分不套视频帧格点，任务文案改「张数/分辨率」 | `[x]` |
| 4 | P2 产出统计 | 右栏每平台按 `capability` 聚合完成/失败计数 | `[x]` |
| 5 | P3 复制命令 | 能力筛选条一键复制 `h3ctl` 命令（保持只读，不发写操作） | `[x]` |
| 6 | 验收 | 超分 before→after 实机（L4/A100）确认分辨率回填正确 | `[ ]` |

---

## 🎞️ 视频超分线（2026-12-01 调研立项；12-02 T4 2×全片实测 + Go 入口落地，L4/A100 生产档后续）

> 详细调研与技术方案见：[`research/video-super-resolution.md`](research/video-super-resolution.md)  
> 目标：低清快速出片（Kaggle 480p / Colab 384×704）→ 选定终版镜头 → 超分 2×~3× 到 1080p/2K，省算力同时把 Kaggle/草稿档拉到正式交付画质。  
> 核心候选：**FlashVSR v1.1**（CVPR 2026，1-step 流式，快，有本机 Apple Silicon **MLX** 移植）+ **SeedVR2 3B/7B**（ICLR 2026，1-step DiT，画质天花板，Colab **L4 24GB** 跑 FP8/INT8 最稳）。

| # | 阶段 | 内容 | 依赖 |
|---|---|---|---|
| 0 | `[x]` 基准样片与验收表 | `test.mov` 转 H.264 完成，124 帧全片跑通并校验产物（见 `data/vsr-benchmark.md`）；仍缺 480p 人脸对白与 480p 复杂运动两条代表片 | 无 |
| 1 | `[ ]` 本机 M4 × FlashVSR MLX 冒烟 | 本机 M4 32GB 跑通 MLX 移植，实测速度；本轮优先云端故暂缓 | 0 |
| 2 | `[~]` Colab SeedVR2 标杆评测 | T4 兼容档已完成（2×/124帧/2h24min，实测数据见 `data/vsr-benchmark.md`）；L4/A100 分配 503，待恢复后补 3B FP8 vs 7B 对比 | 0 |
| 3 | `[~]` 选型收敛与 `h3ctl` 集成 | **已落地**：`vsr` 档案 + 机型 gate + `h3ctl upscale`（批量/回混音轨/看板）+ `h3-vsr` agent skill；待 L4/A100 实机验收后拍板单档/双档 | 1/2 |
| 4 | `[ ]` Kaggle T4 线评估（可选） | T4 × Colab 已验证可行（需 GGUF Q4+BlockSwap+tiling）；Kaggle 线尚未评估 | 3 |

---

## 🎨 Kaggle 生图线（2026-11-24 拍板；2026-12-02 Go `h3ctl` + ComfyUI + 看板落地）

> 目标：短剧设定板/分镜首帧/角色多视角/局部编辑等图片素材，在 Kaggle T4×2 批量出图（零 CU，45h GPU 时/周配额）。
> 架构定案（见 [`research/kaggle-image.md`](research/kaggle-image.md)）：**Go `h3ctl kaggle image` 一等公民** + **Kaggle 远端无头 ComfyUI 通用批处理**（`127.0.0.1:8188`，放 `/kaggle/tmp/`），一套薄 runner 同时覆盖 **`zimage`**（6B）与 **`qwen21t`**（20B INT8，t2i + edit/多参考/中文/RGBA），直接复用仓库 `workflows/*_api.json`、参考图注入、逐条 Dataset 外推、自动补做与 Web Dashboard。

| # | 阶段 | 内容 | 状态 |
|---|---|---|---|
| 1 | `h3ctl kaggle image` + Web Dashboard | Go 命令、ComfyUI 无头 notebook 组装（`zimage`/`qwen21t` t2i+edit）、自动补做、Dashboard 能力筛选/PNG 直出预览/复制命令 | `[x]` |
| 2 | Kaggle T4 实机冒烟 | `zimage` 与 `qwen21t`（t2i + edit）实机跑通：记录单张耗时、显存、中文文字/编辑质量，与 Colab（0.01–0.02 CU/张）做成本对比 | `[ ]` |
| 3 | T4×2 双卡并行 + 短剧接入 | 双端口（8188/8189）分片并行提速；接入 EP02+ 设定板/分镜首帧批量出图 | `[ ]` |

---

## 🎬 视频线遗留（Kaggle T4×2 H3，已交付 EP02 全集）

- `[ ]` 逐条外推钩子修复后实跑验证（metadata 自动补写已修，下一批 gen 自动生效；现状：钩子触发但 version 推送失败，产物不受影响）
- `[ ]` 720p 档实测（704×1280，外推耗时 ≈480p×2.2；EP 正式版候选）
- `[ ]` 12s/15s 档实测（12s 已实测 980s/条 ✓；15s 档未跑）
- `[ ]` kaggle 分支推送 main（`85cbb32` + `11fa326`，等显式指令）
- `[ ]` Colab 侧 `2185c14` 等两提交 + tag 推送 main（同上）
- `[ ]` h3ctl 手册全面重写（旧挂账；短剧侧已有 `AIDuanJu/.../docs/kaggle-分镜出片手册.md` 可作底稿）

---

## 旧挂账（低优先级）

- `[ ]` h3tao 项目挂起中（重启待定）
- `[ ]` 面板原型 v0.2 看板形态（待定）
- `[ ]` v0.3→main 合并（等指令）
