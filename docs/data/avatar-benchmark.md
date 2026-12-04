# 口播数字人（Avatar）实测记录

> 状态：2026-12-04 接入。`havatar` × L4 = 主力交付（HunyuanVideo-Avatar）；`longcat` × L4 = 探针（LongCat Avatar 1.6，允许失败结题）。
> 用户入口：`h3ctl gen --mode avatar`；本文件只记数据与许可结论，不记命令用法（用法见 `h3-colab` skill 的「口播数字人专项」）。
> 数据纪律：**同输入、同帧、同参数才可比**；跨平台只作量级参考；不同输入的结论不可相除。CU 口径来自 `colab usage` 前后读数（余额差），非时长估算。

## ⚠️ 实机实测状态（2026-12-04）：因 Colab L4 供给不足未完成

- 尝试 `h3ctl up havatar` 建 L4 站，`colab new -s havatar --gpu L4` **两轮共 6 次全部失败**（13:06 一轮 3 次 + 19:34 一轮 3 次），错误均为 `...&variant=GPU&accelerator=L4: Service Unavailable`（Colab 侧 L4 GPU 供给不足，非代码/配置问题）。19:34 那轮每次重试约 3m15s 后超时失败，第 1/3、2/3、3/3 次分别于 19:37、19:41、19:44 失败。
- 用户决定（19:45）：**晚点 L4 供给恢复后再试，今天不再重试**，保持 L4 主力口径；A100 兜底虽可行（dry-run 放行、~3× CU）但可能触及 3 CU 硬上限，未采用。
- **CU 零消耗**：两轮全程 `colab usage` 余额 104.69 未变、`Usage rate 0.00/hr`、无活跃会话；VM 从未分配成功，未产生任何计费。
- 因此本文件的耗时/CU/目检表**未取得实机数据**，所有字段保持 `—`，不编造、不推算填充。待 Colab L4 供给恢复后按下方素材与方法论补测。
- 已在无 CU 条件下完成的验证：`make vet/test/all` 全绿；离线 mock WanGP `shared.api` 验证三路径（havatar 冷启/longcat Q4_RAM/INT8 复用）的 settings 与 cli_args 契约；两档案 `--dry-run` 通过；看板 `avatar` 能力七格核验通过。详见 CHANGELOG 0.3.5。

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

## 实测数据（待回填）

> 表内 `—` 表示尚未实测；实测后逐格填写并更新顶部状态。CU/耗时以 `colab usage` 与引擎 `result.json.elapsed_s` 为准。

| 项 | `havatar` × L4（主力） | `longcat` × L4（探针） |
|---|---|---|
| GPU | NVIDIA L4 24G（sm_89） | NVIDIA L4 24G（sm_89） |
| 模型/精度 | HunyuanVideo-Avatar，官方 `quanto_bf16_int8` ~14GB | LongCat Avatar 1.6，INT8 + 双 LoRA（DMD/OPSD），KV Q4_RAM |
| 关键参数 | `sage-attention` + `--profile 4` + video_prompt_type=KI / audio_prompt_type=A | 8 步蒸馏 `guidance=1` `sample_solver=distill`，滑窗 93/overlap 13，KV Q4_RAM |
| 输入 | 同参考图 + 同 10.13s 音频 | 同参考图 + 同 10.13s 音频 |
| 冷启动耗时 | — | — |
| 单条生成耗时（引擎净） | — | — |
| CU 实际消耗（`colab usage` 前后差） | — | — |
| 输出分辨率 / 帧率 / 时长 | — | — |
| 产物路径 | — | — |
| 是否 OOM | — | —（OOM 即结题「需 A100」，不硬调） |
| 口型同步目检 | — | — |
| 造型一致性目检 | — | — |

### 冷启动分解（待回填）

| 阶段 | `havatar` | `longcat` |
|---|---|---|
| 建站（L4 分配） | — | — |
| WanGP git clone + requirements 安装 | — | — |
| INT8 权重 HF CDN 预取 | — | — |
| 首次模型加载 + 首条生成 | — | — |

## A/B 目检结论（待回填）

> 两模型产物同参考图 + 同音频；目检维度：口型同步、表情自然度、造型/身份一致性、画面稳定性、时长机制差异。

- `havatar`：—
- `longcat`：—
- 选择建议：—

## 踩坑清单

- **量化 flag 反直觉**：`defaults/hunyuan_avatar.json` 无 `auto_quantize`，故 `--quantize-transformer` 在线量化 flag 对 avatar 无效；`--save-quantized` 在 wgp.py:4604 会把 `quantizeTransformer` 置 False。**正确路径是默认 `transformer_quantization=int8` 自动选中官方预量化 `quanto_bf16_int8` 文件**，无需任何量化 flag，该文件即天然落盘缓存。
- **模型 ID**：`hunyuan_avatar` / `longcat_avatar_v1_6`（WanGP `defaults/*.json` 精确名），写错则 `list_model_defs` 找不到。
- **媒体键名**：`image_refs`（列表）+ `audio_guide`（单文件路径），配合 `video_prompt_type="KI"` + `audio_prompt_type="A"`（hunyuan_handler.py:334 官方默认）；显式给出避免自动推断选错分支。
- **`generated_files` 是 `list[str]`**（WanGP `GenerationResult`），不是对象列表——引擎 `pick_generated` 已兼容纯字符串路径。
- **gate ≥24G**：口播两档案不复用 vsr 的 ≥14G；T4（sm_75）无 INT8/sage 内核，Kaggle 不做口播。
- **WanGP 单进程单卡**：不做双卡合跑；`--profile 4` 分块装载适配 24G。

## Credits / 许可证核对

| 模型 | 权重/代码许可 | 商用要点 |
|---|---|---|
| **HunyuanVideo-Avatar**（腾讯） | **Tencent Hunyuan Community License Agreement**（非 Apache/非 MIT；版权 THL A29 Limited） | 免费、可商用（全球除 EU/英国/韩国）；**月活 >1 亿需向腾讯单独申请授权**；不得用其输出/权重蒸馏改进其他模型；分发须附协议与 Notice、标注 "Powered by Tencent Hunyuan"；遵守 AUP（禁军事/深度伪造/侵权等）。来源：HF `tencent/HunyuanVideo-Avatar` 的 LICENSE/Notice.txt |
| **LongCat-Video-Avatar 1.6**（美团） | **MIT**（权重与仓库贡献均 MIT） | 可自由商用/修改/分发/闭源集成，仅需保留版权与许可文本；**不授予美团商标与专利使用权**；下游需自行遵守数据保护/隐私/内容安全法规。来源：HF `meituan-longcat/LongCat-Video-Avatar-1.6` 模型卡 |
| **WanGP**（推理框架） | 见上游仓库 `deepbeepmeep/WanGP` | 本仓库仅作为推理引擎调用，不分发其代码；使用前核对上游许可 |

> 商用落地前请自行复核上游最新许可文本；本表仅为接入时（2026-12-04）的核对记录，不构成法律意见。
