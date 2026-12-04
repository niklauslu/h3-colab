# Step 1: InfiniteTalk — WanGP 主线 + 依赖 + INT8 权重（h3ctl kaggle avatar 注入）
# 与 H3 视频线不同：InfiniteTalk 走 DeepBeepMeep/Wan2GP 主线 shared.api（headless），
# 不用 ComfyUI、不用隧道。本 cell 只负责装好环境与权重，生成在 Step 2。

import os
import sys
import time
import shutil
import subprocess

os.environ["HF_HUB_DISABLE_PROGRESS_BARS"] = "1"
os.environ["HF_XET_HIGH_PERFORMANCE"] = "1"
os.environ["HF_XET_CHUNK_CACHE_SIZE_BYTES"] = "0"
os.environ["TOKENIZERS_PARALLELISM"] = "false"

WAN_ROOT = "/kaggle/tmp/WanGP" if os.path.isdir("/kaggle") else os.path.abspath("WanGP")
CKPT_DIR = os.path.join(WAN_ROOT, "ckpts")
WAN_COMMIT = ""  # 空=主线 HEAD（v20，含 infinitetalk）；CI 可钉 commit

# InfiniteTalk 官方 INT8 主权重 + lightx2v 4 步 LoRA（URL 2026-12-05 HEAD=200 核实）
HF_BASE = "https://huggingface.co/DeepBeepMeep/Wan2.1/resolve/main"
WEIGHTS = [
    ("", "wan2.1_infinitetalk_single_14B_quanto_mbf16_int8.safetensors", 14.0),
    ("loras_accelerators/", "Wan21_I2V_14B_lightx2v_cfg_step_distill_lora_rank64.safetensors", 0.3),
]

print("=" * 70)
print("🎙️ InfiniteTalk I2V — WanGP headless (h3ctl kaggle avatar)")
print("=" * 70)
smi = subprocess.check_output(
    ["nvidia-smi", "--query-gpu=name,memory.total", "--format=csv,noheader"], text=True).strip().splitlines()
for i, line in enumerate(smi):
    print(f"✅ GPU {i}: {line}")
print(f"RAM: {shutil.disk_usage('/').free / 1024**3:.0f} GB free")

# ---- 1. WanGP 主线 ----
t0 = time.time()
if not os.path.isdir(os.path.join(WAN_ROOT, ".git")):
    print("\n📥 Fetching Wan2GP (mainline, headless API)...")
    subprocess.run(["git", "init", "-q", WAN_ROOT], check=True)
    subprocess.run(["git", "-C", WAN_ROOT, "remote", "add", "origin",
                    "https://github.com/DeepBeepMeep/Wan2GP.git"], check=True)
ref = WAN_COMMIT or "HEAD"
subprocess.run(["git", "-C", WAN_ROOT, "fetch", "-q", "--depth", "1", "origin", ref], check=True)
subprocess.run(["git", "-C", WAN_ROOT, "reset", "-q", "--hard", "FETCH_HEAD"], check=True)
print(f"✅ Wan2GP @ {ref} ({time.time() - t0:.0f}s)")

# ---- 2. 依赖（InfiniteTalk/WanGP headless 所需；避开完整 requirements 的 nightly 坑）----
# 2026-12-05 真机坑: WanGP utils.py 顶层 `import ffmpeg` = ffmpeg-python(不是 imageio-ffmpeg 二进制),
# 漏装会在排队 1.5h 后进 Step2 秒失败。媒体相关按 requirements 一次补齐, 不在队列里逐个试错。
print("📦 Installing dependencies...")
t0 = time.time()
subprocess.run([sys.executable, "-m", "pip", "install", "-q", "--no-warn-conflicts", "--timeout", "120", "--retries", "5",
                "mmgp==3.8.2", "comfy-kitchen==0.2.35", "transformers==4.54.0", "diffusers==0.36.0",
                "gguf==0.17.1", "optimum-quanto==0.2.7", "accelerate>=1.1.1",
                "huggingface_hub[hf_xet]", "hf_xet>=1.5.2", "sentencepiece", "soundfile",
                "imageio", "imageio-ffmpeg", "ffmpeg-python", "librosa", "einops", "psutil",
                "moviepy==1.0.3", "av", "mutagen", "pyloudnorm", "tqdm", "tokenizers",
                "safetensors", "filelock",
                # wgp.py 顶层启动链: git=GitPython 缺它 Step2 秒失败
                # gradio 必须钉 5.29: WanGP v20.41 的 gradio_frontend_patch 硬读 5.29 的 asset 名
                #   (Dropdown-DSZkNuau.js 等), Kaggle 预装版哈希不符 -> Step2 import wgp 时 FileNotFoundError
                "gitpython", "requests", "orjson", "loguru", "opencv-python",
                "einshape", "num2words", "gradio==5.29.0",
                # 模型/文本编码器懒加载链(逐层试错代价=每次排队 15-30min, 一次补齐):
                #   ftfy=transformers CLIP/T5 tokenizer 依赖(probe8 175s 走到模型加载才暴露)
                "ftfy", "regex", "tiktoken", "piexif", "python-dateutil", "omegaconf",
                "easydict", "pydantic", "scipy", "timm", "open_clip_torch",
                "nvidia-ml-py", "xxhash", "stringzilla", "munch"], check=True)
print(f"✅ Dependencies installed ({time.time() - t0:.0f}s)")

# ---- 2b. 轻量冒烟: 只探纯 import 包(ffmpeg/git/cv2), 不 import wgp ----
# 教训: import wgp 会触发 gradio 组件注册读 frontend js, 在 Kaggle 预装 gradio 下误报 FileNotFoundError;
# 真实引擎 probe2 证明 import wgp 本身可用(走到 utils.py import ffmpeg 才失败)。故只验已踩过的两个纯包。
print("🔍 Smoke test: 关键纯 import 包...")
smoke = subprocess.run([sys.executable, "-c",
                        "import ffmpeg, git, cv2, imageio; print('DEPS_OK')"],
                       capture_output=True, text=True, timeout=60)
print((smoke.stdout + "\n" + smoke.stderr)[-800:], flush=True)
if smoke.returncode != 0 or "DEPS_OK" not in smoke.stdout:
    raise RuntimeError("关键依赖缺失 — 见上方日志; 补齐后重推")
print("✅ 关键依赖 OK")

# ---- 3. 权重（INT8 主权重 + LoRA；VAE/TE 由 WanGP handler 按 architecture 自动补全 HF 直连）----
os.makedirs(CKPT_DIR, exist_ok=True)
attached = {}
if os.path.isdir("/kaggle/input"):
    for root, _, files in os.walk("/kaggle/input"):
        for f in files:
            attached.setdefault(f, os.path.join(root, f))

def fetch(sub, filename, size_gb):
    dest = os.path.join(CKPT_DIR, filename)
    if os.path.exists(dest) and os.path.getsize(dest) > 0:
        return f"✓ {filename} (cached)"
    src = attached.get(filename)
    if src and os.path.getsize(src) > 0:
        os.symlink(src, dest)
        return f"✓ {filename} (from attached dataset)"
    from huggingface_hub import hf_hub_download
    for attempt in range(1, 4):
        try:
            path = hf_hub_download("DeepBeepMeep/Wan2.1", sub + filename, local_dir=CKPT_DIR)
            # hf_hub_download 保留子目录，软链到 ckpts 根方便引擎按 basename 探测
            if os.path.abspath(path) != os.path.abspath(dest):
                if os.path.lexists(dest):
                    os.remove(dest)
                os.symlink(path, dest)
            return f"✅ {filename} ({size_gb:.1f} GB)"
        except Exception as e:
            if attempt == 3:
                raise
            print(f"  ⚠️ {filename}: {e} — retry {attempt}/3", flush=True)
            time.sleep(5 * attempt)

print(f"\n🚀 Downloading InfiniteTalk weights to {CKPT_DIR}...")
t0 = time.time()
for sub, fn, gb in WEIGHTS:
    print("  " + fetch(sub, fn, gb), flush=True)
print(f"✅ Weights ready in {time.time() - t0:.0f}s")

# 写 env 供 Step 2 读（Commit 模式同一会话）
import json
json.dump({"WAN_ROOT": WAN_ROOT, "CKPT_DIR": CKPT_DIR}, open("infinitetalk_settings.json", "w"))
print("=" * 70)
print(f"✅ Step 1 DONE | WanGP={WAN_ROOT} | ckpts={CKPT_DIR}")
print("=" * 70)
