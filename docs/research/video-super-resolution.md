# 视频超分（VSR）技术调研与落地方案

> 立项日期：2026-12-01 · 状态：**已收敛定案（2026-12-03）——Colab L4 × SeedVR2 3B FP8 定为视频超分主力方案**（124 帧全片 9m53s / CU≈0.52 / 帧数无损）；T4 仅兼容兜底。  
> 适用范围：`h3-colab` 短剧视频生产管线（Kaggle T4×2 / Colab L4·A100 / 本机 Apple M4 32GB）  
> 实测数据见 [`../data/vsr-benchmark.md`](../data/vsr-benchmark.md)（T4 8637s / L4 全片 589s / 同输入 14.7×，含对比契约与选型结论）。

---

## 一、研究背景与管线价值

在 `h3-colab` 现有双线生产体系下，生成端耗时与算力成本随分辨率呈近似平方级增长：

| 生成路线 | 常用档位 | 竖屏 9:16 实际分辨率 | 实测耗时 / 成本 | 痛点 |
|---|---|---|---|---|
| **Kaggle T4×2** | 480p / 540p | `480×832` / `544×960` | 快且 0 CU（45h/周） | 画面偏软、细节偏糊，难以直接作为 1080p 成片交付 |
| **Kaggle T4×2** | 720p（上限） | `704×1280` | 耗时约 480p × 2.2 | 批处理吞吐减半，仍未达 1080p |
| **Colab A100** | 384×704 草稿档 | `384×704` | 39–90s | 仅适合抽卡/过分镜 |
| **Colab A100** | 768×1344 HD 档 | `768×1344` | 3.5–8min（294 帧 ≈ 0.6 CU） | 废片重抽成本高；输出仍低于 1080p |

引入**视频超分（Video Super-Resolution, VSR）**后，生产流切换为：

```
低清快速抽卡/量产（Kaggle 480p 或 Colab 384×704）
        ↓  （人工选片、剔除废片）
终版入剪辑镜头 → 视频超分 2×~3× → 1080×1920（或 1440×2560）成片
```

核心收益：
1. **省算力**：只在选定终版镜头上花高清算力，抽卡期零浪费；
2. **提画质**：相比纯拉高 H3 采样分辨率，扩散类 VSR 能同步去除 AI 视频特有的轻微涂抹感、压缩块与边缘软糊，补回皮肤、发丝、织物高频质感；
3. **补短板**：让零 CU 的 Kaggle 480p 产线具备直接交付 1080p+ 短剧成片的能力。

---

## 二、2025–2026 开源视频超分模型全景对比

AI 生成视频超分与传统老片修复的核心区别在于：**不能引入跨帧闪烁（flicker），也不能把人物五官/妆容改漂移**。

传统逐帧图像超分（Real-ESRGAN 等）缺少时序建模，在 AI 视频上极易放大帧间抖动与塑料磨皮感；2025–2026 主流已收敛到 **1-step 扩散视频超分（One-Step Diffusion VSR）**——保留扩散模型的真实质感与时序注意力，同时把步数压到 1 步，使生产级吞吐成为可能。

### 主流候选矩阵

| 模型 | 梯队 / 定位 | 核心架构 | 速度 & 显存特性 | 开源生态与权重 | 对 H3 短剧适配结论 |
|---|---|---|---|---|---|
| **SeedVR2**（ByteDance, ICLR 2026） | **第一梯队 · 画质天花板** | 3B / 7B 单步 DiT 修复+超分，支持任意分辨率 | 较重；原生 FP16 需 24GB+，但提供 **FP8 / INT8 / GGUF Q4_K_M + BlockSwap + VAE Tiling**，可压到 8–16GB VRAM | [IceClear/SeedVR2](https://github.com/IceClear/SeedVR2) · [ComfyUI 官方教程](https://docs.comfy.org/tutorials/utility/seedvr2) · [numz/ComfyUI-SeedVR2_VideoUpscaler](https://github.com/numz/ComfyUI-SeedVR2_VideoUpscaler) · [HF: numz/SeedVR2_comfyUI](https://huggingface.co/numz/SeedVR2_comfyUI) | **精修主力**：写实纹理、人脸皮肤与发丝自然度最好，时间一致性极强 |
| **FlashVSR v1.1**（OpenImagingLab, CVPR 2026） | **第一梯队 · 速度与流式之王** | 1-step 流式扩散 + Block-Sparse Attention + Tiny Conditional Decoder，支持 2× / 4× | 极快；单卡 A100 在 `768×1408` 上约 **17 FPS**（快约 10×+）；带 tiling 后 8GB 起步、16GB+ 流畅 | [OpenImagingLab/FlashVSR](https://github.com/OpenImagingLab/FlashVSR) · [HF: JunhaoZhuang/FlashVSR-v1.1](https://huggingface.co/JunhaoZhuang/FlashVSR-v1.1) · [FlashVSR-Pro](https://github.com/LujiaJin/FlashVSR-Pro) · [ComfyUI-FlashVSR](https://github.com/1038lab/ComfyUI-FlashVSR) · [Flashvsr-Plus-T8](https://github.com/T8mars/Comfyui-Flashvsr-Plus-T8/blob/main/README_EN.md) · **MLX 移植**: [mlx-community/FlashVSR-v1.1-bf16](https://huggingface.co/mlx-community/FlashVSR-v1.1-bf16) / [mlx-flashvsr-swift](https://github.com/xocialize/mlx-flashvsr-swift) | **量产主力**：速度快、显存低，且具备**本机 Apple Silicon MLX 原生运行**可能；注意官方说明偏向写实实拍而非 2D 动漫 |
| **STAR** | 第二梯队 · Prompt 引导生成式超分 | 多步扩散，允许用文本 prompt 指导重绘细节 | 慢、显存高 | [STARVSRNode](https://comfy.icu/node/STARVSRNode) | **仅作极端糊片备选**：容易轻微改脸/漂移，不适合角色一致性敏感的短剧批量处理 |
| **Real-ESRGAN / SPAN** | 传统基线 · 逐帧 GAN | 轻量 CNN/GAN，无时序模块 | 极轻极快，任何 GPU/CPU 可跑 | 成熟通用 | **不建议作写实短剧主力**：逐帧处理易闪烁，只作 2D/UI 或极速兜底 |
| **Vivid-VR / UltraVSR / RelayVSR** | 学术新秀（2025–2026） | 各自探索 DiT 蒸馏 / 大小模型协同 | 社区实测暂未在速度或画质上超越 FlashVSR / SeedVR2 | 工程生态较弱（见 [Reddit 对比](https://www.reddit.com/r/StableDiffusion/comments/1xozwa8/relayvsr_video_superresolution)） | **暂不纳入首轮工程实现**，持续观望即可 |

---

## 三、面向 `h3-colab` 三套算力的落地方案评估

结合当前已有的硬件与基础设施，三条候选运行路线按性价比排序如下：

### 路线 A（首选冒烟）：本机 Apple M4 32GB + FlashVSR v1.1（MLX 原生）

- **定位**：**零 CU、零上传下载、本地离线批量超分主力**。
- **硬件条件**：本机为 Apple M4 + 32GB 统一内存；FlashVSR v1.1 已有社区维护的 MLX 权重与 Swift 推理库（`mlx-community/FlashVSR-v1.1-bf16` + `xocialize/mlx-flashvsr-swift`，内含 Metal block-sparse attention）。
- **核心优势**：
  - 完全脱离 Colab CU 消耗与 Kaggle 黑盒等待；
  - 接在 `h3ctl kaggle output` 或 `h3ctl gen` 下载产物之后，本地即可一键批量超分。
- **待实测风险**：
  1. M4（非 Max/Ultra）上的实际吞吐（预计低于 A100 很多，需实测 5s/12s 480p 镜头是几分钟还是几十分钟）；
  2. `mlx-flashvsr-swift` 输入尺寸要求（×4 bicubic LQ 尺寸需 128 对齐），针对 `480×832 → 1080×1920` 需要明确前/后缩放策略（如 2× 还是 4× 再 Lanczos 下采样到 1080p）；
  3. 对 H3 AI 生成人脸（而非实拍相机素材）是否存在过度锐化、皮肤质感怪异或微表情漂移。

### 路线 B（画质标杆）：Colab L4 (24GB) + SeedVR2 3B/7B（ComfyUI 新档案）

- **定位**：**画质天花板精修线 / 复用 `h3ctl` 三层架构的标准云端超分站**。
- **硬件匹配**：
  - Colab **L4（Ada `sm_89`，24GB VRAM）** 原生支持 **BF16 与 FP8**，在现有站点矩阵里是性价比最高的便宜卡（参考 `qwen21t × L4` ~0.01 CU/图）；
  - 24GB 显存跑 **SeedVR2-3B FP8/INT8** 无需激进 BlockSwap，batch_size 可以拉高（SeedVR2 官方/社区实测 higher batch_size 对时间一致性有明显提升）；也能配合 BlockSwap + VAE Tiling 跑 **SeedVR2-7B FP8/GGUF**。
  - 若已有 A100 会话在线（刚跑完 `h3pika`/`h3turbo`），也可以在同 VM 上热切档案或直接走 `inference_cli.py`（`numz/ComfyUI-SeedVR2_VideoUpscaler` 自带 CLI）。
- **架构契合度**：
  - 完全复用现有 `h3ctl vm → h3ctl load <vsr档案> → h3ctl gen --mode upscale`（或独立 `h3ctl upscale`）；
  - 权重体积友好：VAE ~501MB（`seedvr2_ema_vae_fp16.safetensors`）+ 3B FP8/INT8 约 3–4GB（7B FP8 约 7–8GB），HF 直连 1 分钟内拉完，冷启动比 H3 85GB 轻一个数量级。
- **待实测项**：
  1. L4 上 3B INT8/FP8 vs 7B FP8 处理 5s（~120 帧）和 12s（~290 帧）480p→1080p 的精确秒数、显存峰值与 CU 账单；
  2. `batch_size` 取值（社区提示最低 5 帧，越大时序越稳但越吃显存）对 12s 长镜头段间衔接（temporal seam）的影响；
  3. 同步在 L4 上顺手测一次 **FlashVSR v1.1**，比较 L4 上 SeedVR2 vs FlashVSR 的速度与画质差。

### 路线 C（延后评估）：Kaggle T4×2（免费 45h/周）

- **定位**：潜在的「Kaggle 生成 + 超分一条龙」零 CU 批处理线。
- **关键硬件约束（前置预警）**：
  - T4 是 Turing `sm_75`（15GB×2），**无原生 BF16 / FP8 Tensor Core**；
  - **FlashVSR 风险**：其核心加速依赖 `mit-han-lab` 的 CUDA `Block-Sparse-Attention`，通常面向 Ampere+（`sm_80+`），在 T4 上可能编译失败或回退到稠密注意力导致失去速度优势；
  - **SeedVR2 风险**：在 T4 上只能走 FP16 或 GGUF Q4_K_M + BlockSwap + VAE Tiling，受限于显存与带宽，吞吐可能明显慢于 L4，且占用的也是每周 45h 宝贵的视频生成配额。
- **策略**：**先跑通路线 A（本地 M4）和路线 B（Colab L4）**。如果路线 A 或 B 已经把成本压到极低（例如本地免费且够快，或 L4 单条 < 0.02 CU），就不必硬啃 T4 兼容性；只有当大批量（如整部剧 100+ 镜头）既不想占本机又不想花 CU 时，再立项攻克 Kaggle T4 线。

---

## 四、工程化关键细节与避坑预判

后续实现无论走哪条路线，以下 6 项必须纳入硬约束：

1. **音轨无损保留（Audio Muxing）**
   - H3 产出带原生音轨（对白/环境音）；大部分 VSR 推理链路只输出无声视频帧。
   - 工程封装必须在超分后用 `ffmpeg -c:v copy -c:a copy -map 0:v:0 -map 1:a:0? -shortest` 将原视频音轨无损回混，并校验帧率（fps）与总时长零漂移。
2. **目标分辨率与倍数策略**
   - 短剧竖屏 H3 常见输入：`480×832`（480p）、`544×960`（540p）、`704×1280`（720p）、`768×1344`（Colab HD）。
   - 目标成片规格：`1080×1920`（2K 竖屏 `1440×2560`）。
   - **SeedVR2** 支持任意目标短边（如 `--resolution 1080`）；**FlashVSR v1.1** 以固定 2×/4× 且 128 对齐为主——对于 `480×832`，直接 4× 得到 `1920×3328` 再 Lanczos 下采样到 `1080×1920` 往往比强行缩放输入更锐，但耗时翻倍，需实测 **2× vs 4×+downscale** 的画质/时间比。
3. **色彩空间与偏色校准（Color Shift）**
   - 扩散超分 VAE 编解码常见轻微偏绿/偏灰或对比度抬升（尤其是长镜头分 chunk 时首尾色差）。
   - 优先启用节点自带的 **color correction（Wavelet / AdaIN 色彩对齐）**，并在评测阶段对原片与超分片做直方图/同帧对比检查。
4. **chunk 边界闪烁（Long Video Tiling / Batching）**
   - 12s–15s 短剧镜头约 290–360 帧，无法单 batch 一次性塞进显存。
   - SeedVR2 需验证 `temporal_overlap`（帧重叠融合）与 `batch_size` 组合；FlashVSR 天然流式（streaming cache），需确认长于 300 帧后是否出现显存增长或画面累积漂移。
5. **人脸与文字保真（短剧生死线）**
   - AI 生成视频里的远景小脸/中景人脸在超分时容易出现「五官换人、眼神怪异、牙齿/嘴唇涂抹」。
   - 对比评测时必须重点截取**人脸 200% 放大图**，如果模型过度脑补导致角色脸部偏离设定板，宁可选保守/忠实度高的档位（如调低 noise/cfg 或选忠实度更高的模型）。
6. **编码输出规范**
   - 超分后的最终落盘统一 H.264（`libx264 -crf 16~18 -pix_fmt yuv420p`）或 ProRes（进剪辑软件用），避免二次高压缩把超分出来的细节又压糊。

---

## 五、分阶段实验与实现路线图

| 阶段 | 名称 | 具体工作 | 产出物 / 验收标准 | 依赖 |
|---|---|---|---|---|
| **Phase 0** | 基准测试集与验收表 | 从仓库现有 `samples/` 及近期 EP02 成片选 3 条代表样片：<br>1) **480p 人脸近景/对白**（测五官保真+口型+音画同步）<br>2) **480p 复杂场景/大幅运动**（测时间闪烁+背景纹理）<br>3) **768p HD 档**（如 `samples/ref2v/`，测 HD→2K 边际收益） | 固定输入清单 + 6 维评分表（人脸保真 / 纹理自然度 / 时序稳定 / 色彩一致 / 单条耗时 / 单条成本） | 无 |
| **Phase 1** | 本机 M4 × FlashVSR v1.1 (MLX) 冒烟 | 搭建 `mlx-flashvsr-swift`（或 Python/MLX 封装）+ 拉取 `mlx-community/FlashVSR-v1.1-bf16`；跑完 3 条基准样片，测 2×/4× 速度、内存峰值、画质与回混音轨 | 实测数据入 `docs/data/vsr-benchmark.md`；给出「本地线是否够快够好」结论 | Phase 0 |
| **Phase 2** | Colab L4 × SeedVR2 3B/7B 标杆评测 | 在 Colab L4 临时跑通 ComfyUI + `numz/ComfyUI-SeedVR2_VideoUpscaler`（或 `Comfy-Org` 原生节点 / `inference_cli.py`），对比 **3B INT8/FP8 vs 7B FP8**，并顺测 **FlashVSR v1.1 @ L4**；同帧拼图盲测 | 同批 3 条样片的横向对比图 + L4 耗时/CU 账单；锁定主力模型与量化档 | Phase 0（可与 Phase 1 并行） |
| **Phase 3** | 架构选型与 `h3ctl` 集成 | 根据 Phase 1+2 结果拍板：<br>- 若本地 M4 达标：实现 `h3ctl upscale --engine local`（调用本地 MLX + ffmpeg 自动回混音轨 + 批量目录）<br>- 若云端 L4 为主力（或双档并存）：在 `bootstrap_h3.py` / `h3api.py` 增加 `vsr` 档案（机型 gate = `L4/A100`）+ `workflows/vsr_seedvr2.json` + `h3ctl upscale` 子命令 | `h3ctl` 可一键单条/批量超分，端到端自动回混音频，看板/日志可观测 | Phase 1 & 2 |
| **Phase 4** | Kaggle T4 线评估（可选） | 仅在 Phase 3 后仍有「大量 0 CU 离线超分且不想占本机」诉求时启动；验证 T4 `sm_75` 跑 SeedVR2 GGUF 或 FlashVSR 无稀疏算子回退路径的可行性与耗时 | 决定是否合入 `h3ctl kaggle` | Phase 3 |

---

## 六、预期收敛形态（假设待实测验证）

最有可能落地的**双档混合形态**：
- **日常批量档（0 CU）**：本机 Apple M4 32GB 跑 **FlashVSR v1.1 (MLX)**，处理大部分中远景/常规镜头；
- **精修特写档（极低 CU）**：Colab L4 跑 **SeedVR2 3B/7B (FP8/INT8)**，处理关键人脸特写、海报级镜头与低清重灾区。

如果实测发现 M4 上 FlashVSR 速度偏慢（比如 5s 视频超过 10 分钟），则直接收敛为 **Colab L4 单一云端超分站**（单次开机可连批处理整集 20–30 条镜头，摊薄冷启动成本）。

---

## 七、参考资料与仓库索引

- **SeedVR2**
  - 官方仓库：[IceClear/SeedVR2](https://github.com/IceClear/SeedVR2)
  - ComfyUI 官方教程：[docs.comfy.org/tutorials/utility/seedvr2](https://docs.comfy.org/tutorials/utility/seedvr2)
  - ComfyUI 节点与 CLI：[numz/ComfyUI-SeedVR2_VideoUpscaler](https://github.com/numz/ComfyUI-SeedVR2_VideoUpscaler) · [HF 权重 numz/SeedVR2_comfyUI](https://huggingface.co/numz/SeedVR2_comfyUI)
  - GGUF 量化：[cmeka/SeedVR2-GGUF](https://huggingface.co/cmeka/SeedVR2-GGUF)
  - 显存优化参考：[AInVFX – SeedVR2 v2.5 Redesign (8GB VRAM)](https://www.ainvfx.com/blog/seedvr2-v2-5-the-complete-redesign-that-makes-7b-models-run-on-8gb-gpus)
- **FlashVSR**
  - 官方仓库与论文：[OpenImagingLab/FlashVSR](https://github.com/OpenImagingLab/FlashVSR) · [Project Page](https://zhuang2002.github.io/FlashVSR) · [arXiv:2510.12747](https://arxiv.org/html/2510.12747v1)
  - v1.1 官方权重：[HF: JunhaoZhuang/FlashVSR-v1.1](https://huggingface.co/JunhaoZhuang/FlashVSR-v1.1)
  - 生产化封装：[LujiaJin/FlashVSR-Pro](https://github.com/LujiaJin/FlashVSR-Pro) · [1038lab/ComfyUI-FlashVSR](https://github.com/1038lab/ComfyUI-FlashVSR) · [T8mars/Comfyui-Flashvsr-Plus-T8](https://github.com/T8mars/Comfyui-Flashvsr-Plus-T8/blob/main/README_EN.md) · [ComfyUI 16GB Auto-Tiling 节点讨论](https://forum.comfy.org/t/i-built-a-flashvsr-node-for-comfyui-4k-video-upscaling-that-auto-tiles-to-your-vram-16-gb-cards-included/4609)
  - Apple Silicon MLX 移植：[HF: mlx-community/FlashVSR-v1.1-bf16](https://huggingface.co/mlx-community/FlashVSR-v1.1-bf16) · [xocialize/mlx-flashvsr-swift](https://github.com/xocialize/mlx-flashvsr-swift)
- **综合对比**
  - ComfyUI 视频超分指南：[docs.comfy.org/tutorials/utility/video-upscale](https://docs.comfy.org/tutorials/utility/video-upscale) · [The Complete AI Upscaling Handbook](https://blog.comfy.org/p/upscaling-in-comfyui)
  - STAR ComfyUI 节点：[STARVSRNode](https://comfy.icu/node/STARVSRNode)
  - RelayVSR vs FlashVSR 社区实测：[Reddit Discussion](https://www.reddit.com/r/StableDiffusion/comments/1xozwa8/relayvsr_video_superresolution)

---

## 八、SeedVR2 原生多卡语义（2026-12-03 校正）

调研 `numz/ComfyUI-SeedVR2_VideoUpscaler` 的 `inference_cli.py` 与 README 后确认：SeedVR2 的 `--cuda_device 0,1` 是**原生多卡**，但采用的是 **frame-level parallelism**，不是 tensor/pipeline model parallelism：

- 视频按帧均分给各 GPU；每张卡加载**完整模型副本**，各自跑完 `encode → upscale → decode → postprocess` 四阶段。
- `--temporal_overlap N`（官方推荐 2–4 帧）让相邻 GPU 的 chunk 带重叠帧，CLI 在边界用 `blend_overlapping_frames` 混合，避免硬切闪烁；**默认值为 0**，多卡时必须显式设置，否则边界无混合。
- `--batch_size` 只控制**每张 GPU 内部**的 batching，不跨 GPU；`--uniform_batch_size` 可补齐末批减少尾部 artifacts。
- 多卡显存/RAM 约 2×（每卡完整模型），但处理时间大致减半；官方建议 **<100 帧短片用单卡**，模型加载开销可能抵消并行收益。
- 长视频可配合 `--chunk_size` 做流式分块；多卡开启 `--cache_dit/--cache_vae` 时要求 `chunk_size > 0`，否则 CLI 自动禁用缓存。
- 片头 artifacts 可用 `--prepend_frames 4`，CLI 在多卡结果拼接后统一移除，只作用于 GPU 0。

落地：`h3ctl kaggle upscale --gpus 2` 已按此语义改为**单任务单进程** `--cuda_device 0,1`（不再是“3B/7B 各占一卡”两条独立任务），`--gpus 1` 为单卡基线。数据流与可比性约束见 `docs/data/vsr-benchmark.md`。

**实测印证（2026-12-03，实验 E）**：Kaggle T4×2 上 3B GGUF Q4 / 25 帧跑通，日志出现两个 worker 分别输出 16/12 帧并在 `temporal_overlap=3` 边界混合，最终 25 帧；引擎净 944s、GPU≈0.21h、零 OOM。两卡全程参与（近同时领帧、各自完整四阶段、两份模型副本）已坐实。1s 素材端到端 17m21s，比 Colab L4 同 25 帧（137s）慢 7.6×——四变量（GPU 代差/精度/卡数/参数）不可严格比，差距主因是 GPU 代差 + FP8 而非多卡；Kaggle 线不宜按秒碎片跑。单卡基线 kernel 三次卡 `QUEUED` 未取得，故暂不报加速比。**7B GGUF Q4 于 12-03 决定不再实测**（预计耗时过长），画质结论沿用 Colab L4 7B FP8 实测。
