# 样片库（2026-12-04 更新）

> 全部为实测产出，复现参数见各目录与 `docs/data/test-log.md` / `docs/data/vsr-benchmark.md` / `docs/data/avatar-benchmark.md`。
> 生图档位：Colab A100（`h3image`）/ L4（`qwen21t` ~0.01 CU/条）/ T4（`zimage` ~0.02 CU/条）+ **Kaggle T4×2（`zimage` 0 CU，45h GPU/周，单卡 32s / 双卡 ~25s / LoRA 36–40s）**。

## 视频三模式（H3 · h3turbo/h3pika 配方 · A100 · 1344×768·124f·5s 带音频）

- `t2v/t2v_pika_seed43.mp4` — 文生视频·Pika 6步（热跑 102s ⭐）
- `fl2v/` — 首尾帧·官方 turbo 4步 768p（92s ⭐）+ 帧图源（无水印版）
- `ref2v/` — 人物参考·Pika 6步（107s ⭐）+ 参考图源（汉服少女 + 东方巨构场景）

## 生图·H3 全模态（h3image 配方 · A100 · 6步 CFG-free 免 LoRA）

- `image/t2i_hanfu_1024.png` — 文生图 1024²（95s）
- `image/edit_beach_before.jpg → edit_beach_after.png` — 编辑：雪地→沙滩（猫主体保持）
- `image/edit_neon_before.png → edit_neon_after.png` — 编辑：汉服→雨夜霓虹街

## 生图便宜档·Qwen-Image-2.1-Turbo（qwen21t 配方 · L4 · 8步 ~21s/条）

- `qwen21t/t2i_cat_snow_1024.png` — 文生图（冷跑 21s，含全部模型装载）
- `qwen21t/t2i_poster_cn_text.png` — 中文海报「雪夜归人」+ H3 STUDIO 2026（文字渲染零错字 ⭐）
- `qwen21t/edit_beach.png` — 编辑：汉服女→金色沙滩（人物保持）
- `qwen21t/bgremove_rgba.png` — 透明抠图（RGBA PNG，透明区 RGB 噪点=正常）
- `qwen21t/compose_scene_person.png` — 多参考合成：画布巨构 + 人物材料 ⚠️ 已知限制=人物面部还原有限（调优抓手见 test-log）
- `qwen21t/inpaint_marked_crane.png` — 局部编辑（标记式）：红色标记区→白鹭群，标记外零扰动
- `qwen21t/t2i_transparent_cup.png` — t2i 直接透明生成（茶杯，10s）

## 生图便宜档·Z-Image-Turbo（Colab `zimage` 配方 · T4 · 8步 · 支持多 LoRA + 2×/4× 超分）

- `zimage/t2i_cat_snow_1024.png` — 文生图 1024²（冷跑 2m07s）
- `zimage/t2i_hanfu_832x1216.png` — 竖版 832×1216（热 53s ≈0.02 CU）
- `zimage/iupscale_2x_swordsman_2048.png` — 已有图片独立 2× 超分：1024² → **2048²**（`4x-UltraSharp`，端到端 **28s ⭐**，4.75 MB）
- `zimage/lora_pixel_085_up2x_2048.png` — 生图 + LoRA@0.85 + 内联 2× 超分一条龙：1024² → **2048²**（像素风，端到端 2m28s，3.61 MB）

## Kaggle 生图线·Z-Image-Turbo（`h3ctl kaggle image` · T4×2 · 0 CU · 8步）

> 完整参数与实测日志见 `docs/research/kaggle-image.md` 与 `docs/data/test-log.md`。

- **单卡冒烟**（`h3img-zimage-smoke2-1202-1829`，0.09h）：
  - `kaggle-zimage/smoke_char_sheet_1024.png` — 古装白衣剑客三视图设定板 1024²（冷态首载 96.3s）
  - `kaggle-zimage/smoke_rain_street_768x1344.png` — 9:16 江南雨夜古街红衣回眸 768×1344（热态 **32.0s ⭐**，~112 张/h）
- **T4×2 双卡双端口并行**（`h3img-zimage-dual6-1202-2154`，6/6，0.14h，peak RAM 27.1 GB）：
  - `kaggle-zimage/dual_gpu0_bamboo_768x1344.png` — GPU 0 产出，竹林剑影 768×1344（热态 34.0s）
  - `kaggle-zimage/dual_gpu1_cliff_768x1344.png` — GPU 1 并发产出，悬崖古亭 768×1344（热态并发 48.1s；双卡有效 **~25s/张**）
- **Z-Image + LoRA 同 Seed 对比**（`h3img-zimage-lora-smoke-1203-0906`，3/3，0.10h，peak RAM 22.6 GB，LoRA：`tarn59/pixel_art_style_lora_z_image_turbo`）：
  - `kaggle-zimage/lora_base_seed42_1024.png` → `kaggle-zimage/lora_pixel_085_seed42_1024.png` — 同 seed=42 对比：无 LoRA 写实原图（100.2s 冷态）vs 挂载像素风 LoRA @ 0.85（**40.0s**）
  - `kaggle-zimage/lora_pixel_10_768x1344.png` — 9:16 竖屏像素风 LoRA @ 1.0（热态 **36.1s ⭐**）

## Kaggle 生图线·Qwen-Image-2.1-Turbo（`h3ctl kaggle image --profile qwen21t` · T4×2 跨卡常驻 · 0 CU）

> Kernel：`h3img-qwen21t-smoke4-1203-1407`（`ComfyUI-MultiGPU`：GPU0 常驻 7.26 GB DiT，GPU1 常驻 9.35 GB TE + 0.68 GB VAE，0 offload，peak RAM 25.3 GB，全程 0.13h）。

- `kaggle-qwen21t/t2i_poster_cn_1024.png` — 中文电影海报「雪夜归人」+ H3 STUDIO · 2026（冷态首载 70.1s，中文零错字 ⭐）
- `kaggle-qwen21t/t2i_rgba_teacup_1024.png` — 原生透明 RGBA 青花瓷茶杯（热态 **26.0s ⭐**，~138 张/h，实测 74.4% 真 Alpha 透明区）
- `kaggle-qwen21t/edit_swordsman_bamboo_1024.png` — 单图指定编辑：灰底三视图白衣剑客 → 夕阳竹林（52.4s，主体保持极佳）
- `kaggle-qwen21t/compose_cliff_hanfu_768x1344.png` — 双图多参考合成：悬崖古松 `<image1>` + 汉服少女 `<image2>`（96.1s，768×1344 光影自然融合）

## 视频超分·SeedVR2（Colab L4 / Kaggle T4×2）

> 完整实测数据与对比方法论见 `docs/data/vsr-benchmark.md`。

- `vsr/test_h264_l4_full_2x.mp4` — **L4 3B 主力档全片 2× 实测样片**（输入 `inputs/test_h264.mp4` 768×448·124帧·5.17s → 输出 **1536×896 / 24fps / 124 帧无损 + AAC 音轨回混**，全链路 589s / 9m53s / CU≈0.52）
- `vsr/test_h264_l4_7b_2x.mp4` — **L4 7B 画质优选档同片样片**（1536×896 / 124帧 / AAC，端到端 690s / CU≈0.46，毛发/皮肤/眼镜反光质感可辨提升）
- `vsr/test_h264_kaggle_t4x2_3b_g2_25f.mp4` — **Kaggle T4×2 原生多卡短样本**（SeedVR2 3B GGUF Q4，`--cuda_device 0,1` frame-level 并行 + `temporal_overlap=3`；25 帧 2× → 1536×896 / 24fps / AAC，引擎 944s，零 OOM）

## 口播数字人（WanGP · Colab L4）

> 完整实测数据与许可见 `docs/data/avatar-benchmark.md`。两档案 L4 均**不可生产**，仅留档样片。

- `avatar/longcat_l4_probe.mp4` — **longcat × L4 首个成片**（LongCat Avatar 1.6，官方 INT8 + 8 步蒸馏 + KV Q4_RAM；占位人像 + 10.13s 中文音频 → 1408×656 / 25fps / **93 帧 / 3.72s** + AAC，4.26MB；耗时 59m36s / CU≈4.31，只覆盖首个滑窗。口型有张合、造型一致，目检定性）
