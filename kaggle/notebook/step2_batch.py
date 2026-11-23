# Step 2: jobs -> write engine -> run (no Gradio, no tunnel; h3-colab kaggle fork)
# 产物: /kaggle/working/outputs/*.mp4 + batch_results.json(逐条耗时/显存峰值)
import os, sys, json, codecs, re, time, subprocess, glob, threading

JOBS = json.load(open("jobs_injected.json"))

if os.path.exists("h3_settings.json"):  # Step 1 的选择(变体/模型目录), Commit 模式下两格同一会话, 直接读
    for k, v in json.load(open("h3_settings.json")).items():
        os.environ.setdefault(k, v)

with open("run_h3_batch.py", "w", encoding="utf-8") as f:
    f.write(ENGINE_CODE)
print(f"✅ run_h3_batch.py written ({ENGINE_CODE.count(chr(10))} lines) | {len(JOBS)} job(s)", flush=True)

import psutil


def _die_with_kernel():  # 引擎随 kernel 一起死, 不留孤儿占着两张卡
    try:
        import ctypes, signal
        ctypes.CDLL("libc.so.6").prctl(1, signal.SIGKILL)
    except Exception:
        pass


env = dict(os.environ, PYTHONWARNINGS="ignore", TQDM_DISABLE="1", PYTORCH_CUDA_ALLOC_CONF="expandable_segments:True")
os.makedirs("/kaggle/working/outputs", exist_ok=True)
json.dump(JOBS, open("/kaggle/working/jobs.json", "w"), ensure_ascii=False, indent=1)

print("🚀 Starting H3 batch engine (T4 x2 tensor-parallel)…", flush=True)
proc = subprocess.Popen([sys.executable, "-u", "run_h3_batch.py", "/kaggle/working/jobs.json"],
                        stdout=subprocess.PIPE, stderr=subprocess.STDOUT, env=env, preexec_fn=_die_with_kernel)
_peak = {"ram": 0.0}


def _watch_ram():
    while proc.poll() is None:
        try:
            vm = psutil.virtual_memory()
            _peak["ram"] = max(_peak["ram"], (vm.total - vm.available) / 1024 ** 3)
        except Exception:
            pass
        time.sleep(0.5)


threading.Thread(target=_watch_ram, daemon=True).start()

# 按字节读, 保住 \r: 引擎用回车原地刷新进度行, 文本模式管道会把每次刷新变成一行
decoder = codecs.getincrementaldecoder("utf-8")(errors="replace")
pending = ""
while True:
    chunk = os.read(proc.stdout.fileno(), 65536)
    if not chunk:
        break
    pending += decoder.decode(chunk)
    parts = re.split(r"(?<=[\r\n])", pending)
    pending = parts.pop()
    out = "".join(parts)
    if out:
        sys.stdout.write(out)
        sys.stdout.flush()
sys.stdout.write(pending)
sys.stdout.flush()
rc = proc.wait()
print(f"\n{'✅' if rc == 0 else '❌'} ENGINE_EXIT={rc} | peak RAM {_peak['ram']:.1f} GB", flush=True)
if rc == -9:
    print("   SIGKILL = out of RAM", flush=True)

print("\n==== /kaggle/working/outputs ====", flush=True)
for p in sorted(glob.glob("/kaggle/working/outputs/**", recursive=True)):
    if os.path.isfile(p):
        print(f"  {os.path.getsize(p) / 1e6:8.2f} MB  {p}", flush=True)
if os.path.exists("/kaggle/working/outputs/batch_results.json"):
    print("\n==== batch_results.json ====", flush=True)
    print(open("/kaggle/working/outputs/batch_results.json").read(), flush=True)
