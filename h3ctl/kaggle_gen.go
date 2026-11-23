package main

// kaggle_gen.go — h3ctl kaggle 命令入口与 gen 主流程。

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// cmdKaggle — 子命令分发
func cmdKaggle(args []string) error {
	if len(args) == 0 {
		fmt.Print(`用法: h3ctl kaggle <子命令>   Kaggle T4×2 H3 批处理线(push → 轮询 → 拉产物, 零 CU 用 45h/周配额)

  gen        组 notebook 推送并跟踪到完成, 产物自动回本地
             --name N  --prompt-file F  --ref 图.jpg(≤3, fused)  --ref-names "谢临, 女主"
             --seed 42  --resolution 360p|480p|540p|720p  --aspect 9:16  --seconds 5
             --steps 4  --variant fused|pdmd|dmad|official  --jobs jobs.json(批量)
             --timeout 1500(勿调高, 调度器会等大空位)  --dry-run
  status [slug]       最新运行状态(无参读 ~/.h3ctl/kaggle_state.json)
  logs [slug] [--follow]   运行日志(RUNNING 期平台返回空, 属正常)
  output [slug] [-p 目录]  拉取产物(429 自动退避)
  quota                GPU 配额
  list                 我的 kernels`)
		return nil
	}
	sub, rest := args[0], args[1:]
	switch sub {
	case "gen":
		return cmdKaggleGen(rest)
	case "status":
		fs := flag.NewFlagSet("kaggle status", flag.ExitOnError)
		if err := fs.Parse(rest); err != nil {
			return err
		}
		if err := guardPositional(fs, 1); err != nil {
			return err
		}
		slug, err := kaggleSlugArg(fs)
		if err != nil {
			return err
		}
		out, err := kaggleOut("kernels", "status", slug)
		if err != nil {
			return fmt.Errorf("%v | %s", err, truncate([]byte(out)))
		}
		fmt.Println(strings.TrimSpace(out))
		return nil
	case "logs":
		fs := flag.NewFlagSet("kaggle logs", flag.ExitOnError)
		follow := fs.Bool("follow", false, "持续轮询至终态(20s)")
		if err := fs.Parse(rest); err != nil {
			return err
		}
		if err := guardPositional(fs, 1); err != nil {
			return err
		}
		slug, err := kaggleSlugArg(fs)
		if err != nil {
			return err
		}
		for {
			out, err := kaggleOut("kernels", "logs", slug)
			if err != nil {
				return fmt.Errorf("%v | %s", err, truncate([]byte(out)))
			}
			lines := kaggleLogLines(out)
			if len(lines) == 0 {
				waitf(kaggleMod, "日志为空(排队中或 RUNNING 期平台返回空)")
			} else {
				for _, l := range lines {
					fmt.Println(l)
				}
			}
			if !*follow {
				return nil
			}
			sOut, _ := kaggleOut("kernels", "status", slug)
			st := kaggleStatusOf(sOut)
			if st == "COMPLETE" || st == "ERROR" || st == "CANCEL" {
				okf(kaggleMod, "终态: %s", st)
				return nil
			}
			time.Sleep(20 * time.Second)
			fmt.Println("---- (轮询新日志) ----")
		}
	case "output":
		fs := flag.NewFlagSet("kaggle output", flag.ExitOnError)
		dir := fs.String("p", "", "下载目录(默认 outputs/<slug 尾段>_<时间戳>)")
		if err := fs.Parse(rest); err != nil {
			return err
		}
		if err := guardPositional(fs, 1); err != nil {
			return err
		}
		slug, err := kaggleSlugArg(fs)
		if err != nil {
			return err
		}
		return kagglePull(slug, *dir)
	case "quota":
		out, err := kaggleOut("quota")
		if err != nil {
			return fmt.Errorf("%v | %s", err, truncate([]byte(out)))
		}
		fmt.Print(out)
		return nil
	case "list":
		out, err := kaggleOut("kernels", "list", "-m")
		if err != nil {
			return fmt.Errorf("%v | %s", err, truncate([]byte(out)))
		}
		fmt.Print(out)
		return nil
	default:
		return fmt.Errorf("未知子命令 %q (可用: gen/status/logs/output/quota/list, 无参看帮助)", sub)
	}
}

// cmdKaggleGen — 组 jobs → 组 notebook → push → 轮询 → 拉产物
func cmdKaggleGen(args []string) error {
	fs := flag.NewFlagSet("kaggle gen", flag.ExitOnError)
	name := fs.String("name", "", "任务名(产物目录与 slug 组成)")
	prompt := fs.String("prompt", "", "H3 结构化提示词全文(原样透传)")
	promptFile := fs.String("prompt-file", "", "提示词文件(优先于 --prompt)")
	var refs strSlice
	fs.Var(&refs, "ref", "参考图路径, 最多 3 张(fused 变体), 可重复")
	refNames := fs.String("ref-names", "", "参考图称呼, 逗号分隔")
	seed := fs.Int64("seed", 42, "种子")
	resolution := fs.String("resolution", "480p", "360p|480p|540p|720p")
	aspect := fs.String("aspect", "9:16", "9:16|16:9|1:1|4:3|3:4")
	seconds := fs.Float64("seconds", 5, "时长秒数(自动取最近 8 档)")
	steps := fs.Int("steps", 4, "蒸馏步数(4/6/8)")
	sampler := fs.String("sampler", "res_multistep", "采样器")
	shift := fs.Float64("shift", 3.0, "sigma shift")
	variant := fs.String("variant", "fused", "fused|pdmd|dmad|official")
	jobsFile := fs.String("jobs", "", "批量任务清单 JSON(给了则忽略单条旗标)")
	timeout := fs.Int("timeout", kaggleMaxTime, "kernels push 超时秒数(勿调高: 更长会无限排队)")
	dryRun := fs.Bool("dry-run", false, "只组 notebook 不推送")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if err := guardPositional(fs, 0); err != nil {
		return err
	}
	if err := hasBinary("kaggle"); err != nil {
		return err
	}
	if *timeout > kaggleMaxTime {
		warnf(kaggleMod, "--timeout %d 超过 %d: 调度器会等大空位, 大概率无限排队(实测教训)", *timeout, kaggleMaxTime)
	}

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
		infof(kaggleMod, "批量清单 %s: %d 条", *jobsFile, len(jobs))
	} else {
		if *name == "" {
			return fmt.Errorf("--name 必填(或用 --jobs 批量清单)")
		}
		p := *prompt
		if *promptFile != "" {
			b, err := os.ReadFile(*promptFile)
			if err != nil {
				return err
			}
			p = string(b)
		}
		if strings.TrimSpace(p) == "" && len(refs) == 0 {
			return fmt.Errorf("--prompt/--prompt-file/--ref 至少一个")
		}
		if len(refs) > 3 {
			return fmt.Errorf("--ref 最多 3 张(fused 变体)")
		}
		if *seed < 0 {
			return fmt.Errorf("--seed 需 ≥ 0")
		}
		switch *resolution {
		case "360p", "480p", "540p", "720p":
		default:
			return fmt.Errorf("--resolution 需 360p|480p|540p|720p, 收到 %s", *resolution)
		}
		warn, durKey := kaggleDurationKey(*seconds)
		if warn != "" {
			warnf(kaggleMod, "%s", warn)
		}
		job := map[string]any{
			"name": *name, "prompt": p, "seed": *seed,
			"resolution": *resolution, "aspect": *aspect, "duration": durKey,
			"steps": *steps, "sampler": *sampler, "shift": *shift,
			"out_dir": "/kaggle/working/outputs",
		}
		if len(refs) > 0 {
			job["refs"] = []string(refs)
			job["ref_names"] = *refNames
		}
		jobs = []map[string]any{job}
	}

	user, err := kaggleUser()
	if err != nil {
		return err
	}

	// ---- 参考图 → 私有 Dataset(引擎只认 /kaggle/input 路径) ----
	needRefs := false
	for _, j := range jobs {
		rawAny, okAny := j["refs"].([]any)
		rawStr, okStr := j["refs"].([]string) // 单条模式存 []string
		if (okAny && len(rawAny) > 0) || (okStr && len(rawStr) > 0) {
			needRefs = true
			break
		}
	}
	if needRefs {
		dsSlug, err := kaggleUploadRefs(*name, user, jobs)
		if err != nil {
			return err
		}
		startf(kaggleMod, "参考图 Dataset: %s → notebook 内 /kaggle/input/%s/", dsSlug, strings.SplitN(dsSlug, "/", 2)[1])
	}

	// ---- 组 notebook ipynb(引擎与模板读仓库文件, 惯例同 uploadBootstrap) ----
	root := projRoot()
	engine, err := os.ReadFile(filepath.Join(root, "kaggle", "engine", "run_h3_batch.py"))
	if err != nil {
		return fmt.Errorf("引擎缺失(kaggle 分支应有 kaggle/engine/run_h3_batch.py): %w", err)
	}
	step1, err := os.ReadFile(filepath.Join(root, "kaggle", "notebook", "step1_download.py"))
	if err != nil {
		return err
	}
	step2, err := os.ReadFile(filepath.Join(root, "kaggle", "notebook", "step2_batch.py"))
	if err != nil {
		return err
	}
	s1 := strings.ReplaceAll(string(step1), "__H3_VARIANT__", *variant)
	jb, err := json.MarshalIndent(jobs, "", "  ")
	if err != nil {
		return err
	}
	q3 := strings.Repeat("\x27", 3)
	// 引擎全文作为 ENGINE_CODE 前置注入(step2_batch.py 模板引用该变量写盘为 run_h3_batch.py)
	s2 := "ENGINE_CODE = r" + q3 + string(engine) + q3 + "\n\n" +
		"JOBS = json.loads(r" + q3 + string(jb) + q3 + ")\n\n" +
		strings.ReplaceAll(string(step2), "__JOBS_JSON__", string(jb))
	md := fmt.Sprintf(`<h2>🎬 H3 T4×2 批处理（h3ctl kaggle · %s 变体 · %d 条）</h2>
<p>fork 自 <a href="https://www.kaggle.com/code/gattootv/minimax-h3-turbo-int8-video-audio-reuploaded">AIQUEST Academy · Wan2GP T4×2 notebook</a>（致谢 AIQUEST / DeepBeepMeep），去 Gradio/隧道，Commit 后台批处理。产物与 <code>batch_results.json</code> 在 <code>/kaggle/working/outputs/</code>。</p>
<p><b>设置</b>：Accelerator = GPU T4 x2 · Internet = On · Save &amp; Run All (Commit)</p>`, *variant, len(jobs))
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

	slug := fmt.Sprintf("h3-%s-%s", kaggleSafeSlug(*name), time.Now().Format("0102-1504"))
	workDir, err := os.MkdirTemp("", "h3kaggle")
	if err != nil {
		return err
	}
	if !*dryRun { // dry-run 保留现场供检查
		defer os.RemoveAll(workDir)
	}
	if err := os.WriteFile(filepath.Join(workDir, slug+".ipynb"), nbBody, 0o644); err != nil {
		return err
	}
	meta := map[string]any{
		"id": user + "/" + slug, "title": slug, "code_file": slug + ".ipynb",
		"language": "python", "kernel_type": "notebook", "is_private": true,
		"enable_gpu": true, "enable_tpu": false, "enable_internet": true,
		"dataset_sources": []any{}, "competition_sources": []any{},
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
		okf(kaggleMod, "dry-run: notebook 就绪 %s (%d 条任务, %s 变体, 引擎 %d 行)", workDir, len(jobs), *variant, strings.Count(string(engine), "\n"))
		return nil
	}

	// ---- 推送 ----
	startf(kaggleMod, "推送 %s/%s (T4×2, timeout %ds, %d 条任务)…", user, slug, *timeout, len(jobs))
	out, err := kaggleOutRetry("kernels", "push", "-p", workDir, "--accelerator", "NvidiaTeslaT4", "--timeout", fmt.Sprintf("%d", *timeout))
	if err != nil || !strings.Contains(out, "successfully pushed") {
		return fmt.Errorf("push 失败: %v | %s", err, truncate([]byte(out)))
	}
	full := user + "/" + slug
	okf(kaggleMod, "已推送: https://www.kaggle.com/code/%s", full)
	kaggleStateSave(kaggleState{Slug: full, Name: *name, PushedAt: time.Now().Format("2006-01-02 15:04:05"), Status: "QUEUED"})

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
			return kagglePull(full, dest4name(*name))
		case "ERROR", "CANCEL":
			logs, _ := kaggleOutRetry("kernels", "logs", full)
			errf(kaggleMod, "运行失败(%s)。日志尾部:\n%s", st, kaggleLogTail(logs))
			return fmt.Errorf("kernel %s", st)
		}
	}
}

func dest4name(name string) string {
	return ""
}

// kaggleUploadRefs — 参考图打包私有 Dataset, jobs 里改写为 /kaggle/input/<slug>/<basename>
func kaggleUploadRefs(name, user string, jobs []map[string]any) (string, error) {
	slug := fmt.Sprintf("refs-%s-%s", kaggleSafeSlug(name), time.Now().Format("0102-1504"))
	id := user + "/" + slug
	workDir, err := os.MkdirTemp("", "h3refs")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(workDir)
	count := 0
	for _, j := range jobs {
		var raw []any
		switch v := j["refs"].(type) {
		case []any:
			raw = v
		case []string:
			for _, x := range v {
				raw = append(raw, x)
			}
		}
		if len(raw) == 0 {
			continue
		}
		fixed := make([]any, 0, len(raw))
		for _, r := range raw {
			local, _ := r.(string)
			b, err := os.ReadFile(local)
			if err != nil {
				return "", fmt.Errorf("参考图读取失败 %s: %w", local, err)
			}
			base := filepath.Base(local)
			if err := os.WriteFile(filepath.Join(workDir, base), b, 0o644); err != nil {
				return "", err
			}
			fixed = append(fixed, "/kaggle/input/"+slug+"/"+base)
			count++
		}
		j["refs"] = fixed
	}
	meta := map[string]any{"title": slug, "id": id, "licenses": []map[string]string{{"name": "CC0-1.0"}}}
	mb, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(workDir, "dataset-metadata.json"), mb, 0o644); err != nil {
		return "", err
	}
	startf(kaggleMod, "上传参考图 Dataset %s (%d 张)…", id, count)
	if out, err := kaggleOut("datasets", "create", "-p", workDir); err != nil {
		return "", fmt.Errorf("datasets create 失败: %v | %s", err, truncate([]byte(out)))
	}
	for i := 0; i < 20; i++ { // Kaggle 侧转换异步, 轮询到 ready
		time.Sleep(15 * time.Second)
		if sOut, err := kaggleOut("datasets", "status", id); err == nil && strings.Contains(sOut, "ready") {
			okf(kaggleMod, "Dataset 就绪: %s", id)
			return id, nil
		} else if i == 19 {
			return "", fmt.Errorf("Dataset %s 转换超时: %v | %s", id, err, truncate([]byte(sOut)))
		} else {
			waitf(kaggleMod, "Dataset 转换中… (%d/20)", i+1)
		}
	}
	return id, nil
}

// kagglePull — 拉产物到 dest, 打印 batch_results 摘要
func kagglePull(slug, dest string) error {
	if dest == "" {
		parts := strings.Split(slug, "/")
		dest = filepath.Join("outputs", fmt.Sprintf("%s_%s", parts[len(parts)-1], time.Now().Format("20060102_150405")))
	}
	if err := os.MkdirAll(dest, 0o755); err != nil {
		return err
	}
	out, err := kaggleOutRetry("kernels", "output", slug, "-p", dest, "--file-pattern", "outputs/")
	if err != nil {
		return fmt.Errorf("output 拉取失败: %v | %s", err, truncate([]byte(out)))
	}
	okf(kaggleMod, "产物已下载: %s", dest)
	kagglePrune(dest) // --file-pattern 实测不过滤: 剪掉 Wan2GP/.git 等工作目录垃圾, 只留 outputs/
	br := filepath.Join(dest, "outputs", "batch_results.json")
	b, err := os.ReadFile(br)
	if err != nil {
		return fmt.Errorf("batch_results.json 未随产物下载(%s): %w", br, err)
	}
	var rows []map[string]any
	if json.Unmarshal(b, &rows) != nil {
		return nil
	}
	hr("Kaggle 批处理结果")
	for _, r := range rows {
		mark := "✅"
		if ok, _ := r["ok"].(bool); !ok {
			mark = "❌"
		}
		fmt.Printf("%s %-18s %vx%-4v %3vf %2vs seed %-5v %6.1fs  %s\n",
			mark, r["name"], r["w"], r["h"], r["frames"], r["steps"], r["seed"], r["elapsed_s"], kaggleShortBase(r["path"]))
	}
	return nil
}

// kaggleLogTail — 失败时日志尾部
func kaggleLogTail(raw string) string {
	lines := kaggleLogLines(raw)
	if len(lines) > 25 {
		lines = lines[len(lines)-25:]
	}
	return strings.Join(lines, "\n")
}


// kagglePrune — 只留 outputs/ 子树; kernels output 会把 /kaggle/working 全量拉回
// (Wan2GP 仓库 .git ~60MB、jobs.json 等), --file-pattern 实测不过滤
func kagglePrune(dest string) {
	entries, err := os.ReadDir(dest)
	if err != nil {
		return
	}
	removed := int64(0)
	for _, e := range entries {
		if e.Name() == "outputs" {
			continue
		}
		p := filepath.Join(dest, e.Name())
		var size int64
		filepath.Walk(p, func(_ string, fi os.FileInfo, err error) error {
			if err == nil && !fi.IsDir() {
				size += fi.Size()
			}
			return nil
		})
		if err := os.RemoveAll(p); err == nil {
			removed += size
		}
	}
	if removed > 0 {
		infof(kaggleMod, "已剪枝 %.1f MB 非产物文件(只留 outputs/)", float64(removed)/1e6)
	}
}
