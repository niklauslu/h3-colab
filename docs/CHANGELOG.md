## 2026-11-25 h3ctl kaggle gen 新增 --ref-mode dataset（参考图 Dataset 挂载，治 b64 内联 1MB 上限）

- **问题**：b64 内联受 notebook 1MB 源上限约束（unique 参考图 >6 张必超，EP04 实测 8 张 1075KB 被拒）。
- **新通路**：`--ref-mode dataset` 把全部 unique 参考图打包 Dataset（shrinkInlineImg 压 ≤1024 JPEG）→ 轮询 ready → **分发硬门禁：轮询 datasets files 直到全部 jpg 可见（上限 20 分钟）+60s 缓冲** → 推 kernel（dataset_sources 挂载，refs 改写 /kaggle/input/<slug>/，notebook 只剩 ~100KB）。`auto` 按内联体积自动选（b64 总量 >600KB 走 dataset）。
- **根因修正（11/25 实测）**：Dataset `ready` ≠ 可挂载——分发到 kernel 调度侧实测 **~14 分钟**（08:55 ready → 09:09 files 才全可见）；11/24 三连"挂载失败"与 11/25 首推 120s 缓冲仍空挂载均为此因。首推失败零 GPU 损失（engine 在模型加载后才读 refs，8 分钟即 COMPLETE）。
- **状态**：硬门禁版已构建未实测跑通全集（EP04 因排队过久用户喊停，kernel 已删）。下次推送直接 `--ref-mode dataset` 验证。

# Changelog

## [0.3.10] - 2026-12-05

### infinitetalk × Kaggle T4 真机出片（口播线首个可用产物）

- **出片**：闪电猫图 + 10.13s 音频 + 10s + 480p → `samples/avatar/infinitetalk_kaggle_probe.mp4`（249 帧/9.96s/848×464/H.264+AAC），引擎 48.4min、GPU 配额 ≈1.09h、**0 CU**（Colab 余额 96.58 未动）。Colab 三路径全不可生产后，Kaggle infinitetalk 成为唯一跑通的口播路径（但 48min/条仍非分钟级生产）。
- **逐层修复的坑**（每轮排队 1~30min，实际执行 2~50min）：①`ffmpeg-python`（不是 imageio-ffmpeg）②`gitpython` ③`gradio==5.29.0` 钉版（WanGP frontend_patch 硬读 5.29 asset 名）④首帧三件套 `image_prompt_type="S"`+`image_start`+`image_refs` ⑤`ftfy` 等文本编码器依赖 ⑥`pick_generated` 改按帧数最多挑完整片（原误选首个 81 帧滑窗）。冒烟测试收敛为纯 import 探测，不 `import wgp`（触发 gradio patch 误报）。
- **目检**：闪电猫形象（眼镜/毛衣/闪电标志/花色/背景）全程稳定无崩坏；口型有细微张合但幅度弱（猫脸非真人分布）。
- **踩坑补充**：Kaggle OAuth token 12h 到期后 CLI 误报 wrong slug/无权访问，正解 refresh token 续期（勿删 kernel）；avatar slug 双前缀修复。
- 同步：CAPABILITIES/benchmark/README 双语/SKILL/看板状态；版本 0.3.9→0.3.10。
- 一致性复查：校正 `docs/CAPABILITIES.md` 与 `skills/h3-colab/SKILL.md` 中 `longcat` gate 仍写 ≥24G 的过时值（实为 ≥14G，与 `stations.go`/`bootstrap_h3.py` 对齐），并把 Kaggle infinitetalk「猫脸效果待测/未验证」更新为真机目检结论（形象稳定、口型驱动弱）。

## [0.3.9] - 2026-12-05

### 新增 Kaggle 口播线 infinitetalk（零 CU，WanGP headless I2V + lightx2v 4 步）

- **新入口**：`h3ctl kaggle avatar --ref 人像.jpg --audio 旁白.wav [--seconds 12 --resolution 480p]`，支持 `--jobs` 批量、`--dry-run`；风格仿 kaggle gen 线（notebook 组装 → push → 轮询 → 逐条外推 Dataset → 拉产物）。Colab 三路径实测不可生产后，Kaggle 零 CU 线是当前唯一有希望的口播路径。
- **引擎**：`runtime/kaggle/engine/run_infinitetalk.py`（WanGP `shared.api` headless，不经 ComfyUI/隧道；model_type=infinitetalk，官方 INT8 权重 + lightx2v 4 步 LoRA，媒体键 image_refs/audio_guide、KI/A、滑窗 81/9、4n+1@25fps、上限 ~40s）+ notebook `step1_infinitetalk.py`/`step2_infinitetalk.py`。参数来自 WanGP v20 源码级核实（defaults/infinitetalk.json + Infinitalk.json 预设）。
- **验证**：py_compile、`make vet/test/build`、单条/批量 dry-run（notebook 558/604KB）、notebook 内容完整性、帧数对齐（40s→997 帧封顶）全绿。真机数据待跑；拟人化猫脸口型效果是核心验证项（不设预期、如实记录）。
- **登记**：CAPABILITIES（Kaggle 口播格 + 详情 + 路由 + 入口 + 看板 capabilities）、看板新增 `kaggle/avatar` 格、README 双语、SKILL.md（新增 Kaggle 口播专项）、avatar-benchmark（Kaggle 段 + InfiniteTalk Apache-2.0 credits）、embed.go/config_test（3 个新引擎文件）、版本 0.3.8→0.3.9。

## [0.3.8] - 2026-12-05

### 口播数字人全机型结题：longcat × T4 加载阶段失败，三路径均不可生产

- **longcat × T4 真机探针（用户发起）**：闪电猫参考图 `inputs/lightning_cat.jpg` + 同 10.13s 音频，目标 480p。`MACHINE_RULES["longcat"].min_vram` 24→14（L4 实测峰值仅 9.8GB）+ `--force` 放行；建站 1m53s + 环境 3m6s、17.7GB 权重下载完成。
- **决定性失败**：三次运行（`854x480` / `848x480` / `1280x720`）均在**模型加载阶段** `AssertionError`，GPU 全程 0%/0MiB，从未进推理。720p 是 L4 成功过的分辨率 → 排除分辨率/参考图变量，根因是 **T4 `sm_75` 无 BF16**：WanGP 日志 `Switching to FP16 models when possible as GPU architecture doesn't support optimized BF16 Kernels`，`quanto_bf16_int8` 反量化后需 BF16，T4 回退路径断言失败。
- **纠正过时表述**：文档旧写「T4 无 INT8 内核」不严谨——Turing **有** INT8 Tensor Core，缺的是 BF16/FP8；**gate ≥24G 的本质是 BF16 能力门槛，不是显存容量门槛**。CU 97.03→96.58（≈0.45 CU，远低于 L4 的 4.31），VM 已停、`Usage rate 0.00/hr`。
- **结题**：`havatar`×L4（4h 无产物）、`longcat`×L4（1h 出片仅首滑窗）、`longcat`×T4（加载失败）三条路径全部不可生产；分钟级完整口播需 A100（未测）。引擎补 `traceback.format_exc()` 落盘便于诊断。stations longcat gate 改 14G、CAPABILITIES/benchmark/SKILL 同步。

## [0.3.7] - 2026-12-04

### 口播数字人 L4 结题：longcat 出片（首个可交付样片），两档案均不可生产

- **longcat × L4 真机实测出片**：SSH 隧道仍 403，全程 `colab exec` 在 kernel 内直拉 `avatar_engine.py`（`start_new_session=True` + 重试循环治 Popen 被 SIGTERM）+ `colab upload/download`，绕开 h3api 的 phase gate 与 SSH。引擎 `elapsed_s=3576.1`（**59m36s**）产出 `samples/avatar/longcat_l4_probe.mp4`（H.264 1408×656 / 25fps / **93 帧 / 3.72s** + AAC，4.26MB，md5 `033fc15f…` 远端/本地一致）。量化确认官方 INT8（`longcat_avatar_v1_6_int8_convrot.safetensors`），8 步蒸馏 + KV Q4_RAM，GPU 100% / 峰值 ~9.8GB 无 OOM。
- **诚实的限制**：10.13s 输入音频只出 3.72s（**仅首个 93 帧滑窗，未拼满全程**）；占位人像、非正式定妆照；1h/条不可生产。30 帧拼图目检：口型有张合、造型（白衣/发型/红腰带）一致、无明显漂移，属定性非盲测。CU 101.34→97.03（≈4.31 CU）。VM 已停、`Usage rate 0.00/hr`。
- **关键认知修正**：avatar 引擎只依赖 WanGP `shared.api`，**不需要 ComfyUI**。`h3ctl load` 重启 ComfyUI 时因 WanGP 把 `comfy-kitchen` 降到 0.2.35（requirements 要 0.2.42，缺 `int8_decode`）导致 `phase=ready` 不成立、load 超时失败——这是通用外壳 gate 对口播的误伤，直驱引擎不受影响。
- **结题结论**：`havatar`（4h/条无产物）+ `longcat`（1h/条出片但只首个滑窗）在 L4 均不可生产；要完整 10s 口播 + 分钟级交付需 A100（未测）。CAPABILITIES/stations/看板标签、样片库、实测文档均已同步；版本 0.3.6→0.3.7。

## [0.3.6] - 2026-12-04

### 口播数字人真机实测 + 两个真机 bug 修复

- **真机实测结论**：L4 供给恢复后（19:52 建站成功）实跑 havatar——建站 5m54s + INT8 权重下载十余分钟 + 模型加载约 2 分钟，但 WanGP denoise 进度事件报 **`Denoising | 7m59s / 3h55m38s`**（13B INT8 / 1280x720 / 129 帧 / 30 步），单条近 4 小时，**L4 不可用**，主动终止并停 VM 止血。去掉 `--profile 4` 完整装载仍 3h55m，证明是 13B 算力需求 vs L4 的硬约束、非分块装载问题。GPU 100% / 8.8GB，非卡死。本轮 CU 104.69→101.57（≈3.1 CU）。无成片，目检数据留空不编造。详见 `docs/data/avatar-benchmark.md`。
- **修复 `resolution` 格式**（真机抓到）：`shared.api.parse_resolution` 只认 `WIDTHxHEIGHT`，`"720p"` 被拒；引擎新增 `normalize_resolution()`（720p→1280x720、1080p→1920x1080）。mock 未覆盖因直接读 settings 未走 parse。
- **修复 sage 静默零产物**（真机抓到）：L4 VM 未装 `sageattention`，硬传 `--attention sage` 仅警告后 `GenerationResult(success=True, generated_files=[])`；引擎改为 `find_spec("sageattention")` 探测，装了才用、否则降级 sdpa。
- **环境侧记录**：`colab ssh --proxy-mode` 返回 HTTP 403（runtime-proxy token），SSH 隧道不可用；实测改用 `colab exec` + `colab upload/download` 通道全程驱动引擎（未改 h3ctl 主路径）。
- 验证：py_compile、mock 三路径回归、`cli_args` 自动降级均通过。

## [0.3.5] - 2026-12-04

### 新增口播数字人：`h3ctl gen --mode avatar`（HunyuanAvatar × L4 主力 + LongCat 探针）

- **新档案 `havatar` × L4（主力）**：HunyuanVideo-Avatar，经 WanGP headless API（`shared.api`）加载。WanGP 默认 `transformer_quantization=int8` 会自动选中官方预量化 `hunyuan_video_avatar_720_quanto_bf16_int8`（~14GB）；`get_model_filename()` 双 URL 选择 + `defaults/hunyuan_avatar.json` 已源码核对。`sage-attention`（L4 sm_89 内核）+ `--profile 4` 分块装载。**gate ≥24G，不复用 vsr 的 ≥14G**。L4 24G 为社区最低门槛。
- **新档案 `longcat` × L4（探针）**：LongCat Avatar 1.6，官方 8 步蒸馏配方（DMD+OPSD 双 LoRA、`guidance=1`、`sample_solver=distill`、滑窗 93/overlap 13）+ KV Cache `Q4_RAM` 流式（五档 Disabled/INT8/Q4/INT8_RAM/Q4_RAM）。全精度 >32G VRAM，量化后能否进 24G 为探针项；OOM 即结题记「需 A100」，不硬调。
- **CLI**：`h3ctl gen --mode avatar --ref 人像.jpg --audio 旁白.wav [--profile havatar|longcat] [--seconds 12] [--kv-cache Q4_RAM] [--resolution 720p]`；产物落统一 outputs 目录、看板可观测、CU 记账。`avatarRef` 契约图片+音频两条 reference。
- **引擎**：新增 `runtime/colab/avatar_engine.py`（非用户脚本，WanGP 作为库调用）；`h3api.py` 加 `mode=avatar` 提交/轮询/取消（复用 `_poll_vsr` 通用化），`bootstrap_h3.py` 加两档案的 WanGP 安装、权重 HF CDN 预取与软链（`_link_avatar_weights`）、gate ≥24G。
- **量化定案**：avatar 走官方预量化 INT8，`--save-quantized` 对 avatar 反而置 `quantizeTransformer=False`（wgp.py:4604 已核对），`defaults/hunyuan_avatar.json` 无 `auto_quantize` 故在线量化 flag 无效——**不传任何量化 flag**，官方预量化文件即天然落盘缓存。
- **看板**：`/api/state.capabilities` 新增 colab `avatar` 能力（七格），`mode→capability` 推导 `avatar→avatar`；前端 `types.ts`/`format.ts` 同步。
- **文档/登记**：`docs/CAPABILITIES.md`、`README.md`/`README.zh-CN.md`、`skills/h3-colab/SKILL.md`、`docs/guides/{agent-manual,cookbook}.md` 同步；许可证核对——HunyuanAvatar = Tencent Hunyuan Community License（月活>1亿需单独授权、排除 EU/UK/韩国、禁蒸馏改进他模），LongCat 1.6 权重 = MIT（不授予美团商标/专利），详见 `docs/data/avatar-benchmark.md`。
- **验证**：`make vet/test/all` 全绿；离线 mock WanGP `shared.api` 验证三路径（havatar 冷启/longcat Q4_RAM/INT8 复用）的 settings 与 cli_args 契约；两档案 `--dry-run` 通过；看板 avatar 能力七格核验通过。
- **实机实测未完成（2026-12-04）**：`h3ctl up havatar` 建 L4 站连续 3 次失败，Colab 侧返回 `accelerator=L4: Service Unavailable`（L4 供给不足，非代码问题）；全程 CU 零消耗（余额 104.69 未变）。耗时/CU/目检数据未编造、留空待补，详见 `docs/data/avatar-benchmark.md` 顶部状态。

## [0.3.4] - 2026-12-03

### 超分方案清理：移除本机 M4 / FlashVSR MLX 线，统一推荐 Colab L4

- 按用户决定移除「本机 M4 × FlashVSR MLX 冒烟」——不属于本项目。涉及 `docs/TODO.md`（删阶段 1、核心候选与依赖调整）、`docs/research/video-super-resolution.md`（删路线 A / Phase 1 / 本机收敛形态与 MLX 资料链接，路线重编号）、`docs/README.md`。
- 统一口径「**所有超分推荐使用 Colab L4**」：T4 实测 124 帧 2h24min vs L4 同片 9m53s（慢约 14.7×），效率过慢仅作兼容兜底 / 零 CU 备用。同步 `docs/CAPABILITIES.md`、`docs/data/vsr-benchmark.md`、`skills/h3-colab/SKILL.md`。

### Kaggle 视频超分改为 SeedVR2 原生多卡（frame-level 并行）

- `h3ctl kaggle upscale` 从“3B 占 GPU0 / 7B 占 GPU1 两条独立任务”改为**单任务单进程 `--cuda_device 0,1`**：SeedVR2 CLI 原生 frame-level 并行，两张 T4 各加载完整模型副本独立跑四阶段，边界用 `temporal_overlap`（默认 3 帧）混合；多条视频串行。
- 新参数：`--gpus 1|2`（默认 2，`1` 为单卡基线）、`--temporal-overlap`（0–16，推荐 2–4）、`--chunk-size`、`--prepend-frames`、`--uniform-batch`；`--profile` 收敛为单档 `3b|7b`（多卡由 `--gpus` 控制，不再逗号组合）。
- `runtime/kaggle/engine/run_seedvr2.py` 透传 `--cuda_device` / `--prepend_frames`；notebook markdown 与 dry-run 日志同步标注原生多卡语义。
- 文档同步：`docs/CAPABILITIES.md`、`docs/TODO.md`、`docs/data/vsr-benchmark.md`、`docs/research/video-super-resolution.md`、`skills/h3-colab/SKILL.md`。
- **短样本实测（实验 E，2026-12-03）**：3B GGUF Q4 + `--gpus 2`、25 帧，引擎净 944s / runner 982s / 端到端 17m21s / GPU≈0.21h，产物 1536×896/24fps/25帧/AAC、零 OOM；日志确认两 worker frame-level 并行 + `temporal_overlap=3` 边界混合。样片 `samples/vsr/test_h264_kaggle_t4x2_3b_g2_25f.mp4` 入库。`--gpus 1` 基线三次卡 `QUEUED` 已清理，暂无加速比结论；全片待做。**7B GGUF Q4 于 12-03 决定不再实测**（3B 已 17m21s/25帧，7B 预计耗时过长），画质结论沿用 Colab L4 7B FP8 实测。
- **实验 E 分析补充**：逐条核对日志坐实两卡全程参与（近同时领帧 0.2s 差、各自完整四阶段、两份模型副本）；记录负载不均（16/12 帧）+ 权重加载占 68~300s 导致短样本吃不到多卡收益。补 1 秒视频耗时口径（端到端 17m21s / GPU 0.21h，不宜按秒碎片跑）与 Colab L4 同 25 帧量级对比（137s vs 1041s ≈ 7.6×，四变量不可比，差距主要来自 GPU 代差 + FP8 而非多卡）。均为量级参考，不入严格对比表。

## [0.3.3] - 2026-12-03

### 生图全链路收官：Colab/Kaggle 多 LoRA + 双平台超分(2×/4×) + Kaggle `qwen21t` T4×2 跨卡常驻

- **Colab 生图对齐多 LoRA**（`h3ctl/internal/colab/gen.go`、`runtime/colab/h3api.py`）：
  - `h3ctl gen --mode t2i|edit` 支持可重复 `--lora`（对齐 Kaggle 语法：`hf:owner/repo:file[@0.8]` / `https://...[@0.8]` / 本地 `.safetensors` 按 SHA1 前 8 位去重流式上传 / 远端已有文件名），并保持视频线原有 `--lora` 兼容；
  - `h3api.py` 新增 `GET /lora_exists`、流式分块 `POST /upload?kind=lora`（上限 1.5 GB）、下载缓存软链及 `UNETLoader → LoraLoaderModelOnly` 动态串联（通吃 `zimage`/`qwen21t`/`h3image`）。
- **双平台生图超分（Image Upscale）**（`h3ctl/internal/colab/gen.go`、`h3ctl/internal/kaggle/kaggle_image.go`、`runtime/colab/h3api.py`）：
  - ComfyUI 原生 `UpscaleModelLoader → ImageUpscaleWithModel → [ImageScaleBy 0.5 lanczos]` 动态串联，默认 `Kim2091/UltraSharp:4x-UltraSharp.safetensors`（~67 MB，支持 `--upscale-model hf:owner/repo:file`）；
  - Colab 支持 `--upscale 2x|4x` 生图内联超分与 `--mode iupscale --ref 图=image` 已有图片独立超分；Kaggle 支持 `--upscale 2x|4x` 与 `--mode upscale`（纯超分自动跳过 20 GB 主模型）；
  - 顺手修复生图模式入队日志多余 `seconds=5` 及 `.pth` 模型后缀白名单问题。
- **Colab T4 实机验证通过（2026-12-03 · 会话 `zimg`，全程 0.84 CU）**：
  - Stage 5（3/3）：与 Kaggle 同参产出像素级一致，162.2 MB HF LoRA 首次下载 3s，二次提交命中 `[lora] cache hit` 零重复下载；
  - Stage 6（2/2）：已有图片独立 2× 超分（1024→2048）端到端 **28s**，生图 + LoRA + 2× 内联超分一条龙 **2m28s**；代表 2K 样图归档至 `samples/zimage/`。
- **Kaggle `qwen21t` T4×2 跨卡常驻落地与 4 场景全能力实测通过（2026-12-03）**：
  - `h3ctl/internal/kaggle/kaggle_image.go` 为 `qwen21t`（及 `zimage` 单实例模式）自动引入 `ComfyUI-MultiGPU`（GPU0 常驻 DiT / GPU1 常驻 TE+VAE，零 offload）；
  - 实机 4 场景冒烟（`h3img-qwen21t-smoke4-1203-1407`，4/4，7m52s，0.13h，0 CU，peak RAM 25.3 GB）：中文海报 70.1s（冷，零错字）、**原生透明 RGBA 26.0s（热 ⭐，~138 张/h，74.4% 真 Alpha）**、单图换景 52.4s、双图多参考合成 96.1s；样图归档至 `samples/kaggle-qwen21t/`。

## [0.3.2] - 2026-12-03

### Agent Skill 全面适配 `npx skills` 一键自包含安装

- **标准 Frontmatter 与自包含改造**（`skills/h3-colab/SKILL.md`、`scripts/probe_input.py`）：
  - 移除非标准 `agent_created` 顶层字段，补齐开放规范字段 `license: Apache-2.0` 与 `compatibility`，优化中英触发词；
  - 脱离仓库自包含：将 `probe_input.py` 调用改为相对 skill 目录路径，区分普通使用流与本仓库维护回写说明，所有上游仓库参考文档改用完整 GitHub URL；
  - 新增第 0 步环境前检（检测 `which h3ctl`，缺失时引导 `go install github.com/niklauslu/h3-colab/h3ctl/cmd/h3ctl@latest` 单二进制安装）。
- **规范固化与文档同步**：
  - `skills/README.md` 与中英 `README` 首推 `npx skills add niklauslu/h3-colab` 安装方式；
  - `AGENTS.md` 新增「`skills/` 开源自包含铁律（长期生效）」，要求后续所有 skill 迭代必须遵守自包含红线并通过 `npx skills add . --list` 校验。

## [0.3.1] - 2026-12-03

### 真·单二进制分发（`runtime/` 内嵌 + 根目录 `go.mod`）与 README 精简

- **根目录 Go 模块**：`go.mod` 升至仓库根目录（`module github.com/niklauslu/h3-colab`），开源用户可直接一行 `go install github.com/niklauslu/h3-colab/h3ctl/cmd/h3ctl@latest` 安装完整 CLI，无需克隆仓库或安装 Node.js；开发者在根目录可直接 `go run ./h3ctl/cmd/h3ctl`。
- **内嵌远端运行时负载**：新增 `runtime/embed.go` 将 `runtime/{colab,kaggle,workflows}`（~200 KB）显式白名单 `//go:embed` 编进 `h3ctl`（严禁通配 `colab/*`，单测强制断言 `hf_token.txt` 绝不内嵌），脱离仓库在任意目录均可独立运行；新增 `h3ctl/internal/config/runtime.go` 支持开发者通过 `H3CTL_RUNTIME_DIR=./runtime` 实时覆盖本地 `.py`/`.json`，可选 HF token 优先读取 `~/.h3ctl/hf_token.txt`。
- **README 头部优化与开源说明**：移除双语 README 顶部的版本/变更记录块，改为更清爽的标题导航与一句话定位，并补充「本地 Go 控制面 + 云端 Python 执行面」及单二进制内嵌说明。

## [0.3.0] - 2026-12-03

### 工程化重构、前端 Vite/Vue/Tailwind 化、AGENTS.md 与 README 优化

- **`h3ctl/` Go 工程化拆分**：将扁平 `package main`（19 个 `.go`）重构为标准 Go 工程布局：`h3ctl/cmd/h3ctl/main.go` + `h3ctl/internal/{logx,cliutil,jsonx,config,clean,stations,boardstate,colab,kaggle,dashboard}`；彻底解开 `updown ↔ layers`、`dashboard ↔ kaggle`、`clean → dashboard` 循环/隐性耦合，收敛 `kaggle` 图像缩放全局可变状态为参数结构体，保留纯 stdlib 零第三方依赖。根目录新增 `Makefile`（`make all/web/web-dev/build/test/vet/install`）。
- **看板前端工程化（`web/`）**：将 1,048 行单文件 `dashboard.html` 迁移为 **Vite + Vue 3 + TypeScript + Tailwind CSS v4** 工程（拆分为 8 个 SFC 组件 + `useDashboard` composable，完整保留 `docs/prototypes/h3-dashboard.html` 设计 token 与全功能）；构建静态产物落 `h3ctl/internal/dashboard/dist/`，由 Go 通过 `//go:embed all:dist` + SPA fallback 静态托管（离线可用、纯 Go 用户无需 Node 即可 `go build`）。
- **根目录收敛至 `runtime/` 与 `archive/`**：
  - `colab/`、`kaggle/`、`workflows/` 中的现役远端运行时负载统一收归 `runtime/{colab,kaggle,workflows}`；`h3ctl` 的 `ProjRoot()` 与运行时加载链路同步切换（保留旧路径兼容回退），移除早已归档的 `server_h3.py` 死上传条目，HF token 支持优先从 `~/.h3ctl/hf_token.txt` 读取。
  - 原 `scripts/`、`colab/archived/`、`workflows/archived/` 统一收归 `archive/{colab,scripts,workflows}`（附 `archive/README.md`），删除 9 个 `" 2"` 重复脏文件、含个人路径的 `gen_clips_batch*.sh` 与空 `out/` 目录。
  - 原 `原型/h3-dashboard.html` 移入 `docs/prototypes/h3-dashboard.html`，`.gitignore` 新增 `runtime/colab/hf_token.txt`、`kaggle_tmp/`、`web/node_modules/`。
- **开发规范与文档精简**：
  - 新增根目录 [`AGENTS.md`](../AGENTS.md)，与面向使用者的 `skills/h3-colab/SKILL.md` 互补，规范目录边界、单一事实源、构建测试与安全底线。
  - 瘦身中英双语 `README.md` / `README.zh-CN.md`，能力矩阵改按 **功能（生视频 / 生图 / 视频超分）× 平台（Colab / Kaggle）** 重组；完整 9 档 Colab 站点明细下沉至 `docs/CAPABILITIES.md`。
- **`skills/`、`workflows/` 与 CLI 审查修复**：
  - `h3ctl upscale` 补齐 `--tile-overlap` 旗标并透传至 `vsr_engine.py`；
  - 修正 `skills/h3-colab/SKILL.md`、`references/vsr-contract.md`、`scripts/probe_input.py`、`skills/README.md`、`runtime/workflows/README.md`、`docs/guides/agent-manual.md` 中的 6 处过时或错误指令（删除不存在的 `h3ctl up --wait`、修正 `h3ctl logs -n 30 <会话>` 旗标顺序、修正 `probe_input.py` 路径与 L4 推荐参数、更正软链与模板现役状态说明）。

### 统一产物目录配置（`h3ctl config`）与缓存清理（`h3ctl clean`）

- **背景**：原先 `gen` / `upscale` / `kaggle gen|image|output` 均使用相对路径 `outputs/`，导致在不同目录（仓库根目录 vs `h3ctl/`）执行时长出多份 `outputs/`，且本地生产中转文件与研发样片混杂。
- **新增 · `h3ctl config`（`h3ctl/config.go`）**：持久化配置落 `~/.h3ctl/config.json`，支持 `show` / `get output_dir` / `set output_dir <目录>` / `unset output_dir`。全链路解析优先级：`--out` > 环境变量 `H3CTL_OUTPUT_DIR` > `~/.h3ctl/config.json` > 默认 **`~/.h3ctl/outputs`**（彻底与启动目录解耦）。`gen`、`upscale`、`kaggle gen`、`kaggle image`、`kaggle output`（保留 `-p` 兼容）统一补齐 `--out`，Kaggle 补做子进程同步透传 `--out`。
- **新增 · `h3ctl clean`（`h3ctl/clean.go`）**：无参时只打印产物目录与看板预览缓存（`~/.h3ctl/dashboard_preview`）占用概览；显式传 `--outputs` / `--preview` / `--all` 执行清理，支持 `--older-than 7d|24h` 与 `--dry-run`，内置敏感目录与 Git 仓库根安全拦截。清理不影响 `~/.h3ctl/dashboard_runs.json` 历史记录。
- **样片整理与文档同步**：精选 VSR L4 全片样片迁入 `samples/vsr/test_h264_l4_full_2x.mp4`（与 `samples/kaggle-zimage/` 一并收录于 `samples/README.md`），清理旧的根 `outputs/` 与 `h3ctl/outputs/`；同步更新 `skills/h3-colab/`、`docs/data/vsr-benchmark.md`、`docs/guides/{agent-manual,cookbook}.md`、`kaggle/README.md`、`docs/CAPABILITIES.md`。

### Agent Skills 整合为单一入口、随仓库开源

- **整合为单一 skill · `h3-colab`**：把原 `h3-vsr` 超分 skill 的内容（L4 主力参数、机型 gate、失败排查、可比性口径）与平台×能力路由合并为**一个** skill，明确定位为 **`h3ctl` 的操作代理层**：skill 只决定何时用哪条命令/参数，执行全部由 `h3ctl` 完成。删除 `h3-vsr` 目录与软链，消除双入口。
- **新增 · 根目录 `skills/` 开源实体**：skill 实体从 `.workbuddy/skills/` 移到 `skills/h3-colab/`（含 `references/vsr-contract.md`、`scripts/probe_input.py`）+ `skills/README.md` 复用说明；本地 WorkBuddy 用 `.workbuddy/skills/h3-colab` 软链加载，而 `.workbuddy/` 整体加入 `.gitignore` 不入库。
- **开源与复用**：Apache-2.0；把整个 `skills/h3-colab/` 目录复制到目标工作区 `.workbuddy/skills/`（或建软链）即可用；权重不随仓库分发。
- **文档同步**：中英 README、docs/README、CAPABILITIES、agent-manual、cookbook、vsr-benchmark、TODO 全部改为单一 skill 口径，链接指向 `skills/h3-colab/SKILL.md` 实体文件。

### Kaggle 生图线落地（Go `h3ctl kaggle image` + ComfyUI + 双卡并行 + LoRA + 看板）

- **架构收口**：以 Go `h3ctl kaggle image` 为唯一控制入口，远端采用 **ComfyUI 无头批处理**（`127.0.0.1:8188`，装在 `/kaggle/tmp/`），一套薄 runner 同时覆盖 `zimage`（6B t2i）与 `qwen21t`（20B INT8，t2i + edit 多参考），直接复用仓库 `workflows/*_api.json` 与 Colab 同源权重（`Comfy-Org/*`），不再维护独立手工 Python 模板。
- **新增 · `h3ctl/kaggle_image.go`**：支持 `--profile zimage|qwen21t`、`--mode t2i|edit`、`--ref`（复用 inline/dataset 自动切换）、`--jobs` 批量、自动 timeout、逐条 Dataset 外推、缺失条自动补做与 `--dry-run`。
- **Web Dashboard 打通**：`dashboard.go` + `dashboard.html` 支持 Kaggle 生图 `capability="image"` / `profile` / 尺寸字段、PNG 静帧预览直出（`Still: true`，点开看原图）、能力筛选条与一键复制命令。
- **实机冒烟通过（2026-12-02 · `zimage` × Kaggle T4×2）**：`lucong512/h3img-zimage-smoke2-1202-1829` 全程 6m06s（0.09h GPU 配额，0 CU）；冷启动 164s（ComfyUI 2s + 依赖 26s + 20.69 GB 权重 88s + 启动 48s），首张 1024×1024 耗时 96.32s，**热态 768×1344 耗时 32.04s/张**（~112 张/h）；逐条 Dataset 外推 2–3s 正常。顺手修复 `requirements.txt` 过滤误删 `torchsde` 的坑并补齐 `comfyui.log` 异常输出。
- **双卡双端口并行落地与实测（2026-12-03 · `zimage` × T4×2）**：`h3ctl kaggle image` 新增 `--workers auto|1|2`（双端口 8188/8189 + `LOAD_LOCK` 错峰首载 + 动态队列 + 串行节流 Dataset 外推 + RAM 峰值监控）。6 张图实测（`h3img-zimage-dual6-1202-2154`）6/6 全过、kernel 实跑 492s（0.14h，0 CU）、**peak RAM 27.1 GB / 30 GB**；双卡并发有效吞吐 **~25s/张（~144 张/h，1.28×）**，`auto` 按实测拐点定为 `N ≥ 8` 自动双卡。
- **`image + LoRA` 支持落地与实测（2026-12-03 · `zimage` + 像素风 LoRA）**：`h3ctl kaggle image` 新增可重复 `--lora` 旗标与 `jobs.json` 逐条 `loras` 配置，支持 `hf:` / `ds:` / `https://` / 本地 `.safetensors` 自动打包私有 Kaggle Dataset 四种来源；Cell 2 动态串联 ComfyUI 原生 `LoraLoaderModelOnly`（通吃 `zimage` 与 `qwen21t`）。实机对比冒烟（`h3img-zimage-lora-smoke-1203-0906`，3/3，0.10h，0 CU，**peak RAM 22.6 GB**）：162.2 MB LoRA 下载软链 8s，同 seed 风格迁移 100% 生效，热态加 LoRA **36.1–40.0s/张**。
- **文档同步**：更新 `docs/research/kaggle-image.md`、`docs/data/test-log.md`、`docs/TODO.md`、`docs/CAPABILITIES.md`、`kaggle/README.md` 与示例清单 `kaggle/jobs.image.example.json`。

### 看板能力化（平台 × 能力一以贯之）

- **背景**：能力口径定为「平台（Colab/Kaggle）× 能力（生图/生视频/超分）」；`docs/CAPABILITIES.md` 为单一事实源。数据模型与筛选条先行落地（未提交），本轮补齐观测链的最后一公里。
- **新增 · 生图预览**：Colab 生图产物（png/jpg/webp）经 `/files` 直出为任务卡缩略图（`previewReq.Still`），不再错走 mp4 抽帧链路，也不依赖 ffmpeg；点开看原图。
- **新增 · 超分 before→after**：`h3api.py` 提交时用 ffprobe 探测源分辨率写入 job；引擎 `result.json` 的 probe 回填目标分辨率；看板任务卡渲染 `源尺寸 → 目标尺寸` 与「音轨已回混」，事件流同步该口径。
- **修正 · 帧数口径**：生图/超分不再套视频帧格点（`colabFramesFor` 仅用于 video）。生图按「1 张 + 尺寸」、超分按「源→目标」展示，消除 `完成 · 105f` 这类误导文案。
- **新增 · 能力产出统计**：右栏每平台一张「能力产出」卡，按 `capability` 聚合完成/失败数；规划中的 Kaggle 生图/超分显示「规划中」占位，不造数据。数据全来自 `/api/state`，零新端点。
- **新增 · 一键复制命令**：能力筛选条末尾「复制命令」按钮，按当前平台×能力复制对应 `h3ctl` 命令模板；纯前端剪贴板操作，保持只读铁律。
- **验证**：Go 构建 + `h3api.py` py_compile + 前端 JS 语法校验通过；本地起板确认 `/api/state.capabilities` 六格、页面新元素就位。超分实机 before→after 待 L4/A100 验收。

### 视频超分线（VSR · L4 × SeedVR2 3B FP8 主力定案）

- **新增** `h3ctl upscale`：视频超分唯一用户入口。支持单文件/目录批量、短边分辨率、4n+1 batch、模型/量化切换、VAE tiling、BlockSwap、长视频分块；提交后自动轮询并把产物下载到 `outputs/<name>_<时间戳>/`。
- **新增** `vsr` 档案：`bootstrap_h3.py` 定义 SeedVR2 3B FP8 + 共享 VAE + GGUF Q4 权重与 L4/A100/T4 机型 gate；`colab/vsr_engine.py` 作为 VM 侧正式引擎，跑 SeedVR2 CLI 后用 ffmpeg 无损回混原音轨并用 ffprobe 校验。
- **新增** `h3api.py` `mode=upscale`：豁免 prompt/seconds 生成校验，独立引擎后台执行、`vsr_work/<job>` 落盘 progress/result，产物注册进 ComfyUI/output 复用 `/result` + `/files` 下载链路；看板对 upscale 任务跳过生成帧格点折算。
- **新增** 项目级 agent skill `.workbuddy/skills/h3-vsr/SKILL.md`（历史记录：该文件后于 12-03 合并入 `h3-colab` 单一 skill，原路径已删除）：触发词、机型/参数速查、失败排查；明确 `scripts/vsr_seedvr2_colab.py` 仅为验证脚本，不在新流程调用。
- **文档**：agent-manual / cookbook / 中英 README / docs README / TODO 同步；`scripts/vsr_seedvr2_colab.py` 保留作冒烟验证，不再作为用户入口。
- **实测（2026-12-02，三组完成）**：
  - T4 兼容档：124 帧全片 2× 跑通（GGUF Q4 + BlockSwap16 + 512 tile），1536×896/24fps/124帧 + AAC 回混，8637s（2h24min），CU≈3.37。
  - L4 生产档：25 帧短样本 FP8 跑通（batch9 + 512 tile + BlockSwap16），1536×896/24fps/21帧 + AAC 回混，137s（2m17s），CU≈1.15。不开 tiling 时 VAE decode OOM（19.6/22GiB）。
  - **实验 A · L4 全片**：124 帧全片 FP8 跑通（同 T4 输入文件），1536×896/24fps/**124帧无损** + AAC 回混，589s（9m53s），CU≈0.52。同为 124 帧时 L4/T4 ≈ **14.7×**（整档方案差，非纯 GPU 差）。
  - 新增「对比方法论/可比性契约」：同输入才比总耗时、归一化只作量级参考、画质必须同帧盲测；定义实验 A（全片耗时✅）/B（同模型剥 GPU 差）/C（同帧画质盲测）。数据见 `docs/data/vsr-benchmark.md`。
- **定案（2026-12-03）**：**Colab L4 × SeedVR2 3B FP8 定为视频超分主力方案**（124 帧全片 9m53s / CU≈0.52 / 帧数无损，必带 `--tiled --blocks 16`）；T4 仅兼容兜底。**实验 B/C 取消**——L4 已满足生产需要，14.7× 量级结论足够指导选型，无需拆解 GPU 单项差异或做画质盲测。CAPABILITIES / TODO / 中英 README / research / skill / benchmark 全部同步定案口径。
- **修复（L4 验证全程踩到）**：① `h3ctl loadProfile` 手工会话缺 install/daemon → 补幂等 install 阶段 + `phase_ensure_daemon`（`layers.go`/`bootstrap_h3.py`）；② `h3api.py` 的 `log=open(...)` 覆盖全局 `log()` → `/generate` EOF，改名 `logf`；③ `vsr_engine.py` 的 `run_logged()` 引用裸 `workdir` → NameError 假死，改为传参。新增 `h3ctl upscale --skip-load`（档案已就绪时跳过加载，避免隧道空闲断链）。

## [0.2.1] - 2026-12-02

### 改进：看板历史 run 收敛为独立 `/history` 分页页（主页永远只盯当前在跑的一个）

- **问题**：`/api/state` 的 `kaggle.runs` 每条都被渲染成阶段卡堆在主页，跑的 EP 越多堆得越长。
- **主页**：只渲染 active run（`dashboard_state.json` 对应的最后一个未冻结 run；全部冻结/无 active
  显示空态引导）；标题行右侧新增轻量入口「历史 N 条 →」。
- **`/history` 分页页**：同一 `dashHTML` 客户端路由（服务端两路径返回同一 HTML，前端按
  `location.pathname` 切视图，pushState 无刷新切换、浏览器前进后退可用）。紧凑行列表
  （推送时间 · run 名 · slug · N/M 完成 · 终态 badge 完成/被截断/失败/进行中 · 总耗时），
  每页 10 条，`‹ 2 / 5 ›` 翻页 + 键盘 ←/→；行尾「查看」展开该 run 的分镜卡网格（复用 kagCard
  只读渲染，不触发预览拉取；老 run 的 mp4 不在产物 Dataset 顶层时显示时钟占位）；
  顶部「← 返回看板」；无历史显示空态。数据全部来自现有 `/api/state`，零新后端端点。
- **后端**：run 历史软上限 `dashRunsCap=100`（`dashAssembleRuns` 与 gen 侧 `dashSaveBoardState`
  统一口径，超过丢最旧并注释说明），防 JSON 与 `/api/state` 全量下发无界膨胀。
- **修复**：历史入口链接缺 `id="hist-link"`，`renderKaggle` 写文本时 `getElementById` 返回 null
  抛错被轮询 catch 吞掉 → 整页渲染挂、右上角常显「同步失败」。另：启动日志打印数据目录
  `~/.h3ctl`（state/runs/cache/preview 固定于此，与启动目录无关）。
- **修复**：`dashKaggleLoop` 启动即查首轮——主循环原先是先睡 60s 才轮询，看板启动后已 COMPLETE
  的 run 要干等一分钟仍显示「等待… 0/9」（12/02 EP08 实测）。首轮 reconcile 同步拉 status +
  batch_results + 产物清单 + 配额，终态 run 的 done/failed、条均耗时、预览帧立即落位。

## [0.2.0] - 2026-12-01

### 新增：`h3ctl dashboard` 本地 Web 实时看板（Kaggle + Colab 双线一页看全）

- **形态**：纯 stdlib 零第三方依赖，前端单 HTML `go:embed` 内嵌（按 `原型/h3-dashboard.html` 设计稿实现：
  1440/390 双视口过审计的暗色 token 与组件原样搬运），无构建无 CDN 离线可用；端口 18080 起顺延探测
  （避开 8188/8189 隧道、7860、8080 系），自动开浏览器；**只读**——不碰在途任务、不发写操作。
- **架构**：外部 API 全在后台 goroutine，`/api/state` 只读内存快照（请求路径零外部调用防 429）；
  前端 2s 轮询内存，Colab 进度真实百分比因此能动。Kaggle 轮询 60s 起 + 429 指数退避
  （右栏显示「限流，N 秒后重试」），kernel 终态后降 5min。
- **Kaggle 线**：阶段卡（状态 badge / slug / 已运行 / timeout 上限 / 参考图张数 / N/9 大数字 /
  总进度条 / 均值外推 ETA）；分镜卡 done/running/queued/failed 四态（按 name 对账 batch_results）。
  条内进度平台拿不到（RUNNING 期日志 API 空）——用已完成条目实测 elapsed_s 均值按帧数折算外推，
  「开始生成」标（推算），不伪造条内进度。kernel CANCEL_ACKNOWLEDGED → badge「被截断 · 自动补做中」，
  补做 kernel 推送后以新阶段卡追加（`~/.h3ctl/dashboard_runs.json` run 历史）。
- **Colab 线**：会话卡（隧道 UP / phase badge / 权重 N 份·GB / 已开时长 / GPU 显存负载）+
  生成队列（环形进度 / 名称 / 模式+分辨率+提示词前 40 字 / 百分比条）；多会话扫 `~/.h3ctl/*.tunnel.json`
  （死 pidfile 用 `*.tunnel.log` 痕迹补全标「离线」）；CU 消耗按机型费率×开站时长估算（标注口径）。
- **预览抽帧**：每条完成后自动拉回 mp4（Kaggle 走产物 Dataset 单文件下载 / Colab 走外壳 /files）→
  ffmpeg 抽中段帧（55% 处，`-strict unofficial` 治 ffmpeg 8 mjpeg full-range 拒绝）→
  缓存 `~/.h3ctl/dashboard_preview/`，**不用等全集跑完就能审片**；点开预览帧直接看缓存 mp4。
- **事件流**：右栏随 Tab 切换（`.side-kaggle`/`.side-colab` hidden 互斥）；Kaggle 侧只记可靠事件
  （推送 / kernel 状态 / 完成 / 失败 / 接棒），Colab 侧 /state diff 记 入队/开始生成/完成/失败；
  新事件 300ms 入场动画 + `aria-live="polite"`，上限 50 条。
- **gen 配合**：`kaggle gen` 推送成功后写 `~/.h3ctl/dashboard_state.json`（slug/jobs 元数据/
  timeout/参考图数，剥掉 prompt）+ 追加 `dashboard_runs.json`。


所有显著变更记录于此。格式参考 Keep a Changelog。
## 2026-11-30 Dataset 挂载"失败"真相破案: 路径少一层 datasets/ (CPU 探针实测)

- **现象**: 11/24 三连与 11/25 两次 `--ref-mode dataset` 均 kernel 内 `/kaggle/input/<slug>/` FileNotFoundError; 曾误诊为"分发延迟 14 分钟"并加了 API files 可见性门禁(无效, 该次 files 24 秒即可见仍空挂载)。
- **真相**(11/30 CPU 探针 kernel 实测): CLI 现行挂载布局是 **`/kaggle/input/datasets/<user>/<slug>/`**——多一层 `datasets/`。挂载机制完全正常, 新建 1 分钟的 Dataset 秒挂载; 所有失败均为 h3ctl 拼路径少一层。
- **修复**: kaggleRefsDataset 改写 refs 为 `mountBase(user,slug)=/kaggle/input/datasets/<user>/<slug>/`; 端到端验证 BATCH_RESULT ok=true n_refs=2 ✓。
- **附带**: 新增 `--ref-quality`(默认85)/`--ref-max-side`(默认1024) 旗标——6 张 unique 以上大批次 b64 超 1MB 时降质压入(EP06 实测 q60: 999KB→664KB)。
- **结论**: dataset 模式复活, 大批次参考图不再受 1MB 约束; inline 仍为小批次快捷路径。


## [未发布]

### 修复

- **官方帧格点对齐**：外壳 `frames_for` 旧公式按 4 帧格点取整（历史只跑过恰在格点上的 124 帧所以没暴露），
  算出的 76/92/108 均为非法帧。按官方口径（"5s → 124 frames, 15s → 362 frames"）改为 **17k+5 向上取整**
  （73…362 帧 = 3.04…15.08s），3~15s 全范围验证精确命中

### 新增

- **长镜头实测通过**：>124 帧在 Colab ComfyUI 栈首次验证（最长 311 帧 @768×1344，无 OOM）；竖屏 9:16
  长镜头数据入册（384×704 草稿档 39–90s/条、768×1344 HD 档 3.5–8min/条）
- **ref2v 第三参考槽**：turbo/pika 模板 `max_refs` 2→3；外壳动态整形（单参考自动拆孤儿 LoadImage，第三参考
  动态挂节点接入 `ref_images`），三条 3 参考场次一次通过
- **seconds 下限 4→3**（h3api + `h3ctl gen --seconds` 帮助文本）
- agent-manual 新增「ref2v 人物一致性实操」节：服装逐件写死颜色 / 背景对不上就写暗场 / 远景人脸用 768 档 /
  道具朝向显式锁 / 同 seed 换分辨率=新 take（短剧《守夜人法则》EP01 九条长场次四轮验收沉淀，数据见 test-log）

## [未发布 · kaggle 分支]

### 新增（Kaggle T4×2 H3 批处理线）

- **`h3ctl kaggle` 命令族**：gen（组 notebook→push→轮询→自动拉产物）/ status / logs（JSON 解码）/
  output / quota / list。引擎与 notebook 模板入仓 `kaggle/{engine,notebook,jobs.example.json,README.md}`
- 推理 = **Wan2GP 张量并行**（非 ComfyUI；fork 自 AIQUEST Academy T4×2 notebook，去 Gradio/隧道改
  Commit 批处理），权重与 Colab 同源（Comfy-Org INT8）；变体 fused=Ref2VA（≤3 参考图，对应 ref2v）
- **首测通（2026-11-23）**：下载 39GB 2m44s（236MB/s）+ 加载 195s + **352×640·73帧·4步 = 60s/条**，
  零 CU（45h GPU 时/周配额，账号仅 T4×2）；画质/内搭三黑/提示词透传全部生效，带 32kHz 立体声
- **平台坑固化（11/24 更新）**：`--timeout` 是 **kernel 执行时长上限**而非调度参数——不足被平台
  SIGKILL（exit 137，已落盘条目不丢），h3ctl 缺省按任务量自动估算（420+300s 固定 + 每条
  150+帧数×2.2s×分辨率系数）；**长 timeout 不影响调度**（5508s 也是 61 秒开跑）。并发批会话上限 2；
  output 拉取 429 退避；RUNNING 期 logs 返回空；需 enable_internet；**notebook 源文件上限 1MB**
  （超限=无提示 400，h3ctl 组装后 >950KB 主动报错）
- 参考图 **base64 内联进 notebook**（弃用 Dataset 注入——dataset_sources 填对仍不挂载 /kaggle/input，
  三连实测；内联前压缩至长边 1024 JPEG，Qwen3-VL 编码前本就 resize 视觉无损）；
  时长为固定 8 档（非任意 17k+5 格点），非精确档自动就近并警告；引擎对小数 duration 剥尾零
- **逐条外推**：每条 BATCH_RESULT 后 kernel 自动推 `out-<kernel名>` Dataset 新 version（kernel 自带
  凭据，dir_mode=skip 增量），RUNNING 期即可增量拉取；gen 时自动预建该 Dataset
- **EP02 全集实战（2026-11-24）**：`--jobs` 批量（含 prompt_file 展开）单 kernel 连跑 7 条 1h26m；
  480p 竖屏 10s 档 ≈613-664s/条、12s 档 980s、8s 档 352s；**E01–E09 全集交付**
  （AIDuanJu `out/ep02/video/E0X-kaggle-480p.mp4`，抽帧验收三角色/道具/双场景一致性全命中）

## [0.1.2] - 2026-11-22

> 生图便宜档复活：**z-image-turbo（× T4）与 qwen-image-2.1-turbo（× L4）按 ComfyUI 官方教程接入**
> ——生图单条成本降至 ~0.01-0.02 CU（A100 生图的 1/5、A100 视频的 1/10~1/20），且不占 A100；
> 附带 h3ctl 传输层硬化（多会话并行 + exec 自动重试）。全部数据见 docs/data/test-log.md。

### 站点矩阵（生图便宜档按官方教程复活）

- **qwen21t**（L4 默认）：Qwen-Image-2.1-Turbo 20B int8 + qwen3vl_8b TE + 2.1 VAE；8步 euler +
  ManualSigmas（官方 9 值）+ cfg1；t2i 任意尺寸（原生 2K）+ edit（`<image1>` 参考槽，latent 跟随
  image_1 原尺寸）；**实测 21s/条（含冷装载）≈ 0.01 CU，中文文字渲染零错字**
- **zimage**（T4 默认）：Z-Image-Turbo 6B bf16 + qwen_3_4b(lumina2) + ae VAE；8步 cfg1
  res_multistep + AuraFlow shift3；**实测热 53s/条 ≈ 0.02 CU**（官方口径 16GB 可跑 T4）
- 新模板 workflows/{qwen21t_t2i,qwen21t_edit,zimage_t2i}_api.json（官方模板对齐，ManualSigmas
  用 SamplerCustomAdvanced 链 faithful 还原）
- **qwen21t 进阶四能力实测**：透明抠图（edit+remove background → RGBA PNG，VAE 原生 4 通道）✓、
  多参考合成（edit 双 --ref：image_1=画布/image_2=材料，`<image2>` 引用）⚠️ **用户裁决脸部未还原**
  （衣着/构图 ✓；调优抓手=resolution 像素预算 0/2048 与 PE 增强器，均未接线，见 test-log）、
  局部编辑标记式（画布带颜色标记+提示词点名颜色，标记外零扰动）✓、t2i 直接透明生成 ✓；
  edit 契约扩至 2 参（gen --ref 可重复，客户端 ≤2 校验），外壳新增**声明式缺参断链**（optional：
  单参考时自动拆 image_2 支路防孤儿 LoadImage 炸图）
- **双 VM 并行实证**（L4+T4 同时在线）：`vm/up/tunnel --port/--comfy-port` 错开本地隧道端口
  （转发语义=本地可变→远端固定 8188/8189）；gen --port <本地端口>

### h3ctl 传输层硬化（L4 桥接不稳实测驱动）

- colab exec 统一 3 连试（10s 退避）+ `--timeout` 与本地 ctx 同步给足（CLI 默认 30s 静默杀曾致
  20GB 下载启动窗口被误杀）
- load 重启指令 3 连试（防 config 已换但旧外壳仍持旧模板表的静默丢失）
- gen：mode 帮助补 edit + 客户端 edit 校验（--ref 必填）
- 生图档机型互通：T4/L4 皆放行（A100 警告 3× 浪费）；qwen21t 显存 <22GB 软提醒（权重流送变慢）

## [0.1.1] - 2026-11-22

> 内部开发线 v0.3 / v0.4 合入（分支 v0.3 · commits 737d09b..本版）。视频三模式 + 生图 + 编辑全通。

### 架构（v0.4 官方对齐 · 三层）

- **三层架构**：VM 生命周期 / 方案按需加载 / 生成 各自独立——`h3ctl vm`（裸 VM profile=none）、
  `h3ctl load`（HF 增量只拉缺失 + symlink + ComfyUI 重扫 + 外壳换模板表）、`h3ctl gen`（契约不变）；
  `h3ctl up` = vm+load 糖。热切换实测 1m39s（增量 24GB），全新冷启动 ~13min
- **站点矩阵 v0.4**：官方三教程（minimax-h3-native/fastvideo/pika-h3-flex）逐文件对齐——
  共享底座（TE+双VAE int8）+ 双底模（fl2va/ref2va pruned INT8）+ LoRA 抽屉（官方 turbo 3 件 + Pika 2 件）
  + 生图配方 h3image（TE 与视频栈同文件，共享省 ~25GB）；移除 h3video(FastH3 v2)/h3pdd(PDD)；
  **默认档案 h3pika**；机型×档案 gate 硬校验（A100-40GB 为 D1' 实测生产机，门槛 34GB）
- **配方机制**：`spec.recipe` → 模板表键 `mode@recipe`（同档案多 LoRA/采样变体，零下载切换）
- **新契约 mode=t2i / edit**：生图 6步 CFG-free 免 LoRA；编辑同 checkpoint（参考图入 conditioning，
  源图先压 ~1024——16MP 原生画布编辑在 40GB 卡十分钟级）

### h3ctl（Go 控制端 v0.1.1）

- 命令：stations/up/status/tunnel/gen/down/switch/load/loaded/logs；单二进制纯 stdlib
- 日志体系：模块化分级（中文+emoji）、colab 长命令 15s 心跳、轮询心跳前置、VM 权重下载 20s 落盘进度、
  `logs` 命令 VM 五日志直出（--follow 增量）
- 守卫三件套：guardPositional（Go flag 位置参数陷阱）/validSession/--dry-run；建 VM 503 自动重试+--wait 抢位
- 隧道 pidfile 管理（单会话双 -L 8188+8189）；**控制台由 ComfyUI 原生界面透传替代**（serve 命令与原型页移除）

### 外壳 h3api

- 按档案选模板表 + recipe 键 + t2i/edit 契约；inject 对未暴露参数容错
- **poll 线程异常保护 + 僵尸 running 20min 兜底**（ComfyUI 重启窗口内查询失败曾致线程静默死亡，
  所有 job 永远 queued 收不到结果——实测踩中后修复）

### 实测数据（docs/test-log.md · A100-40GB · 热跑口径）

- **视频路由终表**：t2v pika 102s ⭐ / fl2v 官方 turbo4 768p 92s ⭐ / ref2v pika 107s ⭐（turbo4 134s ≈ PDD 131s 打平，
  4 步省不回 ~84s 参考开销墙）
- **生图**：t2i 1024² 95s（6步免 LoRA）/ 编辑 16s（缓存命中）；文生图+编辑+16 参考能力确认
- 成本：热跑 0.14-0.20 CU/条；全新冷启动 ~1.2 CU；换配方 ~0.1 CU
- 量产验证：素材清单 9 条 pika t2v 一批 18 分钟（续跑稳定 1m47s/条）

### 整理（用户指令：全项目重新整理）

- **docs 分文件夹**：`guides/`（agent-manual/manual）、`data/`（test-log/cost/credits/setup-log）、
  `archive/`（qwen21t 报告）+ `docs/README.md` 索引
- **异家族生图线退役待重做**（用户拍板，统一走 H3 生图 h3image）：qwen21t×5+zimage×1 模板归档
  `workflows/archived/`，stations/h3_up/README 引用同步，bootstrap 档案定义保留（复活即用），
  samples 异家族样片删除
- workflows 清死文件；colab/scripts 退役代码归档（各自 archived/ 带说明）；samples 重建为 v0.4 产出

### 移除

- FastH3 v2 / PDD 全套（档案/模板/文档引用）；`docs/` 旧调研与规划 6 篇（panel-design/research×3/
  plan-nocomfy/plan-qwen21t/test-report——git 历史留存）；`原型/H3控制台.html`；`h3ctl serve`+console.html


## [0.2.1] - 2026-11-21（未发布 · 内部迭代，tag 已撤——该线 qwen21t 已于 0.1.1 退役待重做）

新增 **Qwen-Image-2.1-Turbo 生图编辑档案**（`qwen21t`），三模型多档架构成型。

### 新增

- **`qwen21t` 权重档案**：Qwen-Image-2.1-Turbo INT8 convrot（7.26GB DiT）+ qwen3vl_8b INT8 编码器（9.35GB）+ VAE（0.68GB），单仓库 Comfy-Org 重打包
  - `workflows/qwen21t_t2i_api.json`：`TextEncodeQwenImage21` 双输出（正/负条件一次编码）+ `images` autogrow 参考图入口（16 张）
  - **L4 生产机型实测**：首张 32s（含全量装载）/ 续出 **16s** / **原生 2K 42s**；单张 ≈ 0.0074 CU ≈ **¥0.005（比 API 便宜 20×）**
  - T4 对照实测：69s/张 ¥0.016（可跑但显存满载触发权重流送，慢 4.3×）
  - **图生图三形态全部验证**：指令编辑（CFG3 甜点档）、指哪改哪（颜色标记+CFG1 结构化指代）、参考图合成（人物+场景 `<image1>/<image2>`，16s 电影级）
  - **原生 RGBA 验证**：VAE 四通道直出（T2I 透明背景 16s / 改图抠图 11s）；`EmptyQwenImageLayeredLatentImage` 属于配套分层模型而非 2.1 路径（坑⑲认知修正）
  - 专门测试报告 `docs/test-report-qwen21t.md`（对比表 + 每案例配方）
  - 样例库 `samples/qwen21t/` 按场景分目录（t2i/edit/mask_edit/compose/rgba），img2img 案例均含原图，逐案例可复现
- **bootstrap 多仓库 HF 兜底**：`hf` 支持单仓库或 `[(repo, patterns), …]` 列表
- **守护循环防误杀**（坑⑰）：健康检查 60s 超时 + 连续 2 次失败才重启 + 重启后 90s 装载宽限（此前模型装载期被 3s 检查误杀 8 轮）
- **classify 规范子目录优先**（坑⑱）：HF 仓库自带 `diffusion_models/` 等子目录时直接采信，不再被 `qwen` 等关键字把 DiT 误归 text_encoders
- **样片** `samples/qwen21t/`（T4/L4/中文海报/2K 四张含复现参数）

### 选型记录

- Uncensored 调研结论：DiT 级真去审核（Noct-Q V4 25 步 / chatrlabs 35 步）只存在于基础版血统；
  AtomicChat "Turbo-Uncensored" 仅改文本编码器，实测 45 敏感提示词图像零变化 → **官方 Turbo INT8 即其功能等价物**（Noct-Q 曾实测 T4 712s/张贵过 API，弃）

### 移除

- **Google Drive 整体移除**：权重源改为 HF 优先（CDN 全区 52~156MB/s，实测远超跨区 GCS 13~25MB/s）+ GCS 兜底；
  产出本地即时下载。收益：冷启动免授权弹窗免挂载（根除 drivemount 挂死，坑㉑类故障清零），
  启动序列 6→5 步；代价：产出仅本地（用户目录有 iCloud 同步）

## [0.2.0] - 2026-11-21（未发布 · 内部迭代，tag 已撤）

管线从"H3 视频专用"升级为**多模型档案架构**，新增 AI 生图能力（Z-Image-Turbo @ T4）。

### 新增

- **权重档案机制**（`bootstrap_h3.py` `MODEL_PROFILES`）：`config.json` 的 `weights_profile` 决定拉哪套权重、放哪个子目录；视频 `h3video` 与生图 `zimage` 互不干扰，后续加模型（如 H3-Image）只需新增档案
- **Z-Image-Turbo 生图全链路**（阿里通义 6B，Apache-2.0 可商用，8 步无 CFG）
  - `workflows/zimage_t2i_api.json`（CLIPLoader type=lumina2 + ModelSamplingAuraFlow shift=3 + res_multistep/simple）
  - T4 实测：首张 127s（含模型加载）/ 续出 **61s/张**；中英文字渲染验证通过（海报级）
  - 权重 20.7GB 三级源齐备：HF 拉取 5.4 分钟 → Drive 回写 → **GCS 种子完成**（CPU 会话 0.08 CU/h 上传 9 分钟 @37MB/s，匿名 200 验证通过，冷启动预期 ~4 分钟）
- **机型参数化**：`h3_up.sh` 支持 `MACHINE=T4/L4`（T4 实测 1.15 CU/h，生图不必动 A100）与 `WEIGHTS=zimage`
- **生图样片与文档**：`samples/zimage/`（宇航猫 + 中文海报两张，含可复现参数）、生图选型调研 `docs/research-image.md`、**成本对比** `docs/cost-analysis.md`（自托管 vs API：视频 ~1/12、生图 ~1/7）

### 修复

- 坑⑯：HF 快照保留仓库 `split_files/` 目录层级 → symlink 带前缀导致 ComfyUI 找不到模型；现在 symlink 时自动剥前缀，三源（GCS/Drive/HF）文件名归一
- `gcs_setup.py` 支持外部 `upload_spec.json` 覆盖上传源（为任意权重档案做 GCS 种子）

### 实测指标（Z-Image @ T4）

| 指标 | 数值 |
|---|---|
| 出图（首张 / 续出） | 127 s / **61 s** |
| T4 费率 | 1.15 CU/h（本次全流程验证共 0.35 CU） |
| 权重拉取 | 19.3GB @ ~52MB/s（HF 源，5.4 分钟） |
| 冷启动（分配→就绪） | ~9.5 分钟（含 Drive 回写 3.3 分钟） |

## [0.1.0] - 2026-11-21

首个可用版本：在 Google Colab（AI Pro）上运行 MiniMax H3 视频生成的完整生产管线。

### 新增

- **三种生成模式全部验证通过**
  - T2V 文生视频（`workflows/t2v_api.json`）
  - FL2VA 首尾帧（`workflows/fl2v_api.json`，AI 生成静帧 → 连贯过渡视频）
  - Ref2VA 全能参考（`workflows/ref2v_api.json`，多参考图 autogrow 注入，首发即中）
- **一键运维脚本**（`scripts/`）
  - `h3_up.sh`：拉起工作站（标准 A100 默认，HIGHMEM=1 切 80GB；EXPOSE=cloudflared 备用出口）
  - `h3_up_wait.sh`：高峰期 A100 抢位循环（坑⑮：高峰 503 是容量问题）
  - `h3_tunnel.sh`：SSH 隧道（公钥经 X-Colab-Ssh-Pubkey 注册，root + 私钥）
  - `h3_generate.py`：出片客户端（`--set 节点.键=值` 注入 / 队列 / 轮询 / 自动下载）
  - `h3_status.sh` / `h3_usage.sh` / `h3_down.sh`
- **权重三级源**（`colab/bootstrap_h3.py` 自动选择，均断点续传）
  - GCS 公开读桶（实测 121MB/s 跨区，冷启动拉取 4~8 分钟，并行下载）
  - Google Drive（并行 rsync + append-verify）
  - HuggingFace（`allow_patterns` 限定 4 文件）
- **fire-and-poll 引导架构**：colab-cli exec 长阻塞必断连（坑⑩），重活全在 VM 后台线程，exec 只提交/轮询
- **产出自动归档**：VM 守护循环每 60s 回写 Drive；出片脚本即时下载本地
- **Google Drive 权重持久化 + GCS 加速**（`colab/gcs_setup.py`、`download_to_drive.py`）
- **交接文档全套**：`docs/manual.md`（使用手册）、`test-report.md`（实测数据）、`setup-log.md`（坑①-⑮）、`research.md`、`credits.md`（引用全景）、`agent-manual.md`
- **开源脚手架**：LICENSE（Apache-2.0，不含权重）、`.gitignore`、`samples/`（可复现样片）

### 实测指标

| 指标 | 数值 |
|---|---|
| 出片（会话内首条 / 续出） | 3.5 min / ~2.9 min |
| 冷启动（分配→就绪，GCS 源） | ~13 min（setup 本体 8.5 min） |
| 权重拉取 | 55.08GB @ ~121MB/s |
| 单条成本 | ~0.3 CU（标准 A100）/ ~0.5 CU（High-RAM） |

### 已知限制

- 2K 再生成与 Context-IR 未开源（仅 MiniMax 官方 API）
- 标准 A100 高峰期容量不足（503），需抢位或降级 High-RAM
- Colab 会话最长 24h、闲置 ~180 分钟回收 → 批次制工作
- 每个 VM 的 Drive 授权页会弹一次（自动完成，Google 侧同意已记住）
- NVFP4 量化仅限 Blackwell 机型；本管线 INT8 面向 Ampere（A100）
