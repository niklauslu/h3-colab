# 命令食谱 · Cookbook

> `h3ctl gen` 全场景命令参考（人类视角的完整目录）。当前契约的唯一事实源是外壳 `runtime/colab/h3api.py` TEMPLATES；
> agent 日常一句话指令模板见 [`agent-manual.md`](agent-manual.md)；Kaggle 线详见 [`../../runtime/kaggle/README.md`](../../runtime/kaggle/README.md)。
> 最后更新：2026-12-04 · 对应 h3ctl v0.3.5

## 口播数字人（Avatar · h3ctl gen --mode avatar）

```bash
# 主力: HunyuanAvatar × L4 (官方 INT8 预量化 + sage, gate ≥24G)
h3ctl up havatar havatar
h3ctl gen --mode avatar --ref 人像.jpg --audio 旁白.wav --seconds 12 --name demo

# 同会话第二条(复用已加载模型, --skip-load 跳过重复挂载)
h3ctl gen --mode avatar --profile havatar --ref 人像2.jpg --audio 旁白2.wav \
  --seconds 12 --name demo2 --skip-load

# 探针: LongCat Avatar 1.6 (8 步蒸馏 + KV Q4_RAM; OOM 即结题记「需 A100」)
h3ctl up longcat longcat
h3ctl gen --mode avatar --profile longcat --ref 人像.jpg --audio 旁白.wav \
  --kv-cache Q4_RAM --name probe

# 只看计划 / 指定机型 / 产物目录
h3ctl gen --mode avatar --ref 人像.jpg --audio 旁白.wav --dry-run
h3ctl gen --mode avatar --ref 人像.jpg --audio 旁白.wav --machine L4 --out ~/talking-outputs
```

`--ref` 传一张人像图、`--audio` 传一段驱动音频（二者必填）；音频建议 16kHz 单声道 wav/mp3，10~14s。**L4 实测不可生产**：`havatar` ~4h/条无产物、`longcat` ~1h/条且只出首个 93 帧滑窗，要分钟级需 A100（未测）。产物落统一产物目录（默认 `~/.h3ctl/outputs/<name>_<时间戳>/`）。许可与实测数据见 `docs/data/avatar-benchmark.md`，详细参数与排查见 `h3-colab` skill 的「口播数字人专项」。

## 视频超分（VSR · h3ctl upscale）

```bash
# L4/A100 生产档: 3B FP8, 短边 1080, batch 17, 自动回混音轨
h3ctl upscale --input ~/h3-clips/EP02_480p/clip.mp4 --session vsr --resolution 1080

# 批量目录(逐条提交、逐条下载)
h3ctl upscale --input ~/h3-clips/EP02_480p/ --session vsr

# T4 兼容档(仅当 L4/A100 分配不到; 慢数十分钟/条)
h3ctl upscale --input clip.mp4 --machine T4 --resolution 896 --batch-size 5 \
  --tiled --blocks 16 --tile-size 512 --tile-overlap 64 --chunk-size 25 \
  --model seedvr2_ema_3b-Q4_K_M.gguf

# 只看计划 / 不要音轨
h3ctl upscale --input clip.mp4 --dry-run
h3ctl upscale --input clip.mp4 --no-audio
```

`--resolution` 是短边像素：768×448 → `1080` 得 1851×1080；`896` 才是 2×。
输出落统一产物目录（默认 `~/.h3ctl/outputs/<name>_<时间戳>/`，可通过 `h3ctl config set output_dir` 或 `--out` 自定义），已自动回混原音轨。详细参数与排查见 `h3-colab` skill 的「视频超分专项」。

## 视频三模式（Colab A100）

```bash
# 文生视频 t2v（pika 配方最快 ~102s）
h3ctl gen --mode t2v --prompt "一只橘猫在雪地里奔跑，电影感" --seed 42 --name demo

# 首尾帧 fl2v（turbo 4步最快 92s；需先上传首/尾帧图）
h3ctl gen --mode fl2v --keyframe first.jpg=0 --keyframe last.jpg=-1 --prompt "…"

# 参考图 ref2v（pika 配方 ~107s；最多 3 张参考，顺序即 <Picture 1..3>）
h3ctl gen --mode ref2v --ref person.jpg=image --ref scene.jpg=image --prompt "subject_definitions: …"
```

提示词建议（ref2v/edit）：`subject_definitions:` + `<Picture N>` 位置标记（官方格式）。
**人物板在前、场景板在后**是实测稳定写法；单参考时外壳自动拆掉空槽。

## 竖屏 9:16 长镜头

```bash
h3ctl gen --mode ref2v --width 768 --height 1344 --seconds 12.25 \
    --ref 人物板.jpg=image --ref 女主板.png=image --ref 场景板.jpg=image \
    --prompt "subject_definitions: …"
```

- 时长 3~15s 任填，外壳自动向上对齐官方帧格点 `17k+5`（73/90/107/124 … 362 帧 = 3.04 … 15.08s），改时长不必算帧数
- 草稿档 384×704：39-90s/条；**HD 档 768×1344：3.5-8min/条**（294 帧 ≈ 0.6 CU）

## 生图便宜档（L4/T4，单条 ~0.01-0.02 CU，不占 A100）

```bash
# 第二台 VM：端口错开隧道（默认 8188/8189）
h3ctl up qwen21t h3q21                          # --port 8288 --comfy-port 8289

# 文生图（qwen21t 21s/张；中文文字渲染是强项）
h3ctl gen --port 8288 --mode t2i --prompt "海报「雪夜归人」…" --width 1024 --height 1024

# 透明抠图（RGBA）
h3ctl gen --port 8288 --mode edit --ref 人.png=image --prompt "Remove the background, output a PNG image"

# 多参考合成（第1张=画布，第2张=材料）
h3ctl gen --port 8288 --mode edit --ref 场景.jpg=image --ref 人物.jpg=image \
    --prompt "把 <image2> 的人放进 <image1> 的场景, 保持外观不变"
```

- 局部编辑：给画布涂颜色标记（PIL/Paint Pen），提示词点名颜色区域即可
- ⚠️ 多参考合成的人物面部还原有限（衣着/构图好）；敏感场景见 [`../data/test-log.md`](../data/test-log.md) 调优抓手（resolution/PE）
- 需先 `h3ctl load h3image|qwen21t|zimage <会话>`；档案矩阵见 `h3ctl stations`

## 配方变体（同一档案内切 LoRA/采样，零下载）

```bash
h3ctl gen --mode t2v --recipe pika …      # h3turbo 内: 官方 turbo ↔ pika
```

换配方（盘上已有权重）~1-3min ≈ 0.1 CU；`h3ctl loaded <会话>` 查盘上方案。

## 观察 / 收工

```bash
h3ctl status h3 && h3ctl logs --follow h3 && h3ctl down h3   # 销毁只听显式指令
h3ctl dashboard                                              # 本地实时看板(只读): http://127.0.0.1:18080
```

看板细则：Kaggle+Colab 双线一页看全、`/history` 历史分页、逐条抽帧预览；数据固定 `~/.h3ctl/`（与启动目录无关；源码直接运行用 `go run ./h3ctl/cmd/h3ctl dashboard`）。

## 历史脚本归档

v0.1 时代的 Shell/Python 兜底脚本已整体收归 `archive/scripts/`，不再维护，现行流程统一使用 `h3ctl`。

## 产出归档与清理

`h3ctl gen` / `h3ctl upscale` / `h3ctl kaggle gen|image|output` 完成后统一下载到**配置产物目录**（与启动工作目录无关，避免在代码仓库内散落多个 `outputs/`）：

- 解析优先级：`--out <dir>` > 环境变量 `H3CTL_OUTPUT_DIR` > `~/.h3ctl/config.json`（`output_dir`）> 默认 **`~/.h3ctl/outputs`**
- 每次任务在该目录下新建 `<name>_<时间戳>/`（`--json` 可取机读结果）；业务侧取走归档后，中转副本可随时清理
- Web Dashboard 的状态、历史与预览缓存固定存放在 `~/.h3ctl/`，清理产物目录不影响看板历史记录

```bash
h3ctl config                              # 查看当前生效的 output_dir 与来源
h3ctl config set output_dir ~/h3-outputs  # 修改统一产物根目录
h3ctl config unset output_dir             # 恢复默认 ~/.h3ctl/outputs

h3ctl clean                               # 仅查看产物目录与看板预览缓存占用（不删除）
h3ctl clean --outputs --dry-run           # 预览清理产物目录
h3ctl clean --outputs --older-than 7d     # 清理 7 天前的产物
h3ctl clean --preview                     # 清理 ~/.h3ctl/dashboard_preview 缓存（不影响历史记录）
h3ctl clean --all                         # 同时清理产物目录与预览缓存
```

VM 侧产出在 `/content/ComfyUI/output/`，随 VM 销毁清空——收工前确认已下载。（v0.1 时代的 Drive 三处归档已随架构演进移除，现行以 HF 直连 + 本地下载为准。）
