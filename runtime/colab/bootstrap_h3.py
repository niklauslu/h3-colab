"""H3 生产管线 · Colab VM 端引导脚本（fire-and-poll 架构）

背景: colab-cli 的 exec 对长阻塞任务不可靠(连接易断, 内核侧任务随之夭折)。
因此所有重活在一个后台线程内顺序执行, 只写日志; exec 只做"提交"与"轮询"。

由本地 `colab exec` 传入 kernel 执行, 用 run_name 选择阶段:

    import runpy; runpy.run_path("/content/h3/bootstrap_h3.py", run_name="setup")    # 提交全套(立即返回)
    import runpy; runpy.run_path("/content/h3/bootstrap_h3.py", run_name="status")   # 轮询进度/健康

setup 线程执行: install(ComfyUI+依赖) → weights(Drive rsync 或 HF 下载) → start(守护循环)
完成写 /content/h3/.setup_done; 全程日志 /content/h3/setup.log
"""

import json
import os
import subprocess
import sys
import threading
import time
import urllib.request

ROOT = "/content/h3"
CUI = "/content/ComfyUI"
SETUP_LOG = f"{ROOT}/setup.log"
SETUP_DONE = f"{ROOT}/.setup_done"
GCS_BUCKET = "h3-weights-309005742981"  # 公开读权重桶; 置 None 可关闭 GCS 源

os.makedirs(ROOT, exist_ok=True)


def load_config():
    cfg = {"expose": "ssh", "port": 8188, "weights_profile": "h3pika"}
    try:
        with open(f"{ROOT}/config.json") as f:
            cfg.update(json.load(f))
    except Exception:
        pass
    # v0.3 plan v2: ComfyUI 是唯一能跑 8-step 蒸馏权重的内核(实测结论),
    # 全档案统一 comfyui 运行时; 对外契约由 h3api 外壳(8188)提供, ComfyUI 内部 8189
    # (server 运行时分支归档保留: DiffSynth 支持 v2 架构后可复活, 见 plan-nocomfy.md)
    cfg.setdefault("runtime", "comfyui")
    return cfg


# ---- 模型档案: config.json 的 weights_profile 决定拉哪套权重、放哪个子目录 ----
MODEL_PROFILES = {
    # 生图便宜档: Z-Image-Turbo(6B, 官方 16GB 可跑) —— 2026-11-22 按官方教程复活
    # (https://docs.comfy.org/zh/tutorials/image/z-image/z-image-turbo), T4/L4 皆可
    # files 用 HF 仓库原生 split_files/ 布局(GCS/Drive 同布局), symlink 时自动剥前缀
    "zimage": {
        "dir": "zimage",
        "files": [
            "split_files/diffusion_models/z_image_turbo_bf16.safetensors",
            "split_files/text_encoders/qwen_3_4b.safetensors",
            "split_files/vae/ae.safetensors",
        ],
        "hf": ("Comfy-Org/z_image_turbo", None),  # patterns 同 files
    },
    # 生图编辑档: Qwen-Image-2.1-Turbo INT8(20B, ~30GB 集合) —— 2026-11-22 按官方教程复活
    # (https://docs.comfy.org/zh/tutorials/image/qwen/qwen-image-2-1), 默认 L4;
    # T4 可跑但 20GB DiT>16GB 显存 → 分片流送(慢, 见 MACHINE_RULES.warn_vram)
    "qwen21t": {
        "dir": "qwen21t",
        "files": [
            "diffusion_models/qwen_image_2.1_turbo_int8_convrot.safetensors",
            "text_encoders/qwen3vl_8b_int8_convrot.safetensors",
            "vae/qwen_image_2.1_vae_bf16.safetensors",
        ],
        "hf": ("Comfy-Org/Qwen-Image-2.1", None),  # patterns 同 files
    },
    # v0.4 共享底座 (官方三教程口径): TE + 双 VAE, 所有视频/生图配方复用
    "h3core": {
        "dir": "fasth3",
        "files": [
            "text_encoders/qwen3vl_32b_minimax_h3_int8_convrot.safetensors",
            "vae/minimax_h3_video_vae_int8_convrot.safetensors",
            "vae/minimax_h3_audio_vae_fp32.safetensors",
        ],
        "hf": ("Comfy-Org/MiniMax-H3", None),
    },
    # v0.4 turbo 配方: 官方 turbo LoRA 抽屉(标准 bf16, 免自定义节点) 挂双底模
    # t2v/i2v/fl2v → fl2va 底模 + fl2v turbo LoRA; ref2v → ref2va 底模 + ref2v turbo 4步
    "h3turbo": {
        "dir": "fasth3",
        "files": [
            "diffusion_models/minimax_h3_fl2va_pruned_int8_convrot.safetensors",
            "diffusion_models/minimax_h3_ref2va_pruned_int8_convrot.safetensors",
            "text_encoders/qwen3vl_32b_minimax_h3_int8_convrot.safetensors",
            "vae/minimax_h3_video_vae_int8_convrot.safetensors",
            "vae/minimax_h3_audio_vae_fp32.safetensors",
            "loras/minimax_h3_fl2v_turbo_8step_v1.0_comfyui_bf16.safetensors",
            "loras/minimax_h3_fl2v_turbo_4step_v1.0_768p_comfyui_bf16.safetensors",
            "loras/minimax_h3_ref2v_turbo_4step_v0.1_comfyui_bf16.safetensors",
            "loras/pika_h3_flex_fl2va_v1_bf16.safetensors",
            "loras/pika_h3_flex_ref2va_v1_bf16.safetensors",
        ],
        "hf": ("Comfy-Org/MiniMax-H3", None),
    },
    # v0.4 生图配方 (H3 全模态同家族): TE 与视频栈同一文件(共享!), 独立 image DiT/VAE
    # 6步 CFG-free 蒸馏免 LoRA; 编辑同 checkpoint; 16 参考图; ~16MP
    "h3image": {
        "dir": "fasth3",
        "files": [
            "diffusion_models/minimax_h3_image_pruned_int8_convrot.safetensors",
            "text_encoders/qwen3vl_32b_minimax_h3_int8_convrot.safetensors",
            "vae/minimax_h3_image_vae_fp16.safetensors",
        ],
        "hf": ("Comfy-Org/MiniMax-H3-Image", None),
    },
    # 视频全能档 (v0.3 D2'): FastH3 OmniRef — FastVideo 官方 Ref2VA 蒸馏(2026-10-20)
    # 单 DiT 通吃(零参考=T2V); euler 8步 CFG1 + SigmaShift(12,3); 用户拍板=后续主力扩展位
    "h3omni": {
        "dir": "fasth3",
        "files": [
            "diffusion_models/fasth3_omniref_8step_pruned_int8_convrot.safetensors",
            "text_encoders/qwen3vl_32b_minimax_h3_int8_convrot.safetensors",
            "vae/minimax_h3_video_vae_int8_convrot.safetensors",
            "vae/minimax_h3_audio_vae_fp32.safetensors",
        ],
        "hf": ("FastVideo/FastH3-Omni-Comfy", None),
    },
    # fl2v 提速实验档 (2026-11-22): TaoMate 3步 LoRA(社区 ComfyUI 转化) 套 fl2va pruned INT8 底模
    # 同模板 A/B: lora_strength=0+8步(基线) vs 1.0+3步(TaoMate); 官方语义绑流式, 单条=社区实验用法
    "h3tao": {
        "dir": "fasth3",
        "files": [
            "diffusion_models/minimax_h3_fl2va_pruned_int8_convrot.safetensors",
            "text_encoders/qwen3vl_32b_minimax_h3_int8_convrot.safetensors",
            "vae/minimax_h3_video_vae_int8_convrot.safetensors",
            "vae/minimax_h3_audio_vae_fp32.safetensors",
            "TaoMate-H3-FL2VA-3Step-ComfyUI-BF16.safetensors",
        ],
        "hf": [("Comfy-Org/MiniMax-H3",
                ["diffusion_models/minimax_h3_fl2va_pruned_int8_convrot.safetensors",
                 "text_encoders/qwen3vl_32b_minimax_h3_int8_convrot.safetensors",
                 "vae/minimax_h3_video_vae_int8_convrot.safetensors",
                 "vae/minimax_h3_audio_vae_fp32.safetensors"]),
               ("Robert1212star/TaoMate-H3-3Step-ComfyUI",
                ["TaoMate-H3-FL2VA-3Step-ComfyUI-BF16.safetensors"])],
    },
    "h3pika": {
        "dir": "fasth3",
        "files": [
            "diffusion_models/minimax_h3_ref2va_pruned_int8_convrot.safetensors",
            "text_encoders/qwen3vl_32b_minimax_h3_int8_convrot.safetensors",
            "vae/minimax_h3_video_vae_int8_convrot.safetensors",
            "vae/minimax_h3_audio_vae_fp32.safetensors",
            "loras/pika_h3_flex_ref2va_v1_bf16.safetensors",
        ],
        "hf": ("Comfy-Org/MiniMax-H3", None),
    },
    # 视频超分档 (2026-12-02, 7B 2026-12-03): SeedVR2 3B/7B 单步 DiT + 共享 VAE。
    # 走 inference_cli.py 独立引擎(非 ComfyUI 节点), 权重落在 /content/models/vsr,
    # 由 colab/vsr_engine.py 以 --model-dir 直接读取; L4/A100 默认 FP8, T4 可切 GGUF Q4。
    # 坑㉖: 7B FP8 必须用 AInVFX 的 mixed_block35_fp16 版——CLI registry 只认这个名字;
    #       numz 仓库的 seedvr2_ema_7b_fp8_e4m3fn.safetensors 会被 argparse choices 拒收(退出码 2)。
    "vsr": {
        "dir": "vsr",
        "files": [
            "ema_vae_fp16.safetensors",
            "seedvr2_ema_3b_fp8_e4m3fn.safetensors",
            "seedvr2_ema_3b-Q4_K_M.gguf",
            "seedvr2_ema_7b_fp8_e4m3fn_mixed_block35_fp16.safetensors",
        ],
        "hf": [("numz/SeedVR2_comfyUI",
                ["ema_vae_fp16.safetensors",
                 "seedvr2_ema_3b_fp8_e4m3fn.safetensors"]),
               ("AInVFX/SeedVR2_comfyUI",
                ["seedvr2_ema_3b-Q4_K_M.gguf",
                 "seedvr2_ema_7b_fp8_e4m3fn_mixed_block35_fp16.safetensors"])],
    },
    # 口播数字人 (2026-12-04): WanGP headless API，模型定义见
    # https://github.com/deepbeepmeep/WanGP/blob/main/defaults/hunyuan_avatar.json
    # WanGP 默认 transformer_quantization=int8，get_model_filename() 会从两个 URL
    # 自动选中官方预量化 hunyuan_video_avatar_720_quanto_bf16_int8(~14GB) —— 这才是
    # L4 24G 的主力加载目标。预取它避免冷启动走 HF CDN 下载；bf16 26GB 不预取
    # （仅 --save-quantized 在线量化兜底时需要，由 WanGP 按需补全）。
    # L4 24G 是社区最低门槛；gate ≥24G，不复用 vsr 的 ≥14G。
    "havatar": {
        "dir": "havatar",
        "files": ["hunyuan_video_avatar_720_quanto_bf16_int8.safetensors"],
        "hf": ("DeepBeepMeep/HunyuanVideo", ["hunyuan_video_avatar_720_quanto_bf16_int8.safetensors"]),
    },
    # LongCat Avatar 1.6 探针：全精度 >32G VRAM，量化后能否塞进 L4 24G 待实测。
    # 首选官方 int8_convrot 权重 + 8步蒸馏 LoRA（引擎侧 KV Q4_RAM 流式）。
    "longcat": {
        "dir": "longcat",
        "files": [
            "longcat_avatar_v1_6_int8_convrot.safetensors",
            "longcat_avatar_v1_6/longcat_avatar_v1_6_dmd_bf16.safetensors",
            "longcat_avatar_v1_6/longcat_avatar_v1_6_opsd_bf16.safetensors",
        ],
        "hf": ("DeepBeepMeep/LongCat", [
            "longcat_avatar_v1_6_int8_convrot.safetensors",
            "longcat_avatar_v1_6/longcat_avatar_v1_6_dmd_bf16.safetensors",
            "longcat_avatar_v1_6/longcat_avatar_v1_6_opsd_bf16.safetensors",
        ]),
    },
}
_PROFILE = load_config()["weights_profile"]
if _PROFILE != "none" and _PROFILE not in MODEL_PROFILES:
    _PROFILE = "h3pika"
# v0.3.1 三层架构: "none" = 裸 VM(VM 启动与方案加载解耦, 权重由 h3ctl load 按需挂载)
_P = MODEL_PROFILES.get(_PROFILE) or {"dir": "none", "files": [], "hf": ()}
LOCAL_MODELS = f"/content/models/{_P['dir']}"
WEIGHT_FILES = _P["files"]
HF_SPECS = _P["hf"]  # (repo, patterns) 或 [(repo, patterns), …]
if isinstance(HF_SPECS, tuple):
    HF_SPECS = [HF_SPECS]

# ---- 机型×档案硬校验(站点矩阵, plan-nocomfy.md)----
# 实测结论固化(2026-11-22 gate 修正): ComfyUI 分阶段装载(TE 编码→卸载→DiT 采样),
# 55GB 集合从不同时驻留——A100-40GB 即 D1' 实测生产机(103s/条全速);
# L4(24G)/T4(15G) 在采样段装不下视频 DiT+激活 → 流送死法, 仍拦;
# 生图档允许便宜卡: zimage T4(1.15 CU/h)官方口径 16GB 可跑, qwen21t 默认 L4(1.67);
# warn_vram=软提醒(可跑但慢, 如 qwen21t 的 20GB int8 DiT 超 T4 显存会分片流送)
MACHINE_RULES = {
    "h3omni":  {"min_vram": 34, "kind": "video"},
    "h3pika":  {"min_vram": 34, "kind": "video"},
    "h3core":  {"min_vram": 34, "kind": "video"},
    "h3turbo": {"min_vram": 34, "kind": "video"},
    "h3image": {"min_vram": 34, "kind": "image"},
    "h3tao":   {"min_vram": 34, "kind": "video"},
    "zimage":  {"min_vram": 14, "kind": "image"},
    "qwen21t": {"min_vram": 14, "kind": "image", "warn_vram": 22},
    # VSR 可在 15GB T4 上用 GGUF Q4 + BlockSwap + VAE tiling 跑通, 但慢数倍;
    # 生产建议 L4/A100(FP8, 无 BlockSwap)。warn_vram 只提醒不拦截。
    "vsr":     {"min_vram": 14, "kind": "vsr", "warn_vram": 22},
    # 口播数字人: HunyuanAvatar L4(24G) 是社区最低门槛, INT8 后宽松;
    # LongCat 实测峰值仅 9.8GB(L4), 故 gate 降至 ≥14G 以容纳 T4 15G 探针;
    # 这不代表 T4 可生产(无 BF16 回退 FP32 会慢 2-4x), 只放行可行性验证。
    "havatar": {"min_vram": 24, "kind": "avatar"},
    "longcat": {"min_vram": 14, "kind": "avatar"},
}


def stage_gate():
    """VM 分配到手第一件事: 档案与实际 GPU 匹配校验, 不匹配立刻停(止血省 CU)。"""
    r = sh("nvidia-smi --query-gpu=name,memory.total --format=csv,noheader")
    name, vram = "unknown", 0
    if r.stdout.strip():
        parts = [p.strip() for p in r.stdout.strip().split(",")]
        name = parts[0]
        try:
            vram = int(float(parts[1].split()[0]) / 1024)
        except Exception:  # noqa: BLE001
            pass
    rule = MACHINE_RULES.get(_PROFILE, {"min_vram": 0, "kind": "?"})
    log(f"[gate] profile={_PROFILE} ({rule['kind']}) gpu={name} {vram}GB")
    if os.environ.get("H3_GATE_OVERRIDE") == "1":
        log("[gate] ⚠ H3_GATE_OVERRIDE=1 — 实验放行, 代价未知(如 L4 硬跑视频)")
        return
    if vram and vram < rule["min_vram"]:
        hint = ("口播数字人 L4(24G) 是社区最低门槛, 换 L4/A100"
                if rule["kind"] == "avatar" else "视频 L4/T4 装不下会触发权重流送")
        log(f"[gate] ✗ 显存不足: {rule['kind']} 档案需 ≥{rule['min_vram']}GB "
            f"({hint})。先 h3ctl down 停本会话止血, 再 MACHINE=A100 重开")
        sys.exit(1)
    if rule.get("warn_vram") and vram and vram < rule["warn_vram"]:
        log(f"[gate] ⚠ {vram}GB < 建议 {rule['warn_vram']}GB — 权重超显存将分片流送"
            f"(能跑但慢数倍), 生产建议 L4+")
    if rule["kind"] == "image" and vram > 26:
        log(f"[gate] ⚠ 生图档案被分到 {vram}GB 贵卡 — CU ~3× 浪费; 可接受则继续, "
            f"否则停会话换 MACHINE=T4/L4")


def log(msg):
    line = f"[{time.strftime('%H:%M:%S')}] {msg}"
    print(line, flush=True)
    with open(SETUP_LOG, "a") as f:
        f.write(line + "\n")


def sh(cmd, check=False):
    log(f"$ {cmd}")
    r = subprocess.run(cmd, shell=True, capture_output=True, text=True)
    if r.returncode != 0:
        log(f"  ! exit={r.returncode} {r.stderr[-500:] if r.stderr else ''}")
        if check:
            raise RuntimeError(f"command failed: {cmd}")
    return r


def find_hf_token():
    for p in (f"{ROOT}/hf_token.txt",):
        try:
            t = open(p).read().strip()
            if t:
                return t
        except Exception:
            pass
    return os.environ.get("HF_TOKEN", "")


# ---------------------------------------------------------------- stages

def stage_install():
    r = sh("nvidia-smi --query-gpu=name,memory.total --format=csv,noheader")
    log(f"GPU: {r.stdout.strip() or r.stderr.strip()}")
    if not os.path.exists(f"{CUI}/main.py"):
        sh(f"rm -rf {CUI} && git clone --depth 1 https://github.com/comfyanonymous/ComfyUI {CUI}", check=True)
    else:
        sh(f"git -C {CUI} pull --ff-only || true")
    pip = f"{sys.executable} -m pip install -q"
    sh(f"{pip} -r {CUI}/requirements.txt", check=True)
    sh(f"{pip} -U huggingface_hub || true")
    cfg = load_config()
    if cfg["expose"] == "cloudflared" and not os.path.exists(f"{ROOT}/cloudflared"):
        sh("wget -q -O /content/h3/cloudflared https://github.com/cloudflare/cloudflared/"
           "releases/latest/download/cloudflared-linux-amd64 && chmod +x /content/h3/cloudflared")
    for d in ("diffusion_models", "text_encoders", "vae", "loras", "pdd_acc"):
        os.makedirs(f"{CUI}/models/{d}", exist_ok=True)
    # 档案自带的自定义节点（h3pdd → PDD Acc 节点, 要求 ComfyUI ≥0.33, 新克隆满足）
    for url in (_P.get("custom_nodes") or []):
        name = url.rstrip("/").split("/")[-1]
        d = f"{CUI}/custom_nodes/{name}"
        if not os.path.exists(d):
            sh(f"git clone --depth 1 {url} {d}", check=True)
            log(f"[install] custom node cloned: {name}")
    # VSR 独立引擎: 不依赖 ComfyUI 节点(官方已原生支持, 但 CLI 更适合批处理与参数注入)。
    # 权重由 stage_weights 拉到 /content/models/vsr, 引擎以 --model-dir 直接读取。
    if _PROFILE == "vsr":
        if not os.path.exists("/content/vsr_cli/inference_cli.py"):
            sh("git clone --depth 1 https://github.com/numz/ComfyUI-SeedVR2_VideoUpscaler.git "
               "/content/vsr_cli", check=True)
        sh(f"{pip} 'omegaconf>=2.3.0' 'diffusers>=0.33.1' 'peft>=0.17.0' "
           "'rotary_embedding_torch>=0.5.3' opencv-python gguf einops safetensors tqdm psutil "
           "matplotlib", check=True)
        log("[install] SeedVR2 inference CLI ready")
    # 口播数字人: WanGP 主线(单进程单卡)作为库加载。requirements 全量安装较慢,
    # 可复用的小件(text encoder/VAE/LoRA)由 WanGP 首次加载时 HF CDN 直连补全。
    if _PROFILE in ("havatar", "longcat"):
        if not os.path.exists("/content/WanGP/wgp.py"):
            sh("git clone --depth 1 https://github.com/deepbeepmeep/WanGP.git /content/WanGP", check=True)
        sh(f"{pip} -r /content/WanGP/requirements.txt", check=True)
        os.makedirs("/content/WanGP/ckpts", exist_ok=True)
        log("[install] WanGP headless API ready")
    log("[install] OK")


CLASSIFY = [  # (目标子目录, 文件名小写含任一关键字), 顺序即优先级
    ("pdd_acc", ["acc-8step"]),  # PDD 头库 LoRA: PDD 节点从 pdd_acc 文件夹读, 不能进 loras
    ("loras", ["taomate"]),      # TaoMate 3步 LoRA(文件名无 "lora" 字样, 需显式规则)
    ("vae", ["vae"]),
    ("loras", ["lora"]),
    ("text_encoders", ["text_encoder", "text-encoder", "qwen", "t5", "clip_l", "clip-l", "mmproj"]),
]
WEIGHT_EXT = (".safetensors", ".sft", ".gguf", ".ckpt", ".pt", ".bin")


def classify(relpath):
    n = relpath.lower()
    if n.endswith((".json", ".txt", ".md", ".model")):
        return "vae" if ("vae" in n and n.endswith(".json")) else None
    # 坑⑱: HF 仓库已带规范子目录时直接采信, 避免关键字误判
    # (如 qwen_image_2.1_turbo DiT 含 "qwen" 会被误归 text_encoders)
    top = n.split("/")[0]
    if top in ("diffusion_models", "text_encoders", "vae", "loras", "model_patches"):
        return top if top != "model_patches" else "diffusion_models"
    if n == "ae.safetensors" or n.endswith("/ae.safetensors"):
        return "vae"  # Z-Image VAE 固定名 ae.safetensors, 无关键字可匹配
    for sub, keys in CLASSIFY:
        if any(k in n for k in keys):
            return sub
    return "diffusion_models" if n.endswith(WEIGHT_EXT) else None


def link_into_comfyui():
    made = 0
    for base, _dirs, files in os.walk(LOCAL_MODELS):
        for fn in files:
            src = os.path.join(base, fn)
            rel = os.path.relpath(src, LOCAL_MODELS)
            # HF 快照保留仓库 split_files/ 层级; 剥掉前缀, 三种来源(GCS/Drive/HF)文件名保持一致
            parts = rel.split(os.sep)
            if parts[0] == "split_files":
                rel = os.path.join(*parts[1:])
            sub = classify(rel)
            if not sub:
                continue
            dst = os.path.join(CUI, "models", sub, rel.replace("/", "__"))
            if os.path.islink(dst) or os.path.exists(dst):
                continue
            os.symlink(src, dst)
            made += 1
    log(f"[weights] symlinked {made} files into ComfyUI/models/*")


def _link_if_comfyui():
    """server 运行时无 ComfyUI, symlink 仅在 ComfyUI 存在时执行(生图档案路径)。"""
    if os.path.exists(f"{CUI}/main.py"):
        link_into_comfyui()


def rsync(src, dst):
    # 坑⑧: rsync 不会自动创建多级父目录, 必须先 mkdir -p
    sh(f"mkdir -p '{dst}' && rsync -a '{src}/' '{dst}/'", check=True)


def rsync_parallel(src, dst, jobs=4):
    """按文件并行 rsync(4 路), 带断点续传(--append-verify)。
    冷启动实测: FUSE 单流 ~16-31MB/s, 4 文件并行可显著缩短冷启动。"""
    sh(f"mkdir -p '{dst}'")
    files = [os.path.join(dp, f) for dp, _, fs in os.walk(src) for f in fs]
    procs = []
    for f in files:
        rel = os.path.relpath(f, src)
        ddir = os.path.dirname(os.path.join(dst, rel))
        procs.append(subprocess.Popen(
            ["bash", "-c",
             f"mkdir -p '{ddir}' && rsync -a --partial --append-verify '{f}' '{os.path.join(dst, rel)}'"]))
        if len(procs) >= jobs:
            for p in procs:
                p.wait()
            procs = []
    for p in procs:
        p.wait()
    if any(p.returncode != 0 for p in procs):
        raise RuntimeError("parallel rsync failed")


def gcs_url(rel):
    return f"https://storage.googleapis.com/{GCS_BUCKET}/{rel}"


def gcs_available():
    if not GCS_BUCKET:
        return False
    try:
        req = urllib.request.Request(gcs_url(WEIGHT_FILES[0]), method="HEAD")
        with urllib.request.urlopen(req, timeout=10) as r:
            return r.status == 200
    except Exception:
        return False


def gcs_fast_enough(min_mbps=30.0):
    """坑㉒: 桶在 US-EAST1 而 Colab VM 可能分到 us-west4/asia 等,
    跨区实测仅 ~13MB/s 反而比 HF(52MB/s) 慢 → 先下 32MB 测速再定源"""
    try:
        req = urllib.request.Request(gcs_url(WEIGHT_FILES[0]), headers={"Range": "bytes=0-33554431"})
        t0 = time.time()
        with urllib.request.urlopen(req, timeout=60) as r:
            n = 0
            while True:
                chunk = r.read(4 << 20)
                if not chunk:
                    break
                n += len(chunk)
        dt = max(time.time() - t0, 0.1)
        mbps = n / 1e6 / dt
        log(f"[weights] GCS 测速 {mbps:.0f} MB/s (阈值 {min_mbps:.0f})")
        return mbps >= min_mbps
    except Exception as e:  # noqa: BLE001
        log(f"[weights] GCS 测速失败: {e}")
        return False


def stage_gcs():
    """GCS 公开读直下(HTTP Range 断点续传), 免认证, 4 文件并行(冷启动再省 ~3 分钟)。"""
    import concurrent.futures

    def dl_one(rel):
        dst = os.path.join(LOCAL_MODELS, rel)
        os.makedirs(os.path.dirname(dst), exist_ok=True)
        with urllib.request.urlopen(urllib.request.Request(gcs_url(rel), method="HEAD"), timeout=15) as r:
            total = int(r.headers["Content-Length"])
        offset = os.path.getsize(dst) if os.path.exists(dst) else 0
        if offset >= total:
            log(f"  ✓ skip {rel} (已在本地, {total/1e9:.2f} GB)")
            return
        headers = {"Range": f"bytes={offset}-"} if offset else {}
        log(f"  ↓ {rel} ({total/1e9:.2f} GB, 续传自 {offset/1e9:.2f} GB)")
        req = urllib.request.Request(gcs_url(rel), headers=headers)
        mode = "ab" if offset else "wb"
        with urllib.request.urlopen(req, timeout=3600) as r, open(dst, mode) as f:
            while True:
                chunk = r.read(16 << 20)
                if not chunk:
                    break
                f.write(chunk)
        got = os.path.getsize(dst)
        if got != total:
            raise RuntimeError(f"GCS 下载大小不符 {rel}: {got} != {total}")
        log(f"  ✓ {rel}")

    with concurrent.futures.ThreadPoolExecutor(max_workers=4) as ex:
        for fu in concurrent.futures.as_completed([ex.submit(dl_one, r) for r in WEIGHT_FILES]):
            fu.result()


def _weights_missing():
    """本档案权重缺失清单(档案根路径或已按 CLASSIFY 归位的子目录都算数)。"""
    missing = []
    for rel in WEIGHT_FILES:
        if os.path.exists(os.path.join(LOCAL_MODELS, rel)):
            continue
        base = os.path.basename(rel)
        if any(os.path.exists(os.path.join(LOCAL_MODELS, d, base))
               for d in ("diffusion_models", "text_encoders", "vae", "loras", "pdd_acc")):
            continue
        missing.append(rel)
    return missing


def _prune_foreign_dits():
    # 磁盘安全: 视频档案 DiT ~22GB/个, 同目录多档案共存可堆到 ~130GB;
    # 空间 <45GB 时清理非本档案 DiT(可重下, 换档案重跑 setup 本就会拉回)
    try:
        avail = int(sh_quiet("df -BG --output=avail /content | tail -1").strip().rstrip("G"))
    except Exception:  # noqa: BLE001
        return
    if avail >= 45:
        log(f"[weights] 磁盘余量 {avail}GB, 不清理")
        return
    own = {os.path.basename(f) for f in WEIGHT_FILES}
    dit_dir = f"{LOCAL_MODELS}/diffusion_models"
    for n in (os.listdir(dit_dir) if os.path.isdir(dit_dir) else []):
        if n.endswith(".safetensors") and n not in own:
            log(f"[weights] 磁盘吃紧({avail}GB), 清理非本档案 DiT: {n}")
            os.remove(os.path.join(dit_dir, n))


def _dir_bytes_gb():
    got = 0.0
    for dp, _dns, fns in os.walk(LOCAL_MODELS):
        for fn in fns:
            if fn.endswith((".safetensors", ".incomplete")):
                try:
                    got += os.path.getsize(os.path.join(dp, fn))
                except OSError:
                    pass
    return got / 1e9


def _weights_progress():
    """下载期每 20s 报落盘进度(HF snapshot_download 本体静默, 不报就像卡死)。"""
    import threading as _t
    def _loop():
        last = -1.0
        while True:
            time.sleep(20)
            got = _dir_bytes_gb()
            if got != last:
                log(f"[weights] 已落盘 {got:.1f} GB …")
                last = got
    th = _t.Thread(target=_loop, daemon=True)
    th.start()
    return th


def _link_into_wangp():
    """口播档案: 把预取的主权重扁平软链到 WanGP 的 ckpts/ (默认查找路径之一),
    让 WanGP 跳过自建下载、直接走 HF CDN 已落盘的副本。软链按 basename, 与
    defaults/hunyuan_avatar.json / defaults/longcat_avatar_v1_6.json 的 URL 文件名一致。"""
    if _PROFILE not in ("havatar", "longcat"):
        return
    ckpts = "/content/WanGP/ckpts"
    os.makedirs(ckpts, exist_ok=True)
    made = 0
    for rel in WEIGHT_FILES:
        src = os.path.join(LOCAL_MODELS, rel)
        if not os.path.exists(src):
            continue
        dst = os.path.join(ckpts, os.path.basename(rel))
        if os.path.lexists(dst):
            continue
        os.symlink(src, dst)
        made += 1
    log(f"[weights] symlinked {made} files into WanGP/ckpts")


def stage_weights():
    if _PROFILE == "none":
        log("[weights] profile=none — 裸 VM 模式, 跳过权重, 由 h3ctl load 按需加载")
        return
    # 坑㉕: 多档案共用 models/<dir> 时 .done 必须按档案隔离, 否则换档案后下载被跳过
    # (h3video/h3pdd/h3omni/h3pika 同目录、DiT 文件不同——profile 级标记)
    # 且标记须配合文件齐全校验(被 _prune_foreign_dits 清过的档案标记会失真)
    done_marker = f"{LOCAL_MODELS}/.done_{_PROFILE}"
    if os.path.exists(done_marker) and not _weights_missing():
        _link_if_comfyui()
        _link_into_wangp()
        log("[weights] already ready")
        return
    _prune_foreign_dits()
    os.makedirs(LOCAL_MODELS, exist_ok=True)
    _weights_progress()
    # 坑㉒结论: HF CDN 对 Colab VM 全区快(52~156MB/s), GCS 直连仅桶同区快(121MB/s),
    # 跨区只有 13~25MB/s → 源优先级改为 HF 优先, GCS/Drive 兜底
    try:
        from huggingface_hub import snapshot_download
        token = find_hf_token()
        for repo, patterns in HF_SPECS:
            log(f"[weights] source = HF {repo}")
            snapshot_download(repo, local_dir=LOCAL_MODELS,
                              allow_patterns=(patterns or WEIGHT_FILES),
                              max_workers=4, token=token or None)
        # HF 成功后校验文件齐全(防部分失败静默通过)
        missing = _weights_missing()
        if missing:
            raise RuntimeError(f"HF 拉取缺文件: {missing}")
    except Exception as e:  # noqa: BLE001
        log(f"[weights] HF 失败({e}), 降级 GCS")
        if gcs_available():
            log("[weights] fallback source = GCS")
            stage_gcs()
        else:
            raise
    open(done_marker, "w").write("ok")
    _link_if_comfyui()
    _link_into_wangp()
    log("[weights] OK")


DAEMON_SH = r"""#!/bin/bash
# v0.3 plan v2: 双进程看护 —— h3api 外壳(对外口 PORT) + ComfyUI 内核(内部口 CPORT)
# 坑⑰硬化版沿用: 长超时+连续2次失败才重启+重启宽限; 外壳轻进程宽限短
PORT=__PORT__
CPORT=__CPORT__
EXPOSE=__EXPOSE__
cd /content/ComfyUI
cfail=0
sfail=0
while true; do
  # ComfyUI 看护: 首次模型装载会阻塞 HTTP → 60s 超时+连续2次失败才重启+90s 装载宽限
  if ! curl -s -m 60 "http://127.0.0.1:${CPORT}/system_stats" >/dev/null 2>&1; then
    cfail=$((cfail+1))
    if [ $cfail -ge 2 ]; then
      echo "[daemon $(date +%T)] comfy down x2, (re)starting" >> /content/h3/daemon.log
      pkill -f "main.py --listen" 2>/dev/null; sleep 2
      nohup python3 main.py --listen 127.0.0.1 --port "${CPORT}" \
          >> /content/h3/comfyui.log 2>&1 &
      cfail=0
      sleep 90   # 装载宽限: 冷加载可能长时间阻塞响应
    fi
  else
    cfail=0
  fi
  # h3api 外壳看护: 轻进程秒起; /health 即便返回 503(comfy 未就绪)也算外壳活着
  # stdout→/dev/null（log() 已写 h3api.log，重定向同文件会双行重复）; stderr 单独留痕
  if ! curl -s -m 10 "http://127.0.0.1:${PORT}/health" >/dev/null 2>&1; then
    sfail=$((sfail+1))
    if [ $sfail -ge 2 ]; then
      echo "[daemon $(date +%T)] shell down x2, (re)starting" >> /content/h3/daemon.log
      pkill -f "h3api.py" 2>/dev/null; sleep 2
      nohup python3 /content/h3/h3api.py > /dev/null 2>> /content/h3/h3api.err.log &
      sfail=0
      sleep 12
    fi
  else
    sfail=0
  fi
  if [ "${EXPOSE}" = "cloudflared" ] && [ -x /content/h3/cloudflared ]; then
    if ! pgrep -f cloudflared >/dev/null; then
      nohup /content/h3/cloudflared tunnel --url "http://127.0.0.1:${PORT}" \
          --no-autoupdate > /content/h3/tunnel.log 2>&1 &
    fi
  fi
  sleep 15
done
"""


SERVER_DAEMON_SH = r"""#!/bin/bash
# v0.3 server 运行时守护: server 从第 0 秒起就监听 /health(phase=booting 也算活),
# 只有进程真挂了才重启; 重启后权重已在盘, server 内部只重载模型不重下载(坑⑰教训: 宽限要长)
PORT=__PORT__
EXPOSE=__EXPOSE__
fail=0
while true; do
  if ! curl -s -m 30 "http://127.0.0.1:${PORT}/health" >/dev/null 2>&1; then
    fail=$((fail+1))
    if [ $fail -ge 2 ]; then
      echo "[daemon $(date +%T)] server down x2, (re)starting" >> /content/h3/daemon.log
      pkill -f "server_h3.py" 2>/dev/null; sleep 2
      nohup python3 /content/h3/server_h3.py >> /content/h3/server.log 2>&1 &
      fail=0
      sleep 180   # 重启宽限: 重载模型可达 1-2 分钟
    fi
  else
    fail=0
  fi
  if [ "${EXPOSE}" = "cloudflared" ] && [ -x /content/h3/cloudflared ]; then
    if ! pgrep -f cloudflared >/dev/null; then
      nohup /content/h3/cloudflared tunnel --url "http://127.0.0.1:${PORT}" \
          --no-autoupdate > /content/h3/tunnel.log 2>&1 &
    fi
  fi
  sleep 15
done
"""


def stage_start():
    cfg = load_config()
    if cfg["runtime"] == "server":
        if cfg["expose"] == "cloudflared" and not os.path.exists(f"{ROOT}/cloudflared"):
            sh("wget -q -O /content/h3/cloudflared https://github.com/cloudflare/cloudflared/"
               "releases/latest/download/cloudflared-linux-amd64 && chmod +x /content/h3/cloudflared", check=True)
        script = SERVER_DAEMON_SH.replace("__PORT__", str(cfg["port"])).replace("__EXPOSE__", cfg["expose"])
        with open(f"{ROOT}/daemon.sh", "w") as f:
            f.write(script)
        os.chmod(f"{ROOT}/daemon.sh", 0o755)
        os.makedirs(f"{ROOT}/outputs", exist_ok=True)
        subprocess.Popen(["bash", f"{ROOT}/daemon.sh"], start_new_session=True,
                         stdout=open(f"{ROOT}/daemon.log", "a"), stderr=subprocess.STDOUT)
        log(f"[start] server daemon launched (runtime=server, port={cfg['port']}); "
            f"deps/weights/load 由 server 内部编排, 轮询 run_name='status' 看 phase")
        return
    # comfyui 运行时: 双进程 = h3api 外壳(cfg.port 对外) + ComfyUI(comfy_port 内部)
    comfy_port = int(cfg.get("comfy_port", cfg["port"] + 1))
    script = (DAEMON_SH.replace("__PORT__", str(cfg["port"]))
              .replace("__CPORT__", str(comfy_port))
              .replace("__EXPOSE__", cfg["expose"]))
    with open(f"{ROOT}/daemon.sh", "w") as f:
        f.write(script)
    os.chmod(f"{ROOT}/daemon.sh", 0o755)
    os.makedirs("/content/ComfyUI/output", exist_ok=True)
    subprocess.Popen(["bash", f"{ROOT}/daemon.sh"], start_new_session=True,
                     stdout=open(f"{ROOT}/daemon.log", "a"), stderr=subprocess.STDOUT)
    log(f"[start] daemon launched (shell={cfg['port']} → comfy={comfy_port}, "
        f"两进程由守护循环拉起; READY = 外壳 /state phase=ready)")


def _stage_safe(name, fn):
    """线程内异常必须落 setup.log + 触发 SETUP FAILED —— 线程异常不会传播给 join 方,
    静默死亡曾导致 symlink 失败但 SETUP DONE 照写(2026-11-22 h3pdd 实测)。"""
    try:
        fn()
    except Exception as e:  # noqa: BLE001
        import traceback as _tb
        log(f"SETUP FAILED: [{name}] {e}")
        log(_tb.format_exc())
        raise


def _bg_setup():
    try:
        stage_gate()  # 机型×档案不匹配直接止步, 不烧 CU 干无效活
        if load_config()["runtime"] == "server":
            # 启动归属反转(plan-nocomfy): deps/weights/load 全在 server 进程内编排,
            # bootstrap 只负责把 server 拉起来; .setup_done 由 server READY 后自写
            stage_start()
        else:
            # 坑㉒优化: install 与 weights 并行(互不依赖), 就绪时间省 ~1 分钟
            t1 = threading.Thread(target=_stage_safe, args=("install", stage_install))
            t2 = threading.Thread(target=_stage_safe, args=("weights", stage_weights))
            t1.start(); t2.start(); t1.join(); t2.join()
            stage_start()
            open(SETUP_DONE, "w").write(time.strftime("%Y-%m-%d %H:%M:%S"))
        log("SETUP DONE ✔" if os.path.exists(SETUP_DONE) else "SETUP SUBMITTED (server runtime)")
    except Exception as e:  # noqa: BLE001
        log(f"SETUP FAILED: {e}")

# ---------------------------------------------------------------- phases

def phase_setup():
    if os.path.exists(SETUP_DONE):
        log("setup already done, skip (delete .setup_done to redo)")
        return
    threading.Thread(target=_bg_setup, daemon=True).start()
    print("setup thread started; poll: run_name='status'")


def phase_status():
    cfg = load_config()
    port = cfg["port"]
    comfy_port = int(cfg.get("comfy_port", port + 1))
    r = sh_quiet("nvidia-smi --query-gpu=name,memory.used,memory.total --format=csv,noheader")
    print("GPU:", r.strip() or "n/a")
    print("profile:", _PROFILE, "| runtime:", cfg["runtime"], "| local models:", LOCAL_MODELS)
    print("setup:", "DONE" if os.path.exists(SETUP_DONE) else "RUNNING")
    if cfg["runtime"] == "server":
        ok = _status_server(port)
    else:
        ok = _status_shell(port, comfy_port)
    print("READY-CHECK:", "PASS" if ok else "WAIT")
    print(f"hint: 本地访问 http://127.0.0.1:{port}（经 SSH 隧道时）")


def _status_server(port):
    # server 运行时(归档): 就绪判据 = /state phase == ready
    ok = False
    try:
        with urllib.request.urlopen(f"http://127.0.0.1:{port}/state", timeout=5) as resp:
            st = json.loads(resp.read())
        print(f"server: phase={st.get('phase')} {st.get('phase_detail') or ''}")
        if st.get("error"):
            print("server error:", st["error"])
        jobs = st.get("jobs") or {}
        if jobs:
            live = {jid: j.get("state") for jid, j in jobs.items()
                    if j.get("state") in ("queued", "running")}
            print(f"jobs: total={len(jobs)} live={live or '{}'}")
        ok = st.get("phase") == "ready"
    except Exception as e:  # noqa: BLE001
        print("server: down", e)
    for lf in (f"{ROOT}/server.log",):
        if os.path.exists(lf):
            print(f"---- {os.path.basename(lf)} tail ----")
            print("".join(open(lf).readlines()[-6:]))
    return ok


def _status_shell(port, comfy_port):
    # comfyui 运行时(默认): 就绪判据 = 外壳 /state phase == ready(含 ComfyUI 可达)
    ok = False
    try:
        with urllib.request.urlopen(f"http://127.0.0.1:{port}/state", timeout=5) as resp:
            st = json.loads(resp.read())
        print(f"shell: phase={st.get('phase')} {st.get('phase_detail') or ''}")
        jobs = st.get("jobs") or {}
        if jobs:
            live = {jid: j.get("state") for jid, j in jobs.items()
                    if j.get("state") in ("queued", "running")}
            print(f"jobs: total={len(jobs)} live={live or '{}'}")
        ok = st.get("phase") == "ready"
    except Exception as e:  # noqa: BLE001
        print("shell: down", e)
    try:
        with urllib.request.urlopen(f"http://127.0.0.1:{comfy_port}/system_stats", timeout=5) as resp:
            info = json.loads(resp.read())
        dv = info.get("devices", [{}])[0]
        print(f"comfy: UP  vram_free={dv.get('vram_free')} / {dv.get('vram_total')}")
        with urllib.request.urlopen(f"http://127.0.0.1:{comfy_port}/queue", timeout=5) as resp:
            q = json.loads(resp.read())
        print(f"queue: running={len(q.get('queue_running', []))} pending={len(q.get('queue_pending', []))}")
    except Exception as e:  # noqa: BLE001
        print("comfy: down", e)
    for lf in (f"{ROOT}/h3api.log",):
        if os.path.exists(lf):
            print(f"---- {os.path.basename(lf)} tail ----")
            print("".join(open(lf).readlines()[-6:]))
    return ok


def sh_quiet(cmd):
    return subprocess.run(["bash", "-c", cmd], capture_output=True, text=True).stdout.strip()


def phase_ensure_daemon():
    """幂等守护: daemon.sh 在跑就跳过, 否则补拉一次。

    用途: h3ctl load/upscale 在「手工创建、未走 h3ctl up」的会话上也能自愈 ——
    这类会话没有 stage_start 留下的 daemon, restartPy 杀掉 ComfyUI/外壳后无人拉起,
    pollReady 会死等(2026-12-02 VSR × L4 实测踩坑)。
    """
    running = sh_quiet("pgrep -f 'bash /content/h3/daemon.sh' | head -1")
    if running and os.path.exists(f"{ROOT}/daemon.sh"):
        log("[ensure_daemon] already running (pid %s), skip" % running)
        return
    log("[ensure_daemon] daemon 缺失, 补拉 stage_start …")
    stage_start()
    log("[ensure_daemon] launched")


if __name__ in ("setup", "status", "install", "weights", "start", "ensure_daemon", "__main__"):
    fn = {"setup": phase_setup, "status": phase_status,
          "ensure_daemon": phase_ensure_daemon}.get(__name__)
    if not fn:  # 兼容旧阶段名: 顺序单跑(不推荐, 仅供手动修复)
        legacy = {"install": stage_install, "weights": stage_weights, "start": stage_start}
        legacy.get(__name__, lambda: print(f"unknown phase {__name__!r}"))()
    else:
        fn()
