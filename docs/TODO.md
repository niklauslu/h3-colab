# TODO — H3 工具线

> 最后更新：2026-12-03 · 状态：`[ ]` 待办 · `[~]` 进行中 · `[x]` 完成

---

## 🧭 看板能力化（2026-12-02 立项）

> 目标：能力口径「平台（Colab/Kaggle）× 能力（生图/生视频/超分）」在看板上一以贯之。
> 单一事实源：`docs/CAPABILITIES.md` + `h3ctl stations` + `/api/state.capabilities`。
> 设计铁律不变：只读、纯 stdlib 单 HTML、外部 API 只在后台 goroutine。

**已完成（已随 `da2cbab` 合入 `main`）**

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

## 🎞️ 视频超分线（✅ 已收敛：L4 × SeedVR2 双档——3B 吞吐主力 / 7B 画质优选；2026-12-03 定案）

> 详细调研与技术方案见：[`research/video-super-resolution.md`](research/video-super-resolution.md)  
> 目标：低清快速出片（Kaggle 480p / Colab 384×704）→ 选定终版镜头 → 超分 2×~3× 到 1080p/2K，省算力同时把 Kaggle/草稿档拉到正式交付画质。  
> 核心候选：**FlashVSR v1.1**（CVPR 2026，1-step 流式，快，有本机 Apple Silicon **MLX** 移植）+ **SeedVR2 3B/7B**（ICLR 2026，1-step DiT，画质天花板，Colab **L4 24GB** 跑 FP8/INT8 最稳）。

| # | 阶段 | 内容 | 依赖 |
|---|---|---|---|
| 0 | `[x]` 基准样片与验收表 | `test.mov` 转 H.264 完成，124 帧全片跑通并校验产物（见 `data/vsr-benchmark.md`）；仍缺 480p 人脸对白与 480p 复杂运动两条代表片 | 无 |
| 1 | `[ ]` 本机 M4 × FlashVSR MLX 冒烟 | 本机 M4 32GB 跑通 MLX 移植，实测速度；本轮优先云端故暂缓 | 0 |
| 2 | `[x]` Colab SeedVR2 标杆评测 | **四组实测完成并定案**：T4 全片 2h24min / L4 短样本 2m17s / **L4 3B 全片 9m53s（实验 A，124 帧同输入，≈14.7×）** / **L4 7B 全片 11m30s（实验 D，CU≈0.46，画质更优）**，均 2× + 音轨回混。已建立对比契约；**实验 B/C 于 12-03 取消**（L4 已达标，无需拆 GPU 单项差/画质盲测）。见 `data/vsr-benchmark.md` | 0 |
| 3 | `[x]` 选型收敛与 `h3ctl` 集成 | **已落地并端到端验证，方案定案**：`vsr` 档案 + 机型 gate + `h3ctl upscale`（建站/加载/上传/提交/轮询/下载/音轨回混）+ `h3-colab` skill 超分专项；**L4 × SeedVR2 双档定案**：3B FP8 吞吐主力（`--tiled --blocks 16`）、7B FP8 画质优选（`--blocks 32` + 混合精度权重名） | 1/2 |
| 4 | `[~]` Kaggle T4×2 原生多卡评估（零 CU） | **短样本已实测（实验 E）**：3B GGUF Q4、`--gpus 2`、25 帧，引擎 944s / 端到端 17m21s / GPU≈0.21h，1536×896/25帧/AAC，两 worker frame-level 并行 + overlap=3 边界混合、两卡全程参与坐实，零 OOM；样片入 `samples/vsr/`。1s 素材端到端 17m21s，比 Colab L4 同 25 帧慢 7.6×（GPU 代差+FP8 为主，非多卡），不宜按秒碎片跑。**7B GGUF Q4 已决定不测**（12-03，耗时过长）；124 帧全片、`--gpus 1` 单卡基线仍待做（三次卡 QUEUED 已清理，暂无加速比结论）。数据见 `data/vsr-benchmark.md`。主力仍走 Colab L4 | 3 |

---

## 🎨 生图线（Kaggle T4×2 + Colab 双平台对齐）

> 目标：短剧设定板/分镜首帧/角色多视角/局部编辑/高清出图，Kaggle T4×2 主力批量跑（0 CU，45h GPU/周），Colab T4/L4/A100 交互精修与高速单条，**双平台统一 LoRA 与生图超分能力**。
> 架构定案（见 [`research/kaggle-image.md`](research/kaggle-image.md)）：Kaggle 走 **Go `h3ctl kaggle image` + 远端无头 ComfyUI**（`127.0.0.1:8188/8189`，`/kaggle/tmp/`），Colab 走 **`h3ctl gen --mode t2i|edit` + `runtime/colab/h3api.py` + ComfyUI**，双端共享仓库 `runtime/workflows/*_api.json` 与 `Comfy-Org/*` 权重。

| # | 阶段 | 内容 | 状态 |
|---|---|---|---|
| 1 | Kaggle `h3ctl kaggle image` + 看板 | Go 命令、ComfyUI 无头 notebook 组装（`zimage`/`qwen21t` t2i+edit）、自动补做、Dashboard 能力筛选/PNG 直出预览/复制命令 | `[x]` |
| 2 | Kaggle `zimage` T4 实机冒烟 | **实测通过**（`h3img-zimage-smoke2-1202-1829`）：冷启动 164s（权重 20.69GB/88s），首张 96.3s，**热态 32.0s/张**（~112 张/h，0.09h 配额，0 CU），逐条外推正常；样图归档 `samples/kaggle-zimage/` | `[x]` |
| 3 | Kaggle `zimage` T4×2 双卡双端口并行 | **已落地并实测通过**（`h3img-zimage-dual6-1202-2154`，6/6，8m12s，0.14h，peak RAM 27.1GB）：双卡并发有效 ~25s/张（~144 张/h，1.28×）；`--workers auto` 已定 `N ≥ 8` 自动双卡 | `[x]` |
| 4 | Kaggle `image + LoRA` 支持 | **已落地并实测通过**（`h3img-zimage-lora-smoke-1203-0906`，3/3，0.10h，peak RAM 22.6GB）：`LoraLoaderModelOnly` 动态串联（通吃 `zimage`/`qwen21t`），支持 `hf:`/`ds:`/`https://`/本地自动打包 Dataset，热态加 LoRA **36.1–40.0s/张** | `[x]` |
| 5 | **Colab 生图对齐 LoRA** | **已落地并实机通过**（2026-12-03，`zimage` × Colab T4，3/3，总耗 0.30 CU）：`h3ctl gen --mode t2i\|edit` 支持可重复 `--lora`（`hf:` / `https://` / 本地 `.safetensors` 按 SHA1 哈希去重流式上传 / 远端文件名），`runtime/colab/h3api.py` 补齐 `/lora_exists`、流式 `/upload?kind=lora` 与 `LoraLoaderModelOnly` 动态串联；162.2 MB 下载 3s、二次提交命中缓存零下载，与 Kaggle 同参产出像素级一致 | `[x]` |
| 6 | **生图超分（Image Upscale，双平台）** | **快速主力档已双平台落地并完成 Colab T4 实机通过**（2026-12-03，`Kim2091/UltraSharp` `4x-UltraSharp.safetensors` ~67MB，ComfyUI 原生 `UpscaleModelLoader` + `ImageUpscaleWithModel` + 2× Lanczos 下采样）：<br>① Colab：`h3ctl gen --mode t2i\|edit --upscale 2x\|4x`（内联）与 `--mode iupscale --ref 图=image --upscale 2x\|4x`（独立）；实测 1024→2048 独立超分 **28s**、生图+LoRA+2× 内联 **2m28s**；<br>② Kaggle：`h3ctl kaggle image --upscale 2x\|4x` 与 `--mode upscale`（自动跳过 20GB 主模型，单测与 `--dry-run` 已过）；<br>③ 精修档（SeedVR2 单帧/分块重绘）按需后续补充 | `[x]` |
| 7 | Kaggle `qwen21t` T4×2 全能力实机冒烟 | **已落地并实机通过**（2026-12-03，`h3img-qwen21t-smoke4-1203-1407`，4/4，7m52s，0.13h，peak RAM 25.3GB）：`ComfyUI-MultiGPU` 跨卡全常驻（GPU0 7.26GB DiT / GPU1 10.03GB TE+VAE，零 offload），实测中文海报 70.1s（冷）、**透明 RGBA 26.0s（热 ⭐，~138 张/h，74.4% 真 Alpha）**、单图换景 52.4s、双图多参考合成 96.1s；样图归档 `samples/kaggle-qwen21t/` | `[x]` |
| 8 | 短剧生产接入 | 接入 EP02+ 设定板/分镜首帧批量出图（角色 LoRA + 超分交付） | `[ ]` |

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
