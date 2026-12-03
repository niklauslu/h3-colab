# Kaggle T4×2 · H3 批处理线（视频 + 生图）

> **生图线（2026-12-03 · `zimage` + `qwen21t` 双档案全通）**：统一走 Go 入口 `h3ctl kaggle image --profile zimage|qwen21t [--workers auto|1|2] [--lora ...] [--upscale 2x|4x]`（ComfyUI 无头批处理，支持 t2i/edit/upscale、多 LoRA 叠加与 Web Dashboard 静帧预览）。
> - **`qwen21t`（T4×2 跨卡常驻）**：经 `ComfyUI-MultiGPU` 将 DiT(7.26GB)→GPU0、TE+VAE(10.03GB)→GPU1 全常驻零 offload；实测 **t2i 热态 26.0s/张（~138 张/h，原生透明 RGBA 74.4% Alpha，中文海报零错字）**、单图编辑 52.4s、双图多参考合成 96.1s（peak RAM 25.3GB，0 CU）；样图见 [`samples/kaggle-qwen21t/`](../../samples/kaggle-qwen21t/)。
> - **`zimage`**：冷启动 2m44s，单卡热态 **32.0s/张（~112 张/h）**，T4×2 双卡并行有效 **~25s/张（~144 张/h，1.28×，peak RAM 27.1GB）**，`--workers auto` 在 N ≥ 8 时自动双卡；LoRA 热态 **36.1–40.0s/张（peak RAM 22.6GB，0 CU）**；样图见 [`samples/kaggle-zimage/`](../../samples/kaggle-zimage/)。完整方案与数据见 [`docs/research/kaggle-image.md`](../../docs/research/kaggle-image.md)。
> 下方主体是已交付的视频线文档。

---

> 推理引擎 = **Wan2GP**（DeepBeepMeep）的张量并行 H3 路径，fork 自
> [AIQUEST Academy 的 T4×2 notebook](https://www.kaggle.com/code/gattootv/minimax-h3-turbo-int8-video-audio-reuploaded)
> （去 Gradio/隧道，改 Commit 批处理）。权重与 Colab 管线同源（Comfy-Org INT8，DeepBeepMeep/MiniMax-H3）。
> 实测首跑 2026-11-23：下载 39GB 2m44s（236MB/s）→ 加载 195s → **352×640·73帧·4步 = 60s/条**。
> 控制：`h3ctl kaggle …`（见 `h3ctl/internal/kaggle/`）；本目录（`runtime/kaggle/`）是 `h3ctl` 推送到 Kaggle 的 notebook 模板与引擎。

## 前置（只做一次）

```bash
uv tool install kaggle --with six && kaggle auth login   # 浏览器授权一次; 凭据在 ~/.kaggle
kaggle quota          # 看配额: 账号 45h GPU/周, 周一 UTC 刷新
```

## 日常用法（h3ctl, 主路径）

```bash
h3ctl kaggle gen --name demo --prompt-file 提示词.txt \
    --ref 设定板1.jpg --ref 设定板2.jpg --ref-names "谢临, 404房" \
    --seed 42 --resolution 480p --aspect 9:16 --seconds 5 --variant fused
h3ctl kaggle status            # 无参=最近一次推送
h3ctl kaggle logs --follow <slug>
h3ctl kaggle output <slug>     # 产物回统一目录(默认 ~/.h3ctl/outputs/, 支持 --out/-p)
h3ctl kaggle quota             # GPU 余量(45h/周)
```

- 单条模式 `--name/--prompt-file/--ref…` 或批量 `--jobs jobs.json`（`prompt_file` 自动展开全文）
- 旗标必须放在位置参数之前（Go flag 惯例，guard 会拦）
- gen 全自动：预建外推 Dataset → 组 notebook → push → 轮询 → COMPLETE 后拉远端 `outputs/` 到本地统一产物目录（默认 `~/.h3ctl/outputs/<slug尾段>_<ts>/`，可通过 `h3ctl config set output_dir` 或 `--out` 自定义）
- `--timeout` 缺省**按任务量自动估算**（kernel 执行上限，见下方坑清单）；`--dry-run` 只组 notebook 落盘供检查
- 批量跑分镜最省：一个 kernel 连跑多条，模型只下载加载一次（全集 7 条 ≈1.5h 配额）

## 文件

| 文件 | 作用 |
|---|---|
| `engine/run_h3_batch.py` | 批处理引擎（原引擎 + run_batch 任务循环；29 参数全关键字传参） |
| `notebook/step1_download.py` | notebook Step 1 模板（装依赖+下载权重，`__H3_VARIANT__` 占位） |
| `notebook/step2_batch.py` | notebook Step 2 模板（`__JOBS_JSON__`/`__PUSH_DS__` 占位 + 逐条外推钩子） |
| `jobs.example.json` | 任务清单 schema（h3ctl kaggle gen --jobs 用） |

## 任务字段（jobs.json）

| 字段 | 值域 | 说明 |
|---|---|---|
| name / seed | 任意 | 产物命名与种子 |
| prompt 或 prompt_file | H3 结构化提示词 | `subject_definitions:` 全文**原样透传**（引擎不做改写） |
| resolution | 360p/480p/540p/720p | 竖屏 9:16 实际 = 352×640 / 480×832 / 544×960 / 704×1280 |
| duration | 3/4.5/5/6.5/8/10/12/15 | **固定 8 档**（秒）；其他秒数取最近档，h3ctl 会警告 |
| aspect | 9:16/16:9/1:1/4:3/3:4 | 竖屏短剧用 9:16 |
| steps | 4（fast）/6/8 | 蒸馏 4 步为主 |
| refs | 本地路径数组 ≤3（引擎硬上限） | **两条通路**（`--ref-mode`）：inline=base64 内联进 notebook（`--ref-quality`/`--ref-max-side` 可调，默认 1024/85），kernel 内写盘 `/kaggle/working/refs/`；dataset=打包私有 Dataset 挂载（张数不限），kernel 路径 **`/kaggle/input/datasets/<user>/<slug>/`**。大批次（≥6 张 unique）建议 dataset 或 inline+`--ref-quality 60` |
| ref_names | 逗号分隔 | 写进 subject_definitions 的称呼 |

## 已知限制与坑（全部实测）

- **T4 无 BF16/FP8**：attention 走 FP16（q/k RMS 归一化安全），残差流保持 BF16——引擎处理，无需配置
- **`--timeout` = kernel 执行时长上限**（不是调度参数）：不足会被平台 SIGKILL（exit 137），已落盘条目不丢；h3ctl 缺省按任务量自动估算；**长 timeout 不影响调度**（实测 5508s 也是 61 秒开跑）
- **notebook 源文件上限 1MB**：参考图内联超限 = 400 Bad Request（无明确提示）；h3ctl 压图 + 组装后 >950KB 主动报错（或改 `--ref-mode dataset` / `--ref-quality 60` 压体积）
- **Dataset 挂载路径**：`/kaggle/input/datasets/<user>/<slug>/`（注意多一层 `datasets/`；11/24~25 的「挂载失败三连」实为路径少一层，11/30 探针破案并修复 mountBase）
- **并发上限 2** 个批 GPU 会话；API 有 429 限流（h3ctl 拉取内置退避）
- 产物在 `/kaggle/working/outputs/`（约 20GB 上限）；**Output 只在 Commit 终态打包**，RUNNING 期接口不可用——增量走逐条外推 Dataset
- **逐条外推**：每条 BATCH_RESULT 后 kernel 自动推 `out-<kernel名>` Dataset 新 version，本地增量拉：
  `kaggle datasets download lucong512/out-<slug> -f <mp4> -p 目录 --force`
- 权重每批 HF 直连（~3min@236MB/s）；若日后做 Kaggle Dataset，Step 1 会自动识别挂载并跳过下载
- **时长档是固定菜单**，不像 Colab 外壳任意 17k+5 格点——差 0.7s 内后期裁切吸收；引擎对小数 duration 剥尾零（整十数安全）
- 竖屏成片上限 720p（704×1280）；正式 HD 仍走 Colab A100 768×1344，Kaggle 适合草稿/抽卡/低成本量产

## 致谢与许可

引擎基于 AIQUEST Academy notebook（Wan2GP © DeepBeepMeep）修改；模型权重复用
Comfy-Org/DeepBeepMeep 的 MiniMax H3 INT8 重打包，受 MiniMax H3 Community License 约束（地域限制见上游）。
