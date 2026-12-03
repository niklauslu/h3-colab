package kaggle

// kaggle_image.go — h3ctl kaggle image 子命令(Kaggle T4×2 生图批处理线)。
//
// 引擎选型: ComfyUI 无头批处理(本地 127.0.0.1:8188, 无隧道/无 Gradio)。
// 一套极薄远端 runner 通吃 zimage(6B) 与 qwen21t(20B INT8, t2i + edit/多参考/中文/RGBA),
// 直接复用仓库 runtime/workflows/*_api.json 与 Colab 同源权重(Comfy-Org/*),
// ComfyUI 与模型放 /kaggle/tmp(避开 /kaggle/working 20GB 上限), 产物与 batch_results.json 落 /kaggle/working/outputs/。

import (
	"crypto/sha1"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/niklauslu/h3-colab/h3ctl/internal/boardstate"
	"github.com/niklauslu/h3-colab/h3ctl/internal/cliutil"
	"github.com/niklauslu/h3-colab/h3ctl/internal/config"
	"github.com/niklauslu/h3-colab/h3ctl/internal/logx"
)

type kaggleLoraSpec struct {
	Src      string  `json:"src"`
	Kind     string  `json:"kind"`           // hf | ds | url | local
	Repo     string  `json:"repo,omitempty"` // hf: owner/repo; ds: user/slug
	File     string  `json:"file,omitempty"` // hf/ds 相对路径; local 本地路径
	URL      string  `json:"url,omitempty"`  // url 来源
	Name     string  `json:"name"`           // ComfyUI models/loras/ 目标文件名
	Strength float64 `json:"strength"`
}

type kaggleWeightFile struct {
	Repo   string `json:"repo,omitempty"` // 可选独立 HF 仓库(空则用 profile 默认 HF_REPO)
	Src    string `json:"src"`            // HF 仓库内相对路径
	Subdir string `json:"subdir"`         // ComfyUI/models/<subdir>
	Target string `json:"target"`         // workflow 引用的文件名(含前缀)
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

func kaggleImageTimeoutAuto(prof kaggleImageProfile, n, workers int) int {
	if workers < 1 {
		workers = 1
	}
	perWorker := (n + workers - 1) / workers
	est := prof.SetupSec + perWorker*prof.PerJobSec + 180
	if workers > 1 {
		est += 90 // 错峰首载余量
	}
	return est + est/3 // 33% 安全余量
}

func parseKaggleUpscaleScale(raw any) (int, error) {
	switch v := raw.(type) {
	case nil:
		return 0, nil
	case int:
		if v == 0 || v == 2 || v == 4 {
			return v, nil
		}
		return 0, fmt.Errorf("upscale 仅支持 2x|4x，收到 %d", v)
	case float64:
		iv := int(v)
		if float64(iv) == v && (iv == 0 || iv == 2 || iv == 4) {
			return iv, nil
		}
		return 0, fmt.Errorf("upscale 仅支持 2x|4x，收到 %v", v)
	case string:
		s := strings.ToLower(strings.TrimSpace(v))
		switch s {
		case "":
			return 0, nil
		case "2", "2x":
			return 2, nil
		case "4", "4x":
			return 4, nil
		default:
			return 0, fmt.Errorf("upscale 仅支持 2x|4x，收到 %q", v)
		}
	default:
		return 0, fmt.Errorf("upscale 格式不支持: %v", raw)
	}
}

func resolveKaggleUpscaleModel(modelRaw string) (kaggleWeightFile, error) {
	m := strings.TrimSpace(modelRaw)
	if m == "" || strings.EqualFold(m, "4x-ultrasharp") {
		return kaggleWeightFile{
			Repo:   "Kim2091/UltraSharp",
			Src:    "4x-UltraSharp.safetensors",
			Subdir: "upscale_models",
			Target: "4x-UltraSharp.safetensors",
		}, nil
	}
	if strings.HasPrefix(m, "hf:") {
		rest := strings.TrimPrefix(m, "hf:")
		parts := strings.SplitN(rest, ":", 2)
		if len(parts) != 2 || !strings.Contains(parts[0], "/") || strings.TrimSpace(parts[1]) == "" {
			return kaggleWeightFile{}, fmt.Errorf("--upscale-model hf 格式应为 hf:owner/repo:file，收到 %q", modelRaw)
		}
		repo, file := strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1])
		return kaggleWeightFile{
			Repo:   repo,
			Src:    file,
			Subdir: "upscale_models",
			Target: loraUniqueName("up:"+repo+":"+file, file),
		}, nil
	}
	return kaggleWeightFile{}, fmt.Errorf("--upscale-model 仅支持 4x-UltraSharp 或 hf:owner/repo:file，收到 %q", modelRaw)
}

// cmdKaggleImage — Kaggle T4 生图批处理: 组 jobs → 注入 workflow & ComfyUI runner → push → 轮询 → 拉产物
func cmdKaggleImage(args []string) error {
	fs := flag.NewFlagSet("kaggle image", flag.ExitOnError)
	profileName := fs.String("profile", "zimage", "生图档案: zimage|qwen21t")
	mode := fs.String("mode", "t2i", "生成模式: t2i|edit|upscale (edit 仅 qwen21t; upscale 对已有图片直接超分)")
	name := fs.String("name", "", "任务名(产物目录与 slug 组成)")
	prompt := fs.String("prompt", "", "提示词全文")
	promptFile := fs.String("prompt-file", "", "提示词文件(优先于 --prompt)")
	var refs cliutil.StrSlice
	fs.Var(&refs, "ref", "参考图路径(edit: 最多2张; upscale: 1张源图), 可重复")
	var loraFlags cliutil.StrSlice
	fs.Var(&loraFlags, "lora", "LoRA 权重(可重复): hf:repo:file[@0.8] | ds:user/slug:file[@0.8] | https://...[@0.8] | /local/file.safetensors[@0.8]")
	upscaleFlag := fs.String("upscale", "", "生图/图片超分倍率: 2x|4x (upscale 模式默认 2x)")
	upscaleModelFlag := fs.String("upscale-model", "4x-UltraSharp", "图片超分模型: 4x-UltraSharp | hf:owner/repo:file")
	seed := fs.Int64("seed", 42, "种子")
	width := fs.Int("width", 1024, "宽度(16 的倍数, t2i 生效)")
	height := fs.Int("height", 1024, "高度(16 的倍数, t2i 生效)")
	steps := fs.Int("steps", 0, "采样步数(0=档案默认 8)")
	workersFlag := fs.String("workers", "auto", "并行 GPU 数: auto|1|2(auto: zimage 且 ≥8 条自动双卡)")
	jobsFile := fs.String("jobs", "", "批量任务清单 JSON(给了则忽略单条旗标)")
	outDir := fs.String("out", "", "产物根目录(默认读 h3ctl config output_dir, 缺省 ~/.h3ctl/outputs)")
	timeout := fs.Int("timeout", 0, "kernel 执行上限秒数(0=auto)")
	dryRun := fs.Bool("dry-run", false, "只组 notebook 不推送")
	refQualityF := fs.Int("ref-quality", 85, "参考图内联 JPEG 质量")
	refMaxSideF := fs.Int("ref-max-side", 1024, "参考图内联长边上限")
	refMode := fs.String("ref-mode", "auto", "auto|inline|dataset 参考图注入方式")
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
	prof, ok := kaggleImageProfiles[*profileName]
	if !ok {
		return fmt.Errorf("未知 --profile %q (可用: zimage|qwen21t)", *profileName)
	}
	defaultUpscale, err := parseKaggleUpscaleScale(*upscaleFlag)
	if err != nil {
		return err
	}
	upscaleModelWF, err := resolveKaggleUpscaleModel(*upscaleModelFlag)
	if err != nil {
		return err
	}
	imgOpts := refImgOpts{Quality: *refQualityF, MaxSide: *refMaxSideF}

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
				if len(RefsOf(j)) > 0 {
					m = "edit"
				} else {
					m = "t2i"
				}
				j["mode"] = m
			}
			if m != "upscale" {
				if _, ok := prof.Workflows[m]; !ok {
					return fmt.Errorf("任务 %d mode=%q 不被档案 %s 支持", i, m, prof.Name)
				}
			}
			if m == "edit" && len(RefsOf(j)) == 0 {
				return fmt.Errorf("任务 %d edit 模式至少需要 1 张 refs 参考图", i)
			}
			if m == "upscale" && len(RefsOf(j)) != 1 {
				return fmt.Errorf("任务 %d upscale 模式需要 1 张 refs 源图", i)
			}
			if len(RefsOf(j)) > 2 {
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
			upScale := defaultUpscale
			if rawUp, has := j["upscale"]; has {
				upScale, err = parseKaggleUpscaleScale(rawUp)
				if err != nil {
					return fmt.Errorf("任务 %d %w", i, err)
				}
			}
			if m == "upscale" && upScale == 0 {
				upScale = 2
			}
			if upScale > 0 {
				j["upscale"] = upScale
				j["upscale_model"] = upscaleModelWF.Target
			} else {
				delete(j, "upscale")
			}
			j["capability"] = "image"
			j["profile"] = prof.Name
		}
		if *name == "" {
			base := filepath.Base(*jobsFile)
			*name = strings.TrimSuffix(base, filepath.Ext(base))
		}
		logx.Infof(kaggleMod, "生图批量清单 %s: %d 条 (profile=%s)", *jobsFile, len(jobs), prof.Name)
	} else {
		if *name == "" {
			return fmt.Errorf("--name 必填(或用 --jobs 批量清单)")
		}
		if *mode != "upscale" {
			if _, ok := prof.Workflows[*mode]; !ok {
				return fmt.Errorf("档案 %s 不支持 --mode %s (zimage 仅 t2i|upscale; qwen21t 支持 t2i|edit|upscale)", prof.Name, *mode)
			}
		}
		p := *prompt
		if *promptFile != "" {
			b, err := os.ReadFile(*promptFile)
			if err != nil {
				return err
			}
			p = string(b)
		}
		if *mode != "upscale" && strings.TrimSpace(p) == "" {
			return fmt.Errorf("--prompt 或 --prompt-file 必填")
		}
		if *mode == "edit" && len(refs) == 0 {
			return fmt.Errorf("edit 模式至少需要 1 张 --ref (第1张=画布, 可选第2张=材料)")
		}
		if *mode == "upscale" && len(refs) != 1 {
			return fmt.Errorf("upscale 模式需要 1 张 --ref 源图")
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
		upScale := defaultUpscale
		if *mode == "upscale" && upScale == 0 {
			upScale = 2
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
		if upScale > 0 {
			job["upscale"] = upScale
			job["upscale_model"] = upscaleModelWF.Target
		}
		jobs = []map[string]any{job}
	}

	// ---- 解析并准备 LoRA (hf / ds / url / local 自动打包 Dataset) ----
	var defaultLoras []kaggleLoraSpec
	for _, raw := range loraFlags {
		sp, err := parseKaggleLoraSpec(raw, 0.8)
		if err != nil {
			return fmt.Errorf("--lora %q 解析失败: %w", raw, err)
		}
		defaultLoras = append(defaultLoras, sp)
	}

	workers := 1
	switch *workersFlag {
	case "auto":
		if prof.Name == "zimage" && len(jobs) >= 8 {
			workers = 2
		}
	case "1":
		workers = 1
	case "2":
		workers = 2
	default:
		return fmt.Errorf("--workers 需 auto|1|2, 收到 %s", *workersFlag)
	}
	if workers > len(jobs) {
		workers = len(jobs)
	}

	if *timeout == 0 {
		*timeout = kaggleImageTimeoutAuto(prof, len(jobs), workers)
		logx.Infof(kaggleMod, "timeout 自动估算: %ds (%d 条 · %s · %d 卡)", *timeout, len(jobs), prof.Name, workers)
	}

	user, err := kaggleUser()
	if err != nil {
		if *dryRun {
			user = "dryrun"
		} else {
			return err
		}
	}

	loraFiles, loraDatasets, err := kagglePrepareLoras(user, *name, jobs, defaultLoras, *dryRun)
	if err != nil {
		return err
	}
	if len(loraFiles) > 0 {
		logx.Infof(kaggleMod, "已挂载 %d 个 LoRA 权重 (dataset 来源 %d 个)", len(loraFiles), len(loraDatasets))
	}

	// ---- 参考图注入(复用视频线 inline/dataset 自动切换) ----
	var refsPreload string
	var refDatasetSlug string
	needRefs := false
	for _, j := range jobs {
		if len(RefsOf(j)) > 0 {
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
				for _, r := range RefsOf(j) {
					kname := strings.TrimSuffix(filepath.Base(r), filepath.Ext(r)) + ".jpg"
					if seenSize[kname] {
						continue
					}
					seenSize[kname] = true
					b, err := shrinkInlineImg(r, imgOpts)
					if err != nil {
						return err
					}
					total += base64.StdEncoding.EncodedLen(len(b))
				}
			}
			if total > 600*1024 {
				rm = "dataset"
				logx.Infof(kaggleMod, "ref-mode=auto: 内联 b64 约 %.0fKB 超 600KB 阈值 → 自动改走 dataset 挂载", float64(total)/1024)
			} else {
				rm = "inline"
			}
		}
		switch rm {
		case "inline":
			refsPreload, err = kaggleInlineRefs(jobs, imgOpts)
			if err != nil {
				return err
			}
		case "dataset":
			if *dryRun {
				logx.Infof(kaggleMod, "dry-run: 跳过参考图 Dataset 创建")
			} else {
				refDatasetSlug, err = kaggleRefsDataset(user, *name, jobs, imgOpts)
				if err != nil {
					return err
				}
			}
		default:
			return fmt.Errorf("--ref-mode 需 auto|inline|dataset, 收到 %s", *refMode)
		}
	}

	// ---- 读取官方 workflows/*_api.json(默认读内嵌 runtime/workflows, 支持 H3CTL_RUNTIME_DIR 覆盖) ----
	wfMap := map[string]json.RawMessage{}
	for m, fname := range prof.Workflows {
		b, _, err := config.ReadRuntimeFile("workflows/" + fname)
		if err != nil {
			return fmt.Errorf("workflow 模板缺失 workflows/%s: %w", fname, err)
		}
		wfMap[m] = json.RawMessage(b)
	}
	wfJSON, err := json.Marshal(wfMap)
	if err != nil {
		return err
	}
	needBaseModel := false
	needUpscaleModel := false
	for _, j := range jobs {
		if m, _ := j["mode"].(string); m != "upscale" {
			needBaseModel = true
		}
		if up, _ := j["upscale"].(int); up > 0 {
			needUpscaleModel = true
		}
	}
	weightFiles := []kaggleWeightFile{}
	if needBaseModel {
		weightFiles = append(weightFiles, prof.Files...)
	}
	if needUpscaleModel {
		weightFiles = append(weightFiles, upscaleModelWF)
	}
	filesJSON, err := json.Marshal(weightFiles)
	if err != nil {
		return err
	}
	loraFilesJSON, err := json.Marshal(loraFiles)
	if err != nil {
		return err
	}
	jb, err := json.MarshalIndent(jobs, "", "  ")
	if err != nil {
		return err
	}

	slug := fmt.Sprintf("h3img-%s-%s", kaggleSafeSlug(*name), time.Now().Format("0102-1504"))
	pushDS := user + "/out-" + slug

	s1 := buildKaggleImageCell1(prof, string(filesJSON), string(loraFilesJSON))
	s2 := buildKaggleImageCell2(prof.Name, refsPreload, string(jb), string(wfJSON), pushDS, workers)
	md := fmt.Sprintf(`<h2>🎨 H3 Kaggle 生图批处理（h3ctl kaggle image · %s · %d 卡 · %d 条）</h2>
<p>ComfyUI 无头批处理（本地 <code>127.0.0.1:8188+</code>），与 Colab 共享官方 workflow 与权重。产物与 <code>batch_results.json</code> 在 <code>/kaggle/working/outputs/</code>。</p>
<p><b>设置</b>：Accelerator = GPU T4 x2 · Internet = On · Save &amp; Run All (Commit)</p>`, prof.Name, workers, len(jobs))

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
	dsSeen := map[string]bool{}
	dsSources := []any{}
	addDS := func(id string) {
		if id == "" || dsSeen[id] {
			return
		}
		dsSeen[id] = true
		dsSources = append(dsSources, id)
	}
	if refDatasetSlug != "" {
		addDS(user + "/" + refDatasetSlug)
	}
	for _, ds := range loraDatasets {
		addDS(ds)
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
		logx.Okf(kaggleMod, "dry-run: 生图 notebook 就绪 %s (%d 条任务, profile=%s, workers=%d, %.1fKB)",
			workDir, len(jobs), prof.Name, workers, float64(len(nbBody))/1024)
		return nil
	}

	// ---- 预创建逐条外推产物 Dataset ----
	if err := kaggleEnsureOutDataset(user, "out-"+slug); err != nil {
		return err
	}

	// ---- 推送 ----
	logx.Startf(kaggleMod, "推送生图 %s/%s (T4×2, profile=%s, workers=%d, timeout %ds, %d 条)…", user, slug, prof.Name, workers, *timeout, len(jobs))
	out, err := kaggleOutRetry("kernels", "push", "-p", workDir, "--accelerator", "NvidiaTeslaT4", "--timeout", fmt.Sprintf("%d", *timeout))
	if err != nil || !strings.Contains(out, "successfully pushed") {
		return fmt.Errorf("push 失败: %v | %s", err, cliutil.Truncate([]byte(out)))
	}
	full := user + "/" + slug
	logx.Okf(kaggleMod, "已推送: https://www.kaggle.com/code/%s", full)
	kaggleStateSave(kaggleState{Slug: full, Name: *name, PushedAt: time.Now().Format("2006-01-02 15:04:05"), Status: "QUEUED"})
	boardstate.Save(*name, full, *jobsFile, *timeout, jobs, "image", prof.Name, FramesOf, RefsOf)

	// ---- 轮询到终态 ----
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
			kaggleStateSave(kaggleState{Slug: full, Name: *name, PushedAt: time.Now().Format("2006-01-02 15:04:05"), Status: st})
		}
		switch st {
		case "COMPLETE":
			logx.Okf(kaggleMod, "运行完成(%s)", time.Since(t0).Round(time.Second))
			dest, err := kagglePullInRoot(full, *outDir)
			if err != nil {
				return err
			}
			return kaggleImageResumeIfMissing(*jobsFile, *name, prof.Name, *refMode, loraFlags, *outDir, dest)
		case "ERROR", "CANCEL", "CANCEL_ACKNOWLEDGED", "CANCEL_REQUESTED":
			logs, _ := kaggleOutRetry("kernels", "logs", full)
			logx.Warnf(kaggleMod, "kernel 非正常终态(%s), 尝试拉回已完成条目。日志尾部:\n%s", st, kaggleLogTail(logs))
			dest, pullErr := kagglePullInRoot(full, *outDir)
			if pullErr != nil {
				return fmt.Errorf("kernel %s 且产物拉取失败: %v", st, pullErr)
			}
			if err := kaggleImageResumeIfMissing(*jobsFile, *name, prof.Name, *refMode, loraFlags, *outDir, dest); err != nil {
				return err
			}
			return fmt.Errorf("kernel %s(缺失条目已自动补做, 见上方输出)", st)
		}
	}
}

// kaggleImageResumeIfMissing — 生图批量终态后对照 batch_results.json 自动补做缺失条目
func kaggleImageResumeIfMissing(jobsFile, name, profile, refMode string, loraFlags []string, outDir, dest string) error {
	if jobsFile == "" || os.Getenv("H3_NO_RESUME") != "" {
		return nil
	}
	b, err := os.ReadFile(filepath.Join(dest, "outputs", "batch_results.json"))
	if err != nil {
		logx.Warnf(kaggleMod, "无 batch_results.json(%v), 跳过自动补做", err)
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
	logx.Warnf(kaggleMod, "检测到 %d 条生图未完成(%s), 自动起补做 kernel…", len(missing), strings.Join(names, ","))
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
	cmdArgs := []string{
		"kaggle", "image",
		"--profile", profile,
		"--jobs", tmp.Name(),
		"--name", name + "-resume",
		"--ref-mode", refMode,
	}
	for _, lf := range loraFlags {
		cmdArgs = append(cmdArgs, "--lora", lf)
	}
	if strings.TrimSpace(outDir) != "" {
		cmdArgs = append(cmdArgs, "--out", outDir)
	}
	cmd := exec.Command(self, cmdArgs...)
	cmd.Env = append(os.Environ(), "H3_NO_RESUME=1")
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("补做生图 kernel 失败: %w", err)
	}
	return nil
}

// loraUniqueName — 为 LoRA 生成确定性且防冲突的 ComfyUI models/loras/ 目标文件名
func loraUniqueName(key, rawBase string) string {
	h := sha1.Sum([]byte(key))
	prefix := hex.EncodeToString(h[:4])
	base := filepath.Base(rawBase)
	base = strings.TrimSpace(base)
	if base == "" || base == "." || base == "/" {
		base = "lora.safetensors"
	}
	ext := strings.ToLower(filepath.Ext(base))
	if ext != ".safetensors" && ext != ".pt" && ext != ".pth" && ext != ".ckpt" && ext != ".bin" {
		base += ".safetensors"
	}
	// 仅保留安全字符
	var sb strings.Builder
	for _, r := range base {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '_' || r == '-' {
			sb.WriteRune(r)
		} else {
			sb.WriteByte('_')
		}
	}
	return prefix + "__" + sb.String()
}

// parseKaggleLoraSpec — 解析单条 LoRA 声明:
//   - hf:owner/repo:path/to/file.safetensors[@0.8]
//   - ds:user/slug:file.safetensors[@0.8]
//   - https://.../file.safetensors[@0.8]
//   - /local/path/to/file.safetensors[@0.8]
func parseKaggleLoraSpec(raw string, defaultStrength float64) (kaggleLoraSpec, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return kaggleLoraSpec{}, fmt.Errorf("LoRA 来源不能为空")
	}
	strength := defaultStrength
	if idx := strings.LastIndex(s, "@"); idx > 0 && idx < len(s)-1 {
		if v, err := strconv.ParseFloat(strings.TrimSpace(s[idx+1:]), 64); err == nil {
			strength = v
			s = strings.TrimSpace(s[:idx])
		}
	}
	sp := kaggleLoraSpec{Src: s, Strength: strength}
	switch {
	case strings.HasPrefix(s, "hf:"):
		rest := strings.TrimPrefix(s, "hf:")
		parts := strings.SplitN(rest, ":", 2)
		if len(parts) != 2 || !strings.Contains(parts[0], "/") || strings.TrimSpace(parts[1]) == "" {
			return sp, fmt.Errorf("hf 格式应为 hf:owner/repo:path/to/lora.safetensors，收到 %q", raw)
		}
		sp.Kind = "hf"
		sp.Repo = strings.TrimSpace(parts[0])
		sp.File = strings.TrimSpace(parts[1])
		sp.Name = loraUniqueName("hf:"+sp.Repo+":"+sp.File, sp.File)
	case strings.HasPrefix(s, "ds:"):
		rest := strings.TrimPrefix(s, "ds:")
		parts := strings.SplitN(rest, ":", 2)
		if len(parts) != 2 || !strings.Contains(parts[0], "/") || strings.TrimSpace(parts[1]) == "" {
			return sp, fmt.Errorf("ds 格式应为 ds:user/slug:file.safetensors，收到 %q", raw)
		}
		sp.Kind = "ds"
		sp.Repo = strings.TrimSpace(parts[0])
		sp.File = strings.TrimSpace(parts[1])
		sp.Name = loraUniqueName("ds:"+sp.Repo+":"+sp.File, sp.File)
	case strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://"):
		u, err := url.Parse(s)
		if err != nil || u.Host == "" {
			return sp, fmt.Errorf("非法 URL: %q", raw)
		}
		sp.Kind = "url"
		sp.URL = s
		base := filepath.Base(u.Path)
		if base == "" || base == "/" || base == "." {
			base = "lora.safetensors"
		}
		sp.Name = loraUniqueName("url:"+s, base)
	default:
		p := s
		if strings.HasPrefix(p, "~/") {
			if home, err := os.UserHomeDir(); err == nil {
				p = filepath.Join(home, p[2:])
			}
		}
		abs, err := filepath.Abs(p)
		if err != nil {
			return sp, err
		}
		fi, err := os.Stat(abs)
		if err != nil || fi.IsDir() {
			return sp, fmt.Errorf("本地 LoRA 文件不存在或不是文件: %s", abs)
		}
		sp.Kind = "local"
		sp.File = abs
		sp.Name = loraUniqueName("local:"+abs, filepath.Base(abs))
	}
	return sp, nil
}

// kaggleParseJobLoras — 解析单条 job 的 "loras" 字段(支持字符串数组或 {src, strength} 对象数组)
func kaggleParseJobLoras(raw any) ([]kaggleLoraSpec, error) {
	if raw == nil {
		return nil, nil
	}
	arr, ok := raw.([]any)
	if !ok {
		return nil, fmt.Errorf("loras 需为数组")
	}
	out := make([]kaggleLoraSpec, 0, len(arr))
	for i, item := range arr {
		switch v := item.(type) {
		case string:
			sp, err := parseKaggleLoraSpec(v, 0.8)
			if err != nil {
				return nil, fmt.Errorf("loras[%d]: %w", i, err)
			}
			out = append(out, sp)
		case map[string]any:
			src, _ := v["src"].(string)
			st := 0.8
			if sv, ok := v["strength"].(float64); ok {
				st = sv
			}
			sp, err := parseKaggleLoraSpec(src, st)
			if err != nil {
				return nil, fmt.Errorf("loras[%d]: %w", i, err)
			}
			if sv, ok := v["strength"].(float64); ok {
				sp.Strength = sv
			}
			out = append(out, sp)
		default:
			return nil, fmt.Errorf("loras[%d] 格式不支持(需字符串或 {src, strength})", i)
		}
	}
	return out, nil
}

// kaggleLorasDataset — 将本地 LoRA 文件打包上传为私有 Kaggle Dataset
func kaggleLorasDataset(user, name string, locals map[string]string) (string, error) {
	slug := "loras-" + kaggleSafeSlug(name)
	id := user + "/" + slug
	workDir, err := os.MkdirTemp("", "h3loras")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(workDir)

	var totalBytes int64
	for kname, localPath := range locals {
		src, err := os.Open(localPath)
		if err != nil {
			return "", err
		}
		dst, err := os.Create(filepath.Join(workDir, kname))
		if err != nil {
			src.Close()
			return "", err
		}
		n, cpErr := io.Copy(dst, src)
		src.Close()
		dst.Close()
		if cpErr != nil {
			return "", cpErr
		}
		totalBytes += n
	}
	meta := map[string]any{
		"title":    slug,
		"id":       id,
		"licenses": []map[string]string{{"name": "CC0-1.0"}},
	}
	mb, _ := json.MarshalIndent(meta, "", "  ")
	if err := os.WriteFile(filepath.Join(workDir, "dataset-metadata.json"), mb, 0o644); err != nil {
		return "", err
	}
	logx.Startf(kaggleMod, "上传本地 LoRA Dataset %s (%d 个文件, %.1f MB)…", id, len(locals), float64(totalBytes)/(1024*1024))
	out, err := kaggleOutRetry("datasets", "create", "-p", workDir)
	if err != nil {
		if strings.Contains(out, "exist") || strings.Contains(out, "409") || strings.Contains(out, "Conflict") {
			logx.Infof(kaggleMod, "LoRA Dataset %s 已存在, 推送新版本…", id)
			if vOut, vErr := kaggleOutRetry("datasets", "version", "-p", workDir, "-m", "update loras", "-r", "skip"); vErr != nil {
				return "", fmt.Errorf("LoRA Dataset 更新失败: %v | %s", vErr, cliutil.Truncate([]byte(vOut)))
			}
		} else {
			return "", fmt.Errorf("LoRA Dataset 创建失败: %v | %s", err, cliutil.Truncate([]byte(out)))
		}
	}
	for i := 0; i < 36; i++ {
		time.Sleep(10 * time.Second)
		if sOut, err := Out("datasets", "status", id); err == nil && strings.Contains(sOut, "ready") {
			logx.Okf(kaggleMod, "LoRA Dataset 就绪: %s", id)
			return id, nil
		}
	}
	return "", fmt.Errorf("LoRA Dataset 转换超时: %s", id)
}

// kagglePrepareLoras — 统一解析全部 job 的 LoRA, 打包本地文件, 产出 Cell 1 清单与 dataset_sources
func kagglePrepareLoras(user, name string, jobs []map[string]any, defaultLoras []kaggleLoraSpec, dryRun bool) ([]kaggleLoraSpec, []string, error) {
	parsed := make([][]kaggleLoraSpec, len(jobs))
	locals := map[string]string{} // targetName -> localAbsPath
	for i, j := range jobs {
		var list []kaggleLoraSpec
		if raw, has := j["loras"]; has {
			var err error
			list, err = kaggleParseJobLoras(raw)
			if err != nil {
				return nil, nil, fmt.Errorf("任务 %d %w", i, err)
			}
		} else if len(defaultLoras) > 0 {
			list = append([]kaggleLoraSpec(nil), defaultLoras...)
		}
		for _, sp := range list {
			if sp.Kind == "local" {
				locals[sp.Name] = sp.File
			}
		}
		parsed[i] = list
	}

	var localDSID string
	if len(locals) > 0 {
		if dryRun {
			localDSID = user + "/loras-" + kaggleSafeSlug(name)
			logx.Infof(kaggleMod, "dry-run: 跳过本地 LoRA Dataset 上传(%d 个文件 → %s)", len(locals), localDSID)
		} else {
			var err error
			localDSID, err = kaggleLorasDataset(user, name, locals)
			if err != nil {
				return nil, nil, err
			}
		}
	}

	seenFile := map[string]bool{}
	seenDS := map[string]bool{}
	loraFiles := []kaggleLoraSpec{}
	loraDatasets := []string{}

	for i, list := range parsed {
		if len(list) == 0 {
			delete(jobs[i], "loras")
			continue
		}
		jobLoras := make([]map[string]any, 0, len(list))
		for _, sp := range list {
			if sp.Kind == "local" {
				sp.Kind = "ds"
				sp.Repo = localDSID
				sp.File = sp.Name
			}
			if !seenFile[sp.Name] {
				seenFile[sp.Name] = true
				loraFiles = append(loraFiles, sp)
			}
			if sp.Kind == "ds" && sp.Repo != "" && !seenDS[sp.Repo] {
				seenDS[sp.Repo] = true
				loraDatasets = append(loraDatasets, sp.Repo)
			}
			jobLoras = append(jobLoras, map[string]any{
				"name":     sp.Name,
				"strength": sp.Strength,
				"src":      sp.Src,
			})
		}
		jobs[i]["loras"] = jobLoras
	}
	return loraFiles, loraDatasets, nil
}

// buildKaggleImageCell1 — 组装 Cell 1: ComfyUI 安装到 /kaggle/tmp/ComfyUI + 并行下载权重与 LoRA 并软链
func buildKaggleImageCell1(prof kaggleImageProfile, filesJSON, loraFilesJSON string) string {
	return fmt.Sprintf(`# Cell 1: ComfyUI + weights + LoRAs (auto-generated by h3ctl kaggle image · profile=%s)
import json, os, re, shutil, subprocess, sys, time, urllib.request
from concurrent.futures import ThreadPoolExecutor

PROFILE = %q
HF_REPO = %q
WEIGHT_FILES = json.loads(%q)
LORA_FILES = json.loads(%q)

BASE_TMP = "/kaggle/tmp" if os.path.isdir("/kaggle") else os.path.abspath("kaggle_tmp")
CUI_DIR = os.path.join(BASE_TMP, "ComfyUI")
MODELS_DIR = os.path.join(BASE_TMP, "comfy_models")
LORAS_DIR = os.path.join(BASE_TMP, "comfy_loras")
os.makedirs(MODELS_DIR, exist_ok=True)
os.makedirs(LORAS_DIR, exist_ok=True)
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
if PROFILE in ("qwen21t", "zimage"):
    mgpu_dir = os.path.join(CUI_DIR, "custom_nodes", "ComfyUI-MultiGPU")
    if not os.path.isdir(mgpu_dir):
        print(f"📥 Cloning ComfyUI-MultiGPU (T4x2 VRAM split for {PROFILE})…", flush=True)
        subprocess.run(["git", "clone", "-q", "--depth", "1", "https://github.com/pollockjj/ComfyUI-MultiGPU.git", mgpu_dir], check=True)
print(f"✅ ComfyUI ready at {CUI_DIR} ({time.time() - t0:.0f}s)", flush=True)

# 2) Install ComfyUI deps without overwriting Kaggle's CUDA PyTorch
t0 = time.time()
req_src = os.path.join(CUI_DIR, "requirements.txt")
req_flt = os.path.join(BASE_TMP, "comfy_reqs_filtered.txt")
with open(req_src, encoding="utf-8") as fi, open(req_flt, "w", encoding="utf-8") as fo:
    for line in fi:
        s = line.strip().lower()
        if not s or s.startswith("#"):
            continue
        pkg = re.split(r"[=<>!~\[;\s]", s, maxsplit=1)[0]
        if pkg in ("torch", "torchvision", "torchaudio"):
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
        repo_id = item.get("repo") or HF_REPO
        for attempt in range(1, 4):
            try:
                real_path = hf_hub_download(repo_id=repo_id, filename=src, local_dir=MODELS_DIR)
                tag = f"hf:{repo_id}" if item.get("repo") else "hf"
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

# 4) Fetch & link LoRAs into ComfyUI/models/loras/
if LORA_FILES:
    lora_link_dir = os.path.join(CUI_DIR, "models", "loras")
    os.makedirs(lora_link_dir, exist_ok=True)

    def _find_dataset_lora(repo, rel_file):
        parts = repo.split("/", 1)
        user_part, slug_part = (parts[0], parts[1]) if len(parts) == 2 else ("", repo)
        candidates = [
            os.path.join("/kaggle/input", slug_part, rel_file),
            os.path.join("/kaggle/input/datasets", user_part, slug_part, rel_file),
            os.path.join("/kaggle/input", slug_part, os.path.basename(rel_file)),
            os.path.join("/kaggle/input/datasets", user_part, slug_part, os.path.basename(rel_file)),
        ]
        for c in candidates:
            if os.path.isfile(c) and os.path.getsize(c) > 0:
                return c
        base = os.path.basename(rel_file)
        if base in attached and os.path.getsize(attached[base]) > 0:
            return attached[base]
        raise FileNotFoundError(f"Dataset LoRA not found: {repo}:{rel_file} (checked {candidates[:2]})")

    def fetch_and_link_lora(item):
        from huggingface_hub import hf_hub_download
        kind = item["kind"]
        target = item["name"]
        link_path = os.path.join(lora_link_dir, target)
        if os.path.exists(link_path):
            return f"✓ {target} (cached)"
        if kind == "hf":
            for attempt in range(1, 4):
                try:
                    real_path = hf_hub_download(repo_id=item["repo"], filename=item["file"], local_dir=LORAS_DIR)
                    tag = f"hf:{item['repo']}"
                    break
                except Exception as e:
                    if attempt == 3:
                        raise
                    print(f"  ⚠️ LoRA {item['repo']}:{item['file']}: {e} — retry {attempt}/3", flush=True)
                    time.sleep(5 * attempt)
        elif kind == "ds":
            real_path = _find_dataset_lora(item["repo"], item["file"])
            tag = f"dataset:{item['repo']}"
        elif kind == "url":
            real_path = os.path.join(LORAS_DIR, target)
            for attempt in range(1, 4):
                try:
                    req = urllib.request.Request(item["url"], headers={"User-Agent": "h3ctl/1.0"})
                    with urllib.request.urlopen(req, timeout=180) as resp, open(real_path, "wb") as fo:
                        shutil.copyfileobj(resp, fo)
                    tag = "url"
                    break
                except Exception as e:
                    if attempt == 3:
                        raise
                    print(f"  ⚠️ LoRA URL {item['url']}: {e} — retry {attempt}/3", flush=True)
                    time.sleep(5 * attempt)
        else:
            raise ValueError(f"Unsupported LoRA kind: {kind}")
        if os.path.lexists(link_path):
            os.unlink(link_path)
        os.symlink(real_path, link_path)
        sz_mb = os.path.getsize(real_path) / (1024 * 1024)
        return f"✅ LoRA {target} ({sz_mb:.1f} MB, {tag})"

    tl = time.time()
    print(f"🧩 Preparing {len(LORA_FILES)} LoRA file(s)…", flush=True)
    with ThreadPoolExecutor(max_workers=4) as pool:
        for msg in pool.map(fetch_and_link_lora, LORA_FILES):
            print(" ", msg, flush=True)
    shutil.rmtree(os.path.join(LORAS_DIR, ".cache"), ignore_errors=True)
    print(f"✅ All LoRAs linked in {time.time() - tl:.0f}s", flush=True)

free_gb = shutil.disk_usage(BASE_TMP).free / 1024**3
print(f"✅ All weights linked in {time.time() - t0:.0f}s | tmp free: {free_gb:.1f} GB", flush=True)
`, prof.Name, prof.Name, prof.HFRepo, filesJSON, loraFilesJSON)
}

// buildKaggleImageCell2 — 组装 Cell 2: 无头 ComfyUI 批处理(支持 T4×2 双卡双端口并行 + 错峰首载 + 节流外推)
func buildKaggleImageCell2(profile, refsPreload, jobsJSON, wfJSON, pushDS string, workers int) string {
	return refsPreload + fmt.Sprintf(`# Cell 2: Headless ComfyUI batch runner (auto-generated by h3ctl kaggle image)
import copy, glob, json, os, queue, shutil, subprocess, sys, threading, time, traceback, urllib.request

PROFILE = %q
JOBS = json.loads(%q)
WORKFLOWS = json.loads(%q)
_PUSH_DS = %q
REQ_WORKERS = %d

BASE_TMP = "/kaggle/tmp" if os.path.isdir("/kaggle") else os.path.abspath("kaggle_tmp")
CUI_DIR = os.path.join(BASE_TMP, "ComfyUI")
CUI_IN = os.path.join(CUI_DIR, "input")
OUT_DIR = "/kaggle/working/outputs"
os.makedirs(CUI_IN, exist_ok=True)
os.makedirs(OUT_DIR, exist_ok=True)

def _detect_gpus():
    try:
        out = subprocess.check_output(
            ["nvidia-smi", "--query-gpu=name", "--format=csv,noheader"],
            text=True).strip().splitlines()
        return max(1, len([x for x in out if x.strip()]))
    except Exception:
        return 1

DETECTED_GPUS = _detect_gpus()
NUM_WORKERS = max(1, min(REQ_WORKERS, DETECTED_GPUS, len(JOBS)))
SPLIT_MULTI_GPU = (
    PROFILE in ("qwen21t", "zimage")
    and NUM_WORKERS == 1
    and DETECTED_GPUS >= 2
    and os.path.isdir(os.path.join(CUI_DIR, "custom_nodes", "ComfyUI-MultiGPU"))
)

# ---- 串行节流 Dataset 外推(防双卡并发写 version 触发 409/限流) ----
_PUSH_EVT = threading.Event()
_PUSH_STOP = threading.Event()
_PUSH_DIRTY = [False]
_PUSH_LAST_LABEL = [""]
_PUSH_LOCK = threading.Lock()

def _do_push(ds, label):
    if not ds:
        return
    try:
        md = os.path.join(OUT_DIR, "dataset-metadata.json")
        if not os.path.exists(md):
            json.dump({"title": ds.split("/", 1)[1], "id": ds,
                       "licenses": [{"name": "CC0-1.0"}]}, open(md, "w"))
        from kaggle.api.kaggle_api_extended import KaggleApi
        api = KaggleApi()
        api.authenticate()
        api.dataset_create_version(OUT_DIR, "auto: " + label, dir_mode="skip")
        print(f"📤 PUSHED {label} -> dataset {ds}", flush=True)
    except Exception as e:
        print(f"⚠️ push {label} failed: {e}", flush=True)

def _pusher_loop():
    last_push = 0.0
    while not _PUSH_STOP.is_set():
        _PUSH_EVT.wait(timeout=5.0)
        _PUSH_EVT.clear()
        with _PUSH_LOCK:
            dirty = _PUSH_DIRTY[0]
            label = _PUSH_LAST_LABEL[0]
        if not dirty:
            continue
        wait = 15.0 - (time.time() - last_push)
        if wait > 0 and not _PUSH_STOP.is_set():
            _PUSH_STOP.wait(timeout=wait)
        with _PUSH_LOCK:
            if not _PUSH_DIRTY[0]:
                continue
            label = _PUSH_LAST_LABEL[0]
            _PUSH_DIRTY[0] = False
        _do_push(_PUSH_DS, label)
        last_push = time.time()

def _mark_push(label):
    if not _PUSH_DS:
        return
    with _PUSH_LOCK:
        _PUSH_DIRTY[0] = True
        _PUSH_LAST_LABEL[0] = label
    _PUSH_EVT.set()

_PUSHER = None
if _PUSH_DS:
    _PUSHER = threading.Thread(target=_pusher_loop, daemon=True)
    _PUSHER.start()

# ---- 主机 RAM 峰值监控 ----
_PEAK_RAM = [0.0]
_RAM_STOP = threading.Event()
def _watch_ram():
    try:
        import psutil
    except Exception:
        return
    while not _RAM_STOP.is_set():
        try:
            vm = psutil.virtual_memory()
            _PEAK_RAM[0] = max(_PEAK_RAM[0], (vm.total - vm.available) / 1024 ** 3)
        except Exception:
            pass
        _RAM_STOP.wait(timeout=1.0)
threading.Thread(target=_watch_ram, daemon=True).start()

def _die_with_kernel():
    try:
        import ctypes, signal
        ctypes.CDLL("libc.so.6").prctl(1, signal.SIGKILL)
    except Exception:
        pass

def _http_json(base_url, method, path, payload=None, timeout=60):
    data = json.dumps(payload).encode("utf-8") if payload is not None else None
    headers = {"Content-Type": "application/json"} if data is not None else {}
    req = urllib.request.Request(base_url + path, data=data, headers=headers, method=method)
    with urllib.request.urlopen(req, timeout=timeout) as resp:
        return json.loads(resp.read().decode("utf-8"))

def _wait_comfy(base_url, proc, log_path, gpu_id, max_wait=180):
    t0 = time.time()
    while time.time() - t0 < max_wait:
        if proc.poll() is not None:
            tail = ""
            try:
                tail = open(log_path, encoding="utf-8", errors="replace").read()[-4000:]
            except Exception:
                pass
            print(f"==== comfyui_gpu{gpu_id}.log ====\n" + tail, flush=True)
            raise RuntimeError(f"ComfyUI GPU {gpu_id} exited early (rc={proc.returncode})")
        try:
            _http_json(base_url, "GET", "/system_stats", timeout=5)
            return
        except Exception:
            time.sleep(2)
    raise TimeoutError(f"ComfyUI GPU {gpu_id} failed to become ready in 180s")

def _stage_ref(src_path, tag):
    if not os.path.isfile(src_path):
        raise FileNotFoundError(f"ref image not found: {src_path}")
    ext = os.path.splitext(src_path)[1] or ".jpg"
    dst_name = f"h3ref_{tag}{ext}"
    shutil.copy2(src_path, os.path.join(CUI_IN, dst_name))
    return dst_name

def _build_workflow(job, idx):
    mode = job.get("mode", "t2i")
    seed = int(job.get("seed", 42))
    w = max(64, (int(job.get("width", 1024)) // 16) * 16)
    h = max(64, (int(job.get("height", 1024)) // 16) * 16)
    steps = int(job.get("steps", 8))
    prefix = f"h3img_{idx:03d}_{job.get('name', 'img')}"

    if mode == "upscale":
        refs = job.get("refs") or []
        if len(refs) != 1:
            raise ValueError("upscale mode requires exactly 1 ref image")
        wf = {
            "4": {"class_type": "LoadImage", "inputs": {"image": _stage_ref(refs[0], f"{idx}_0")}},
            "9": {"class_type": "SaveImage", "inputs": {"filename_prefix": prefix, "images": ["4", 0]}},
        }
    else:
        wf = copy.deepcopy(WORKFLOWS[mode])
        prompt = job["prompt"]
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

        if SPLIT_MULTI_GPU:
            if "1" in wf and wf["1"].get("class_type") == "UNETLoader":
                wf["1"]["class_type"] = "UNETLoaderMultiGPU"
                wf["1"]["inputs"]["device"] = "cuda:0"
            if "2" in wf and wf["2"].get("class_type") == "CLIPLoader":
                wf["2"]["class_type"] = "CLIPLoaderMultiGPU"
                wf["2"]["inputs"]["device"] = "cuda:1"
            if "3" in wf and wf["3"].get("class_type") == "VAELoader":
                wf["3"]["class_type"] = "VAELoaderMultiGPU"
                wf["3"]["inputs"]["device"] = "cuda:1"

        loras = job.get("loras") or []
        if loras:
            prev_ref = ["1", 0]
            chain_ids = set()
            for li, lr in enumerate(loras, 1):
                nid = f"lora_{li}"
                wf[nid] = {
                    "class_type": "LoraLoaderModelOnly",
                    "inputs": {
                        "model": prev_ref,
                        "lora_name": lr["name"],
                        "strength_model": float(lr.get("strength", 0.8)),
                    },
                }
                prev_ref = [nid, 0]
                chain_ids.add(nid)
            for nid, node in wf.items():
                if nid in chain_ids:
                    continue
                inputs = node.get("inputs") or {}
                if inputs.get("model") == ["1", 0]:
                    inputs["model"] = prev_ref

    up_scale = int(job.get("upscale") or 0)
    if up_scale in (2, 4):
        up_model = job.get("upscale_model") or "4x-UltraSharp.safetensors"
        orig_img = wf["9"]["inputs"]["images"]
        wf["up_loader"] = {"class_type": "UpscaleModelLoader", "inputs": {"model_name": up_model}}
        wf["up_run"] = {
            "class_type": "ImageUpscaleWithModel",
            "inputs": {"upscale_model": ["up_loader", 0], "image": orig_img},
        }
        if up_scale == 2:
            wf["up_down"] = {
                "class_type": "ImageScaleBy",
                "inputs": {"image": ["up_run", 0], "upscale_method": "lanczos", "scale_by": 0.5},
            }
            wf["9"]["inputs"]["images"] = ["up_down", 0]
        else:
            wf["9"]["inputs"]["images"] = ["up_run", 0]

    return wf, w, h, seed, steps

def _run_prompt(base_url, wf, out_dir):
    res = _http_json(base_url, "POST", "/prompt", {"prompt": wf})
    pid = res["prompt_id"]
    while True:
        hist = _http_json(base_url, "GET", f"/history/{pid}", timeout=30)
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
                    return os.path.join(out_dir, sub, fn) if sub else os.path.join(out_dir, fn)
            raise RuntimeError("ComfyUI finished without output images")
        time.sleep(2)

# 启动 NUM_WORKERS 个独立 ComfyUI 实例(端口 8188, 8189…)
procs = []
if SPLIT_MULTI_GPU:
    print("🚀 Starting 1 headless ComfyUI with T4x2 MultiGPU split (DiT->cuda:0, CLIP+VAE->cuda:1)…", flush=True)
else:
    print(f"🚀 Starting {NUM_WORKERS} headless ComfyUI worker(s) (ports 8188..{8187 + NUM_WORKERS})…", flush=True)
for w in range(NUM_WORKERS):
    port = 8188 + w
    cui_out = os.path.join(BASE_TMP, f"comfy_out_{w}")
    os.makedirs(cui_out, exist_ok=True)
    log_path = os.path.join(BASE_TMP, f"comfyui_gpu{w}.log")
    log_fh = open(log_path, "w", encoding="utf-8")
    vis_dev = "0,1" if SPLIT_MULTI_GPU else str(w)
    env = dict(os.environ, CUDA_VISIBLE_DEVICES=vis_dev, PYTORCH_CUDA_ALLOC_CONF="expandable_segments:True")
    p = subprocess.Popen(
        [sys.executable, "-u", "main.py", "--listen", "127.0.0.1", "--port", str(port),
         "--disable-auto-launch", "--dont-print-server", "--output-directory", cui_out],
        cwd=CUI_DIR, stdout=log_fh, stderr=subprocess.STDOUT, env=env, preexec_fn=_die_with_kernel)
    procs.append((w, f"http://127.0.0.1:{port}", cui_out, log_path, log_fh, p))

results = []
RES_LOCK = threading.Lock()
LOAD_LOCK = threading.Lock()  # 错峰首载锁: 防止双卡同时把 20GB 权重读进 30GB 主机 RAM
task_q = queue.Queue()
for idx, job in enumerate(JOBS, 1):
    task_q.put((idx, job))

t_batch = time.time()
try:
    for w, base_url, _, log_path, _, p in procs:
        _wait_comfy(base_url, p, log_path, w)
    print(f"✅ All {NUM_WORKERS} ComfyUI worker(s) ready · dispatching {len(JOBS)} job(s)", flush=True)

    def _worker_fn(gpu_id, base_url, cui_out):
        warmed = False
        while True:
            try:
                idx, job = task_q.get_nowait()
            except queue.Empty:
                return
            name = str(job.get("name", f"img{idx:03d}"))
            mode = str(job.get("mode", "t2i"))
            t0 = time.time()
            rec = {"name": name, "capability": "image", "profile": PROFILE, "mode": mode, "gpu": gpu_id, "ok": False}
            try:
                wf, w, h, seed, steps = _build_workflow(job, idx)
                rec.update(w=w, h=h, seed=seed, steps=steps)
                loras = job.get("loras") or []
                lora_tag = ""
                if loras:
                    rec["loras"] = [{"src": lr.get("src", lr["name"]), "strength": lr.get("strength", 0.8)} for lr in loras]
                    lora_tag = " · loras=" + ",".join(f"{os.path.basename(lr['name'])}@{lr.get('strength', 0.8)}" for lr in loras)
                print(f"🎨 [GPU{gpu_id} · {idx}/{len(JOBS)}] {name} · {PROFILE}/{mode} · {w}x{h} · seed={seed}{lora_tag}", flush=True)
                if not warmed and NUM_WORKERS > 1:
                    with LOAD_LOCK:
                        t_gen = time.time()
                        src_img = _run_prompt(base_url, wf, cui_out)
                        warmed = True
                else:
                    t_gen = time.time()
                    src_img = _run_prompt(base_url, wf, cui_out)
                    warmed = True
                ext = os.path.splitext(src_img)[1] or ".png"
                dst_name = f"{name}_seed{seed}{ext}"
                dst_path = os.path.join(OUT_DIR, dst_name)
                shutil.copy2(src_img, dst_path)
                elapsed = round(time.time() - t_gen, 2)
                rec.update(ok=True, path=dst_path, elapsed_s=elapsed)
                print(f"   ✅ [GPU{gpu_id}] {dst_name} · {elapsed}s (wall {round(time.time() - t0, 1)}s)", flush=True)
            except Exception as e:
                elapsed = round(time.time() - t0, 2)
                rec.update(status=f"{type(e).__name__}: {e}", elapsed_s=elapsed)
                print(f"   ❌ [GPU{gpu_id}] {name}: {rec['status']}", flush=True)
                traceback.print_exc()
            with RES_LOCK:
                results.append(rec)
                with open(os.path.join(OUT_DIR, "batch_results.json"), "w", encoding="utf-8") as f:
                    json.dump(results, f, ensure_ascii=False, indent=1)
                print("BATCH_RESULT " + json.dumps(rec, ensure_ascii=False), flush=True)
            if rec.get("ok") and rec.get("path"):
                _mark_push(os.path.basename(rec["path"]))
            task_q.task_done()

    threads = [threading.Thread(target=_worker_fn, args=(w, base_url, cui_out))
               for w, base_url, cui_out, _, _, _ in procs]
    for t in threads:
        t.start()
    for t in threads:
        t.join()
finally:
    _RAM_STOP.set()
    for _, _, _, _, log_fh, p in procs:
        p.terminate()
    for _, _, _, _, log_fh, p in procs:
        try:
            p.wait(timeout=15)
        except Exception:
            p.kill()
        log_fh.close()

# 结束前同步 flush 最后一次 Dataset 外推
if _PUSHER is not None:
    _PUSH_STOP.set()
    _PUSH_EVT.set()
    _PUSHER.join(timeout=60)
    with _PUSH_LOCK:
        leftover = _PUSH_DIRTY[0]
        label = _PUSH_LAST_LABEL[0] or "final"
        _PUSH_DIRTY[0] = False
    if leftover:
        _do_push(_PUSH_DS, label)

ok_n = sum(1 for r in results if r.get("ok"))
print(f"\n{'✅' if ok_n == len(results) else '⚠️'} DONE {ok_n}/{len(results)} · {NUM_WORKERS} GPU(s) · batch {time.time() - t_batch:.1f}s · peak RAM {_PEAK_RAM[0]:.1f} GB", flush=True)
print("\n==== /kaggle/working/outputs ====", flush=True)
for p in sorted(glob.glob(OUT_DIR + "/**", recursive=True)):
    if os.path.isfile(p):
        print(f"  {os.path.getsize(p) / 1e6:8.2f} MB  {p}", flush=True)
if ok_n < len(results):
    sys.exit(1)
`, profile, jobsJSON, wfJSON, pushDS, workers)
}
