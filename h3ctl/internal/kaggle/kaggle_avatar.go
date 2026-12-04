package kaggle

// kaggle_avatar.go — Kaggle T4×2 InfiniteTalk 口播线（h3ctl kaggle avatar）。
// 复用 kaggle.go 的控制面与 kaggle_gen.go 的 push/轮询/拉产物骨架，
// 引擎走 WanGP shared.api（run_infinitetalk.py），不经 ComfyUI/隧道。零 CU（45h/周配额）。

import (
	"encoding/base64"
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

// cmdKaggleAvatar — 组 jobs（人像+音频）→ 注入 refs/audio → 组 notebook → push → 轮询 → 拉产物
func cmdKaggleAvatar(args []string) error {
	fs := flag.NewFlagSet("kaggle avatar", flag.ExitOnError)
	name := fs.String("name", "", "任务名(产物目录与 slug 组成)")
	ref := fs.String("ref", "", "参考人像图路径(I2V 首帧)")
	audio := fs.String("audio", "", "驱动音频路径(wav/mp3, 10~15s)")
	prompt := fs.String("prompt", "", "口播提示词(可选)")
	seconds := fs.Float64("seconds", 12, "时长秒数(InfiniteTalk 上限 ~40s, 引擎按 4n+1 对齐)")
	seed := fs.Int("seed", 42, "种子")
	resolution := fs.String("resolution", "480p", "480p|720p")
	jobsFile := fs.String("jobs", "", "批量任务清单 JSON(给了则忽略单条旗标)")
	outDir := fs.String("out", "", "产物根目录(默认读 h3ctl config output_dir)")
	timeout := fs.Int("timeout", 0, "kernel 执行上限秒数(0=auto)")
	dryRun := fs.Bool("dry-run", false, "只组 notebook 不推送")
	refMode := fs.String("ref-mode", "auto", "auto|inline|dataset 参考图注入方式(音频始终 inline)")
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

	// ---- 组 jobs ----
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
	} else {
		if *name == "" || *ref == "" || *audio == "" {
			return fmt.Errorf("--name/--ref/--audio 必填(或用 --jobs 批量清单)")
		}
		if *seconds <= 0 || *seconds > 40 {
			return fmt.Errorf("--seconds 需在 (0,40] 内(InfiniteTalk 官方上限 ~40s)")
		}
		switch *resolution {
		case "480p", "720p":
		default:
			return fmt.Errorf("--resolution 需 480p|720p, 收到 %s", *resolution)
		}
		jobs = []map[string]any{{
			"name": *name, "image": *ref, "audio": *audio, "prompt": *prompt,
			"seconds": *seconds, "duration": fmt.Sprintf("%gs", *seconds),
			"seed": *seed, "resolution": *resolution,
			"out_dir": "/kaggle/working/outputs",
		}}
	}
	logx.Infof(kaggleMod, "InfiniteTalk 任务 %d 条", len(jobs))

	// timeout 自动估算：InfiniteTalk 14B 慢，单条按 40 分钟保守估（4 步 + 滑窗 + 首次加载）
	if *timeout == 0 {
		*timeout = 900 + len(jobs)*2400
		logx.Infof(kaggleMod, "timeout 自动估算: %ds (%d 条)", *timeout, len(jobs))
	}

	user, err := kaggleUser()
	if err != nil {
		return err
	}

	// ---- 注入参考图（inline b64 或 dataset）+ 音频（始终 inline）----
	imgOpts := refImgOpts{Quality: 85, MaxSide: 1024}
	var preload strings.Builder
	preload.WriteString("import base64, os\n")

	// 音频：base64 内联（10~15s wav ~300KB，b64 ~430KB），单条安全
	audioSeen := map[string]string{}
	for _, j := range jobs {
		ap, _ := j["audio"].(string)
		if ap == "" {
			return fmt.Errorf("任务 %v 缺 audio", j["name"])
		}
		if _, ok := audioSeen[ap]; !ok {
			b, err := os.ReadFile(ap)
			if err != nil {
				return fmt.Errorf("音频读取失败 %s: %w", ap, err)
			}
			audioSeen[ap] = base64.StdEncoding.EncodeToString(b)
		}
		j["audio"] = "/kaggle/working/audio/" + filepath.Base(ap)
	}
	preload.WriteString("_AUDIO_B64 = {\n")
	for ap, b64 := range audioSeen {
		fmt.Fprintf(&preload, "  %q: %q,\n", filepath.Base(ap), b64)
	}
	preload.WriteString("}\nos.makedirs(\"/kaggle/working/audio\", exist_ok=True)\n")
	preload.WriteString("for _n, _b in _AUDIO_B64.items():\n")
	preload.WriteString("    open(os.path.join(\"/kaggle/working/audio\", _n), \"wb\").write(base64.b64decode(_b))\n")
	preload.WriteString("print(f\"\\u2705 audio extracted: {len(_AUDIO_B64)}\", flush=True)\n\n")

	// 参考图：复用现有注入逻辑（把 image 暂映射到 refs 字段），注入后写回 image
	var refSlug string
	if strings.EqualFold(*refMode, "dataset") {
		for _, j := range jobs {
			if im, ok := j["image"].(string); ok {
				j["refs"] = []string{im}
			}
		}
		refSlug, err = kaggleRefsDataset(user, *name, jobs, imgOpts)
		if err != nil {
			return err
		}
		for _, j := range jobs {
			refs := RefsOf(j)
			if len(refs) > 0 {
				j["image"] = refs[0]
			}
			delete(j, "refs")
		}
	} else {
		// inline：用现有 shrinkInlineImg + b64 注入（生成的代码段追加到 preload）
		seen := map[string]string{}
		for _, j := range jobs {
			im, _ := j["image"].(string)
			if im == "" {
				return fmt.Errorf("任务 %v 缺 image", j["name"])
			}
			kname := strings.TrimSuffix(filepath.Base(im), filepath.Ext(im)) + ".jpg"
			b64, ok := seen[kname]
			if !ok {
				b, err := shrinkInlineImg(im, imgOpts)
				if err != nil {
					return err
				}
				b64 = base64.StdEncoding.EncodeToString(b)
				seen[kname] = b64
			}
			j["image"] = "/kaggle/working/refs/" + kname
		}
		preload.WriteString("_REFS_B64 = {\n")
		for kname, b64 := range seen {
			fmt.Fprintf(&preload, "  %q: %q,\n", kname, b64)
		}
		preload.WriteString("}\nos.makedirs(\"/kaggle/working/refs\", exist_ok=True)\n")
		preload.WriteString("for _n, _b in _REFS_B64.items():\n")
		preload.WriteString("    open(os.path.join(\"/kaggle/working/refs\", _n), \"wb\").write(base64.b64decode(_b))\n")
		preload.WriteString("print(f\"\\u2705 refs extracted: {len(_REFS_B64)}\", flush=True)\n\n")
	}

	// ---- 组 notebook ----
	engine, _, err := config.ReadRuntimeFile("kaggle/engine/run_infinitetalk.py")
	if err != nil {
		return fmt.Errorf("引擎缺失: %w", err)
	}
	s1b, _, err := config.ReadRuntimeFile("kaggle/notebook/step1_infinitetalk.py")
	if err != nil {
		return err
	}
	s2b, _, err := config.ReadRuntimeFile("kaggle/notebook/step2_infinitetalk.py")
	if err != nil {
		return err
	}
	jb, err := json.MarshalIndent(jobs, "", "  ")
	if err != nil {
		return err
	}
	q3 := strings.Repeat("'", 3)
	slugBase := kaggleSafeSlug(*name)
	var slug string
	if strings.HasPrefix(slugBase, "ita-") { // name 已带 ita 前缀则不重复(避免 ita-ita-xxx)
		slug = fmt.Sprintf("%s-%s", slugBase, time.Now().Format("0102-1504"))
	} else {
		slug = fmt.Sprintf("ita-%s-%s", slugBase, time.Now().Format("0102-1504"))
	}
	pushDS := user + "/out-" + slug
	s2 := preload.String() +
		"ENGINE_CODE = r" + q3 + string(engine) + q3 + "\n\n" +
		strings.ReplaceAll(
			strings.ReplaceAll(string(s2b), "__JOBS_JSON__",
				"JOBS = json.loads(r"+q3+string(jb)+q3+")"),
			"__PUSH_DS__", pushDS)
	md := fmt.Sprintf(`<h2>🎙️ InfiniteTalk 口播（h3ctl kaggle avatar · %d 条）</h2>
<p>I2V 一图+音频 → 口播视频。WanGP headless（shared.api）+ lightx2v 4 步 LoRA，零 CU。产物与 batch_results.json 在 <code>/kaggle/working/outputs/</code>。</p>
<p><b>设置</b>：Accelerator = GPU T4×2 · Internet = On · Save &amp; Run All (Commit)</p>`, len(jobs))
	nb := map[string]any{
		"cells": []map[string]any{
			{"cell_type": "markdown", "metadata": map[string]any{}, "source": []string{md}},
			{"cell_type": "code", "metadata": map[string]any{}, "outputs": []any{}, "source": []string{string(s1b)}},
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
		return fmt.Errorf("notebook %.0fKB 超过 Kaggle 1MB 上限(音频/参考图太大)", float64(len(nbBody))/1024)
	}

	workDir, err := os.MkdirTemp("", "h3kaggle-ita")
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
	if refSlug != "" {
		dsSources = append(dsSources, user+"/"+refSlug)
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
		logx.Okf(kaggleMod, "dry-run: notebook 就绪 %s (%d 条, %.0fKB, 引擎 %d 行)",
			workDir, len(jobs), float64(len(nbBody))/1024, strings.Count(string(engine), "\n"))
		return nil
	}

	if err := kaggleEnsureOutDataset(user, "out-"+slug); err != nil {
		return err
	}
	logx.Startf(kaggleMod, "推送 %s/%s (T4×2, timeout %ds, %d 条 InfiniteTalk)…", user, slug, *timeout, len(jobs))
	out, err := kaggleOutRetry("kernels", "push", "-p", workDir, "--accelerator", "NvidiaTeslaT4", "--timeout", fmt.Sprintf("%d", *timeout))
	if err != nil || !strings.Contains(out, "successfully pushed") {
		return fmt.Errorf("push 失败: %v | %s", err, cliutil.Truncate([]byte(out)))
	}
	full := user + "/" + slug
	logx.Okf(kaggleMod, "已推送: https://www.kaggle.com/code/%s", full)
	kaggleStateSave(kaggleState{Slug: full, Name: *name, PushedAt: time.Now().Format("2006-01-02 15:04:05"), Status: "QUEUED"})
	boardstate.Save(*name, full, *jobsFile, *timeout, jobs, "avatar", "infinitetalk", nil, avatarRefsOf)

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
			_, err := kagglePullInRoot(full, *outDir)
			return err
		case "ERROR", "CANCEL", "CANCEL_ACKNOWLEDGED", "CANCEL_REQUESTED":
			logs, _ := kaggleOutRetry("kernels", "logs", full)
			logx.Warnf(kaggleMod, "kernel 非正常终态(%s), 日志尾部:\n%s", st, kaggleLogTail(logs))
			_, pullErr := kagglePullInRoot(full, *outDir)
			if pullErr != nil {
				return fmt.Errorf("kernel %s 且产物拉取失败: %v", st, pullErr)
			}
			return fmt.Errorf("kernel %s(已完成条目已拉回, 见上方输出)", st)
		}
	}
}

// avatarRefsOf — 看板取 job 的参考图（infinitetalk 用 image 字段）
func avatarRefsOf(j map[string]any) []string {
	if s, ok := j["image"].(string); ok {
		return []string{s}
	}
	return nil
}
