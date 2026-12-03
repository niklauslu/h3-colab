# H3 测试数据册（test-log · v0.4 重写版 2026-11-22）

> 旧轮数据（D1'/D2' v2/PDD 时代）已随 v0.4 架构退役移除；历史见 git log 与 plan-nocomfy.md 归档节。
> 记录纪律：跑完一条立刻补一行；会话收工（h3ctl down）后回填"会话 CU"。

## 字段说明

| 字段 | 含义 |
|---|---|
| run | 会话内序号（首条=含模型装载，续条=热跑） |
| 臂 | 配方（turbo8 / turbo4 / pika / …） |
| 端到端 | 提交→成片落地（h3ctl gen 输出） |
| 会话 CU | 本次会话总消耗（下站后读数；CLI 无余额接口时按时长估算） |

## v0.4 三模式多方实测（2026-11-22 · h3turbo 全抽屉一站 · A100-40GB）

> 统一条件：1344×768 · 124f(5s) · seed42 首跑 / seed43 热跑（防同图缓存命中）。
> 会话 h3t：13:04–13:51（47min ≈ 4.2 CU 估）；裸 VM 7m23s + load h3turbo 6m20s(85GB) = 新架构全程 13.7min。

### ① 文生视频 t2v（同 prompt 同 seed）

| 臂 | 配方 | 首条端到端 | 热跑端到端 | 产物 | 备注 |
|---|---|---|---|---|---|
| turbo 8步 | 官方 fl2v turbo 8步 LoRA @ fl2va | 3m55s（含 DiT 装载） | **2m14s (134s)** | t2v_turbo8_00001/00002 (1.6/3.0MB) | 教程官方配方 |
| pika 6步 | pika fl2va LoRA @ fl2va（lcm+专用sigma） | 1m47s | **1m42s (102s) ⭐** | t2v_pika_00001/00002 (2.5/2.9MB) | 官方 Pika t2v=FL2VA 门下 |

**t2v 判定：pika 快 24%**（lcm 蒸馏调度每步效率 > 官方 turbo euler）

### ② 首尾帧 fl2v（同首尾帧同 prompt 同 seed）

| 臂 | 配方 | 首条端到端 | 热跑端到端 | 产物 | 备注 |
|---|---|---|---|---|---|
| turbo 8步 | fl2v turbo 8步 | 2m50s | 2m35s (155s) | fl2v_turbo8_00001/00002 (2.3MB) | DiT 已被 t2v 臂装热 |
| turbo 4步 768p | fl2v turbo 4步 v1.0 768p | **1m31s** | **1m32s (92s) ⭐** | fl2v_turbo4_00001/00002 (2.7MB) | 官方 4步档，全场最快 |
| pika 6步 | pika fl2va LoRA | 2m03s | 2m03s (123s) | fl2v_pika_00001/00002 (2.4MB) | |

**fl2v 判定：官方 turbo 4步 768p 最快（92s）**，比 pika 快 25%；步数减半 ≈ 时间减半（线性）

### ③ 全能参考 ref2v（同人物+场景参考同 seed，与 D2' 数据可比）

| 臂 | 配方 | 首条端到端 | 热跑端到端 | 产物 | 备注 |
|---|---|---|---|---|---|
| turbo 4步 | **官方 ref2v turbo 4步 v0.1**（标准 LoRA 免自定义节点） | 3m27s（含 ref2va DiT 装载） | 2m14s (134s) | ref2v_turbo4_00001/00002 (2.8/2.9MB) | fingerprint 通过 |
| pika 6步 | pika ref2va LoRA | —（D2' 首条 2m56s） | **1m47s (107s) ⭐**（本 VM 复测，D2' 112s 吻合） | ref2v_pika_00001 (2.2MB) | 同参同 seed |
| omni 8步 | OmniRef DiT | —（D2' 4m00s） | 139s（D2' 实测） | omni_00002_ | 独立 DiT，本轮未重测 |

**ref2v 判定：pika 仍最快（107s）**；官方 turbo 4步=134s ≈ PDD 头库 4步 131s（两种 4 步实现打平）——
ref2v 参考开销墙（~84s 固定成本）对 turbo LoRA 同样成立，lcm 蒸馏调度（Pika）每步效率占优

### fl2v 无水印重生成（2026-11-22 下午）

> 背景：本轮 fl2v 三片继承了帧图右下角 "Z.AI生成" 水印（帧图出 Z-Image）。
> 处理：inputs 5 张参考图统一裁掉底部 16%（84% 高度，原图备份 inputs/orig_backup/）后重新生成。

| 臂 | 首条端到端 | 热跑端到端 | 产物 | 备注 |
|---|---|---|---|---|
| turbo 8步 | 4m32s（新 VM，DiT 冷装载） | — | fl2v_turbo8_20261122_141433 (2.9MB) | |
| turbo 4步 768p | **1m31s** | — | fl2v_turbo4_20261122_141606 (3.1MB) | 与上轮 91s 完全吻合 |
| pika 6步 | 2m02s | — | fl2v_pika_20261122_141810 (2.9MB) | 与上轮 123s 吻合 |

**速度与带水印轮一致（裁剪不影响性能）；三片无水印，等用户验收**

## 生图 h3image 首测（2026-11-22 下午 · 同 VM load h3image 4m09s 增量 22GB）

| 任务 | 提示词/源图 | 端到端 | 产物 | 备注 |
|---|---|---|---|---|
| t2i 文生图 1024² | 汉服少女正面（同 ref2v 人物设定） | **1m35s** | img_hanfu_20261122_142908 (1.0MB) | 6步 CFG-free 免 LoRA |
| edit 编辑·沙滩 | 猫猫雪地→金色沙滩（保猫不变） | **16s**（缓存命中；冷跑见下方说明） | img_edit_beach_fixed_20261122_150752 (1.0MB) | 猫主体保持 ✓ 场景替换 ✓ |
| edit 编辑·霓虹 | 汉服少女→雨夜霓虹街 | 缓存命中 | img_edit_neon_manual (1.0MB) | 身份保持良好 |

**过程中修的外壳真 bug（poll 死锁）**：ComfyUI 重启窗口内 /history 查询失败 → 无保护的轮询线程静默死亡
→ 后续所有 job 永远 queued、收结果环节全堵。修复=每轮 try/except + 僵尸 running 20min 兜底标 failed。
另两坑：①官方 ResizeImageMaskNode 是 V3 动态组合节点，API 序列化三种写法两种挂执行 → 模板绕开
（ImageScale 压 1024 或直连）；②16MP 原生画布编辑在 40GB 卡上十分钟级——**编辑一律先压到 ~1024**。

## 生图便宜档复活首测（2026-11-22 傍晚 · 官方教程对齐 · T4/L4 双机并行实证）

> qwen21t（Qwen-Image-2.1-Turbo 20B int8）/ zimage（Z-Image-Turbo 6B bf16）按 ComfyUI 官方教程
> 复活（docs.comfy.org tutorials: qwen-image-2-1 / z-image-turbo）；**双 VM 并行**（L4 h3q21 +
> T4 h3img 同时在线，第二台隧道本地端口 8288/8289 错开）。
> 本轮修的传输层坑：①colab exec CLI 默认 30s 静默杀 → h3ctl 传 --timeout 与本地 ctx 同步；
> ②隧道 -L 必须本地≠远端（8288→远端固定 8188，同号转发打到没人听的端口）；③exec 传输层
> 统一 3 连试（发往内核的 exec 全幂等）；④本地取消 CLI 不取消内核 cell → 队列堆积会堵后续 exec。

### zimage × T4（1.15 CU/h · 权重 21GB · 8步 cfg1 res_multistep + shift3）

| 项 | 数据 |
|---|---|
| 裸 VM + load | 3m32s + 5m16s（21GB @ ~130MB/s） |
| t2i 1024² 冷 | 2m07s |
| t2i 832×1216 热 | 53s（≈0.02 CU/条） |

### qwen21t × L4（1.67 CU/h · 权重 30GB int8 · 8步 euler + ManualSigmas + cfg1）

| 任务 | 端到端 | 产物 | 备注 |
|---|---|---|---|
| t2i 1024² 冷 | **21s** | qwen_cold (1.8MB) | 含全部模型首次装载（safetensors mmap 快） |
| t2i 中文海报 热 | **21s** | qwen_text (0.2MB) | 「雪夜归人」+ "H3 STUDIO 2026" 零错字 |
| edit 人物换沙滩 | **21s** | qwen_edit (1.4MB) | 汉服身份保持 ✓ 输出跟随参考图原比例 |

> **本轮 CU 终账（colab usage 权威读数）**：开工前 143.46 → 双机收站后 **137.88 = 全轮 5.58 CU**。
> 拆解：纯生成（9 张图，含装载）≈0.3 CU；T4 闲置 ~85min ≈1.6 CU；L4 排障挂机（exec 静默杀/
> 桥接抖动/队列堆积排查）≈3.7 CU——**教训：挂机与排障是大头，生成本身几乎免费**。
> 生产折算：qwen21t ~0.01 CU/条、zimage ~0.02 CU/条——便宜卡生图单条成本约为 A100 视频的 1/10~1/20。
> **质量裁决（用户验收 2026-11-22）**：整体"还行"；唯一不通过=多参考合成的人物面部还原（见下）。

### qwen21t 进阶能力四连测（同日 18:40-18:49 · L4 · 官方教程三特性补齐）

| 能力 | 输入 | 端到端 | 验证 | 备注 |
|---|---|---|---|---|
| 透明抠图（bg removal） | ref_char_front + "Remove the background…" | 26s | PNG 颜色类型 6(RGBA)+hasAlpha ✓ | VAE 原生 4 通道输出，SaveImage 直存 alpha；透明区 RGB=噪点属正常（合成器里即透明） |
| 多参考合成 | ref_scene=画布 + ref_char=材料 + `<image2>` 引用 | 31s | ⚠️ **用户裁决：脸部未还原**；衣着/姿态/构图 ✓ | **image_1=画布/image_2+=材料**（官方语义）；输出跟随画布原比例 1504×704 |
| 局部编辑（标记式） | PIL 画红色标记块当画布 + prompt 点名红色区域 | 21s | 红标区→白鹭群 ✓ 标记外零扰动 ✓ | 官方 Paint Pen 的 API 等价=画布带颜色标记+提示词点名颜色 |
| t2i 直接透明生成 | "isolated on transparent background" | 10s | hasAlpha ✓ | 主体完整背景全透明 |

**⚠️ 多参考合成的脸部还原限制（用户验收 2026-11-22，唯一不通过项）**：人物衣着/发型/姿态还原好，
但**面部细节与参考图不一致**。根因与官方调优抓手（均未接线，按需实装）：
①**resolution 像素预算**（模板现固定 1024）——参考图被缩到 ~1024² 预算后面部细节丢失；
  官方支持 0=参考图原生尺寸（仅 32px 对齐）或 2048（模型上限），脸部敏感场景可调高，inject 表
  加一行 `("5","resolution")` 即可暴露（gen 侧需新增 flag，待需求实装）；
②**PE 提示词增强器**（qwen3.5_9b pe_i2i，8.8GB，官方原话 "usually better results"）——未下载未接；
③提示词辅助：把人物特征写进 prompt（发饰/腰带等已验证有效，面部结构描述帮助有限）。

### 本轮产出物索引（outputs/ · 全部本地已落地）

| 产物 | 内容 | 档案×机型 |
|---|---|---|
| zimg_cold_20261122_170642 | 雪地橘猫 1024²（冷跑 2m07s） | zimage × T4 |
| zimg_warm_20261122_170743 | 汉服竖版 832×1216（热 53s） | zimage × T4 |
| qwen_cold_20261122_182150 | 雪地长毛猫 1024²（冷 21s 含全部装载） | qwen21t × L4 |
| qwen_text_20261122_182756 | 中文海报「雪夜归人」（零错字） | qwen21t × L4 |
| qwen_edit_20261122_182833 | 汉服女换金色沙滩 | qwen21t × L4 |
| qwen_alpha_20261122_184025 | 透明抠图 RGBA（hasAlpha 验证） | qwen21t × L4 |
| qwen_compose_20261122_184747 | 双参考合成：汉服女进巨构场景（⚠️ 脸部未还原） | qwen21t × L4 |
| qwen_inpaint_20261122_184846 | 标记式局部编辑：红标区→白鹭群 | qwen21t × L4 |
| qwen_t2i_alpha_20261122_184915 | t2i 透明生成：茶杯（10s） | qwen21t × L4 |
| qwen_mark_scene.png | 测试辅助：红色标记块画布（PIL 生成） | — |

**本轮新坑（已修）**：①edit 的 image_2 材料槽不能直接注入路径字符串（`'str' object has no attribute
'movedim'`——IMAGE 输入要张量）→ 模板加独立 LoadImage("6") 转接；②模板预置的 image_2 支路在
单参考时会因孤儿 LoadImage 文件不存在炸整图 → h3api 新增**声明式缺参断链**（`tpl["optional"] =
{ref1: ([节点], [(节点, 输入键)])}`，inject 后拆链拆节点）。

## 官方帧格点修正 + 长镜头/竖屏 HD 实测（2026-11-23 · 短剧《守夜人法则》EP01 量产驱动）

> 触发：短剧 EP01 分镜改为 8–13s 多镜长场次（条内 `[Shot N]` 切镜 + 原生对白），此前全程只跑过 124 帧。
> **外壳潜伏 bug**：旧 `frames_for`=(n//4)*4+4 按 4 帧格点取整，历史恰只命中 124（在格点上）所以没炸；
> 按它算出的 76/92/108 全是非法帧。用户贴官方口径后修正。

**官方口径**：`Durations are rounded up to the supported frame grid: 5s → 124 frames (≈5.17s), 15s → 362 frames (≈15.08s)`
→ **合法帧数 = 17k+5**（73 / 90 / 107 / 124 … 362 = 3.04 … 15.08s）。新公式：
`k = max(ceil((round(s×24) − 5) / 17), 4); frames = min(k×17+5, 362)`（h3api.py `frames_for`，配 `import math`）。
验证：3.04/3.75/4.46/5.17s → 73/90/107/124 精确命中；8s→192、10s→243、15s→362。同轮 seconds 下限 4→3。

### 逐镜实测（h3pika × A100 · pika ref2v 6步 · 全部帧数精确命中格点）

| 场次 | 帧 / 时长 | 参考图 | 384×704 端到端 | 768×1344 端到端 | 备注 |
|---|---|---|---|---|---|
| s01 | 73 / 3.04s | 2 | — | ~1.5min* | 钩子镜头 |
| C02 | 294 / 12.25s | **3** | ~90s | 7.5min* | 3 参考 + 条内 3 切镜 |
| C03 | 294 / 12.25s | 2 | ~65s | 7m30s | 看表特写 |
| C04 | 311 / 12.96s | **3** | **3m01s**（首条含冷装载；纯采样 178s） | 8m21s | 最长镜头 |
| C05 | 243 / 10.13s | 2 | ~53s | 5m26s | |
| C06 | 260 / 10.83s | **3** | 55s | 6m06s | |
| C07 | 226 / 9.42s | 2 | 50s | 4m47s | 裴烬出场 |
| C08 | 226 / 9.42s | 2 | 44s | 9m12s* | |
| C09 | 192 / 8.00s | 2 | 39s | 3m41s | |

\* 含与其他任务并行提交的排队等待（单卡串行），非纯采样。**>124 帧在 Colab ComfyUI 栈首次实测通过**：
311 帧 @768×1344 无 OOM、无质量异常。768 档纯采样 ≈ 3.5–8min/条（294 帧 ≈ 7.5min），384 档 39–90s/条。

**ref2v 参考槽扩展**（同轮）：turbo/pika 模板 `max_refs` 2→3，外壳动态整形——单参考自动拆孤儿 LoadImage(6)
（同 qwen21t 缺参断链思路），第三参考动态挂 LoadImage(18) 接入 `ref_images`，免改模板文件。三条 3 参考场次
（人物板 + 女主板 + 场景板）全部一次通过。

**CU**：137.88 → 127.28 = **10.60**（冷启动 17.8min + 草稿档 9 条 2.17 + 三轮修复重卷 + HD 全集 9 条 + 排队挂机）。

### ref2v 人物一致性·提示词工程沉淀（用户四轮验收逼出）

| 问题（384×704 首轮） | 根因 | 修法（已固化进提示词，重卷一次过） |
|---|---|---|
| 男主内搭变白衬衫/蓝马甲 | Subject 只锁了风衣+胸针+手套，内搭未描述 | 写死 `black waistcoat over a black dress shirt with a black necktie under the coat` |
| 看表镜头表盘角度歪、罗马数字错乱 | 未锁道具朝向 | `dial facing the camera dead-on with the XII upright at the top` |
| 远景人物脸崩 | 384×704 远景脸仅 ~20px | 该镜升 768×1344（用户随后拍板全集默认 768 档） |
| 门外走廊穿帮（画成无尽帷幕大厅） | 提示词"curtains stretching down the corridor" + 场景板空间逻辑对不上 | **改暗场**：`corridor swallowed in deep darkness, only silhouettes and a faint distant golden glow`——看不见即不穿帮 |

**重生成语义提醒**：同 prompt/seed/参考换分辨率 = 从新尺寸噪声重新去噪的**新 take**（非超分、非 v2v），构图相近但细节不逐帧一致，HD 版需重新过目。

**流程纪律**：后台长命令（`h3ctl up` / 批量脚本）**不要接 `| tail` 管道**——流式日志被缓冲到结束才吐，期间像卡死。
正解 = `nohup … > /tmp/x.log 2>&1 &` 直写日志 + 看门狗进程监控。

## v0.4 路由终表（热跑口径 · 2026-11-22 · 含便宜档生图）

| 模式 | 最快 | 次快 | 数据 |
|---|---|---|---|
| t2v | **pika 6步 102s** | turbo 8步 134s | pika 快 24% |
| fl2v | **turbo 4步 768p 92s** | pika 123s | 官方 turbo 反超 |
| ref2v | **pika 6步 107s** | turbo 4步 134s ≈ PDD 131s(退役前数据) | pika 蝉联 |
| 生图 t2i | **qwen21t × L4 21s** (~0.01 CU) | zimage × T4 53s / h3image × A100 95s | 便宜卡碾压 |
| 生图 edit | **qwen21t × L4 21s** | h3image × A100 16s(热缓存) | 身份保持两者都好 |
| 竖屏长镜头 ref2v | 384×704 草稿档 39–90s/条 | 768×1344 HD 档 3.5–8min/条 | 8–13s 多镜长场次（2026-11-23 首测通过）|

（质量裁决待用户看片：outputs/ 本轮全部成片已落地；fl2v 无水印版重生成后替换对比基线）

## 成本模型折算（随数据更新）

| 配方 | CU/条（热跑折算） | 100 CU 月产能 | 状态 |
|---|---|---|---|
| **qwen21t 生图 L4** | **~0.01** | ~8000+ | 实测 |
| **zimage 生图 T4** | **~0.02** | ~4000+ | 实测 |
| pika 6步 t2v/ref2v | ~0.19 / ~0.20 | ~500-550 | 实测 |
| turbo 4步 fl2v | ~0.14 | ~700 | 实测 |
| turbo 8步 t2v | ~0.25 | ~400 | 实测 |
| omni 8步 ref2v | ~0.26 | ~380 | D2' 实测 |
| **竖屏长镜头 384×704** | 294帧 ~0.10–0.13 | ~800–1000 | 2026-11-23 实测（12s 内容/条）|
| **竖屏长镜头 768×1344** | 294帧 ~0.6–0.7 | ~150 | 2026-11-23 实测（HD 档）|

> 启动成本：A100 全新冷启动 ≈ 1.2 CU（裸 VM 7m23s + load 85GB 6m20s）；T4/L4 生图站冷启动
> ≈ 0.4~0.5 CU（裸 VM 3.5min + load 21~30GB 5min）；换配方（盘上已有）≈ 0.04~0.1 CU。
> 批量出片摊薄后单条成本如上。

> 启动成本：裸 VM 7m23s(0.66 CU) + load 85GB 6m20s(0.57 CU) ≈ 1.2 CU/次全新冷启动；
> 换配方（盘上已有）≈ 40s 纯换表 ≈ 0.04 CU。批量出片摊薄后单条成本如上。

---

## Kaggle 生图线实测（2026-12-02 · `zimage` × Kaggle T4×2 · ComfyUI 无头批处理）

> 入口：`h3ctl kaggle image --profile zimage --jobs kaggle/jobs.image.example.json --name zimage-smoke2`
> Kernel：`lucong512/h3img-zimage-smoke2-1202-1829` · 单卡 `CUDA_VISIBLE_DEVICES=0` · 全程 6m06s（kernel 实跑 315s）
> 冷启动分解：ComfyUI 克隆 2s + 依赖 26s + 20.69 GB 权重并行下载 88s（~235 MB/s，`/kaggle/tmp` 空余 2491.9 GB）+ ComfyUI 就绪 48s = **164s（2m44s）**
> 配额消耗：GPU `7.19h → 7.28h` = **0.09h**（**0 CU**）

| run | 任务 | 尺寸 | 步数/种子 | 耗时 | 产物大小 | 备注 |
|---|---|---|---|---|---|---|
| 1 | `char_sheet_01`（古装白衣剑客三视图） | 1024×1024 | 8 / 42 | **96.32s** | 939 KB | 首张含模型首次装载；三视图一致、光影干净 |
| 2 | `shot_e01_first`（江南雨夜古街红衣回眸） | 768×1344 | 8 / 101 | **32.04s ⭐** | 1.25 MB | 热态；中文提示词精准还原，逐条外推 Dataset 2–3s |

**结论**：单卡 T4 热态 **32.0s/张（~112 张/h）**，比 Colab T4（~53s/张 ≈ 0.02 CU）更快且 **0 CU**；45h/周配额单卡可批量产出 ~4,400 张图，非常适合短剧设定板与分镜首帧量产。

### Kaggle `zimage` T4×2 双卡双端口并行实测（2026-12-03 · 6 张 · `--workers 2`）

> Kernel：`lucong512/h3img-zimage-dual6-1202-2154` · 端口 `8188`（GPU0）+ `8189`（GPU1）+ `LOAD_LOCK` 错峰首载
> 实跑时长：492s（8m12s；不含晚高峰排队）· GPU 配额：`7.28h → 7.42h` = **0.14h**（0 CU）· **peak RAM：27.1 GB / 30 GB**

| run | GPU | 任务 | 尺寸 | 耗时 | 产物大小 | 备注 |
|---|---|---|---|---|---|---|
| 1 | GPU 0 | `dual_01_char` | 1024×1024 | 94.09s | 918 KB | 冷态首载 |
| 2 | GPU 0 | `dual_03_bamboo` | 768×1344 | 34.04s | 1.44 MB | 热态（GPU 1 刚拿锁加载） |
| 3 | GPU 0 | `dual_04_palace` | 768×1344 | 58.08s | 1.30 MB | 热态（与 GPU 1 并发，共享 PCIe/RAM 换入换出） |
| 4 | GPU 1 | `dual_02_rain` | 768×1344 | 118.48s | 1.25 MB | 错峰冷载（310s 起跑） |
| 5 | GPU 0 | `dual_05_tavern` | 768×1344 | 52.07s | 1.01 MB | 热态并发 |
| 6 | GPU 1 | `dual_06_cliff` | 768×1344 | 48.05s | 1.27 MB | 热态并发 |

**结论**：双卡 6/6 全过零 OOM（peak RAM 27.1 GB）。受单卡 15GB VRAM 与主机 RAM/PCIe 换入换出带宽制约，双卡并发下单卡热态为 ~48–52s，合算有效吞吐 **~25s/张（~144 张/h，相对单卡 1.28×）**；扣除 GPU 1 冷载 118s 后，**N ≥ 8 张时双卡优于单卡**（`--workers auto` 已按此阈值切换）。

### Kaggle `zimage + LoRA` 同 seed 对比实测（2026-12-03 · 3 张 · `--workers 1`）

> Kernel：`lucong512/h3img-zimage-lora-smoke-1203-0906` · LoRA：`hf:tarn59/pixel_art_style_lora_z_image_turbo:pixel_art_style_z_image_turbo.safetensors`（162.2 MB，下载软链 8s）
> 实跑时长：367s（墙钟 7m08s，排队 1m01s）· 冷启动 158s · GPU 配额：`7.42h → 7.52h` = **0.10h**（0 CU）· **peak RAM：22.6 GB / 30 GB**

| run | 任务 | 尺寸 | LoRA 强度 | 耗时 | 产物大小 | 备注 |
|---|---|---|---|---|---|---|
| 1 | `base_no_lora`（seed 42） | 1024×1024 | 无（`[]`） | 100.21s | 1.32 MB | 冷态首载；电影写实古装白衣剑客 |
| 2 | `pixel_lora_085`（seed 42） | 1024×1024 | **0.85** | **40.0s** | 0.95 MB | 首次加载并 patch LoRA；同 seed 完整转为 16-bit 像素风 ✓ |
| 3 | `pixel_lora_10_916`（seed 101） | 768×1344 | **1.00** | **36.1s ⭐** | 1.10 MB | 热态复用 LoRA 换强度；9:16 江南雨夜像素风 ✓ |

**结论**：`LoraLoaderModelOnly` 动态串联实测通过，3/3 全部成功且风格对比鲜明；LoRA 下载（8s）与热态推理额外开销（+4–8s）极低，单卡 RAM 峰值仅 22.6 GB / 30 GB，完全适合短剧角色/画风 LoRA 批量出图。三轮精选样图已归档至 [`samples/kaggle-zimage/`](../../samples/kaggle-zimage/)（见 [`samples/README.md`](../../samples/README.md)）。

---

## Colab 生图对齐 LoRA + v0.3.2 单二进制全链路实测（2026-12-03 · `zimage` × Colab T4）

> 入口：`h3ctl up zimage zimg` → `h3ctl gen --mode t2i [--lora hf:tarn59/pixel_art_style_lora_z_image_turbo:pixel_art_style_z_image_turbo.safetensors@0.85]`
> 建站：裸 VM 4m13s（含内嵌 `runtime/` 上传 24s）+ `load zimage` 6m04s = **10m18s** · 会话总 CU：`107.09 → 106.79` = **0.30 CU**（T4 费率 1.32 CU/h）
> 产物目录：统一落 `~/.h3ctl/outputs/`（`h3ctl config`/`h3ctl clean` 全通）

| run | 任务 | 尺寸 | LoRA | 远端推理耗时 | 端到端 | 产物大小 | 备注 |
|---|---|---|---|---|---|---|---|
| 1 | `colab_base_no_lora`（seed 42） | 1024×1024 | 无 | 132.4s | 2m18s | 1,323,612 B | 冷态首载；与 Kaggle 同参产出像素级一致 |
| 2 | `colab_pixel_lora_085`（seed 42） | 1024×1024 | **0.85**（首次 HF） | **93.5s** | 1m35s | 954,628 B | 162.2 MB 下载软链仅 **3s**；ComfyUI 挂载 `180 patches`；像素风 100% 生效 ✓ |
| 3 | `colab_pixel_lora_cache`（seed 101） | 768×1344 | **1.00**（缓存命中） | **93.7s** | 1m35s | 1,100,329 B | `[lora] cache hit` 零重复下载（1s 入队）；`/lora_exists` 核验通过 ✓ |

**结论**：重构后单二进制全链路（`up`/`status`/`logs`/`gen`/`config`/`clean`）零阻塞 bug；Colab 与 Kaggle 同参 LoRA 产出完全一致。因 Colab T4 主机 RAM 较小（动态 offload 阶段模型初始化约 57s），热态 ~93.5s/张（~0.034 CU/张），慢于 Kaggle T4（36–40s/张，0 CU）——批量生图仍主力走 Kaggle，Colab 适合交互式精修、L4 `qwen21t` 与 A100 `h3image`。

### Colab 生图超分实测（2026-12-03 · 同 `zimg` T4 会话 · `4x-UltraSharp.safetensors`）

> 模型：`Kim2091/UltraSharp:4x-UltraSharp.safetensors`（~67 MB，首次下载软链 **2s**）；节点链：`UpscaleModelLoader → ImageUpscaleWithModel → ImageScaleBy(0.5, lanczos)`

| run | 任务 | 输入 → 输出 | 端到端 | 产物大小 | 备注 |
|---|---|---|---|---|---|
| 1 | `colab_iupscale_2x`（`--mode iupscale --upscale 2x`） | 1024×1024 → **2048×2048** | **28s ⭐** | 4.75 MB | 含首次 67MB 模型下载 2s；织物/雨滴/五官细节锐利无伪影 ✓ |
| 2 | `colab_lora_up2x`（`--mode t2i --lora ...@0.85 --upscale 2x`） | 1024×1024 → **2048×2048** | **2m28s** | 3.61 MB | LoRA + 超分模型双缓存命中，一次直出 2K 像素风成图 ✓ |

> **会话下站总 CU（`h3ctl down zimg`）**：`107.09 → 106.25` = **0.84 CU**（含完整冷启动 + Stage 5 3 张图 + 热更新 + Stage 6 2 张 2K 超分，共约 41 min T4）。代表 2K 样图已归档至 [`samples/zimage/`](../../samples/zimage/)（见 [`samples/README.md`](../../samples/README.md)）。

---

## Kaggle `qwen21t` T4×2 跨卡常驻全能力实测（2026-12-03 · 4 场景 · `ComfyUI-MultiGPU`）

> Kernel：`lucong512/h3img-qwen21t-smoke4-1203-1407` · 权重总计 **17.29 GB**（DiT 7.26 GB + Qwen3-VL-8B TE 9.35 GB + VAE 0.68 GB）
> 双卡拆分：`ComfyUI-MultiGPU` 自动路由（**GPU 0 常驻 7.26 GB DiT / GPU 1 常驻 10.03 GB TE+VAE，零 offload**）
> 冷启动：213s（ComfyUI+MultiGPU 3s + 依赖 25s + 17.29 GB 权重 145s + 启动 40s）· 实跑：472s（7m52s）· GPU 配额：`7.52h → 7.65h` = **0.13h（0 CU）** · **peak RAM：25.3 GB / 30 GB**

| run | 任务 | 模式/尺寸 | 耗时 | 产物大小 | 备注 |
|---|---|---|---|---|---|
| 1 | `qwen_t2i_poster` | t2i · 1024×1024 | 70.11s | 1.26 MB | 冷态首载；中文电影海报「雪夜归人」+ H3 STUDIO · 2026 零错字 ✓ |
| 2 | `qwen_t2i_rgba` | t2i · 1024×1024 | **26.04s ⭐** | 414 KB | 热态；青花瓷茶杯，**真 RGBA（74.4% 透明区，alpha 0–255）** ✓ |
| 3 | `qwen_edit_scene` | edit(1 ref) · 1024×1024 | **52.35s** | 1.55 MB | 灰底白衣剑客三视图 → 夕阳竹林背景，人物主体完美保持 ✓ |
| 4 | `qwen_ref_compose` | edit(2 refs) · 768×1344 | **96.12s** | 1.62 MB | `<image1>` 悬崖古松日落 + `<image2>` 汉服少女无缝融合 ✓ |

**结论**：`ComfyUI-MultiGPU` 跨卡全常驻让 Kaggle T4×2 的 `qwen21t` 彻底摆脱单卡 15GB 显存瓶颈，**热态 t2i 仅 26.0s/张（~138 张/h，比 `zimage` 单卡 32.0s 还快，直逼 Colab L4 的 21s，且 0 CU）**，中文渲染/原生透明/单双图编辑四大场景全优。4 张样图已归档至 [`samples/kaggle-qwen21t/`](../../samples/kaggle-qwen21t/)。
