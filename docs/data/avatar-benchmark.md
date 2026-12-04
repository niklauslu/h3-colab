# 口播数字人（Avatar）实测记录

> 状态：2026-12-04 接入。`havatar` × L4 = 主力交付（HunyuanVideo-Avatar，**实测不可用**）；`longcat` × L4 = 探针（LongCat Avatar 1.6，**实测出片但 1 小时/条**）；`longcat` × T4 = 探针（**实测模型加载阶段即失败，不可行**）；`infinitetalk` × Kaggle T4 = **🟢 零 CU 新线，真机出片成功**（WanGP headless I2V + lightx2v 4 步，10s/48min/1.09h GPU 配额，样片 `samples/avatar/infinitetalk_kaggle_probe.mp4`）。Colab 三路径均非生产可用，**Kaggle infinitetalk 是唯一跑通的口播路径**（但 48min/条仍非分钟级生产）。
> 用户入口：`h3ctl gen --mode avatar`；本文件只记数据与许可结论，不记命令用法（用法见 `h3-colab` skill 的「口播数字人专项」）。
> 数据纪律：**同输入、同帧、同参数才可比**；跨平台只作量级参考；不同输入的结论不可相除。CU 口径来自 `colab usage` 前后读数（余额差），非时长估算。

## 🟢 Kaggle `infinitetalk` I2V（0 CU）：真机出片成功（口播线首个可用产物）

**用户任务（2026-12-05）新增的零 CU 口播线**——Colab 三路径均不可生产后，转 Kaggle InfiniteTalk：

- **接入**：WanGP 主线 `shared.api` headless（模型 `infinitetalk`，I2V 单说话人 480p 14B），官方 INT8 预量化权重 + lightx2v 4 步蒸馏 LoRA；媒体键 `image_refs`（首帧）+ `audio_guide`（音频）、`video_prompt_type=KI` / `audio_prompt_type=A`、滑窗 81/overlap 9、4n+1@25fps、上限 ~40s（1000 帧）。源码级事实来自 WanGP `defaults/infinitetalk.json` 与 `shared/deepy/settings/gen_video_with_speech/Infinitalk.json`（2026-12-05 核实，不重新调研）。
- **实现**：`runtime/kaggle/engine/run_infinitetalk.py`（批处理引擎，复用 `BATCH_RESULT` 逐条外推契约）+ notebook `step1_infinitetalk.py`（装依赖/预取权重）/ `step2_infinitetalk.py`（注入 jobs/refs/audio + 跑批）；入口 `h3ctl kaggle avatar`（`kaggle_avatar.go`），支持单条与 `--jobs` 批量、音频/参考图 base64 内联（notebook 1MB 上限内）。
- **离线验证全绿**：py_compile、`make vet/test/build`、单条/批量 `--dry-run`（notebook 558KB/604KB，远低于 1MB）、notebook 内容完整性（引擎/JOBS/音频 b64/refs b64/外推 Dataset 均在）、DRY 帧数对齐（4n+1、40s→997 帧封顶）。
- **🟢 实机实测结论（2026-12-05 04:48，probe9 出片）**：闪电猫图（`inputs/lightning_cat.jpg`）+ 同 10.13s 中文音频 + 10s + 480p，Kaggle T4×2 单卡跑通，**口播线首个可用产物** `samples/avatar/infinitetalk_kaggle_probe.mp4`。

  | 项 | 实测 |
  |---|---|
  | 成片规格 | H.264 848×464（WanGP 按 16 对齐，非请求的 832×480）/ 25fps / **249 帧 / 9.96s** / H.264+AAC 16kHz 单声道 / 5.44MB |
  | 引擎耗时 | **2903.9s ≈ 48.4min**（滑窗 81→153→225→249 四次续写；`elapsed_s` 含全部滑窗） |
  | peak RAM | 24.7 GB |
  | Colab CU | **0**（余额 96.58 全程未动） |
  | Kaggle GPU 配额 | 8.31h → 9.40h（≈**1.09h**/条，45h/周） |
  | 排队 | 波动极大（1min ~ 1.5h），**排队不计费**；kernel 排队期 GPU 配额不动 |
  | 冷启动 | 依赖安装 + 14B INT8 权重下载 16s（HF CDN 直连），WanGP v20.41 / mmgp 4.8.0 正常 |

- **目检（拟人化猫，核心验证项）**：眼镜/米色毛衣/肩上闪电标志/花色/背景全程稳定一致，无崩坏无变形；**口型有细微张合但幅度弱**——猫脸非真人训练分布，唇形驱动明显弱于真人（符合探针前"不设预期"的预判）。静态帧间嘴部嘴角有变化、非完全静止。
- **修过的坑（逐层试错，详见 SKILL「InfiniteTalk Kaggle 依赖三连坑」）**：①`ffmpeg-python` → ②`gitpython` → ③`gradio==5.29.0` 钉版 → ④`image_prompt_type="S"` + `image_start` 首帧三件套 → ⑤`ftfy` 等文本编码器依赖 → ⑥`pick_generated` 误选首个 81 帧滑窗片段（已改为按帧数最多挑完整 249 帧片）。
- **双卡**：当前按单卡（WanGP 主线单进程单卡）；官方 torchrun+FSDP/Ulysses 双卡合跑一条是可选后续项，sm_75 未验证，失败即记录停。

## 🔴 实机实测结论（2026-12-05 凌晨）：longcat × T4 模型加载阶段即 AssertionError，不可行

**用户发起的低显存探针**：用闪电猫参考图 `inputs/lightning_cat.jpg`（2752×1536，正面戴眼镜米色毛衣猫）+ 同 10.13s 中文音频，目标 480p（`854x480`），验证 T4(15G) 能否跑 longcat。

- **放行方式**：`MACHINE_RULES["longcat"].min_vram` 由 24 → **14**（实测 L4 峰值仅 9.8GB，24G 是探针前保守值）；本地预检用 `--force` 放行。这不代表 T4 可生产，只放行验证。
- **环境**：`h3ctl up --machine T4 --force longcat lct4` 建站成功（VM 1m53s + 环境 3m6s）；隧道仍 403；`h3ctl load` 下完 17.7GB INT8 + 双 LoRA 并软链；素材/引擎走 `colab upload` 直驱。
- **失败（决定性）**：三次运行均在**模型加载阶段** `AssertionError`，GPU 全程 **0% / 0MiB**，从未进入推理：
  - `854x480` → 104.9s 失败；`848x480`（16 倍数，排除对齐断言）→ 17.2s 失败；`1280x720`（**L4 成功过的分辨率**）→ 15.4s 失败。
  - 三次同错说明与分辨率/参考图无关，是 **T4 本身**。WanGP 启动日志明示：`Switching to FP16 models when possible as GPU architecture doesn't support optimized BF16 Kernels` —— T4 `sm_75` 无 BF16 内核，longcat INT8（convrot 权重 + 双 LoRA）加载路径断言失败。
  - 纠正一处过时表述：文档旧写「T4 无 INT8 内核」不严谨——Turing **有** INT8 Tensor Core；真正缺的是 **BF16**（和 FP8），而 `quanto_bf16_int8` 权重反量化后需 BF16 计算，T4 回退 FP32/FP16 路径触发断言。**gate ≥24G 的本质是 BF16 能力门槛，不是显存容量门槛**。
- **CU 消耗**：97.03 → 96.58，本次探针共 **≈0.45 CU**（T4 1.32 CU/h + 15s~105s × 3 次快速失败，远低于 L4 的 4.31 CU）。会话已 `h3ctl down` 释放，`Usage rate 0.00/hr` 无残留。
- **结论**：longcat × T4 **在模型加载阶段即失败，连图都出不了**。至此 havatar×L4、longcat×L4、longcat×T4 三条路径全部结题，口播数字人**无任何可生产机型**；分钟级完整口播需 A100（未测）。本次给引擎补了 `traceback.format_exc()` 落盘（诊断改进）。

## 🟡 实机实测结论（2026-12-04 深夜）：longcat × L4 出成片，但 ≈1 小时/条且只覆盖首个滑窗

**探针跑通并拿到真实成片**——`longcat` 是本项目第一个有产物的口播数字人档案：

- **驱动路径**：SSH 隧道仍 403（与 havatar 同）；全程 `colab exec` 在 kernel 内直接后台拉 `avatar_engine.py`（`start_new_session=True`）+ `colab upload/download`，绕开 h3api 的 phase gate 与 SSH。**更关键的是 avatar 引擎只依赖 WanGP 的 `shared.api`，根本不需要 ComfyUI**：`h3ctl load` 重启 ComfyUI 后因 `comfy-kitchen` 版本被 WanGP 降到 0.2.35（requirements 要 0.2.42，缺 `int8_decode`）导致 `phase=ready` 永远不成立、load 超时失败——但这是通用外壳 gate 对口播的误伤，直驱引擎不受影响。
- **量化与参数**：`engine.log` 确认 `prequantized=/content/WanGP/ckpts/longcat_avatar_v1_6_int8_convrot.safetensors`（官方 INT8），`cli_args=["--profile","4"]`；settings = 8 步蒸馏 / `guidance=1` / `sample_solver=distill` / 滑窗 93·overlap 13 / KV `Q4_RAM` / 1280x720。
- **性能实测（决定性）**：引擎 `elapsed_s=3576.1`（**59m36s**）跑出成片。GPU 全程 100%，显存峰值 ~9.8GB（KV Q4_RAM 卸载生效，远未触顶 22GB），无 OOM、无卡死。进度按滑窗分段推进（每段独立 inference→decoding，pct 会重置），约 3 段串行。
- **成片**：`samples/avatar/longcat_l4_probe.mp4`（md5 `033fc15feea3c95dad34f85ea81800c6`），H.264 **1408×656 / 25fps / 93 帧 / 3.72s** + AAC 音轨，4.26MB。远端口令大小与本地下载 md5 完全一致。
- **限制（如实标注）**：① 输入音频 10.13s，成片仅 3.72s（93 帧）——**只覆盖首个滑窗，未拼满全程**；② 参考图是占位人像 `inputs/ref_char_front.jpeg`，非用户正式定妆照；③ 1 小时/条不具备生产价值。
- **目检（30 帧拼图）**：口型有张合变化（像在说话）；白色练功服/发型/红腰带全程一致，无明显漂移或崩坏；后段帧文件变小是趋于静态（闭嘴）压缩率高，非画面退化——拼图 30 帧均清晰正常。属定性目检，非盲测打分。
- **CU 消耗**：101.34 → 97.03，本次探针共 **≈4.31 CU**（建站 + 18.1GB 权重下载 + 约 1 小时推理）。会话已 `h3ctl down` 释放，`Usage rate 0.00/hr` 无残留。
- **结论**：longcat × L4 **能出片但不可生产**（1h/条、只首个滑窗）。8 步蒸馏相对 havatar 30 步（4h/条主动终止无产物）快约 4×且真出片，但绝对耗时仍不可接受。要完整 10s 口播 + 分钟级交付需 A100，本次未做。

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

**未取得的数据**：因单条 4h 主动终止，**没有成片产出**，故口型同步/造型一致性目检、产物分辨率/帧率留 `—`，不编造。冷启动各环节耗时有日志支撑（见下）。LongCat 探针于当晚深夜另行实跑并出片，见文首 🟡 段落。

**无 CU 条件的离线验证仍全绿**：`make vet/test/all`、mock 三路径、`--dry-run`、看板七格、`npx skills`。详见 CHANGELOG 0.3.5 / 0.3.6 / 0.3.7。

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

> 表内 `—` 表示未取得；CU/耗时以 `colab usage` 与引擎事件日志为准。两档案为**两次独立的会话**（不同时间、各自建站），CU 各记各的，不相加也不互除。

| 项 | `havatar` × L4（主力） | `longcat` × L4（探针） |
|---|---|---|
| GPU | NVIDIA L4 24G（sm_89），推理时 100% / 8.8GB 显存 | NVIDIA L4 24G（sm_89），100% / 峰值 ~9.8GB 显存 |
| 模型/精度 | HunyuanVideo-Avatar，官方 `quanto_bf16_int8` 13.4GB | LongCat Avatar 1.6，官方 int8_convrot + 双 LoRA（DMD/OPSD），KV Q4_RAM |
| 关键参数 | `--profile 4`（实测非瓶颈）+ sdpa（sage 未装自动降级）+ vpt=KI / apt=A，129 帧 / 1280x720 | 8 步蒸馏 `guidance=1` `sample_solver=distill`，滑窗 93/overlap 13，KV Q4_RAM，1280x720 |
| 输入 | 同参考图 + 同 10.13s 音频 | 同参考图 + 同 10.13s 音频 |
| 建站（VM+环境） | 1m52s + 4m2s ≈ **5m54s** | 1m54s + 上传 2m13s + 服务 5m38s（load 超时失败，见文首） |
| WanGP + INT8 权重下载 | ≈ 十余分钟（13.4GB HF CDN） | ≈ 1 分钟（18.1GB HF CDN，落盘 3.1→18.1GB） |
| 首次模型加载 | ≈ 2 分钟（"Model Loaded" 事件） | ≈ 2 分钟（含 Triton 内核冷编译） |
| 单条耗时 | **3h55m38s**（30 步，实测事件外推，主动终止未跑完） | **59m36s**（3576.1s，引擎实测 elapsed，出片） |
| CU 实际消耗（各轮全部） | **≈3.1 CU**（104.69→101.57） | **≈4.31 CU**（101.34→97.03，含建站/下载/约1h推理） |
| 输出分辨率 / 帧率 / 时长 | 1280x720 / 25fps / 目标 129 帧（约 5.2s）— 未出片 | **1408×656 / 25fps / 93 帧 / 3.72s**（首个滑窗）+ AAC |
| 产物路径 | 无（主动终止） | `samples/avatar/longcat_l4_probe.mp4`（4.26MB，md5 `033fc15f…`） |
| 是否 OOM | 否（显存 8.8GB，远未触顶） | 否（峰值 ~9.8GB，Q4_RAM 卸载生效） |
| 口型同步目检 | —（无成片） | 有张合变化，像在说话（30 帧拼图定性） |
| 造型一致性目检 | —（无成片） | 白衣/发型/红腰带全程一致，无明显漂移 |

### 冷启动分解（实测）

| 阶段 | `havatar` | `longcat` |
|---|---|---|
| 建站（L4 分配） | 1m52s（19:52 供给恢复后一次成功） | 1m54s（一次成功） |
| 环境/服务 + 引导上传 | 4m2s + 14s | 5m38s + 2m13s |
| INT8 权重 HF CDN 预取 | 十余分钟（13.4GB，落盘 2.5→10.3GB） | ≈1 分钟（18.1GB，落盘 3.1→18.1GB） |
| 首次模型加载 | ≈2 分钟 | ≈2 分钟（含 Triton 冷编译） |
| 首条耗时 | 3h55m（主动终止，未出片） | 59m36s（出片，93 帧/3.72s） |

## A/B 目检结论

> 仅 `longcat` 有可比产物；`havatar` 无成片，两者**不构成严格 A/B**（不同模型、不同会话、时长机制不同），耗时只作分档案记录，不相除。

- `havatar`：无成片（4h/条主动终止），口型/造型目检不适用。
- `longcat`：出成片（`samples/avatar/longcat_l4_probe.mp4`）。30 帧拼图目检：口型有张合变化、像在说话；白衣练功服/发型/红腰带全程一致，无明显漂移或崩坏；后段帧文件变小是趋于静态闭嘴的压缩率变化，非画面退化。占位人像，非正式定妆照。
- **选择建议**：当前 L4（24G/sm_89）**不适合口播数字人**——havatar 13B 单条约 4 小时（无产物），longcat 8 步蒸馏约 1 小时且只覆盖首个 93 帧滑窗。两者均不具备生产价值；要完整 10s 口播 + 分钟级交付需 A100（未测）。
- **数据性质**：havatar 的 3h55m38s 来自 WanGP 进度事件 `Denoising | 7m59s / 3h55m38s`（30 步，第 1 步实测约 8 分钟线性外推），因成本主动终止，属「实测事件外推」；longcat 的 59m36s 是引擎 `result.json.elapsed_s` 实测值（整条跑完出片）。

## 踩坑清单

- **量化 flag 反直觉**：`defaults/hunyuan_avatar.json` 无 `auto_quantize`，故 `--quantize-transformer` 在线量化 flag 对 avatar 无效；`--save-quantized` 在 wgp.py:4604 会把 `quantizeTransformer` 置 False。**正确路径是默认 `transformer_quantization=int8` 自动选中官方预量化 `quanto_bf16_int8` 文件**，无需任何量化 flag，该文件即天然落盘缓存。
- **模型 ID**：`hunyuan_avatar` / `longcat_avatar_v1_6`（WanGP `defaults/*.json` 精确名），写错则 `list_model_defs` 找不到。
- **媒体键名**：`image_refs`（列表）+ `audio_guide`（单文件路径），配合 `video_prompt_type="KI"` + `audio_prompt_type="A"`（hunyuan_handler.py:334 官方默认）；显式给出避免自动推断选错分支。
- **`generated_files` 是 `list[str]`**（WanGP `GenerationResult`），不是对象列表——引擎 `pick_generated` 已兼容纯字符串路径。
- **gate（havatar ≥24G / longcat ≥14G）**：口播不复用 vsr 的 14G；`havatar` 官方最低门槛 24G，`longcat` 因 L4 实测峰值仅 9.8GB 于 2026-12-05 降至 14G 以放行 T4 探针（实测证明 T4 仍因无 BF16 在加载阶段失败）。**T4 `sm_75` 有 INT8 Tensor Core 但无 BF16/FP8**：`quanto_bf16_int8` 反量化后需 BF16 计算，T4 回退路径触发断言（见顶部 T4 结论）；sage-attention 亦需 `sm_80+`。Kaggle 不做口播。
- **WanGP 单进程单卡**：不做双卡合跑；`--profile 4` 分块装载适配 24G（实测对速度无显著影响，13B 在 L4 本身就是 4h 级）。
- **【真机】resolution 必须是 `WIDTHxHEIGHT`**：`shared.api` 的 `parse_resolution` 正则 `[1-9]\d*x[1-9]\d*`，传 `"720p"` 报 `resolution must be a positive "WIDTHxHEIGHT" string`；`"720p"` 只是 CLI 显示标签。引擎已加 `normalize_resolution()`（720p→1280x720）；mock 因直接读 settings 未走 parse_resolution，故未覆盖此坑。
- **【真机】sage 未装 → 静默零产物**：L4 VM 默认无 `sageattention`（WanGP requirements 不含），硬传 `--attention sage` 仅 print 一行 "not installed"，随后 `GenerationResult(success=True, generated_files=[])` —— 任务"成功"却零产物，极难排查。引擎已改为 `importlib.util.find_spec("sageattention")` 探测，装了才用，否则降级 sdpa。若要启用 sage 需 `pip install sageattention==1.0.6`（WanGP 官方指引）。
- **【真机】SSH 隧道 403 的绕行**：`colab ssh --proxy-mode` 被 runtime-proxy token 拒绝（HTTP 403）时，`h3ctl` 的隧道路径不可用；应急可用 `colab exec`（kernel 内 HTTP 调 h3api）+ `colab upload/download` 全程驱动引擎。此为本仓库之外的环境侧问题，h3ctl 主路径仍为 SSH 隧道。
- **【真机】13B 在 L4 是 4h 级**：denoise 进度事件 `Denoising | 7m59s / 3h55m38s`（30 步 @1280x720/129帧，INT8）；去掉 `--profile 4` 完整装载仍是 3h55m。GPU 100% / 8.8GB 非卡死，是算力硬约束。L4 不适合 Havavatar 生产。
- **【真机】avatar 只需 WanGP，不需 ComfyUI；但 h3api 的 phase gate 误伤**：`avatar_engine.py` 只用 WanGP `shared.api`，产物落 `H3_CUI_OUTPUT` 目录纯为复用 `/result`+`/files` 契约。但 `h3ctl load` 会重启 ComfyUI，而 h3api 的 `phase=ready` 要求 ComfyUI `/system_stats` 可达 —— ComfyUI 起不来则 load 卡在 pollReady 15 分钟超时失败。隧道 403 时更直接：用 `colab exec` 在 kernel 内 `subprocess.Popen(start_new_session=True)` 直拉 `avatar_engine.py`，完全绕开 h3api/ComfyUI/隧道。Popen 偶发被 SIGTERM(143)，用重试循环直到拿到 "LAUNCHED" 输出即可；exec 里执行 `/usr/bin/python3`（WanGP 所在解释器）。
- **【真机】comfy-kitchen 版本冲突（仅当你想修 ComfyUI 时）**：WanGP 安装把 `comfy-kitchen` 从 requirements 要求的 `0.2.42` 降到 `0.2.35`，缺 `comfy_kitchen.int8_decode` 模块，ComfyUI 启动即 `ModuleNotFoundError`。`pip install comfy-kitchen==0.2.42` 可修，但 avatar 直驱路径根本不需要 ComfyUI，无需处理。
- **【真机】longcat 滑窗只产首个窗口**：10.13s 音频输入，成片仅 93 帧/3.72s（= 滑窗 93 帧，未拼满全程）。引擎 pct 按窗口重置（每段窗口独立 inference→decoding），约 3 段窗口；本次拿到的产物是首个窗口。要完整时长需在 WanGP 侧确认滑窗拼接策略，非引擎 bug，如实标注。
- **【真机】longcat 出片但 1h/条**：8 步蒸馏相对 havatar 30 步快约 4×且真出片（59m36s vs 主动终止无产物），GPU 100% / 峰值 ~9.8GB（KV Q4_RAM 卸载生效），但绝对耗时仍不可生产。

## Credits / 许可证核对

| 模型 | 权重/代码许可 | 商用要点 |
|---|---|---|
| **HunyuanVideo-Avatar**（腾讯） | **Tencent Hunyuan Community License Agreement**（非 Apache/非 MIT；版权 THL A29 Limited） | 免费、可商用（全球除 EU/英国/韩国）；**月活 >1 亿需向腾讯单独申请授权**；不得用其输出/权重蒸馏改进其他模型；分发须附协议与 Notice、标注 "Powered by Tencent Hunyuan"；遵守 AUP（禁军事/深度伪造/侵权等）。来源：HF `tencent/HunyuanVideo-Avatar` 的 LICENSE/Notice.txt |
| **LongCat-Video-Avatar 1.6**（美团） | **MIT**（权重与仓库贡献均 MIT） | 可自由商用/修改/分发/闭源集成，仅需保留版权与许可文本；**不授予美团商标与专利使用权**；下游需自行遵守数据保护/隐私/内容安全法规。来源：HF `meituan-longcat/LongCat-Video-Avatar-1.6` 模型卡 |
| **InfiniteTalk**（MeiGen-AI） | **Apache-2.0**（仓库 LICENSE 节：模型权重 Apache-2.0，作者不主张生成内容的权利） | 干净可商用；须遵守 Apache-2.0 与 AUP（不得用于违法/伤害/造谣/针对弱势群体等）；生成内容合规责任在使用方。来源：GitHub `MeiGen-AI/InfiniteTalk` README §License（2026-12-05 核实） |
| **lightx2v 4 步 LoRA**（accelerator） | 权重托管于 `DeepBeepMeep/Wan2.1` `loras_accelerators/` | 经 WanGP 官方预设 `Infinitalk.json` 引用；上游 lightx2v 项目许可请商用前自行复核；本仓库仅运行时下载不分发 |
| **WanGP**（推理框架） | 见上游仓库 `deepbeepmeep/WanGP` | 本仓库仅作为推理引擎调用，不分发其代码；使用前核对上游许可 |

> 商用落地前请自行复核上游最新许可文本；本表仅为接入时（2026-12-04）的核对记录，不构成法律意见。
