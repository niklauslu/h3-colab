# Kaggle 生图线技术方案（h3ctl Go + ComfyUI 无头批处理）

> 更新日期：2026-12-02 · 状态：Go `h3ctl kaggle image` 与 Web Dashboard 已落地，待 Kaggle T4 实机冒烟
> 目标：短剧设定板 / 分镜首帧 / 角色多视角 / 局部编辑，在 Kaggle T4×2 批量出图（零 CU，45h GPU/周配额）。

## 0. 核心决策

| 决策点 | 结论 | 关键理由 |
|---|---|---|
| **控制入口** | **Go `h3ctl kaggle image` 一等公民**，不维护手工 Python 模板 | 本地编排、参数校验、参考图注入、`.ipynb` 组装、push/轮询/补做/回收与看板全部收口在 `h3ctl`；远端仅由 Go 动态生成极薄执行载荷 |
| **执行引擎** | **ComfyUI 无头批处理**（本地 `127.0.0.1:8188`，无隧道/无 Gradio） | 一套极薄 runner 同时覆盖 `zimage`（6B）与 `qwen21t`（20B INT8，含 t2i / 多参考 / 局部编辑 / 中文文字 / RGBA），直接复用仓库已验证的 `workflows/*_api.json` 与 Colab 同源权重，免去每模型手写一套 Diffusers 引擎 |
| **权重与磁盘** | `Comfy-Org/z_image_turbo` & `Comfy-Org/Qwen-Image-2.1`，放 `/kaggle/tmp/` | 与 Colab `bootstrap_h3.py` 完全同源；ComfyUI 仓库与权重全落 `/kaggle/tmp`（并支持复用挂载 Dataset），避免触发 `/kaggle/working` 20GB 输出上限 |
| **双卡策略** | 第一版单卡（`CUDA_VISIBLE_DEVICES=0`）；后续扩展双端口（8188/8189）分片并行 | `zimage` 6B 单卡 T4 已在 Colab 实测通过（53s/张）；`qwen21t` 20B INT8 依赖 ComfyUI 原生显存流送；双卡并行只需起两个本地 ComfyUI 实例按 jobs 分片 |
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

# 批量清单 + dry-run 检查
h3ctl kaggle image --profile zimage --jobs kaggle/jobs.image.example.json --dry-run
```

## 4. 验收与后续步骤

1. **已完成（代码级）**：`h3ctl/kaggle_image.go`、`h3ctl/dashboard.go`、`h3ctl/dashboard.html` 全部落地，编译与 `--dry-run`（含生成的 Python cell 语法检查）通过。
2. **待实机冒烟**：在 Kaggle T4×2 上分别跑 `zimage` 和 `qwen21t`（t2i + edit），记录冷启动耗时、单张耗时、峰值显存与中文文字/编辑质量，并与 Colab（0.01–0.02 CU/张）做成本账对比。
3. **后续优化**：T4×2 双卡双端口（8188/8189）分片并行、权重 Dataset 持久化复用。
