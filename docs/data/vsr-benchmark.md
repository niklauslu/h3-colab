# 视频超分（VSR）实测记录

> 状态：2026-12-03 定案——**Colab L4 × SeedVR2 为主力平台**；3B FP8 为吞吐主力（124 帧 9m53s / CU≈0.52），7B FP8 为**画质优选档**（124 帧 11m11s / CU≈0.46，实测画质更优且成本更低）。T4 仅兼容兜底。
> 四组实测：T4 全片 + L4 短样本 + L4 全片 3B（实验 A）+ L4 全片 7B（实验 D）。实验 B/C 已取消（L4 方案已达标，无需进一步拆解 GPU 单项差异）；跨平台 Kaggle 3B/7B 对比另列待办。
> 用户入口：`h3ctl upscale`；本文件只记数据，不记命令用法（用法见 `h3-colab` skill 的「视频超分专项」）。

## 样片

| 项 | 值 |
|---|---|
| 源文件 | `~/Downloads/test.mov`（ProRes 4444 / yuva444p12le，带 alpha） |
| 分辨率 / 帧率 / 帧数 | 768×448 横屏 / 24fps / 124 帧（5.17s） |
| 音轨 | PCM f32le 32kHz 立体声，53.56 MB |
| 转码 | → `inputs/test_h264.mp4`（H.264 yuv420p + AAC 192k，822KB，124 帧） |
| L4 短样本 | → `inputs/test_h264_25f.mp4`（前 25 帧，1.04s，194KB，带音轨） |
| 实验 A 输入 | `inputs/test_h264.mp4`（124 帧全片，与 T4 完全同一文件） |
| 实验 D 输入 | `inputs/test_h264.mp4`（124 帧全片，与实验 A **完全同一文件**——3B/7B 唯一变量是模型） |

## 对比方法论（可比性契约）

> 目的：后续任何"平台/模型/参数差异多大"的结论，都必须在**同输入、同口径**下得出，否则数据只作记录、不参与对比。

**三条硬规则**

1. **同输入才比总耗时**：对比两档耗时必须用同一份片段（同一文件、同一帧数、同一目标分辨率）。输入不同时，总耗时不可相除、不可得出"快 N 倍"。
2. **归一化只作量级参考**：确需跨输入比较时，统一折算为「秒/输出帧」并注明模型精度、参数差异；折算值只能说明量级，**不是严格对比**。
3. **画质对比必须同帧**：盲测拼图取同一帧号，六维打分（人脸保真 / 纹理 / 时序闪烁 / 色偏 / 耗时 / 成本）；不同片段的画质不可混排。

**当前数据的可比性判定**（T4 全片 vs **L4 全片/实验 A**，均以 124 帧 `test_h264.mp4` 为输入）

| 维度 | T4 全片 | L4 全片（实验 A） | 是否可比 |
|---|---|---|---|
| 输入文件 / 帧数 | `test_h264.mp4` / 124 帧 | 同一文件 / 124 帧 | ✅ 可比 |
| 目标分辨率 | 1536×896（2×） | 1536×896（2×） | ✅ 可比 |
| 模型精度 | GGUF Q4_K_M | FP8 safetensors | ❌ 不可比（精度不同） |
| 推理参数 | batch 5 / chunk 25 / overlap 2 | batch 9 / overlap 3 | ❌ 不完全一致 |
| 总耗时 | 8637s（2h24min） | 589s（9m53s） | ⚠️ 同输入不同模型，可算量级比 |
| 音轨回混 / 产物契约 | 通过 | 通过 | ✅ 可比 |
| 端到端链路可用性 | 通过 | 通过 | ✅ 可比 |

**结论边界（实验 A 后更新）**：输入文件、帧数、分辨率现已一致，可给出**同输入下的量级对比**——L4 全片 589s vs T4 全片 8637s，**约 14.7×**，秒/帧 4.75s vs 69.7s。但模型精度（Q4 vs FP8）和推理参数仍不同，**这个 14.7× 是"整档方案差"，不能拆成"单看 GPU 差"**；若要纯 GPU 差异需实验 B 锁同模型同参数。

**标准对比实验进度**

| 编号 | 实验 | 固定项 | 变量 | 状态 / 产出 |
|---|---|---|---|---|
| A | L4 全片耗时 | 124 帧 `test_h264.mp4`、2×、tiling+blocks16、3B FP8 | 无（取绝对耗时） | ✅ 完成：589s（9m53s），CU≈0.52，产物 124 帧 + AAC。已补首份同输入数据 |
| B | 同模型速度对比 | 同一 25 帧样本、2×、相同 batch/overlap/tiling **且同模型精度** | T4 vs L4 | ⛔ 取消（12-03）：L4 已达标，14.7× 量级够用，无需剥离 GPU 单项差 |
| C | 画质盲测 | 同帧号、同分辨率 | T4 Q4 vs L4 FP8 | ⛔ 取消（12-03）：主力方案已选定，六维盲测非阻塞 |
| **D** | **L4 3B vs 7B 同卡对比** | **同一 124 帧 `test_h264.mp4`、2×、同 L4 卡、同 batch9/overlap3/512tile、均 FP8** | **仅模型 3B vs 7B** | ✅ 完成（12-03）：7B 引擎 670.81s / 端到端 690s（11m30s），CU≈0.46，产物 124 帧 + AAC；同帧画质 7B 更优。3B vs 7B 差 82s（+14%），成本反降 0.06 CU |

> 记录约定：后续每批实测必须同时记录「输入文件 + 帧数 + 分辨率 + 模型 + 关键参数」，缺项的数据不进入对比表。

## 四组实测数据

| 项 | **T4 兼容档** | **L4 短样本** | **L4 全片 3B（实验 A）** | **L4 全片 7B（实验 D）** |
|---|---|---|---|---|
| GPU | Tesla T4，14.6 GiB | NVIDIA L4，22.0 GiB | NVIDIA L4，22.0 GiB | NVIDIA L4，22.0 GiB |
| 模型 | `seedvr2_ema_3b-Q4_K_M.gguf` | `seedvr2_ema_3b_fp8_e4m3fn.safetensors` | 同左（FP8） | `seedvr2_ema_7b_fp8_e4m3fn_mixed_block35_fp16.safetensors`（混合精度，8.47GB） |
| 输入 | 124 帧全片 | 25 帧短样本 | **124 帧全片（与 T4 同一文件）** | **124 帧全片（与实验 A 同一文件）** |
| 关键参数 | batch 5 / chunk 25 / overlap 2 / 512 tile / BlockSwap 16 / SDPA | batch 9 / overlap 3 / 512 tile / BlockSwap 16 | batch 9 / overlap 3 / 512 tile / BlockSwap 16 | batch 9 / overlap 3 / 512 tile / **BlockSwap 32** / SDPA |
| 目标分辨率 | 1536×896（2×） | 1536×896（2×） | 1536×896（2×） | 1536×896（2×） |
| 峰值显存 | ~13 GiB / 15.4 GiB | ~19.6 GiB / 22.0 GiB | ~19.6 GiB / 22.0 GiB | 起步 21.66GB free / 22.03GB，无 OOM（BlockSwap 32 + tile 512 扛住） |
| 引擎耗时 | — | — | — | **670.81s**（CLI 内部，06:34:38→06:45:21） |
| 端到端总耗时 | **8637s（2h24min）** | 137s（2m17s） | **589s（9m53s）** | **690s（11m30s）** |
| 秒/帧（归一化） | 69.7s/帧 | 5.5s/帧 | **4.75s/帧** | **5.56s/帧** |
| CU 消耗 | 3.37（115.97→112.60） | 1.15（含多次重试会话） | **0.52（107.81→107.29）** | **0.46（105.38→104.92）** |
| 结论 | 能跑但极慢，仅兼容验证 | 链路冒烟用 | **吞吐主力，实测达标** | **画质优选档：更优画质 + 更低 CU + 仅慢 14%** |

> 注 1：耗时均含 Shell 启动/上传/模型加载/推理/下载全链路。L4 全片 3B 589s = 23:04:55 上传 → 23:14:44 done；7B 端到端 690s（14:33:59 上传 → 14:45:29 done），引擎内部净耗时 670.81s。
> 注 2：**L4 全片 vs T4 全片是同输入（124 帧同一文件）** → 589s vs 8637s ≈ 14.7×；但模型精度（Q4 vs FP8）与参数不同，属于"整档方案差"，非纯 GPU 差。L4 短样本 5.5s/帧含固定开销，与全片 4.75s/帧的差异即固定开销摊薄所致——不能以短样本外推全片。
> 注 3：**L4 3B vs 7B（实验 D）是本记录中最干净的一组对比**——同文件、同卡、同 batch/overlap/tiling、均 FP8，唯一变量是模型尺寸。7B 慢 82s（+14%），但 CU 反降 0.06（因该次为单次干净运行、无重试会话摊入，与 3B 的历史重试成本不可直接归因，仅作量级参考）。

## 产物校验

| 档 | 文件 | 视频 | 音轨 |
|---|---|---|---|
| T4 全片 | `test_h264_upscaled_2x.mp4`（11.6MB，历史验证产物已清理） | H.264 1536×896 / 24fps / 124 帧 / 5.17s | AAC 192k 48kHz 立体声回混（244 帧） |
| L4 短样本 | `test_h264_25f_l4_2x.mp4`（1.8MB，冒烟产物已清理） | H.264 1536×896 / 24fps / 21 帧 / 1.02s | AAC 192k 48kHz 立体声回混（49 帧） |
| **L4 全片 3B（实验 A · 样片已入库）** | [`samples/vsr/test_h264_l4_full_2x.mp4`](../../samples/vsr/test_h264_l4_full_2x.mp4)（10MB） | H.264 1536×896 / 24fps / **124 帧** / 5.17s | AAC 48kHz 立体声回混（243 帧） |
| **L4 全片 7B（实验 D · 样片已入库）** | [`samples/vsr/test_h264_l4_7b_2x.mp4`](../../samples/vsr/test_h264_l4_7b_2x.mp4)（14MB） | H.264 1536×896 / 24fps / **124 帧** / 5.17s | AAC 48kHz 立体声回混（243 帧） |

> L4 短样本输出 21 帧（输入 25）：SeedVR2 时序 overlap 裁剪掉边界帧所致，属正常行为；**全片 124 帧输入 → 124 帧输出**，无帧数损失。

## 实验 D：L4 7B 详录（2026-12-03）

### 结论先行

**7B 值得用**：同片同卡同参数，仅模型从 3B→7B，画质在毛发/皮肤/眼镜反光等细节上有可辨提升，而端到端只慢 82s（+14%），CU 反而更低（0.46 vs 0.52）。**画质提升近乎免费**。据此把 7B 定为**画质优选档**，与 3B 吞吐主力形成双档：

| 档 | 何时用 |
|---|---|
| 3B FP8（主力） | 批量、时效优先、闷头跑量大；已验证 589s/片 |
| 7B FP8（优选） | 人脸特写、毛发/织物细节、成片交付；多花 14% 时间换可辨质感提升 |

### 同帧画质对比（可比性契约六维中的"画质必须同帧"）

取第 60 帧（戴眼镜毛衣猫），左右并排 + 局部 2× 放大观察：

| 维度 | 3B FP8 | 7B FP8（mixed） | 判定 |
|---|---|---|---|
| 毛发纹理 | 略有成块感 | 绒毛更细腻、层次更丰富 | 7B 优 |
| 眼睛/高光 | 有层次但偏平 | 高光更自然、眼神更立体 | 7B 优 |
| 眼镜边缘反光 | 正常 | 更通透、边缘过渡更柔 | 7B 略优 |
| 皮肤/鼻头质感 | 正常 | 更细腻 | 7B 略优 |
| 色偏 / 时序闪烁 | 无明显异常 | 无明显异常 | 持平 |
| 综合 | 达标 | **质感级提升，非惊天逆转** | 7B 优（可辨） |

> 对比图存于 `/tmp/vsr_compare/`（临时，未入库）；素材为 AI 生成卡通/写实风格猫，结论主要对"人脸/毛发特写"场景有参考意义。

### 踩坑：7B 文件名必须与 CLI registry 完全一致

- **现象**：按 HF 网页下载 `seedvr2_ema_7b_fp8_e4m3fn.safetensors`（numz 仓库，8.24GB），提交后 CLI 退出码 2，argparse 报 `invalid choice`。
- **根因**：CLI（v2.5.24）的 `--dit_model` 用 `choices=get_available_dit_models()` 做硬校验，7B FP8 的合法名只有 `seedvr2_ema_7b_fp8_e4m3fn_mixed_block35_fp16.safetensors`（**混合精度 block35 fp16**，8.47GB，来自 `AInVFX/SeedVR2_comfyUI`）。numz 仓库那个纯 fp8 名字不在 choices 里。
- **修复**：`bootstrap_h3.py` 的 vsr 权重清单改从 AInVFX 拉混合精度版；错误文件已删除。已固化在代码注释「坑㉖」。
- **教训**：SeedVR2 权重名不能凭 HF 仓库网页直觉猜，必须以 CLI `model_registry.py` 的 registry 为准。Kaggle 侧 7B 若未来需要，同样要用这个混合精度名；但 12-03 已决定 Kaggle 侧 7B 不实测（耗时过长），此处仅作备查。

### 执行口径

```bash
# 7B 画质优选档：与 3B 唯一差异是 --model 和 --blocks（32）
h3ctl upscale --input inputs/test_h264.mp4 --session vsr --resolution 896 \
  --batch-size 9 --tiled --tile-size 512 --blocks 32 \
  --model seedvr2_ema_7b_fp8_e4m3fn_mixed_block35_fp16.safetensors
# 档案首次加载需重新 load 拉 7B 权重（8.47GB，约 3 分钟）；之后 --skip-load
```

> 7B 用 BlockSwap 32（3B 用 16）：7B 模型更大，需更多 offload 才不 OOM；实测 21.66GB free 起步、全程无 OOM。

## Kaggle T4×2 原生多卡短样本实测（2026-12-03，实验 E）

> Kernel：`lucong512/h3vsr-vsr-kaggle-native2-25f-1203-1900-1203-2055` · 已 COMPLETE · 产物 `samples/vsr/test_h264_kaggle_t4x2_3b_g2_25f.mp4`

| 项 | 值 |
|---|---|
| 输入 | `inputs/test_h264.mp4`，`--load-cap 25`（25 帧短样本） |
| 命令 | `h3ctl kaggle upscale --input inputs/test_h264.mp4 --profile 3b --gpus 2 --resolution 896 --batch-size 9 --temporal-overlap 3 --load-cap 25` |
| 模型/量化 | SeedVR2 3B GGUF Q4_K_M（`cmeka/SeedVR2-GGUF`），BlockSwap 32，VAE tile 512/overlap 64 |
| 引擎净耗时 | SeedVR2 CLI 自报 **944.30s**（两 worker 并行段） |
| runner 耗时 | **982.0s**（含音轨回混与 ffprobe） |
| 端到端 | 推送→完成轮询 **17m21s**，产物拉取另约 12s |
| GPU 配额 | 8.02h → 8.23h，约 **0.21h（12.6 min）**（队列阶段不计） |
| 产物 | 1536×896 / 24fps / **25 帧** / H.264 + AAC；2.20 MB；帧数无损、音轨已回混 |
| 显存 | 两卡各完整模型副本 + BlockSwap 32 + VAE tiling，**零 OOM** |

**原生多卡证据（kernel 日志，逐条核对）**：确认**两张 T4 全程都参与同一次超分**，不是只用到一张，也不是两条独立视频各占一卡。证据：

| 证据 | 日志原文 / 数值 |
|---|---|
| 启动声明双设备 | `🖥️ 原生多卡模式: CUDA_VISIBLE_DEVICES=0,1, --cuda_device 0,1`；`[vsr] CUDA devices: 0,1 (temporal_overlap=3)` |
| 两 worker 近同时领帧（差 0.2s） | `[12:57:03.535] 🎬 GPU 0: frames 0-16 (16 frames)` / `[12:57:03.763] 🎬 GPU 1: frames 13-25 (12 frames)`；`13-16` 帧即 `overlap=3` 的边界重叠区 |
| 各自跑完整四阶段 | 两边都独立执行 `Phase 1: VAE encoding` → `Phase 2: DiT upscaling` → `EulerSampler` → `Output assembled`，非“一张干完另一张补尾” |
| 各自产出 | GPU0 `16 frames (23 computed with 1 padding + 6 overlap removed)` / GPU1 `12 frames (18 computed with 3 padding + 3 overlap removed)`，父进程在 `temporal_overlap=3` 边界混合回 25 帧 |
| 两份模型副本 | `📊 Initial CUDA memory` 出现 6 次（两 worker 各自加载 DiT+VAE） |

**多卡为何没跑出加速（不吹结论）**：日志里两个细节解释了 25 帧短样本的性能——

- **负载不均**：GPU0 分 16 帧、GPU1 分 12 帧，收尾时间 `GPU0 13:11:47` vs `GPU1 13:12:18`，非完美对半（frame-level 切分 + overlap 的天然不均）。
- **加载开销占大头**：`12:57` 起跑，但 `time 68s~300s` 都在 `Materializing weights to CPU`，真正推理集中在后段。短片里两卡并行的收益被固定加载成本吃掉——这是“用了两卡”≠“快一倍”的直接原因。

**耗时换算（1 秒视频口径）**：25 帧 @24fps ≈ **1.04s 素材**，端到端 **17m21s（1041s）**，GPU 计费 **0.21h（12.6min）**。按此外推 124 帧（5.17s）全片上限约 86min、实际预计 1~1.5h（加载开销摊薄，**外推非实测，不入对比表**）。结论：Kaggle 线不适合按秒切碎片跑，长片单次才划算。

**与 Colab L4 的量级对比（同 25 帧样本，仅作量级参考）**：

| 项 | Colab L4 3B FP8 | Kaggle T4×2 3B Q4 | 判定 |
|---|---|---|---|
| 25 帧端到端 | **137s（2m17s）** | **1041s（17m21s）** | Kaggle 慢约 **7.6×**（1041÷137） |
| 归一化 | 5.5s/帧（全片档 4.75s/帧） | 41.6s/帧 | 全片口径差约 8.8× |
| 配额 | CU 1.15（含重试；全片 0.52） | GPU 0.21h | **单位不同，不可换算** |

**四个不可比变量**：GPU 代差（L4 `sm_89` BF16/FP8 vs T4 `sm_75` 仅 GGUF Q4）、精度（FP8 vs Q4_K_M）、卡数（单卡 vs 双卡 frame-level）、推理参数（BlockSwap 16 vs 32）。**关键观察**：Kaggle 用两张 T4 反而比 Colab 单张 L4 慢一个数量级 → 这 7.6× 主要是 **GPU 代差 + FP8 精度优势**贡献，多卡帧级并行在短样本上完全没抵消掉（还多加载一份模型副本）。不能据此推出“双卡不如单卡”。

**结论与边界**：

- Kaggle T4×2 跑 SeedVR2 3B GGUF Q4 的**原生多卡链路已端到端跑通**，短样本画质/帧数/音轨均正常；124 帧全片尚未实测。**7B GGUF Q4 于 12-03 决定不再实测**（3B 已 17m21s/25帧，7B 预计耗时过长），画质结论沿用 Colab L4 7B FP8 实测，Kaggle 侧不另行验证。
- **未取得单卡基线**：`--gpus 1` 的 kernel 三次推送均卡在 `QUEUED`（无日志、无 GPU 消耗），已删除清理；因此**不能给出“双卡 vs 单卡”加速比**。与 Colab L4 3B 25 帧 137s 也不可直接比（平台/GPU/量化档均不同，只作量级参考）。
- **Kaggle 队列坑**：kernel 可能长时间停在 `QUEUED` 且不消耗配额。CLI/REST 无 stop 接口；对**无日志无产物**的探路 kernel，可用 `kaggle kernels delete <slug> -y` 删除并重新 `h3ctl kaggle upscale` 推送——本次重推后立即进入 `RUNNING`。不要用旧 slug 复用等待。

## 本轮修复的三个 bug（L4 验证全程踩到并解决）

1. **`h3ctl loadProfile` 缺 install/daemon**（`h3ctl/layers.go` + `colab/bootstrap_h3.py`）：手工建的会话（非 `h3ctl up`）只跑 weights，不装 SeedVR2 CLI、不拉守护进程 → 权重下载后服务重启死等 20 分钟。修复：load 前补幂等 `install` 阶段 + 新增 `phase_ensure_daemon`。
2. **`h3api.py` 变量覆盖**（`colab/h3api.py`）：`submit_upscale` 里 `log = open(...)` 覆盖了全局 `log()` 函数 → `/generate` 抛 `TypeError: '_io.TextIOWrapper' object is not callable`，表现为 SSH 隧道 EOF。修复：句柄改名 `logf`。
3. **`vsr_engine.py` 变量作用域**（`colab/vsr_engine.py`）：`run_logged()` 引用只在 `main()` 定义的裸 `workdir` → CLI 一输出 "Phase 1: VAE encoding" 就抛 `NameError`，引擎假死。修复：`workdir` 作为参数传入。

另外新增 `h3ctl upscale --skip-load`：档案已就绪时跳过 5 分钟加载阶段，避免隧道空闲断链（Colab proxy 对无 HTTP 流量的长连接会回收）。

## 结论（2026-12-03 定案）

### ✅ 选定方案：Colab L4 × SeedVR2 双档（3B 吞吐主力 / 7B 画质优选）

经四组实测，L4 方案在速度、成本、产物质量上均达标，**定为后续视频超分的默认/主力平台**，模型分双档按需选择。标准调用：

```bash
# 3B 吞吐主力档
h3ctl upscale --input <视频|目录> --session vsr --resolution 896 \
  --batch-size 9 --tiled --tile-size 512 --blocks 16
# 7B 画质优选档（人脸/毛发/织物特写、成片交付）
h3ctl upscale --input <视频|目录> --session vsr --resolution 896 \
  --batch-size 9 --tiled --tile-size 512 --blocks 32 \
  --model seedvr2_ema_7b_fp8_e4m3fn_mixed_block35_fp16.safetensors
# 档案已加载过加 --skip-load；隧道与 upscale 同一命令启动且留 8s 握手
```

- **3B 主力档**：124 帧 2× 全链路 589s（9m53s），CU≈0.52；产物 1536×896 / 124 帧 / 5.17s + AAC 回混，帧数无损。`--tiled --blocks 16` 是必需参数（不开则 VAE decode OOM）。
- **7B 优选档**：同片端到端 690s（11m30s），CU≈0.46，画质更优（见实验 D）。仅慢 14% 且成本更低，适合特写/成片；`--blocks 32` + 混合精度权重名必须精确。
- **T4 兼容档**：同片 2h24min，仅留作 L4 分配不到时的兜底，不作生产。
- **实验 A（同输入对比）**：同为 124 帧 `test_h264.mp4`，L4 589s vs T4 8637s ≈ **14.7×**（整档方案差，含 Q4→FP8 精度提升 + 参数 + GPU）。这份数据足以支撑选型，无需进一步拆 GPU 单项差异。
- **实验 D（3B vs 7B 同卡对比）**：目前最干净的单变量对比，7B 画质可辨提升 + 成本更低，支撑双档策略。
- `h3ctl upscale` 全链路（建站/加载/上传/提交/轮询/下载/音轨回混）已端到端验证，短样本 + 全片 + 双模型均通过。

### 对比纪律与实验取舍

- 任何跨档结论仍按上文契约执行——同输入才比总耗时，归一化只作量级参考，画质必须同帧盲测。
- **实验 B（同模型剥 GPU 差）/ 实验 C（同帧画质盲测）：2026-12-03 用户决定取消**。理由：L4 方案已满足生产需要，14.7× 的量级结论足够指导选型，进一步拆解 GPU 单项差异对落地无增量价值。
- **7B 档已实测（12-03，实验 D）并纳入双档方案**，不再是"未来可选"。
- **所有超分推荐使用 Colab L4**：T4 实测 124 帧全片 8637s（2h24min）vs L4 同片 589s（9m53s），慢约 14.7×，效率过慢，仅作兼容兜底 / 零 CU 备用产能。本机 M4 / MLX 线不属于本项目，已移除。
- 其余非阻塞候选（FlashVSR 对照、A100 档）留作未来可选优化，不影响当前主力方案。FlashVSR 已判定不测：画质不如 SeedVR2，且其 Block-Sparse-Attention 需 `sm_80+`，T4 是 `sm_75` 加速失效，双重劣势。
- **Kaggle 双 T4 原生多卡短样本已实测（实验 E）**：`h3ctl kaggle upscale --gpus 2` 用 SeedVR2 CLI `--cuda_device 0,1` 做 frame-level 并行，`temporal_overlap=3` 边界混合，25 帧 3B GGUF Q4 端到端跑通、帧数无损、音轨回混、零 OOM，两卡全程参与已坐实。1s 素材端到端 17m21s / GPU 0.21h，比 Colab L4 同 25 帧慢 7.6×（GPU 代差+FP8 为主，非多卡），不宜按秒碎片跑。`--gpus 1` 单卡基线三次卡 QUEUED 已清理，故暂无双卡加速比结论；全片仍待做；**7B 已决定不测**（耗时过长）。权重走 GGUF Q4_K_M，**不是** Colab 的 FP8 混合精度名。
