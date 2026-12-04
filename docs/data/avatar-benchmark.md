# 口播数字人（Avatar）实测记录

> 状态：2026-12-04 接入。`havatar` × L4 = 主力交付（HunyuanVideo-Avatar）；`longcat` × L4 = 探针（LongCat Avatar 1.6，允许失败结题）。
> 用户入口：`h3ctl gen --mode avatar`；本文件只记数据与许可结论，不记命令用法（用法见 `h3-colab` skill 的「口播数字人专项」）。
> 数据纪律：**同输入、同帧、同参数才可比**；跨平台只作量级参考；不同输入的结论不可相除。CU 口径来自 `colab usage` 前后读数（余额差），非时长估算。

## 🔴 实机实测结论（2026-12-04 晚）：havatar × L4 单条约 4 小时，L4 不可用

**建站与执行均成功，但性能不可接受**——这是真机实测（非推算）得出的硬结论：

- **L4 供给 19:52 恢复**：`h3ctl up havatar` 第 3 轮（19:34/19:44 两次 `Service Unavailable` 后）建站成功，VM 1m52s + 环境服务 4m2s；`h3ctl load havatar` 十余分钟下完 WanGP + 官方 INT8 权重 13.4GB 并软链到 `WanGP/ckpts`。
- **SSH 隧道 403**：`colab ssh --proxy-mode` 被 runtime-proxy token 拒绝（HTTP 403），隧道探活失败；改走 `colab exec`（kernel 内 HTTP）+ `colab upload/download` 通道驱动引擎，绕开隧道成功跑通代码路径。此通道差异非本仓库代码问题。
- **性能实测（决定性）**： WanGP denoise 事件明确报 **`Denoising | 7m 59s / 3h 55m 38s`**（30 步，HunyuanAvatar 13B INT8，1280x720，129 帧）——**单条预计近 4 小时**。去掉 `--profile 4` 完整装载后仍为 `3h 55m`，证明瓶颈是 13B 模型算力需求 vs L4 算力，不是分块装载。GPU 全程 100% / 8.8GB 显存，非卡死。
- **决策**：按 4h/条，CU 将烧到 ~10+，远超任何合理预算，**主动终止推理、停 VM 止血**。havatar × L4 判定为**不可用**；若要产物需 A100（CU ~3× 但时长可压到分钟级）——留待后续，本次不硬调。
- **CU 消耗**：104.69 → 101.57，本次实测共消耗 **≈3.1 CU**（建站+权重下载+两次约 20 分钟推理）。会话已 `h3ctl down` 释放，无残留进程，`Usage rate 0.00/hr`。

**真机暴露 3 个 mock 未覆盖的坑（均已修复到引擎）**：

1. **`resolution` 格式**：`shared.api` 的 `parse_resolution` 只认 `WIDTHxHEIGHT`，传 `"720p"` 直接报 `resolution must be a positive "WIDTHxHEIGHT" string`。引擎新增 `normalize_resolution()`（720p→1280x720）。
2. **sage 未装静默零产物**：L4 VM 未装 `sageattention`（WanGP requirements 不含），硬传 `--attention sage` 只 print 一行警告，随后 `GenerationResult(success=True, generated_files=[])` 静默零产物——极难排查。引擎改为启动时 `find_spec("sageattention")` 探测，装了才用 sage，否则降级 sdpa（WanGP 默认）。
3. **SSH 隧道 403 时的替代驱动路径**：`colab exec` + `colab upload/download` 可在隧道不可用时全程驱动引擎（本仓库 h3ctl 仍以隧道为主路径，此为应急手段，未改代码）。

**未取得的数据**：因单条 4h 主动终止，**没有成片产出**，故口型同步/造型一致性目检、产物分辨率/帧率留 `—`，不编造。冷启动各环节耗时有日志支撑（见下）。LongCat 探针本次未跑（优先定位 havatar，且 L4 上同样面临 13B 级算力问题）。

**无 CU 条件的离线验证仍全绿**：`make vet/test/all`、mock 三路径、`--dry-run`、看板七格、`npx skills`。详见 CHANGELOG 0.3.5 / 0.3.6。

## 测试素材

| 项 | 值 |
|---|---|
| 参考图 | `inputs/ref_char_front.jpeg`（正面人像占位，用户后续替换正式定妆照） |
| 驱动音频 | edge-tts `zh-CN-XiaoxiaoNeural` 生成，10.13s 中文台词，转 16kHz 单声道 wav |
| 台词 | 「大家好，欢迎收看这期口播测试。今天我们演示一张图片加一段音频，如何自动生成数字人播报视频。」 |
| 音频生成命令（可复现） | `edge-tts --voice zh-CN-XiaoxiaoNeural --text "..." --write-media /tmp/havatar_test_zh.mp3 && ffmpeg -y -i /tmp/havatar_test_zh.mp3 -ar 16000 -ac 1 /tmp/havatar_test_zh.wav`（edge-tts 装于 `~/.local/bin`；音频二进制不入库，inputs/ 保持轻量） |
| A/B 前提 | 两模型共用同一参考图 + 同一音频；`HunyuanAvatar` 单条约 13s（4n+1 帧格点），LongCat 滑窗分钟级——**时长口径不同，耗时只作分模型记录，不相除** |

## 方法论与可比性契约

1. **同输入才比总耗时**：两模型 A/B 用同一参考图与同一音频，但模型架构/时长机制不同（单条 13s vs 滑窗），总耗时不可直接相除得出"快 N 倍"。
2. **CU 为硬口径**：`colab usage` 余额前后差值为实际消耗；预算硬上限 **全部冒烟 ≤ 3 CU**，超限先停汇报。
3. **冷启动 vs 热跑分离**：冷启动 = 建站 + WanGP 依赖 + 官方 INT8 权重预取 + 首次加载；热跑 = 同会话第二条（复用已加载模型）。
4. **目检结论定性**：口型同步、造型一致性、面部漂移为人工目检项，标注样本帧号与观察窗口，不造盲测打分。

## 实测数据（2026-12-04 晚）

> 表内 `—` 表示未取得；CU/耗时以 `colab usage` 与 WanGP 事件日志为准。**单条 4h 主动终止，故无成片**。

| 项 | `havatar` × L4（主力） | `longcat` × L4（探针） |
|---|---|---|
| GPU | NVIDIA L4 24G（sm_89），推理时 100% / 8.8GB 显存 | 未实测 |
| 模型/精度 | HunyuanVideo-Avatar，官方 `quanto_bf16_int8` 13.4GB | LongCat Avatar 1.6，INT8 + 双 LoRA（DMD/OPSD），KV Q4_RAM |
| 关键参数 | `--profile 4`（实测非瓶颈）+ sdpa（sage 未装自动降级）+ video_prompt_type=KI / audio_prompt_type=A，129 帧 / 1280x720 | 8 步蒸馏 `guidance=1` `sample_solver=distill`，滑窗 93/overlap 13，KV Q4_RAM |
| 输入 | 同参考图 + 同 10.13s 音频 | 同参考图 + 同 10.13s 音频 |
| 建站（VM+环境） | 1m52s + 4m2s ≈ **5m54s** | — |
| WanGP + INT8 权重下载 | ≈ **十余分钟**（13.4GB HF CDN） | — |
| 首次模型加载 | ≈ **2 分钟**（"Model Loaded" 事件） | — |
| 单条 denoise 耗时 | **3h55m38s**（30 步，实测事件日志，主动终止未跑完） | — |
| CU 实际消耗（本轮全部） | **≈3.1 CU**（104.69→101.57，含建站/下载/两次推理） | — |
| 输出分辨率 / 帧率 / 时长 | 1280x720 / 25fps / 目标 129 帧（约 5.2s）— 未出片 | — |
| 产物路径 | 无（主动终止） | — |
| 是否 OOM | 否（显存 8.8GB，远未触顶） | — |
| 口型同步目检 | —（无成片） | — |
| 造型一致性目检 | —（无成片） | — |

### 冷启动分解（实测）

| 阶段 | `havatar` | `longcat` |
|---|---|---|
| 建站（L4 分配） | 1m52s（19:52 供给恢复后一次成功） | — |
| 环境/服务 + WanGP clone/requirements | 4m2s + 引导上传 14s | — |
| INT8 权重 HF CDN 预取 | 十余分钟（13.4GB，落盘 2.5→10.3GB） | — |
| 首次模型加载 | ≈2 分钟 | — |
| 首条 denoise | 3h55m（主动终止，未出片） | — |

## A/B 目检结论

> 无可比产物，目检结论无法得出——不编造。

- `havatar`：无成片（4h/条主动终止），口型/造型目检不适用。
- `longcat`：本次未跑（优先定位 havatar 性能）。
- **选择建议**：当前 L4（24G/sm_89）**不适合口播数字人**——HunyuanAvatar 13B 单条约 4 小时，不具备生产价值。若必须产物，需 A100（预计分钟级，CU 约 3×）或更小模型。本结论仅基于 havatar；longcat 是否在 L4 可行仍未验证（8 步蒸馏理论上可能快得多，可作为后续轻量探针）。
- **数据性质**：3h55m38s 来自 WanGP 官方进度事件 `Denoising | 7m59s / 3h55m38s`（30 步，第 1 步实测约 8 分钟线性外推），非整条跑完的实测值——因成本主动终止，如实标注为「实测事件外推」。

## 踩坑清单

- **量化 flag 反直觉**：`defaults/hunyuan_avatar.json` 无 `auto_quantize`，故 `--quantize-transformer` 在线量化 flag 对 avatar 无效；`--save-quantized` 在 wgp.py:4604 会把 `quantizeTransformer` 置 False。**正确路径是默认 `transformer_quantization=int8` 自动选中官方预量化 `quanto_bf16_int8` 文件**，无需任何量化 flag，该文件即天然落盘缓存。
- **模型 ID**：`hunyuan_avatar` / `longcat_avatar_v1_6`（WanGP `defaults/*.json` 精确名），写错则 `list_model_defs` 找不到。
- **媒体键名**：`image_refs`（列表）+ `audio_guide`（单文件路径），配合 `video_prompt_type="KI"` + `audio_prompt_type="A"`（hunyuan_handler.py:334 官方默认）；显式给出避免自动推断选错分支。
- **`generated_files` 是 `list[str]`**（WanGP `GenerationResult`），不是对象列表——引擎 `pick_generated` 已兼容纯字符串路径。
- **gate ≥24G**：口播两档案不复用 vsr 的 ≥14G；T4（sm_75）无 INT8/sage 内核，Kaggle 不做口播。
- **WanGP 单进程单卡**：不做双卡合跑；`--profile 4` 分块装载适配 24G（实测对速度无显著影响，13B 在 L4 本身就是 4h 级）。
- **【真机】resolution 必须是 `WIDTHxHEIGHT`**：`shared.api` 的 `parse_resolution` 正则 `[1-9]\d*x[1-9]\d*`，传 `"720p"` 报 `resolution must be a positive "WIDTHxHEIGHT" string`；`"720p"` 只是 CLI 显示标签。引擎已加 `normalize_resolution()`（720p→1280x720）；mock 因直接读 settings 未走 parse_resolution，故未覆盖此坑。
- **【真机】sage 未装 → 静默零产物**：L4 VM 默认无 `sageattention`（WanGP requirements 不含），硬传 `--attention sage` 仅 print 一行 "not installed"，随后 `GenerationResult(success=True, generated_files=[])` —— 任务"成功"却零产物，极难排查。引擎已改为 `importlib.util.find_spec("sageattention")` 探测，装了才用，否则降级 sdpa。若要启用 sage 需 `pip install sageattention==1.0.6`（WanGP 官方指引）。
- **【真机】SSH 隧道 403 的绕行**：`colab ssh --proxy-mode` 被 runtime-proxy token 拒绝（HTTP 403）时，`h3ctl` 的隧道路径不可用；应急可用 `colab exec`（kernel 内 HTTP 调 h3api）+ `colab upload/download` 全程驱动引擎。此为本仓库之外的环境侧问题，h3ctl 主路径仍为 SSH 隧道。
- **【真机】13B 在 L4 是 4h 级**：denoise 进度事件 `Denoising | 7m59s / 3h55m38s`（30 步 @1280x720/129帧，INT8）；去掉 `--profile 4` 完整装载仍是 3h55m。GPU 100% / 8.8GB 非卡死，是算力硬约束。L4 不适合 Havavatar 生产。

## Credits / 许可证核对

| 模型 | 权重/代码许可 | 商用要点 |
|---|---|---|
| **HunyuanVideo-Avatar**（腾讯） | **Tencent Hunyuan Community License Agreement**（非 Apache/非 MIT；版权 THL A29 Limited） | 免费、可商用（全球除 EU/英国/韩国）；**月活 >1 亿需向腾讯单独申请授权**；不得用其输出/权重蒸馏改进其他模型；分发须附协议与 Notice、标注 "Powered by Tencent Hunyuan"；遵守 AUP（禁军事/深度伪造/侵权等）。来源：HF `tencent/HunyuanVideo-Avatar` 的 LICENSE/Notice.txt |
| **LongCat-Video-Avatar 1.6**（美团） | **MIT**（权重与仓库贡献均 MIT） | 可自由商用/修改/分发/闭源集成，仅需保留版权与许可文本；**不授予美团商标与专利使用权**；下游需自行遵守数据保护/隐私/内容安全法规。来源：HF `meituan-longcat/LongCat-Video-Avatar-1.6` 模型卡 |
| **WanGP**（推理框架） | 见上游仓库 `deepbeepmeep/WanGP` | 本仓库仅作为推理引擎调用，不分发其代码；使用前核对上游许可 |

> 商用落地前请自行复核上游最新许可文本；本表仅为接入时（2026-12-04）的核对记录，不构成法律意见。
