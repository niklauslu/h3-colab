package kaggle

// kaggle_upscale.go — Kaggle T4×2 视频超分入口(唯一)。SeedVR2 GGUF Q4 + BlockSwap + VAE tiling。
// 契约: 输入视频打包 Dataset → kernel clone CLI/拉权重 → 双卡各跑一条 → outputs + batch_results → 拉取。
// 不依赖 ComfyUI, 不经 SSH 隧道; 与 Colab h3ctl upscale 参数口径对齐。

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/niklauslu/h3-colab/h3ctl/internal/boardstate"
	"github.com/niklauslu/h3-colab/h3ctl/internal/cliutil"
	"github.com/niklauslu/h3-colab/h3ctl/internal/config"
	"github.com/niklauslu/h3-colab/h3ctl/internal/logx"
)

// vsrDitModel — profile → GGUF 文件名(cmeka/SeedVR2-GGUF, 下载在 kernel 内完成)
var vsrDitModel = map[string]string{
	"3b": "seedvr2_ema_3b-Q4_K_M.gguf",
	"7b": "seedvr2_ema_7b-Q4_K_M.gguf",
}

// vsrBlocks — T4 15GB 推荐 BlockSwap 数(3B≤32, 7B≤36)
var vsrBlocks = map[string]int{"3b": 32, "7b": 36}

type kaggleUpscaleJob struct {
	Name       string `json:"name"`
	Model      string `json:"model"` // 3b | 7b
	Input      string `json:"input"` // kernel 内文件名(在 /kaggle/input/<ds>/ 下)
	Resolution int    `json:"resolution"`
	BatchSize  int    `json:"batch_size"`
	Blocks     int    `json:"blocks"`
	TileSize   int    `json:"tile_size"`
	LoadCap    int    `json:"load_cap"` // >0 只处理前 N 帧(探路用)
	Seed       int    `json:"seed"`
	GPU        int    `json:"gpu"` // 0 | 1
	Output     string `json:"output"`
	Capability string `json:"capability"` // vsr
}

// cmdKaggleUpscale — 组 jobs → 上传输入 Dataset → 组 notebook → push → 轮询 → 拉产物
func cmdKaggleUpscale(args []string) error {
	fs := flag.NewFlagSet("kaggle upscale", flag.ExitOnError)
	input := fs.String("input", "", "输入视频文件或目录(必填)")
	profile := fs.String("profile", "3b,7b", "模型档(逗号分隔): 3b|7b|3b,7b(双卡并行各跑一条)")
	session := fs.String("name", "", "任务名(产物目录与 slug 组成, 缺省取输入文件名)")
	resolution := fs.Int("resolution", 896, "短边目标像素(768×448 横屏 896=2×)")
	batchSize := fs.Int("batch-size", 9, "每批帧数, 必须 4n+1")
	blocks := fs.Int("blocks", 0, "BlockSwap 数(0=按 profile 自动: 3b=32, 7b=36)")
	tileSize := fs.Int("tile-size", 512, "VAE tile 尺寸(T4 必开 tiling)")
	loadCap := fs.Int("load-cap", 0, "只处理前 N 帧(探路用, 0=全片)")
	seed := fs.Int64("seed", 42, "随机种子")
	outDir := fs.String("out", "", "产物根目录(默认读 h3ctl config output_dir)")
	timeout := fs.Int("timeout", 0, "kernel 执行上限秒数(0=按帧数自动估算)")
	dryRun := fs.Bool("dry-run", false, "只组 notebook 不推送")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if err := cliutil.GuardPositional(fs, 0); err != nil {
		return err
	}
	if !*dryRun {
		if err := cliutil.HasBinary("kaggle"); err != nil {
			return err
		}
	}
	if strings.TrimSpace(*input) == "" {
		return fmt.Errorf("--input 必填")
	}
	if (*batchSize-1)%4 != 0 || *batchSize < 1 {
		return fmt.Errorf("--batch-size 必须 4n+1 (1,5,9,13,17,…), 收到 %d", *batchSize)
	}
	var profiles []string
	for _, p := range strings.Split(*profile, ",") {
		p = strings.TrimSpace(strings.ToLower(p))
		if _, ok := vsrDitModel[p]; !ok {
			return fmt.Errorf("--profile 仅 3b|7b(可逗号组合), 收到 %q", p)
		}
		profiles = append(profiles, p)
	}
	if len(profiles) > 2 {
		return fmt.Errorf("--profile 最多两档(双 T4)")
	}

	// ---- 输入文件清单(文件或目录) ----
	var inputs []string
	fi, err := os.Stat(*input)
	if err != nil {
		return err
	}
	if fi.IsDir() {
		entries, err := os.ReadDir(*input)
		if err != nil {
			return err
		}
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			ext := strings.ToLower(filepath.Ext(e.Name()))
			if ext == ".mp4" || ext == ".mov" || ext == ".mkv" || ext == ".webm" || ext == ".avi" {
				inputs = append(inputs, filepath.Join(*input, e.Name()))
			}
		}
		if len(inputs) == 0 {
			return fmt.Errorf("目录内无视频文件: %s", *input)
		}
	} else {
		inputs = []string{*input}
	}
	// 每个输入 × 每档 profile = 一条 job; 双档时 3b→GPU0, 7b→GPU1
	jobs := make([]kaggleUpscaleJob, 0, len(inputs)*len(profiles))
	for _, ip := range inputs {
		for pi, p := range profiles {
			b := *blocks
			if b == 0 {
				b = vsrBlocks[p]
			}
			base := strings.TrimSuffix(filepath.Base(ip), filepath.Ext(ip))
			name := base + "_" + p
			jobs = append(jobs, kaggleUpscaleJob{
				Name: name, Model: p, Input: filepath.Base(ip),
				Resolution: *resolution, BatchSize: *batchSize, Blocks: b,
				TileSize: *tileSize, LoadCap: *loadCap, Seed: int(*seed), GPU: pi % 2,
				Output: "/kaggle/working/outputs/" + name + ".mp4", Capability: "vsr",
			})
		}
	}

	name := *session
	if name == "" {
		name = strings.TrimSuffix(filepath.Base(inputs[0]), filepath.Ext(inputs[0]))
	}
	// timeout 估算: 冷启动 600s + 权重下载(3B 2GB/7B 4.76GB ~180s) + 每 job 按 12s/帧×124帧×档系数
	if *timeout == 0 {
		est := 600 + 180
		for _, j := range jobs {
			coef := 1.0
			if j.Model == "7b" {
				coef = 2.5 // 7B Q4 在 T4 上约 3B 的 2–3×(待实测校准)
			}
			est += int(12*124*coef) + 120
		}
		*timeout = est + est/3
		logx.Infof(kaggleMod, "timeout 自动估算: %ds (%d jobs)", *timeout, len(jobs))
	}

	user, err := kaggleUser()
	if err != nil {
		return err
	}
	slug := fmt.Sprintf("h3vsr-%s-%s", kaggleSafeSlug(name), time.Now().Format("0102-1504"))

	// ---- 输入视频 Dataset(视频无法内联 1MB notebook) ----
	inputDS := "vsr-in-" + kaggleSafeSlug(name)
	dsWork, err := os.MkdirTemp("", "h3vsrin")
	if err != nil {
		return err
	}
	if !*dryRun {
		defer os.RemoveAll(dsWork)
	}
	for _, ip := range inputs {
		b, err := os.ReadFile(ip)
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(dsWork, filepath.Base(ip)), b, 0o644); err != nil {
			return err
		}
	}
	dsMeta := map[string]any{"title": inputDS, "id": user + "/" + inputDS,
		"licenses": []map[string]string{{"name": "CC0-1.0"}}}
	dsMB, _ := json.MarshalIndent(dsMeta, "", "  ")
	if err := os.WriteFile(filepath.Join(dsWork, "dataset-metadata.json"), dsMB, 0o644); err != nil {
		return err
	}

	// ---- 组 notebook(先组出来, dry-run 直接落盘供检查) ----
	runner, _, err := config.ReadRuntimeFile("kaggle/engine/run_seedvr2.py")
	if err != nil {
		return fmt.Errorf("引擎缺失: %w", err)
	}
	jb, err := json.MarshalIndent(jobs, "", "  ")
	if err != nil {
		return err
	}
	models := map[string]bool{}
	for _, p := range profiles {
		models[p] = true
	}
	inputMount := mountBase(user, inputDS)
	cell1 := buildKaggleVSRCell1(models)
	cell2 := buildKaggleVSRCell2(string(runner), string(jb), inputMount, len(profiles))
	md := fmt.Sprintf(`<h2>🎬 SeedVR2 视频超分（h3ctl kaggle upscale · %s）</h2>
<p>T4×2 并行: 3B/7B GGUF Q4_K_M + BlockSwap + VAE tiling, 自动回混音轨。设置: Accelerator = GPU T4 x2 · Internet = On · Save &amp; Run All。</p>`, *profile)
	nb := map[string]any{
		"cells": []map[string]any{
			{"cell_type": "markdown", "metadata": map[string]any{}, "source": []string{md}},
			{"cell_type": "code", "metadata": map[string]any{}, "outputs": []any{}, "source": []string{cell1}},
			{"cell_type": "code", "metadata": map[string]any{}, "outputs": []any{}, "source": []string{cell2}},
		},
		"metadata": map[string]any{
			"kernelspec":    map[string]any{"display_name": "Python 3", "language": "python", "name": "python3"},
			"language_info": map[string]any{"name": "python", "version": "3.11"},
		},
		"nbformat": 4, "nbformat_minor": 5,
	}
	nbBody, err := json.Marshal(nb)
	if err != nil {
		return err
	}
	if len(nbBody) > 950*1024 {
		return fmt.Errorf("notebook %.0fKB 超 1MB 上限", float64(len(nbBody))/1024)
	}
	workDir, err := os.MkdirTemp("", "h3kvsr")
	if err != nil {
		return err
	}
	if !*dryRun {
		defer os.RemoveAll(workDir)
	}
	if err := os.WriteFile(filepath.Join(workDir, slug+".ipynb"), nbBody, 0o644); err != nil {
		return err
	}
	meta := map[string]any{
		"id": user + "/" + slug, "title": slug, "code_file": slug + ".ipynb",
		"language": "python", "kernel_type": "notebook", "is_private": true,
		"enable_gpu": true, "enable_tpu": false, "enable_internet": true,
		"dataset_sources": []any{user + "/" + inputDS}, "competition_sources": []any{},
		"kernel_sources": []any{}, "model_sources": []any{},
		"machine_shape": "NvidiaTeslaT4",
	}
	mb, _ := json.MarshalIndent(meta, "", "  ")
	if err := os.WriteFile(filepath.Join(workDir, "kernel-metadata.json"), mb, 0o644); err != nil {
		return err
	}
	if *dryRun {
		logx.Okf(kaggleMod, "dry-run: notebook 就绪 %s (%d jobs, %d 档, %d 视频, %.1fKB)",
			workDir, len(jobs), len(profiles), len(inputs), float64(len(nbBody))/1024)
		return nil
	}

	// ---- 上传输入 Dataset ----
	logx.Startf(kaggleMod, "上传输入 Dataset %s (%d 视频)…", user+"/"+inputDS, len(inputs))
	out, err := kaggleOutRetry("datasets", "create", "-p", dsWork)
	if err != nil && !strings.Contains(out, "exist") && !strings.Contains(out, "409") && !strings.Contains(out, "Conflict") {
		return fmt.Errorf("输入 Dataset 创建失败: %v | %s", err, cliutil.Truncate([]byte(out)))
	}
	// 轮询 ready + 分发门禁(ready ≠ 可挂载, 参考 11/25 教训)
	for i := 0; i < 24; i++ {
		time.Sleep(10 * time.Second)
		if sOut, err := Out("datasets", "status", user+"/"+inputDS); err == nil && strings.Contains(sOut, "ready") {
			break
		}
	}
	deadline := time.Now().Add(20 * time.Minute)
	for {
		fOut, err := Out("datasets", "files", user+"/"+inputDS)
		visible := 0
		if err == nil {
			for _, ip := range inputs {
				if strings.Contains(fOut, filepath.Base(ip)) {
					visible++
				}
			}
		}
		if visible == len(inputs) {
			break
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("输入 Dataset 分发超时(20 分钟仅可见 %d/%d)", visible, len(inputs))
		}
		logx.Infof(kaggleMod, "分发中: %d/%d 视频可见, 30s 复查…", visible, len(inputs))
		time.Sleep(30 * time.Second)
	}
	logx.Okf(kaggleMod, "输入 Dataset 就绪: %s", user+"/"+inputDS)

	// ---- push + 轮询 + 拉取 ----
	logx.Startf(kaggleMod, "推送超分 %s/%s (T4×2, timeout %ds, %d jobs)…", user, slug, *timeout, len(jobs))
	pushOut, err := kaggleOutRetry("kernels", "push", "-p", workDir, "--accelerator", "NvidiaTeslaT4", "--timeout", fmt.Sprintf("%d", *timeout))
	if err != nil || !strings.Contains(pushOut, "successfully pushed") {
		return fmt.Errorf("push 失败: %v | %s", err, cliutil.Truncate([]byte(pushOut)))
	}
	full := user + "/" + slug
	logx.Okf(kaggleMod, "已推送: https://www.kaggle.com/code/%s", full)
	kaggleStateSave(kaggleState{Slug: full, Name: name, PushedAt: time.Now().Format("2006-01-02 15:04:05"), Status: "QUEUED"})
	boardstateSaveVSR(name, full, len(jobs))

	t0 := time.Now()
	var last string
	for {
		time.Sleep(kagglePollSec * time.Second)
		sOut, err := kaggleOutRetry("kernels", "status", full)
		if err != nil {
			logx.Warnf(kaggleMod, "status 查询失败(继续轮询): %v", err)
			continue
		}
		st := StatusOf(sOut)
		if st != last {
			logx.Waitf(kaggleMod, "%s (已等 %s)", st, time.Since(t0).Round(time.Second))
			last = st
			kaggleStateSave(kaggleState{Slug: full, Name: name, PushedAt: time.Now().Format("2006-01-02 15:04:05"), Status: st})
		}
		switch st {
		case "COMPLETE":
			logx.Okf(kaggleMod, "运行完成(%s)", time.Since(t0).Round(time.Second))
			_, perr := kagglePullInRoot(full, *outDir)
			return perr
		case "ERROR", "CANCEL", "CANCEL_ACKNOWLEDGED", "CANCEL_REQUESTED":
			logs, _ := kaggleOutRetry("kernels", "logs", full)
			logx.Warnf(kaggleMod, "kernel 非正常终态(%s), 日志尾部:\n%s", st, kaggleLogTail(logs))
			_, perr := kagglePullInRoot(full, *outDir)
			if perr != nil {
				return fmt.Errorf("kernel %s 且产物拉取失败: %v", st, perr)
			}
			return fmt.Errorf("kernel %s(见上方日志)", st)
		}
	}
}

// boardstateSaveVSR — 看板快照(走 boardstate 包, 不反向依赖 dashboard)
func boardstateSaveVSR(name, slug string, n int) {
	jobs := make([]map[string]any, n)
	for i := range jobs {
		jobs[i] = map[string]any{"name": fmt.Sprintf("vsr-%d", i+1), "capability": "vsr", "mode": "upscale"}
	}
	boardstate.Save(name, slug, "", 0, jobs, "vsr", "", FramesOf, RefsOf)
}

// buildKaggleVSRCell1 — 装 CLI + 下载权重(3B/7B GGUF + VAE)
func buildKaggleVSRCell1(models map[string]bool) string {
	var b strings.Builder
	b.WriteString(`import os, subprocess, sys
CLI = "/kaggle/tmp/vsr_cli"
MD = "/kaggle/tmp/vsr_models"
os.makedirs(MD, exist_ok=True)
os.environ["HF_HUB_DISABLE_PROGRESS_BARS"] = "1"
os.environ["HF_XET_HIGH_PERFORMANCE"] = "1"

if not os.path.isfile(CLI + "/inference_cli.py"):
    print("⬇️ clone SeedVR2 CLI…", flush=True)
    subprocess.run(["git", "clone", "--depth", "1", "https://github.com/numz/ComfyUI-SeedVR2_VideoUpscaler.git", CLI], check=True)
    subprocess.run([sys.executable, "-m", "pip", "install", "-q", "-r", CLI + "/requirements.txt"], check=True)
print("✅ SeedVR2 CLI ready", flush=True)

from huggingface_hub import hf_hub_download
def dl(repo, fn, dest):
    target = os.path.join(dest, fn)
    if os.path.isfile(target) and os.path.getsize(target) > 0:
        print(f"  cache hit: {fn}", flush=True); return
    print(f"  ⬇️ {repo}:{fn}…", flush=True)
    src = hf_hub_download(repo_id=repo, filename=fn)
    os.symlink(src, target)

print("⬇️ VAE…", flush=True)
dl("numz/SeedVR2_comfyUI", "ema_vae_fp16.safetensors", MD)
`)
	if models["3b"] {
		b.WriteString(`print("⬇️ 3B Q4_K_M…", flush=True)
dl("cmeka/SeedVR2-GGUF", "seedvr2_ema_3b-Q4_K_M.gguf", MD)
`)
	}
	if models["7b"] {
		b.WriteString(`print("⬇️ 7B Q4_K_M…", flush=True)
dl("cmeka/SeedVR2-GGUF", "seedvr2_ema_7b-Q4_K_M.gguf", MD)
`)
	}
	b.WriteString(`print("✅ weights ready", flush=True)
`)
	return b.String()
}

// buildKaggleVSRCell2 — 写 runner → 双卡并行跑 jobs → 结果落盘
func buildKaggleVSRCell2(runner, jobsJSON, inputMount string, workers int) string {
	tpl := `import os, sys, json, subprocess, time
RUNNER_CODE = r'''__RUNNER__'''
with open("/kaggle/tmp/run_seedvr2.py", "w", encoding="utf-8") as f:
    f.write(RUNNER_CODE)

JOBS = json.loads(r'''__JOBS__''')
INPUT_MOUNT = "__INPUT_MOUNT__"
DIT = {"3b": "seedvr2_ema_3b-Q4_K_M.gguf", "7b": "seedvr2_ema_7b-Q4_K_M.gguf"}
for j in JOBS:
    j["input_path"] = INPUT_MOUNT + "/" + j["input"]

os.makedirs("/kaggle/working/outputs", exist_ok=True)
open("/kaggle/working/outputs/batch_results.json", "w").close()

# 按 GPU 分组, 同卡串行; 双卡并行(3B/7B 各一卡)
from concurrent.futures import ThreadPoolExecutor
def run_on_gpu(gpu):
    mine = [j for j in JOBS if j.get("gpu", 0) == gpu]
    for j in mine:
        cmd = [sys.executable, "-u", "/kaggle/tmp/run_seedvr2.py",
               "--video", j["input_path"], "--output", j["output"],
               "--name", j["name"], "--dit-model", DIT[j["model"]],
               "--resolution", str(j["resolution"]), "--batch-size", str(j["batch_size"]),
               "--blocks", str(j["blocks"]), "--tile-size", str(j["tile_size"])]
        if j.get("load_cap", 0) > 0:
            cmd += ["--load-cap", str(j["load_cap"])]
        env = dict(os.environ, CUDA_VISIBLE_DEVICES=str(gpu),
                   PYTORCH_CUDA_ALLOC_CONF="expandable_segments:True")
        print(f"🚀 GPU {gpu}: {j['name']} start", flush=True)
        t = time.time()
        p = subprocess.run(cmd, env=env)
        print(f"✅ GPU {gpu}: {j['name']} rc={p.returncode} wall={time.time()-t:.0f}s", flush=True)

with ThreadPoolExecutor(max_workers=__WORKERS__) as pool:
    list(pool.map(run_on_gpu, range(__WORKERS__)))

print("\n==== batch_results.json ====", flush=True)
print(open("/kaggle/working/outputs/batch_results.json").read(), flush=True)
`
	s := strings.ReplaceAll(tpl, "__RUNNER__", runner)
	s = strings.ReplaceAll(s, "__JOBS__", jobsJSON)
	s = strings.ReplaceAll(s, "__INPUT_MOUNT__", inputMount)
	s = strings.ReplaceAll(s, "__WORKERS__", fmt.Sprintf("%d", workers))
	return s
}
