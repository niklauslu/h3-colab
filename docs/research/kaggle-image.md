# Kaggle 生图线技术方案（h3ctl Go + ComfyUI 无头批处理）

> 更新日期：2026-12-02 · 状态：**`zimage` 实机冒烟通过**（单卡热态 **32.04s/张**，零 CU）；`qwen21t` 待实机冒烟
> 目标：短剧设定板 / 分镜首帧 / 角色多视角 / 局部编辑，在 Kaggle T4×2 批量出图（零 CU，45h GPU/周配额）。

## 0. 核心决策

| 决策点 | 结论 | 关键理由 |
|---|---|---|
| **控制入口** | **Go `h3ctl kaggle image` 一等公民**，不维护手工 Python 模板 | 本地编排、参数校验、参考图注入、`.ipynb` 组装、push/轮询/补做/回收与看板全部收口在 `h3ctl`；远端仅由 Go 动态生成极薄执行载荷 |
| **执行引擎** | **ComfyUI 无头批处理**（本地 `127.0.0.1:8188`，无隧道/无 Gradio） | 一套极薄 runner 同时覆盖 `zimage`（6B）与 `qwen21t`（20B INT8，含 t2i / 多参考 / 局部编辑 / 中文文字 / RGBA），直接复用仓库已验证的 `runtime/workflows/*_api.json` 与 Colab 同源权重，免去每模型手写一套 Diffusers 引擎 |
| **权重与磁盘** | `Comfy-Org/z_image_turbo` & `Comfy-Org/Qwen-Image-2.1`，放 `/kaggle/tmp/` | 与 Colab `bootstrap_h3.py` 完全同源；ComfyUI 仓库与权重全落 `/kaggle/tmp`（并支持复用挂载 Dataset），避免触发 `/kaggle/working` 20GB 输出上限 |
| **双卡策略** | 支持 `--workers auto\|1\|2`（双端口 8188/8189 + 错峰首载锁）；`auto` 在 `zimage` 且 **N ≥ 8** 时自动启双卡 | 实测双卡 `peak RAM 27.1GB/30GB` 零 OOM；因共享 PCIe/RAM 换入换出，单卡热态 32s → 双卡并发有效 ~25s/张（~144 张/h，1.28×），小批走单卡、大批（≥8）走双卡最优 |
| **Web Dashboard** | 同步打通 `dashboard.go` / `dashboard.html` | Kaggle 生图任务带 `capability="image"`、`profile`、`width`/`height`，产物 PNG 直出缩略图（`Still: true`，不走 ffmpeg），支持能力筛选、尺寸文案和一键复制命令 |

## 1. 为什么不用独立的 Diffusers Python 脚本

1. **避免旧脚本工作流回潮**：项目本地控制面已统一到 Go `h3ctl`，再维护手工修改 `image_step1/2.py` + `run_zimage_batch.py` 会制造两套入口。
2. **算总账选 ComfyUI**：
   - `z-image-turbo` 单独看 Diffusers 更轻，但短剧主力还强依赖 `qwen-image-2.1-turbo`（中文文字零错字、透明 RGBA、多参考、标记式局部编辑）。
   - `qwen21t` 是 20B 模型，T4 15GB 显存跑 Diffusers bf16 极易 OOM，而 ComfyUI 官方仓库直接提供 **INT8 convrot** 权重与原生显存分片流送，且仓库里已有现成验证过的 `workflows/zimage_t2i_api.json`、`workflows/qwen21t_t2i_api.json`、`workflows/qwen21t_edit_api.json`。
   - Kaggle 内部起无头 ComfyUI（`--listen 127.0.0.1 --port 8188 --disable-auto-launch`）冷启动多 ~30–60s，批量跑 10–50 张图时摊薄可忽略。

## 2. 架构与数据流

```
h3ctl kaggle image --profile zimage|qwen21t [--mode t2i|edit] [--jobs jobs.image.json]
   │
   ├─ 1. Go 校验参数 / 展开 prompt_file / 处理参考图（auto: inline b64 或 Dataset 挂载）
   ├─ 2. Go 读取仓库 workflows/*_api.json，组装 2-cell .ipynb（<1MB 门禁）
   │      ├─ Cell 1: 浅克隆 ComfyUI 到 /kaggle/tmp/ComfyUI，装依赖（保留 Kaggle CUDA PyTorch），并行拉权重并软链
   │      └─ Cell 2: 起无头 ComfyUI (127.0.0.1:8188) → 逐条注入节点 → /prompt → 落 /kaggle/working/outputs/<name>_seed<seed>.png + BATCH_RESULT + 逐条推 Dataset
   ├─ 3. Go 预建产物 Dataset → push → 写 ~/.h3ctl/dashboard_state.json(capability=image) → 轮询终态 → 拉产物 → 缺失条自动补做
   └─ 4. h3ctl dashboard 实时展示阶段卡、PNG 静帧缩略图（点开看原图）、事件流与能力产出统计
```

## 3. CLI 用法

```bash
# 单张文生图（zimage，便宜快）
h3ctl kaggle image --profile zimage --name demo --prompt "a red panda, studio light" --seed 42

# 竖屏分镜首帧（qwen21t，中文文字强）
h3ctl kaggle image --profile qwen21t --name shot01 --prompt-file prompt.txt --width 768 --height 1344

# 图生图 / 局部编辑（qwen21t，最多 2 张 --ref：第 1 张画布，第 2 张材料）
h3ctl kaggle image --profile qwen21t --mode edit --name edit01 --ref canvas.png --ref mat.png --prompt "..."

# 批量清单（--workers auto 在 zimage 且 N ≥ 8 时自动启双卡，也可手动 --workers 1|2）
h3ctl kaggle image --profile zimage --jobs runtime/kaggle/jobs.image.example.json --workers auto --dry-run
```

## 4. 实机冒烟数据（2026-12-02 · `zimage` × Kaggle T4×2）

- **Kernel**：`lucong512/h3img-zimage-smoke2-1202-1829`（单卡 `CUDA_VISIBLE_DEVICES=0`，8 步 `res_multistep` + `AuraFlow shift=3`）
- **端到端总耗时**：**6m06s**（18:29:24 推送 → 18:30:25 RUNNING → 18:35:29 COMPLETE；kernel 实跑 315s）
- **GPU 配额消耗**：`7.19h → 7.28h` = **0.09h**（~5.4 分钟，**0 CU**）
- **分阶段实测**：

| 阶段 | 实测耗时 | 说明 |
|---|---|---|
| ComfyUI 浅克隆（`/kaggle/tmp/ComfyUI`） | **2s** | 不占 `/kaggle/working` |
| pip 依赖安装（保留 Kaggle CUDA PyTorch） | **26s** | 需精确过滤 `torch/torchvision/torchaudio`，不能误删 `torchsde` |
| 并行拉取权重（`Comfy-Org/z_image_turbo`，20.69 GB） | **88s** | DiT 12.31 GB + Qwen3-4B TE 8.04 GB + VAE 0.34 GB（~235 MB/s，`/kaggle/tmp` 空余 2491.9 GB） |
| 无头 ComfyUI 启动就绪（`127.0.0.1:8188`） | **48s** | 总冷启动 **164s（2m44s）** |
| 第 1 张 `char_sheet_01`（1024×1024，seed 42，冷态含装载） | **96.32s** | 939 KB PNG；三视图角色设定板，一致性和光影达标 |
| 第 2 张 `shot_e01_first`（768×1344，seed 101，热态） | **32.04s** | 1.25 MB PNG；9:16 江南雨夜首帧，中文提示词准确还原 |
| 逐条外推 Dataset（`out-h3img-zimage-smoke2-1202-1829`） | **~2–3s/条** | 后台自动推送 PNG + `batch_results.json`，看板可实时拉图 |

- **批量产能与成本账（基于实测 32.04s/张热态）**：
  - 单卡热态吞吐：**~112 张/小时**（比 Colab T4 实测 ~53s/张更快，且 **0 CU**）。
  - 单批 20 张预计 ~14.4 分钟（~0.24h 配额）；单批 50 张预计 ~30.3 分钟（~0.51h 配额）。
  - 45h/周免费配额按单批 50 张算，单卡每周可产 **~4,400 张图**（对比 Colab `zimage` 0.02 CU/张约省 **88 CU/周**）；后续开 T4×2 双端口并行后产能可再翻倍。

- **实机踩坑记录**：
  - 首轮冒烟（`h3img-zimage-smoke-1202-1631`）因 `startswith("torch")` 过滤误删 `torchsde` 导致 ComfyUI `rc=1`；已改为正则精确匹配包名，并在 `_wait_comfy` 异常退出时打印 `comfyui.log` 尾部。

- **双卡双端口实测（2026-12-03 · `lucong512/h3img-zimage-dual6-1202-2154` · 6 张 · `--workers 2`）**：
  - 全程 kernel 实跑 **492s（8m12s）**，GPU 配额 `7.28h → 7.42h` = **0.14h**（0 CU），**6/6 全部通过**。
  - **主机峰值 RAM**：**27.1 GB / 30 GB**（靠 `LOAD_LOCK` 错峰首载避开了双卡同时读 20GB 权重的 OOM 风险）。
  - **并发实测与瓶颈**：两卡同时启动就绪仅 42s；但因单卡 15GB VRAM 无法同时常驻 8GB Qwen3-4B TE + 12.3GB DiT，并发时两卡共享 CPU RAM/PCIe 换入换出，单卡热态耗时从 32s 变为 **48–52s**，双卡合算有效吞吐 **~25s/张（~144 张/小时，实际提速 1.28×）**。
  - **分工记录**：GPU 0 跑 4 张（94.1s 冷 → 34.0s / 58.1s / 52.1s），GPU 1 跑 2 张（118.5s 错峰冷 → 48.1s）；纯生图墙钟 260s（vs 单卡 6 张估 256s）。
  - **结论**：因第 2 卡有 ~118s 冷载开销，**N < 8 张走单卡（`--workers 1`）更快且 RAM 余量大；N ≥ 8 张走双卡（`--workers 2`）反超**（50 张单卡 ~27.7min vs 双卡 ~23.5min）。`--workers auto` 已按 `N ≥ 8` 自动切换。

- **`zimage + LoRA` 实测（2026-12-03 · `lucong512/h3img-zimage-lora-smoke-1203-0906` · 3 张 · `--workers 1`）**：
  - **实现机制**：Cell 1 并行把去重后的 LoRA 落盘/软链至 `/kaggle/tmp/ComfyUI/models/loras/`，支持四种来源：`hf:owner/repo:file`、`ds:user/slug:file`（私有角色 LoRA 主力，走 `dataset_sources` 零下载挂载）、`https://...`、以及本地 `.safetensors`（自动打包上传私有 Kaggle Dataset）。Cell 2 的 `_build_workflow()` 按顺序动态串联 ComfyUI 原生 `LoraLoaderModelOnly` 节点并接管节点 `"1"`（`UNETLoader`）的下游 `model` 连线，同时通吃 `zimage` 与 `qwen21t` 且支持单条 `loras: []` 显式关闭对比。
  - **实测样本**：Apache-2.0 公开风格 LoRA `tarn59/pixel_art_style_lora_z_image_turbo`（`pixel_art_style_z_image_turbo.safetensors`，162.2 MB），同 seed=42 对比无 LoRA vs `@0.85`，加测 9:16 竖屏 `@1.0`。
  - **全程**：排队 1m01s，墙钟 7m08s（kernel 实跑 367s），GPU 配额 `7.42h → 7.52h` = **0.10h**（0 CU），**3/3 全过**，**主机峰值 RAM 22.6 GB / 30 GB**。
  - **明细**：冷启动 158s（含 162.2 MB LoRA 下载软链仅 **8s**）；`base_no_lora`（1024×1024 冷态首载）**100.21s**（1.32 MB）；`pixel_lora_085`（同 seed 首次加载并 patch LoRA）**40.0s**（0.95 MB）；`pixel_lora_10_916`（768×1344 热态复用 LoRA 换强度）**36.1s**（1.10 MB）。
  - **视觉验收**：同 seed=42 下原图呈电影写实古装，挂载 LoRA 后完整转为 16-bit 像素风，风格迁移 100% 生效；热态叠加 LoRA 仅比纯基模（32.0s）多 ~4–8s。
  - **精选样图归档**：三轮实测代表样图已收归 [`samples/kaggle-zimage/`](../../samples/kaggle-zimage/)（索引见 [`samples/README.md`](../../samples/README.md)）。

- **`qwen21t` T4×2 跨卡全常驻实测（2026-12-03 · `lucong512/h3img-qwen21t-smoke4-1203-1407` · 4 场景）**：
  - **跨卡拆分机制**：`qwen21t` INT8 权重总计 **17.29 GB**（DiT 7.26 GB + Qwen3-VL-8B TE 9.35 GB + VAE 0.68 GB）。Cell 1 自动浅克隆 `pollockjj/ComfyUI-MultiGPU`（~1s），Cell 2 检测到双卡时以 `CUDA_VISIBLE_DEVICES=0,1` 启动单实例，动态将 `UNETLoader → cuda:0`、`CLIPLoader + VAELoader → cuda:1`，实现 **GPU 0（7.26 GB）+ GPU 1（10.03 GB）双卡全常驻零 offload**。
  - **实测数据**：冷启动 213s（含 17.29 GB 下载 145s），实跑 472s（7m52s），GPU 配额 `7.52h → 7.65h` = **0.13h（0 CU）**，**4/4 全过**，**peak RAM 25.3 GB / 30 GB**。
  - **四场景耗时与验收**：中文海报 `qwen_t2i_poster`（冷态 **70.1s**，零错字）、原生透明 `qwen_t2i_rgba`（热态 **26.0s ⭐ / ~138 张/h**，实测 `74.4%` 真 RGBA Alpha）、单图换景 `qwen_edit_scene`（**52.4s**）、双图多参考合成 `qwen_ref_compose`（**96.1s**，768×1344）。样图归档 [`samples/kaggle-qwen21t/`](../../samples/kaggle-qwen21t/)。

## 5. 后续步骤

1. **短剧生产接入**：EP02+ 设定板 / 分镜首帧批量出图（`zimage` LoRA 批量 + `qwen21t` 中文海报/多参考合成/透明素材 + `--upscale 2x` 高清交付）。
