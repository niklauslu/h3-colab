package main

// kaggle_image.go — h3ctl kaggle image 子命令(Kaggle T4×2 生图批处理线)。
//
// 引擎选型: ComfyUI 无头批处理(本地 127.0.0.1:8188, 无隧道/无 Gradio)。
// 一套极薄远端 runner 通吃 zimage(6B) 与 qwen21t(20B INT8, t2i + edit/多参考/中文/RGBA),
// 直接复用仓库 workflows/*_api.json 与 Colab 同源权重(Comfy-Org/*),
// ComfyUI 与模型放 /kaggle/tmp(避开 /kaggle/working 20GB 上限), 产物与 batch_results.json 落 /kaggle/working/outputs/。

import (
	"encoding/base64"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

type kaggleWeightFile struct {
	Src    string `json:"src"`    // HF 仓库内相对路径
	Subdir string `json:"subdir"` // ComfyUI/models/<subdir>
	Target string `json:"target"` // workflow 引用的文件名(含前缀)
}

type kaggleImageProfile struct {
	Name       string
	HFRepo     string
	Files      []kaggleWeightFile
	Workflows  map[string]string // mode -> workflows/<file>
	SetupSec   int
	PerJobSec  int
	DefaultStp int
}

var kaggleImageProfiles = map[string]kaggleImageProfile{
	"zimage": {
		Name:   "zimage",
		HFRepo: "Comfy-Org/z_image_turbo",
		Files: []kaggleWeightFile{
			{Src: "split_files/diffusion_models/z_image_turbo_bf16.safetensors", Subdir: "diffusion_models", Target: "diffusion_models__z_image_turbo_bf16.safetensors"},
			{Src: "split_files/text_encoders/qwen_3_4b.safetensors", Subdir: "text_encoders", Target: "text_encoders__qwen_3_4b.safetensors"},
			{Src: "split_files/vae/ae.safetensors", Subdir: "vae", Target: "vae__ae.safetensors"},
		},
		Workflows: map[string]string{
			"t2i": "zimage_t2i_api.json",
		},
		SetupSec:   360,
		PerJobSec:  90,
		DefaultStp: 8,
	},
	"qwen21t": {
		Name:   "qwen21t",
		HFRepo: "Comfy-Org/Qwen-Image-2.1",
		Files: []kaggleWeightFile{
			{Src: "diffusion_models/qwen_image_2.1_turbo_int8_convrot.safetensors", Subdir: "diffusion_models", Target: "diffusion_models__qwen_image_2.1_turbo_int8_convrot.safetensors"},
			{Src: "text_encoders/qwen3vl_8b_int8_convrot.safetensors", Subdir: "text_encoders", Target: "text_encoders__qwen3vl_8b_int8_convrot.safetensors"},
			{Src: "vae/qwen_image_2.1_vae_bf16.safetensors", Subdir: "vae", Target: "vae__qwen_image_2.1_vae_bf16.safetensors"},
		},
		Workflows: map[string]string{
			"t2i":  "qwen21t_t2i_api.json",
			"edit": "qwen21t_edit_api.json",
		},
		SetupSec:   420,
		PerJobSec:  180,
		DefaultStp: 8,
	},
}

func kaggleImageTimeoutAuto(prof kaggleImageProfile, n int) int {
	est := prof.SetupSec + n*prof.PerJobSec + 180
	return est + est/3 // 33% 安全余量
}

// cmdKaggleImage — Kaggle T4 生图批处理: 组 jobs → 注入 workflow & ComfyUI runner → push → 轮询 → 拉产物
func cmdKaggleImage(args []string) error {
	fs := flag.NewFlagSet("kaggle image", flag.ExitOnError)
	profileName := fs.String("profile", "zimage", "生图档案: zimage|qwen21t")
	mode := fs.String("mode", "t2i", "生成模式: t2i|edit(edit 仅 qwen21t 支持)")
	name := fs.String("name", "", "任务名(产物目录与 slug 组成)")
	prompt := fs.String("prompt", "", "提示词全文")
	promptFile := fs.String("prompt-file", "", "提示词文件(优先于 --prompt)")
	var refs strSlice
	fs.Var(&refs, "ref", "参考图路径(edit 模式: 第1张=画布, 第2张=材料, 最多2张), 可重复")
	seed := fs.Int64("seed", 42, "种子")
	width := fs.Int("width", 1024, "宽度(16 的倍数, t2i 生效)")
	height := fs.Int("height", 1024, "高度(16 的倍数, t2i 生效)")
	steps := fs.Int("steps", 0, "采样步数(0=档案默认 8)")
	jobsFile := fs.String("jobs", "", "批量任务清单 JSON(给了则忽略单条旗标)")
	timeout := fs.Int("timeout", 0, "kernel 执行上限秒数(0=auto)")
	dryRun := fs.Bool("dry-run", false, "只组 notebook 不推送")
	refQualityF := fs.Int("ref-quality", 85, "参考图内联 JPEG 质量")
	refMaxSideF := fs.Int("ref-max-side", 1024, "参考图内联长边上限")
	refMode := fs.String("ref-mode", "auto", "auto|inline|dataset 参考图注入方式")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if err := guardPositional(fs, 0); err != nil {
		return err
	}
	if !*dryRun {
		if err := hasBinary("kaggle"); err != nil {
			return err
		}
	}
	prof, ok := kaggleImageProfiles[*profileName]
	if !ok {
		return fmt.Errorf("未知 --profile %q (可用: zimage|qwen21t)", *profileName)
	}
	refQuality, refMaxSide = *refQualityF, *refMaxSideF

	// ---- 组任务清单 ----
	var jobs []map[string]any
	if *jobsFile != "" {
		b, err := os.ReadFile(*jobsFile)
		if err != nil {
			return err
		}
		if err := json.Unmarshal(b, &jobs); err != nil {
			return fmt.Errorf("jobs 文件解析失败: %w", err)
		}
		if len(jobs) == 0 {
			return fmt.Errorf("jobs 文件为空")
		}
		for i, j := range jobs {
			if pf, ok := j["prompt_file"].(string); ok && pf != "" {
				pb, err := os.ReadFile(pf)
				if err != nil {
					return fmt.Errorf("任务 %d prompt_file 读取失败: %w", i, err)
				}
				if s, _ := j["prompt"].(string); strings.TrimSpace(s) == "" {
					j["prompt"] = string(pb)
				}
			}
			m, _ := j["mode"].(string)
			if m == "" {
				if len(kaggleRefsOf(j)) > 0 {
					m = "edit"
				} else {
					m = "t2i"
				}
				j["mode"] = m
			}
			if _, ok := prof.Workflows[m]; !ok {
				return fmt.Errorf("任务 %d mode=%q 不被档案 %s 支持", i, m, prof.Name)
			}
			if m == "edit" && len(kaggleRefsOf(j)) == 0 {
				return fmt.Errorf("任务 %d edit 模式至少需要 1 张 refs 参考图", i)
			}
			if len(kaggleRefsOf(j)) > 2 {
				return fmt.Errorf("任务 %d refs 最多 2 张(画布 + 材料)", i)
			}
			if _, ok := j["width"]; !ok {
				j["width"] = 1024
			}
			if _, ok := j["height"]; !ok {
				j["height"] = 1024
			}
			if _, ok := j["seed"]; !ok {
				j["seed"] = 42
			}
			if _, ok := j["steps"]; !ok {
				j["steps"] = prof.DefaultStp
			}
			j["capability"] = "image"
			j["profile"] = prof.Name
		}
		if *name == "" {
			base := filepath.Base(*jobsFile)
			*name = strings.TrimSuffix(base, filepath.Ext(base))
		}
		infof(kaggleMod, "生图批量清单 %s: %d 条 (profile=%s)", *jobsFile, len(jobs), prof.Name)
	} else {
		if *name == "" {
			return fmt.Errorf("--name 必填(或用 --jobs 批量清单)")
		}
		if _, ok := prof.Workflows[*mode]; !ok {
			return fmt.Errorf("档案 %s 不支持 --mode %s (zimage 仅 t2i; qwen21t 支持 t2i|edit)", prof.Name, *mode)
		}
		p := *prompt
		if *promptFile != "" {
			b, err := os.ReadFile(*promptFile)
			if err != nil {
				return err
			}
			p = string(b)
		}
		if strings.TrimSpace(p) == "" {
			return fmt.Errorf("--prompt 或 --prompt-file 必填")
		}
		if *mode == "edit" && len(refs) == 0 {
			return fmt.Errorf("edit 模式至少需要 1 张 --ref (第1张=画布, 可选第2张=材料)")
		}
		if len(refs) > 2 {
			return fmt.Errorf("--ref 最多 2 张(画布 + 材料)")
		}
		if *seed < 0 {
			return fmt.Errorf("--seed 需 ≥ 0")
		}
		if *width < 64 || *height < 64 {
			return fmt.Errorf("--width / --height 需 ≥ 64")
		}
		stp := *steps
		if stp <= 0 {
			stp = prof.DefaultStp
		}
		job := map[string]any{
			"name":       *name,
			"mode":       *mode,
			"prompt":     p,
			"seed":       *seed,
			"width":      *width,
			"height":     *height,
			"steps":      stp,
			"capability": "image",
			"profile":    prof.Name,
		}
		if len(refs) > 0 {
			job["refs"] = []string(refs)
		}
		jobs = []map[string]any{job}
	}

	if *timeout == 0 {
		*timeout = kaggleImageTimeoutAuto(prof, len(jobs))
		infof(kaggleMod, "timeout 自动估算: %ds (%d 条 · %s)", *timeout, len(jobs), prof.Name)
	}

	user, err := kaggleUser()
	if err != nil {
		if *dryRun {
			user = "dryrun"
		} else {
			return err
		}
	}

	// ---- 参考图注入(复用视频线 inline/dataset 自动切换) ----
	var refsPreload string
	var refDatasetSlug string
	needRefs := false
	for _, j := range jobs {
		if len(kaggleRefsOf(j)) > 0 {
			needRefs = true
			break
		}
	}
	if needRefs {
		rm := *refMode
		if rm == "auto" {
			total := 0
			seenSize := map[string]bool{}
			for _, j := range jobs {
				for _, r := range kaggleRefsOf(j) {
					kname := strings.TrimSuffix(filepath.Base(r), filepath.Ext(r)) + ".jpg"
					if seenSize[kname] {
						continue
					}
					seenSize[kname] = true
					b, err := shrinkInlineImg(r)
					if err != nil {
						return err
					}
					total += base64.StdEncoding.EncodedLen(len(b))
				}
			}
			if total > 600*1024 {
				rm = "dataset"
				infof(kaggleMod, "ref-mode=auto: 内联 b64 约 %.0fKB 超 600KB 阈值 → 自动改走 dataset 挂载", float64(total)/1024)
			} else {
				rm = "inline"
			}
		}
		switch rm {
		case "inline":
			refsPreload, err = kaggleInlineRefs(jobs)
			if err != nil {
				return err
			}
		case "dataset":
			if *dryRun {
				infof(kaggleMod, "dry-run: 跳过参考图 Dataset 创建")
			} else {
				refDatasetSlug, err = kaggleRefsDataset(user, *name, jobs)
				if err != nil {
					return err
				}
			}
		default:
			return fmt.Errorf("--ref-mode 需 auto|inline|dataset, 收到 %s", *refMode)
		}
	}

	// ---- 读取仓库官方 workflows/*_api.json ----
	root := projRoot()
	wfMap := map[string]json.RawMessage{}
	for m, fname := range prof.Workflows {
		b, err := os.ReadFile(filepath.Join(root, "workflows", fname))
		if err != nil {
			return fmt.Errorf("workflow 模板缺失 workflows/%s: %w", fname, err)
		}
		wfMap[m] = json.RawMessage(b)
	}
	wfJSON, err := json.Marshal(wfMap)
	if err != nil {
		return err
	}
	filesJSON, err := json.Marshal(prof.Files)
	if err != nil {
		return err
	}
	jb, err := json.MarshalIndent(jobs, "", "  ")
	if err != nil {
		return err
	}

	slug := fmt.Sprintf("h3img-%s-%s", kaggleSafeSlug(*name), time.Now().Format("0102-1504"))
	pushDS := user + "/out-" + slug

	s1 := buildKaggleImageCell1(prof, string(filesJSON))
	s2 := buildKaggleImageCell2(prof.Name, refsPreload, string(jb), string(wfJSON), pushDS)
	md := fmt.Sprintf(`<h2>🎨 H3 Kaggle 生图批处理（h3ctl kaggle image · %s · %d 条）</h2>
<p>ComfyUI 无头批处理（本地 <code>127.0.0.1:8188</code>），与 Colab 共享官方 workflow 与权重。产物与 <code>batch_results.json</code> 在 <code>/kaggle/working/outputs/</code>。</p>
<p><b>设置</b>：Accelerator = GPU T4 x2 · Internet = On · Save &amp; Run All (Commit)</p>`, prof.Name, len(jobs))

	nb := map[string]any{
		"cells": []map[string]any{
			{"cell_type": "markdown", "metadata": map[string]any{}, "source": []string{md}},
			{"cell_type": "code", "metadata": map[string]any{}, "outputs": []any{}, "source": []string{s1}},
			{"cell_type": "code", "metadata": map[string]any{}, "outputs": []any{}, "source": []string{s2}},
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
		return fmt.Errorf("notebook %.0fKB 超过 Kaggle 1MB 上限(参考图太多或太大, 请用 --ref-mode dataset)", float64(len(nbBody))/1024)
	}

	workDir, err := os.MkdirTemp("", "h3kaggle-img")
	if err != nil {
		return err
	}
	if !*dryRun {
		defer os.RemoveAll(workDir)
	}
	if err := os.WriteFile(filepath.Join(workDir, slug+".ipynb"), nbBody, 0o644); err != nil {
		return err
	}
	dsSources := []any{}
	if refDatasetSlug != "" {
		dsSources = []any{user + "/" + refDatasetSlug}
	}
	meta := map[string]any{
		"id": user + "/" + slug, "title": slug, "code_file": slug + ".ipynb",
		"language": "python", "kernel_type": "notebook", "is_private": true,
		"enable_gpu": true, "enable_tpu": false, "enable_internet": true,
		"dataset_sources": dsSources, "competition_sources": []any{},
		"kernel_sources": []any{}, "model_sources": []any{},
		"machine_shape": "NvidiaTeslaT4",
	}
	mb, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(workDir, "kernel-metadata.json"), mb, 0o644); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(workDir, "jobs_injected.json"), jb, 0o644); err != nil {
		return err
	}

	if *dryRun {
		okf(kaggleMod, "dry-run: 生图 notebook 就绪 %s (%d 条任务, profile=%s, %.1fKB)",
			workDir, len(jobs), prof.Name, float64(len(nbBody))/1024)
		return nil
	}

	// ---- 预创建逐条外推产物 Dataset ----
	if err := kaggleEnsureOutDataset(user, "out-"+slug); err != nil {
		return err
	}

	// ---- 推送 ----
	startf(kaggleMod, "推送生图 %s/%s (T4×2, profile=%s, timeout %ds, %d 条)…", user, slug, prof.Name, *timeout, len(jobs))
	out, err := kaggleOutRetry("kernels", "push", "-p", workDir, "--accelerator", "NvidiaTeslaT4", "--timeout", fmt.Sprintf("%d", *timeout))
	if err != nil || !strings.Contains(out, "successfully pushed") {
		return fmt.Errorf("push 失败: %v | %s", err, truncate([]byte(out)))
	}
	full := user + "/" + slug
	okf(kaggleMod, "已推送: https://www.kaggle.com/code/%s", full)
	kaggleStateSave(kaggleState{Slug: full, Name: *name, PushedAt: time.Now().Format("2006-01-02 15:04:05"), Status: "QUEUED"})
	dashSaveBoardState(*name, full, *jobsFile, *timeout, jobs, "image", prof.Name)

	// ---- 轮询到终态 ----
	t0 := time.Now()
	var last string
	for {
		time.Sleep(kagglePollSec * time.Second)
		sOut, err := kaggleOutRetry("kernels", "status", full)
		if err != nil {
			warnf(kaggleMod, "status 查询失败(继续轮询): %v", err)
			continue
		}
		st := kaggleStatusOf(sOut)
		if st != last {
			waitf(kaggleMod, "%s (已等 %s)", st, time.Since(t0).Round(time.Second))
			last = st
			kaggleStateSave(kaggleState{Slug: full, Name: *name, PushedAt: time.Now().Format("2006-01-02 15:04:05"), Status: st})
		}
		switch st {
		case "COMPLETE":
			okf(kaggleMod, "运行完成(%s)", time.Since(t0).Round(time.Second))
			dest, err := kagglePull(full, "")
			if err != nil {
				return err
			}
			return kaggleImageResumeIfMissing(*jobsFile, *name, prof.Name, *refMode, dest)
		case "ERROR", "CANCEL", "CANCEL_ACKNOWLEDGED", "CANCEL_REQUESTED":
			logs, _ := kaggleOutRetry("kernels", "logs", full)
			warnf(kaggleMod, "kernel 非正常终态(%s), 尝试拉回已完成条目。日志尾部:\n%s", st, kaggleLogTail(logs))
			dest, pullErr := kagglePull(full, "")
			if pullErr != nil {
				return fmt.Errorf("kernel %s 且产物拉取失败: %v", st, pullErr)
			}
			if err := kaggleImageResumeIfMissing(*jobsFile, *name, prof.Name, *refMode, dest); err != nil {
				return err
			}
			return fmt.Errorf("kernel %s(缺失条目已自动补做, 见上方输出)", st)
		}
	}
}

// kaggleImageResumeIfMissing — 生图批量终态后对照 batch_results.json 自动补做缺失条目
func kaggleImageResumeIfMissing(jobsFile, name, profile, refMode, dest string) error {
	if jobsFile == "" || os.Getenv("H3_NO_RESUME") != "" {
		return nil
	}
	b, err := os.ReadFile(filepath.Join(dest, "outputs", "batch_results.json"))
	if err != nil {
		warnf(kaggleMod, "无 batch_results.json(%v), 跳过自动补做", err)
		return nil
	}
	var rows []map[string]any
	if json.Unmarshal(b, &rows) != nil {
		return nil
	}
	done := map[string]bool{}
	for _, r := range rows {
		if n, _ := r["name"].(string); n != "" {
			if ok, _ := r["ok"].(bool); ok {
				done[n] = true
			}
		}
	}
	raw, err := os.ReadFile(jobsFile)
	if err != nil {
		return nil
	}
	var all []map[string]any
	if json.Unmarshal(raw, &all) != nil {
		return nil
	}
	var missing []map[string]any
	for _, j := range all {
		if n, _ := j["name"].(string); n != "" && !done[n] {
			missing = append(missing, j)
		}
	}
	if len(missing) == 0 {
		return nil
	}
	names := make([]string, len(missing))
	for i, j := range missing {
		names[i], _ = j["name"].(string)
	}
	warnf(kaggleMod, "检测到 %d 条生图未完成(%s), 自动起补做 kernel…", len(missing), strings.Join(names, ","))
	tmp, err := os.CreateTemp("", "h3img-resume-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	mb, _ := json.MarshalIndent(missing, "", "  ")
	if _, err := tmp.Write(mb); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	cmd := exec.Command(self, "kaggle", "image",
		"--profile", profile,
		"--jobs", tmp.Name(),
		"--name", name+"-resume",
		"--ref-mode", refMode,
	)
	cmd.Env = append(os.Environ(), "H3_NO_RESUME=1")
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("补做生图 kernel 失败: %w", err)
	}
	return nil
}

// buildKaggleImageCell1 — 组装 Cell 1: ComfyUI 安装到 /kaggle/tmp/ComfyUI + 并行下载权重并软链
func buildKaggleImageCell1(prof kaggleImageProfile, filesJSON string) string {
	return fmt.Sprintf(`# Cell 1: ComfyUI + weights (auto-generated by h3ctl kaggle image · profile=%s)
import json, os, shutil, subprocess, sys, time
from concurrent.futures import ThreadPoolExecutor

PROFILE = %q
HF_REPO = %q
WEIGHT_FILES = json.loads(%q)

BASE_TMP = "/kaggle/tmp" if os.path.isdir("/kaggle") else os.path.abspath("kaggle_tmp")
CUI_DIR = os.path.join(BASE_TMP, "ComfyUI")
MODELS_DIR = os.path.join(BASE_TMP, "comfy_models")
os.makedirs(MODELS_DIR, exist_ok=True)
os.makedirs("/kaggle/working/outputs", exist_ok=True)

os.environ["HF_HUB_DISABLE_PROGRESS_BARS"] = "1"
os.environ["HF_XET_HIGH_PERFORMANCE"] = "1"
os.environ["HF_XET_CHUNK_CACHE_SIZE_BYTES"] = "0"
os.environ["TOKENIZERS_PARALLELISM"] = "false"

print("=" * 70, flush=True)
print(f"🎨 H3 Kaggle Image · ComfyUI headless · profile={PROFILE}", flush=True)
print("=" * 70, flush=True)
try:
    smi = subprocess.check_output(
        ["nvidia-smi", "--query-gpu=name,memory.total", "--format=csv,noheader"],
        text=True).strip().splitlines()
    for i, line in enumerate(smi):
        print(f"✅ GPU {i}: {line}", flush=True)
except Exception as e:
    print(f"⚠️ nvidia-smi unavailable: {e}", flush=True)

# 1) Clone ComfyUI into /kaggle/tmp (keeps /kaggle/working clean & under 20GB)
t0 = time.time()
if not os.path.isdir(os.path.join(CUI_DIR, ".git")):
    print("📥 Cloning ComfyUI…", flush=True)
    subprocess.run(["git", "clone", "-q", "--depth", "1", "https://github.com/comfyanonymous/ComfyUI.git", CUI_DIR], check=True)
print(f"✅ ComfyUI ready at {CUI_DIR} ({time.time() - t0:.0f}s)", flush=True)

# 2) Install ComfyUI deps without overwriting Kaggle's CUDA PyTorch
t0 = time.time()
req_src = os.path.join(CUI_DIR, "requirements.txt")
req_flt = os.path.join(BASE_TMP, "comfy_reqs_filtered.txt")
with open(req_src, encoding="utf-8") as fi, open(req_flt, "w", encoding="utf-8") as fo:
    for line in fi:
        s = line.strip().lower()
        if not s or s.startswith("#") or s.startswith(("torch", "torchvision", "torchaudio")):
            continue
        fo.write(line)
print("📦 Installing dependencies…", flush=True)
subprocess.run([sys.executable, "-m", "pip", "install", "-q", "--no-warn-conflicts",
                "--timeout", "120", "--retries", "5",
                "-r", req_flt, "huggingface_hub[hf_xet]", "hf_xet>=1.5.2"], check=True)
print(f"✅ Dependencies ready ({time.time() - t0:.0f}s)", flush=True)

# 3) Download weights in parallel (reuse attached Kaggle Dataset if present)
attached = {}
if os.path.isdir("/kaggle/input"):
    for root, _, files in os.walk("/kaggle/input"):
        for f in files:
            attached.setdefault(f, os.path.join(root, f))

def fetch_and_link(item):
    from huggingface_hub import hf_hub_download
    src = item["src"]
    subdir = item["subdir"]
    target = item["target"]
    link_dir = os.path.join(CUI_DIR, "models", subdir)
    os.makedirs(link_dir, exist_ok=True)
    link_path = os.path.join(link_dir, target)
    if os.path.exists(link_path):
        return f"✓ {target} (cached)"
    base = os.path.basename(src)
    if base in attached and os.path.getsize(attached[base]) > 0:
        real_path = attached[base]
        tag = "attached dataset"
    else:
        for attempt in range(1, 4):
            try:
                real_path = hf_hub_download(repo_id=HF_REPO, filename=src, local_dir=MODELS_DIR)
                tag = "hf"
                break
            except Exception as e:
                if attempt == 3:
                    raise
                print(f"  ⚠️ {src}: {e} — retry {attempt}/3", flush=True)
                time.sleep(5 * attempt)
    if os.path.lexists(link_path):
        os.unlink(link_path)
    os.symlink(real_path, link_path)
    sz = os.path.getsize(real_path) / 1e9
    return f"✅ {target} ({sz:.2f} GB, {tag})"

t0 = time.time()
print(f"🚀 Fetching {len(WEIGHT_FILES)} weight files from {HF_REPO}…", flush=True)
with ThreadPoolExecutor(max_workers=3) as pool:
    for msg in pool.map(fetch_and_link, WEIGHT_FILES):
        print(" ", msg, flush=True)
shutil.rmtree(os.path.join(MODELS_DIR, ".cache"), ignore_errors=True)
free_gb = shutil.disk_usage(BASE_TMP).free / 1024**3
print(f"✅ All weights linked in {time.time() - t0:.0f}s | tmp free: {free_gb:.1f} GB", flush=True)
`, prof.Name, prof.Name, prof.HFRepo, filesJSON)
}

// buildKaggleImageCell2 — 组装 Cell 2: 无头 ComfyUI 批处理 + 逐条 Dataset 外推钩子
func buildKaggleImageCell2(profile, refsPreload, jobsJSON, wfJSON, pushDS string) string {
	return refsPreload + fmt.Sprintf(`# Cell 2: Headless ComfyUI batch runner (auto-generated by h3ctl kaggle image)
import copy, glob, json, os, shutil, subprocess, sys, threading, time, traceback, urllib.request

PROFILE = %q
JOBS = json.loads(%q)
WORKFLOWS = json.loads(%q)
_PUSH_DS = %q

BASE_TMP = "/kaggle/tmp" if os.path.isdir("/kaggle") else os.path.abspath("kaggle_tmp")
CUI_DIR = os.path.join(BASE_TMP, "ComfyUI")
CUI_IN = os.path.join(CUI_DIR, "input")
CUI_OUT = os.path.join(BASE_TMP, "comfy_out")
OUT_DIR = "/kaggle/working/outputs"
COMFY_URL = "http://127.0.0.1:8188"
os.makedirs(CUI_IN, exist_ok=True)
os.makedirs(CUI_OUT, exist_ok=True)
os.makedirs(OUT_DIR, exist_ok=True)

_PUSHED = set()
def _push_one(ds, path):
    if not ds:
        return
    base = os.path.basename(path)
    if base in _PUSHED or not os.path.isfile(path):
        return
    _PUSHED.add(base)
    def _run():
        try:
            md = os.path.join(OUT_DIR, "dataset-metadata.json")
            if not os.path.exists(md):
                json.dump({"title": ds.split("/", 1)[1], "id": ds,
                           "licenses": [{"name": "CC0-1.0"}]}, open(md, "w"))
            from kaggle.api.kaggle_api_extended import KaggleApi
            api = KaggleApi()
            api.authenticate()
            api.dataset_create_version(OUT_DIR, "auto: " + base, dir_mode="skip")
            print(f"📤 PUSHED {base} -> dataset {ds}", flush=True)
        except Exception as e:
            print(f"⚠️ push {base} failed: {e}", flush=True)
    threading.Thread(target=_run, daemon=True).start()

def _die_with_kernel():
    try:
        import ctypes, signal
        ctypes.CDLL("libc.so.6").prctl(1, signal.SIGKILL)
    except Exception:
        pass

def _http_json(method, path, payload=None, timeout=60):
    data = json.dumps(payload).encode("utf-8") if payload is not None else None
    headers = {"Content-Type": "application/json"} if data is not None else {}
    req = urllib.request.Request(COMFY_URL + path, data=data, headers=headers, method=method)
    with urllib.request.urlopen(req, timeout=timeout) as resp:
        return json.loads(resp.read().decode("utf-8"))

def _wait_comfy(proc, max_wait=180):
    t0 = time.time()
    while time.time() - t0 < max_wait:
        if proc.poll() is not None:
            raise RuntimeError(f"ComfyUI exited early (rc={proc.returncode})")
        try:
            _http_json("GET", "/system_stats", timeout=5)
            return
        except Exception:
            time.sleep(2)
    raise TimeoutError("ComfyUI failed to become ready in 180s")

def _stage_ref(src_path, tag):
    if not os.path.isfile(src_path):
        raise FileNotFoundError(f"ref image not found: {src_path}")
    ext = os.path.splitext(src_path)[1] or ".jpg"
    dst_name = f"h3ref_{tag}{ext}"
    shutil.copy2(src_path, os.path.join(CUI_IN, dst_name))
    return dst_name

def _build_workflow(job, idx):
    mode = job.get("mode", "t2i")
    wf = copy.deepcopy(WORKFLOWS[mode])
    prompt = job["prompt"]
    seed = int(job.get("seed", 42))
    w = max(64, (int(job.get("width", 1024)) // 16) * 16)
    h = max(64, (int(job.get("height", 1024)) // 16) * 16)
    steps = int(job.get("steps", 8))
    prefix = f"h3img_{idx:03d}_{job.get('name', 'img')}"

    if PROFILE == "zimage":
        wf["5"]["inputs"]["text"] = prompt
        wf["12"]["inputs"]["seed"] = seed
        if steps > 0:
            wf["12"]["inputs"]["steps"] = steps
        wf["7"]["inputs"]["width"] = w
        wf["7"]["inputs"]["height"] = h
        wf["9"]["inputs"]["filename_prefix"] = prefix
    elif PROFILE == "qwen21t" and mode == "t2i":
        wf["5"]["inputs"]["prompt"] = prompt
        wf["11"]["inputs"]["noise_seed"] = seed
        wf["7"]["inputs"]["width"] = w
        wf["7"]["inputs"]["height"] = h
        wf["9"]["inputs"]["filename_prefix"] = prefix
    elif PROFILE == "qwen21t" and mode == "edit":
        wf["5"]["inputs"]["prompt"] = prompt
        wf["11"]["inputs"]["noise_seed"] = seed
        wf["9"]["inputs"]["filename_prefix"] = prefix
        refs = job.get("refs") or []
        if len(refs) < 1:
            raise ValueError("edit mode requires at least 1 ref image")
        wf["4"]["inputs"]["image"] = _stage_ref(refs[0], f"{idx}_0")
        if len(refs) >= 2:
            wf["6"]["inputs"]["image"] = _stage_ref(refs[1], f"{idx}_1")
        else:
            wf.pop("6", None)
            wf["5"]["inputs"].pop("images.image_2", None)
    return wf, w, h, seed, steps

def _run_prompt(wf):
    res = _http_json("POST", "/prompt", {"prompt": wf})
    pid = res["prompt_id"]
    while True:
        hist = _http_json("GET", f"/history/{pid}", timeout=30)
        if pid in hist:
            entry = hist[pid]
            st = entry.get("status", {})
            if st.get("status_str") == "error":
                raise RuntimeError(f"ComfyUI execution error: {st.get('messages')}")
            for node_out in (entry.get("outputs") or {}).values():
                imgs = node_out.get("images") or []
                if imgs:
                    info = imgs[0]
                    sub = info.get("subfolder", "")
                    fn = info["filename"]
                    return os.path.join(CUI_OUT, sub, fn) if sub else os.path.join(CUI_OUT, fn)
            raise RuntimeError("ComfyUI finished without output images")
        time.sleep(2)

# Start headless ComfyUI on GPU 0
env = dict(os.environ, CUDA_VISIBLE_DEVICES="0", PYTORCH_CUDA_ALLOC_CONF="expandable_segments:True")
cui_log = open(os.path.join(BASE_TMP, "comfyui.log"), "w", encoding="utf-8")
print("🚀 Starting headless ComfyUI (127.0.0.1:8188)…", flush=True)
proc = subprocess.Popen(
    [sys.executable, "-u", "main.py", "--listen", "127.0.0.1", "--port", "8188",
     "--disable-auto-launch", "--dont-print-server", "--output-directory", CUI_OUT],
    cwd=CUI_DIR, stdout=cui_log, stderr=subprocess.STDOUT, env=env, preexec_fn=_die_with_kernel)

results = []
try:
    _wait_comfy(proc)
    print(f"✅ ComfyUI ready · running {len(JOBS)} job(s)", flush=True)
    for idx, job in enumerate(JOBS, 1):
        name = str(job.get("name", f"img{idx:03d}"))
        mode = str(job.get("mode", "t2i"))
        t0 = time.time()
        rec = {"name": name, "capability": "image", "profile": PROFILE, "mode": mode, "ok": False}
        try:
            wf, w, h, seed, steps = _build_workflow(job, idx)
            rec.update(w=w, h=h, seed=seed, steps=steps)
            print(f"\n🎨 [{idx}/{len(JOBS)}] {name} · {PROFILE}/{mode} · {w}x{h} · seed={seed}", flush=True)
            src_img = _run_prompt(wf)
            ext = os.path.splitext(src_img)[1] or ".png"
            dst_name = f"{name}_seed{seed}{ext}"
            dst_path = os.path.join(OUT_DIR, dst_name)
            shutil.copy2(src_img, dst_path)
            elapsed = round(time.time() - t0, 2)
            rec.update(ok=True, path=dst_path, elapsed_s=elapsed)
            print(f"   ✅ {dst_name} · {elapsed}s", flush=True)
        except Exception as e:
            elapsed = round(time.time() - t0, 2)
            rec.update(status=f"{type(e).__name__}: {e}", elapsed_s=elapsed)
            print(f"   ❌ {name}: {rec['status']}", flush=True)
            traceback.print_exc()
        results.append(rec)
        with open(os.path.join(OUT_DIR, "batch_results.json"), "w", encoding="utf-8") as f:
            json.dump(results, f, ensure_ascii=False, indent=1)
        print("BATCH_RESULT " + json.dumps(rec, ensure_ascii=False), flush=True)
        if rec.get("ok") and rec.get("path"):
            _push_one(_PUSH_DS, rec["path"])
finally:
    proc.terminate()
    try:
        proc.wait(timeout=15)
    except Exception:
        proc.kill()
    cui_log.close()

time.sleep(3)  # let background push threads finish
ok_n = sum(1 for r in results if r.get("ok"))
print(f"\n{'✅' if ok_n == len(results) else '⚠️'} DONE {ok_n}/{len(results)}", flush=True)
print("\n==== /kaggle/working/outputs ====", flush=True)
for p in sorted(glob.glob(OUT_DIR + "/**", recursive=True)):
    if os.path.isfile(p):
        print(f"  {os.path.getsize(p) / 1e6:8.2f} MB  {p}", flush=True)
if ok_n < len(results):
    sys.exit(1)
`, profile, jobsJSON, wfJSON, pushDS)
}
