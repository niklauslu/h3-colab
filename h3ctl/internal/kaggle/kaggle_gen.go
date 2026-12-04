package kaggle

// kaggle_gen.go — h3ctl kaggle 命令入口与 gen 主流程。

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	_ "image/jpeg"
	_ "image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/niklauslu/h3-colab/h3ctl/internal/boardstate"
	"github.com/niklauslu/h3-colab/h3ctl/internal/cliutil"
	"github.com/niklauslu/h3-colab/h3ctl/internal/config"
	"github.com/niklauslu/h3-colab/h3ctl/internal/logx"
)

// CmdKaggle — 子命令分发
func CmdKaggle(args []string) error {
	if len(args) == 0 {
		fmt.Print(`用法: h3ctl kaggle <子命令>   Kaggle T4×2 批处理线(push → 轮询 → 拉产物, 零 CU 用 45h/周配额)

  gen        视频批处理: 组 notebook 推送并跟踪到完成, 产物自动回本地
             --name N  --prompt-file F  --ref 图.jpg(≤3, fused)  --ref-names "谢临, 女主"
             --seed 42  --resolution 360p|480p|540p|720p  --aspect 9:16  --seconds 5
             --steps 4  --variant fused|pdmd|dmad|official  --jobs jobs.json(批量)
             --out 目录(默认读 h3ctl config output_dir)  --timeout N(缺省自动估算)  --dry-run
  upscale    视频超分批处理(SeedVR2 GGUF Q4, T4×2 原生多卡): 单任务 --cuda_device 0,1 frame-level 并行+边界混合, 自动回混音轨
             --input 视频|目录  --profile 3b|7b|3b,7b  --name N  --resolution 896
             --batch-size 9  --blocks 0(自动32/36)  --tile-size 512  --load-cap N(探路只跑前N帧)  --out 目录  --timeout N  --dry-run
  image      生图批处理(ComfyUI 无头): 支持 zimage(t2i, T4×2 双卡并行) / qwen21t(t2i|edit)
             --profile zimage|qwen21t  --mode t2i|edit  --workers auto|1|2  --name N
             --prompt "..." | --prompt-file F  --width 1024  --height 1024  --seed 42
             --ref 画布.jpg [--ref 材料.jpg]  --jobs jobs.image.json(批量)  --out 目录  --timeout N  --dry-run
  avatar     口播批处理(InfiniteTalk I2V, WanGP headless, 零 CU): 一图+音频→口播视频
             --name N  --ref 人像.jpg  --audio 旁白.wav(10~15s)  --prompt "..."  --seconds 12
             --resolution 480p|720p  --seed 42  --jobs jobs.avatar.json(批量)  --out 目录  --timeout N  --dry-run
  status [slug]       最新运行状态(无参读 ~/.h3ctl/kaggle_state.json)
  logs [slug] [--follow]   运行日志(RUNNING 期平台返回空, 属正常)
  output [slug] [--out|-p 目录]  拉取产物(429 自动退避)
  quota                GPU 配额
  list                 我的 kernels`)
		return nil
	}
	sub, rest := args[0], args[1:]
	switch sub {
	case "gen":
		return cmdKaggleGen(rest)
	case "image":
		return cmdKaggleImage(rest)
	case "avatar":
		return cmdKaggleAvatar(rest)
	case "upscale":
		return cmdKaggleUpscale(rest)
	case "status":
		fs := flag.NewFlagSet("kaggle status", flag.ExitOnError)
		if err := fs.Parse(rest); err != nil {
			return err
		}
		if err := cliutil.GuardPositional(fs, 1); err != nil {
			return err
		}
		slug, err := kaggleSlugArg(fs)
		if err != nil {
			return err
		}
		out, err := Out("kernels", "status", slug)
		if err != nil {
			return fmt.Errorf("%v | %s", err, cliutil.Truncate([]byte(out)))
		}
		fmt.Println(strings.TrimSpace(out))
		return nil
	case "logs":
		fs := flag.NewFlagSet("kaggle logs", flag.ExitOnError)
		follow := fs.Bool("follow", false, "持续轮询至终态(20s)")
		if err := fs.Parse(rest); err != nil {
			return err
		}
		if err := cliutil.GuardPositional(fs, 1); err != nil {
			return err
		}
		slug, err := kaggleSlugArg(fs)
		if err != nil {
			return err
		}
		for {
			out, err := Out("kernels", "logs", slug)
			if err != nil {
				return fmt.Errorf("%v | %s", err, cliutil.Truncate([]byte(out)))
			}
			lines := kaggleLogLines(out)
			if len(lines) == 0 {
				logx.Waitf(kaggleMod, "日志为空(排队中或 RUNNING 期平台返回空)")
			} else {
				for _, l := range lines {
					fmt.Println(l)
				}
			}
			if !*follow {
				return nil
			}
			sOut, _ := Out("kernels", "status", slug)
			st := StatusOf(sOut)
			if st == "COMPLETE" || st == "ERROR" || st == "CANCEL" {
				logx.Okf(kaggleMod, "终态: %s", st)
				return nil
			}
			time.Sleep(20 * time.Second)
			fmt.Println("---- (轮询新日志) ----")
		}
	case "output":
		fs := flag.NewFlagSet("kaggle output", flag.ExitOnError)
		dir := fs.String("p", "", "下载目标目录(与 --out 同义; 缺省落 <output_dir>/<slug 尾段>_<时间戳>)")
		outDir := fs.String("out", "", "下载目标目录(缺省落 <output_dir>/<slug 尾段>_<时间戳>)")
		if err := fs.Parse(rest); err != nil {
			return err
		}
		if err := cliutil.GuardPositional(fs, 1); err != nil {
			return err
		}
		slug, err := kaggleSlugArg(fs)
		if err != nil {
			return err
		}
		target := config.ExpandPath(*outDir)
		if target == "" {
			target = config.ExpandPath(*dir)
		}
		_, perr := kagglePull(slug, target)
		return perr
	case "quota":
		out, err := Out("quota")
		if err != nil {
			return fmt.Errorf("%v | %s", err, cliutil.Truncate([]byte(out)))
		}
		fmt.Print(out)
		return nil
	case "list":
		out, err := Out("kernels", "list", "-m")
		if err != nil {
			return fmt.Errorf("%v | %s", err, cliutil.Truncate([]byte(out)))
		}
		fmt.Print(out)
		return nil
	default:
		return fmt.Errorf("未知子命令 %q (可用: gen/image/avatar/upscale/status/logs/output/quota/list, 无参看帮助)", sub)
	}
}

// cmdKaggleGen — 组 jobs → 组 notebook → push → 轮询 → 拉产物
func cmdKaggleGen(args []string) error {
	fs := flag.NewFlagSet("kaggle gen", flag.ExitOnError)
	name := fs.String("name", "", "任务名(产物目录与 slug 组成)")
	prompt := fs.String("prompt", "", "H3 结构化提示词全文(原样透传)")
	promptFile := fs.String("prompt-file", "", "提示词文件(优先于 --prompt)")
	var refs cliutil.StrSlice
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
	outDir := fs.String("out", "", "产物根目录(默认读 h3ctl config output_dir, 缺省 ~/.h3ctl/outputs)")
	timeout := fs.Int("timeout", 0, "kernel 执行上限秒数(缺省按任务量自动估算; 0=auto)")
	dryRun := fs.Bool("dry-run", false, "只组 notebook 不推送")
	refQualityF := fs.Int("ref-quality", 85, "参考图内联 JPEG 质量 shrinkInlineImg 重编码用; 大批次(≥6 张 unique)建议 60 以下压进 1MB")
	refMaxSideF := fs.Int("ref-max-side", 1024, "参考图内联长边上限; 大批次建议 896/832")
	refMode := fs.String("ref-mode", "auto", "auto|inline|dataset 参考图注入方式: inline=base64 内联(notebook 1MB 上限, ≤6 张); dataset=预建参考图 Dataset 等 ready 后挂 /kaggle/input(张数不限, 治内联超限; 11/24 三连失败根因=建完立刻推, 分发未完成); auto=按内联体积自动选")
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
		for i, j := range jobs { // prompt_file 展开为全文(引擎只认 prompt 字段)
			if pf, ok := j["prompt_file"].(string); ok && pf != "" {
				pb, err := os.ReadFile(pf)
				if err != nil {
					return fmt.Errorf("任务 %d prompt_file 读取失败: %w", i, err)
				}
				if s, _ := j["prompt"].(string); strings.TrimSpace(s) == "" {
					j["prompt"] = string(pb)
				}
			}
		}
		logx.Infof(kaggleMod, "批量清单 %s: %d 条", *jobsFile, len(jobs))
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
			logx.Warnf(kaggleMod, "%s", warn)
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

	// ---- timeout: 0=auto 按任务量估算(语义=kernel 执行上限, 不足会被平台 SIGKILL=exit 137, 11/24 实测) ----
	if *timeout == 0 {
		*timeout = kaggleTimeoutAuto(jobs)
		logx.Infof(kaggleMod, "timeout 自动估算: %ds (%d 条)", *timeout, len(jobs))
	}

	user, err := kaggleUser()
	if err != nil {
		return err
	}

	// ---- 参考图注入: inline(b64, 有 1MB notebook 上限) 或 dataset(预建 Dataset 挂 /kaggle/input, 张数不限) ----
	var refsPreload string
	var refDatasetSlug string // dataset 模式的 slug(不带 user), 空=未用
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
		mode := *refMode
		if mode == "auto" { // 按内联体积自动选: shrink 后 b64 总量 >600KB 就走 dataset(EP03 实测 678KB b64 可过, 留余量)
			total := 0
			seenSize := map[string]bool{}
			for _, j := range jobs {
				raw := RefsOf(j)
				for _, r := range raw {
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
				mode = "dataset"
				logx.Infof(kaggleMod, "ref-mode=auto: 内联 b64 约 %.0fKB 超 600KB 阈值 → 自动改走 dataset 挂载", float64(total)/1024)
			} else {
				mode = "inline"
			}
		}
		switch mode {
		case "inline":
			refsPreload, err = kaggleInlineRefs(jobs, imgOpts)
			if err != nil {
				return err
			}
		case "dataset":
			refDatasetSlug, err = kaggleRefsDataset(user, *name, jobs, imgOpts)
			if err != nil {
				return err
			}
		default:
			return fmt.Errorf("--ref-mode 需 auto|inline|dataset, 收到 %s", *refMode)
		}
	}

	// ---- 组 notebook ipynb(默认读内嵌 runtime/kaggle, 支持 H3CTL_RUNTIME_DIR 覆盖) ----
	engine, _, err := config.ReadRuntimeFile("kaggle/engine/run_h3_batch.py")
	if err != nil {
		return fmt.Errorf("引擎缺失(kaggle/engine/run_h3_batch.py): %w", err)
	}
	step1, _, err := config.ReadRuntimeFile("kaggle/notebook/step1_download.py")
	if err != nil {
		return err
	}
	step2, _, err := config.ReadRuntimeFile("kaggle/notebook/step2_batch.py")
	if err != nil {
		return err
	}
	s1 := strings.ReplaceAll(string(step1), "__H3_VARIANT__", *variant)
	jb, err := json.MarshalIndent(jobs, "", "  ")
	if err != nil {
		return err
	}
	q3 := strings.Repeat("\x27", 3)
	slug := fmt.Sprintf("h3-%s-%s", kaggleSafeSlug(*name), time.Now().Format("0102-1504"))
	pushDS := user + "/out-" + slug // 逐条外推 Dataset(kernel 内每条 BATCH_RESULT 后推 version, 本地可增量拉)
	// 引擎全文作为 ENGINE_CODE 前置注入(step2_batch.py 模板引用该变量写盘为 run_h3_batch.py);
	// 模板的 __JOBS_JSON__ 占位行替换为内联 jobs(模板不得再硬编码 JOBS 赋值, 否则覆盖内联值后 open 不存在的文件 — 11/24 实测教训)
	s2 := refsPreload +
		"ENGINE_CODE = r" + q3 + string(engine) + q3 + "\n\n" +
		strings.ReplaceAll(
			strings.ReplaceAll(string(step2), "__JOBS_JSON__",
				"JOBS = json.loads(r"+q3+string(jb)+q3+")"),
			"__PUSH_DS__", pushDS)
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
	if len(nbBody) > 950*1024 { // Kaggle notebook 源上限 1MB(11/24 实测超限=400 Bad Request), 留 50KB 余量
		return fmt.Errorf("notebook %.0fKB 超过 Kaggle 1MB 上限(参考图太多或太大)", float64(len(nbBody))/1024)
	}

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
	dsSources := []any{}
	if refDatasetSlug != "" {
		dsSources = []any{user + "/" + refDatasetSlug}
	}
	meta := map[string]any{
		"id": user + "/" + slug, "title": slug, "code_file": slug + ".ipynb",
		"language": "python", "kernel_type": "notebook", "is_private": true,
		"enable_gpu": true, "enable_tpu": false, "enable_internet": true,
		"dataset_sources": dsSources, "competition_sources": []any{}, // inline 模式参考图走内联; dataset 模式挂参考图 Dataset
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
		logx.Okf(kaggleMod, "dry-run: notebook 就绪 %s (%d 条任务, %s 变体, 引擎 %d 行)", workDir, len(jobs), *variant, strings.Count(string(engine), "\n"))
		return nil
	}

	// ---- 逐条外推的落点 Dataset 需先存在(kernel 内推 version 才有目标) ----
	if err := kaggleEnsureOutDataset(user, "out-"+slug); err != nil {
		return err
	}

	// ---- 推送 ----
	logx.Startf(kaggleMod, "推送 %s/%s (T4×2, timeout %ds, %d 条任务)…", user, slug, *timeout, len(jobs))
	out, err := kaggleOutRetry("kernels", "push", "-p", workDir, "--accelerator", "NvidiaTeslaT4", "--timeout", fmt.Sprintf("%d", *timeout))
	if err != nil || !strings.Contains(out, "successfully pushed") {
		return fmt.Errorf("push 失败: %v | %s", err, cliutil.Truncate([]byte(out)))
	}
	full := user + "/" + slug
	logx.Okf(kaggleMod, "已推送: https://www.kaggle.com/code/%s", full)
	kaggleStateSave(kaggleState{Slug: full, Name: *name, PushedAt: time.Now().Format("2006-01-02 15:04:05"), Status: "QUEUED"})
	boardstate.Save(*name, full, *jobsFile, *timeout, jobs, "video", *variant, FramesOf, RefsOf) // 看板快照(state=当前 run, runs=历史; dashboard 启动读)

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
			return kaggleResumeIfMissing(*jobsFile, *name, *variant, string(*refMode), *outDir, dest)
		case "ERROR", "CANCEL", "CANCEL_ACKNOWLEDGED", "CANCEL_REQUESTED":
			// 超时被平台杀(timeout 上限 SIGKILL=exit 137, 11/24 实测)也会走 CANCEL_ACKNOWLEDGED;
			// 已完成条目不丢(batch_results.json 与 mp4 均已落 /kaggle/working 并外推 Dataset), 拉回后自动补做缺失条
			logs, _ := kaggleOutRetry("kernels", "logs", full)
			logx.Warnf(kaggleMod, "kernel 非正常终态(%s), 尝试拉回已完成条目。日志尾部:\n%s", st, kaggleLogTail(logs))
			dest, pullErr := kagglePullInRoot(full, *outDir)
			if pullErr != nil {
				return fmt.Errorf("kernel %s 且产物拉取失败: %v", st, pullErr)
			}
			if err := kaggleResumeIfMissing(*jobsFile, *name, *variant, string(*refMode), *outDir, dest); err != nil {
				return err
			}
			return fmt.Errorf("kernel %s(缺失条目已自动补做, 见上方输出)", st)
		}
	}
}

// kaggleResumeIfMissing — 终态后对照 batch_results.json 找 ok!=true 的缺失条目, 起子进程 kernel 自动补做。
// 仅 --jobs 批量模式生效; 子进程设 H3_NO_RESUME=1 防递归(补做轮再缺就报给人工)。
func kaggleResumeIfMissing(jobsFile, name, variant, refMode, outDir, dest string) error {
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
	logx.Warnf(kaggleMod, "检测到 %d 条未完成(%s), 自动起补做 kernel…", len(missing), strings.Join(names, ","))
	tmp, err := os.CreateTemp("", "h3-resume-*.json")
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
		"kaggle", "gen",
		"--jobs", tmp.Name(),
		"--name", name + "-resume",
		"--variant", variant,
		"--ref-mode", refMode,
	}
	if strings.TrimSpace(outDir) != "" {
		cmdArgs = append(cmdArgs, "--out", outDir)
	}
	cmd := exec.Command(self, cmdArgs...)
	cmd.Env = append(os.Environ(), "H3_NO_RESUME=1")
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("补做 kernel 失败: %w", err)
	}
	return nil
}

// refImgOpts — 参考图内联压缩参数(--ref-quality/--ref-max-side 可调)
type refImgOpts struct {
	Quality int
	MaxSide int
}

// shrinkInlineImg — 参考图内联前统一压到长边 ≤MaxSide 的 JPEG(白底)。
// 原因: Kaggle notebook 源文件上限 1MB, 原图(设定板 ~1.2MB)base64 必超 → 400 Bad Request(11/24 实测);
// Qwen3-VL 编码参考图前本就会 resize, 长边 1024/1280 视觉无损。最近邻缩放足够。
func shrinkInlineImg(path string, opts refImgOpts) ([]byte, error) {
	quality := opts.Quality
	if quality <= 0 {
		quality = 85
	}
	maxSide := opts.MaxSide
	if maxSide <= 0 {
		maxSide = 1024
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	img, _, err := image.Decode(f)
	if err != nil {
		return nil, fmt.Errorf("参考图解码失败 %s: %w", path, err)
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	nw, nh := w, h
	if maxSide < w || maxSide < h {
		if w >= h {
			nw, nh = maxSide, h*maxSide/w
		} else {
			nw, nh = w*maxSide/h, maxSide
		}
	}
	dst := image.NewRGBA(image.Rect(0, 0, nw, nh))
	draw.Draw(dst, dst.Bounds(), &image.Uniform{color.White}, image.Point{}, draw.Src) // 白底接透明通道
	for y := 0; y < nh; y++ {
		sy := b.Min.Y + y*h/nh
		for x := 0; x < nw; x++ {
			dst.Set(x, y, img.At(b.Min.X+x*w/nw, sy))
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: quality}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// kaggleEnsureOutDataset — 预创建逐条外推的产物 Dataset(kernel 内每条 BATCH_RESULT 后推 version 的目标)。
// datasets create 要求至少一个文件, 放 README 占位; 已存在视为就绪(重跑同名场景)。
func kaggleEnsureOutDataset(user, slug string) error {
	id := user + "/" + slug
	workDir, err := os.MkdirTemp("", "h3out")
	if err != nil {
		return err
	}
	defer os.RemoveAll(workDir)
	os.WriteFile(filepath.Join(workDir, "README.md"), []byte("# h3 batch outputs (auto push per job)\n"), 0o644)
	meta := map[string]any{"title": slug, "id": id, "licenses": []map[string]string{{"name": "CC0-1.0"}}}
	mb, _ := json.MarshalIndent(meta, "", "  ")
	os.WriteFile(filepath.Join(workDir, "dataset-metadata.json"), mb, 0o644)
	logx.Startf(kaggleMod, "预创建产物 Dataset %s…", id)
	out, err := Out("datasets", "create", "-p", workDir)
	if err != nil && !strings.Contains(out, "exist") && !strings.Contains(out, "409") && !strings.Contains(out, "Conflict") {
		return fmt.Errorf("outputs dataset 创建失败: %v | %s", err, cliutil.Truncate([]byte(out)))
	}
	for i := 0; i < 12; i++ {
		time.Sleep(10 * time.Second)
		if sOut, err := Out("datasets", "status", id); err == nil && strings.Contains(sOut, "ready") {
			logx.Okf(kaggleMod, "产物 Dataset 就绪: %s (kernel 每条完成自动推 version, 增量拉取: kaggle datasets download %s)", id, id)
			return nil
		}
	}
	return fmt.Errorf("outputs dataset 转换超时: %s", id)
}

// kaggleInlineRefs — 参考图压缩后 base64 内联(小批次快捷路径; 大批次走 --ref-mode dataset): 返回 kernel 前置写盘代码, 并把 jobs 的 refs 改写为 /kaggle/working/refs/<base>.jpg。
// 历史: 11/24 曾误判 Dataset 挂载不可靠而转 b64; 11/30 CPU 探针破案——挂载正常, 路径应为 /kaggle/input/datasets/<user>/<slug>(mountBase 已修)。dataset 模式已复活。
func kaggleInlineRefs(jobs []map[string]any, opts refImgOpts) (string, error) {
	seen := map[string]string{} // kernel 内文件名 → b64(同图多任务复用)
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
			kname := strings.TrimSuffix(filepath.Base(local), filepath.Ext(local)) + ".jpg" // 统一压成 JPEG
			b64, ok := seen[kname]
			if !ok {
				b, err := shrinkInlineImg(local, opts)
				if err != nil {
					return "", err
				}
				b64 = base64.StdEncoding.EncodeToString(b)
				seen[kname] = b64
				logx.Infof(kaggleMod, "  %s (%.0fKB → %.0fKB b64)", filepath.Base(local), float64(len(b64))*3/4/1024, float64(len(b64))/1024)
			}
			fixed = append(fixed, "/kaggle/working/refs/"+kname)
		}
		j["refs"] = fixed
	}
	if len(seen) == 0 {
		return "", nil
	}
	var b strings.Builder
	b.WriteString("import base64, os\n_REFS_B64 = {\n")
	for kname, b64 := range seen {
		fmt.Fprintf(&b, "  %q: %q,\n", kname, b64)
	}
	b.WriteString("}\n")
	b.WriteString("os.makedirs(\"/kaggle/working/refs\", exist_ok=True)\n")
	b.WriteString("for _n, _b in _REFS_B64.items():\n")
	b.WriteString("    open(os.path.join(\"/kaggle/working/refs\", _n), \"wb\").write(base64.b64decode(_b))\n")
	b.WriteString("print(f\"\\u2705 refs extracted: {len(_REFS_B64)}\", flush=True)\n\n")
	return b.String(), nil
}

// kaggleRefsOf — 取 job 的 refs 字段为 []string(兼容 []any / []string 两种存放)
func RefsOf(j map[string]any) []string {
	var out []string
	switch v := j["refs"].(type) {
	case []any:
		for _, x := range v {
			if s, ok := x.(string); ok {
				out = append(out, s)
			}
		}
	case []string:
		out = v
	}
	return out
}

// mountBase — kernel 内 Dataset 挂载基路径。11/30 CPU 探针实测: CLI 现行布局是
// /kaggle/input/datasets/<user>/<slug>/ (多一层 datasets/, 新旧 Dataset 均如此, 秒挂载);
// 此前 /kaggle/input/<slug>/ 404 的"三连失败"与"分发延迟 14 分钟"皆为此路径误诊。
func mountBase(user, slug string) string {
	return "/kaggle/input/datasets/" + user + "/" + slug
}

// kaggleRefsDataset — 参考图打包 Dataset 并挂载(替代 b64 内联, 治 notebook 1MB 上限):
// 收集全部 unique 参考图 → shrinkInlineImg 压成 ≤1024 JPEG → datasets create →
// 轮询 ready 后【额外等 120s】再返回(11/24 三连失败根因=新建 Dataset 分发未完成就推 kernel,
// /kaggle/input 挂载为空; ready 只代表转换完成, 分发到 kernel 调度侧还有延迟) →
// jobs refs 改写为 /kaggle/input/<slug>/<base>.jpg。已存在同名 Dataset 直接复用(仍等 ready+120s)。
func kaggleRefsDataset(user, name string, jobs []map[string]any, opts refImgOpts) (string, error) {
	slug := "refs-" + kaggleSafeSlug(name)
	id := user + "/" + slug
	seen := map[string]string{} // kernel 内文件名 → 本地源路径
	for _, j := range jobs {
		for _, r := range RefsOf(j) {
			kname := strings.TrimSuffix(filepath.Base(r), filepath.Ext(r)) + ".jpg"
			seen[kname] = r
		}
	}
	workDir, err := os.MkdirTemp("", "h3refs")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(workDir)
	for kname, local := range seen {
		b, err := shrinkInlineImg(local, opts)
		if err != nil {
			return "", err
		}
		if err := os.WriteFile(filepath.Join(workDir, kname), b, 0o644); err != nil {
			return "", err
		}
	}
	meta := map[string]any{"title": slug, "id": id, "licenses": []map[string]string{{"name": "CC0-1.0"}}}
	mb, _ := json.MarshalIndent(meta, "", "  ")
	if err := os.WriteFile(filepath.Join(workDir, "dataset-metadata.json"), mb, 0o644); err != nil {
		return "", err
	}
	logx.Startf(kaggleMod, "参考图 Dataset %s(%d 张 unique, 压缩 JPEG)…", id, len(seen))
	out, err := kaggleOutRetry("datasets", "create", "-p", workDir)
	if err != nil && !strings.Contains(out, "exist") && !strings.Contains(out, "409") && !strings.Contains(out, "Conflict") {
		return "", fmt.Errorf("参考图 Dataset 创建失败: %v | %s", err, cliutil.Truncate([]byte(out)))
	}
	// 轮询 ready(转换完成)
	ready := false
	for i := 0; i < 24; i++ {
		time.Sleep(10 * time.Second)
		if sOut, err := Out("datasets", "status", id); err == nil && strings.Contains(sOut, "ready") {
			ready = true
			break
		}
	}
	if !ready {
		return "", fmt.Errorf("参考图 Dataset 转换超时: %s", id)
	}
	// 分发硬门禁: ready 只代表转换完成, /kaggle/input 可挂载还依赖平台分发(11/25 实测 ~14 分钟)。
	// 轮询 datasets files 直到全部 jpg 可见(上限 20 分钟), 再加 60s 缓冲。
	deadline := time.Now().Add(20 * time.Minute)
	for {
		fOut, err := Out("datasets", "files", id)
		visible := 0
		if err == nil {
			for kname := range seen {
				if strings.Contains(fOut, kname) {
					visible++
				}
			}
		}
		if visible == len(seen) {
			break
		}
		if time.Now().After(deadline) {
			return "", fmt.Errorf("参考图 Dataset 分发超时(20 分钟仅可见 %d/%d 张), 稍后重跑或改 --ref-mode inline", visible, len(seen))
		}
		logx.Infof(kaggleMod, "分发中: %d/%d 张可见, 30s 后复查…", visible, len(seen))
		time.Sleep(30 * time.Second)
	}
	logx.Infof(kaggleMod, "全部参考图已可见, 再等 60s 分发缓冲…")
	time.Sleep(60 * time.Second)
	// jobs refs 改写为挂载路径
	for _, j := range jobs {
		var fixed []any
		for _, r := range RefsOf(j) {
			kname := strings.TrimSuffix(filepath.Base(r), filepath.Ext(r)) + ".jpg"
			fixed = append(fixed, mountBase(user, slug)+"/"+kname)
		}
		j["refs"] = fixed
	}
	logx.Okf(kaggleMod, "参考图 Dataset 就绪: %s (%d 张, kernel 走 %s/)", id, len(seen), mountBase(user, slug))
	return slug, nil
}

// kagglePullInRoot — 拉产物到指定根目录(空则读 h3ctl config output_dir)下的 <slug尾段>_<时间戳>
func kagglePullInRoot(slug, outRoot string) (string, error) {
	parts := strings.Split(slug, "/")
	dest := filepath.Join(config.OutputRoot(outRoot), fmt.Sprintf("%s_%s", parts[len(parts)-1], time.Now().Format("20060102_150405")))
	return kagglePull(slug, dest)
}

// kagglePull — 拉产物到 dest(空则自动落 <output_dir>/<slug尾段>_<时间戳>), 打印 batch_results 摘要; 返回实际 dest
func kagglePull(slug, dest string) (string, error) {
	if dest == "" {
		parts := strings.Split(slug, "/")
		dest = filepath.Join(config.OutputRoot(""), fmt.Sprintf("%s_%s", parts[len(parts)-1], time.Now().Format("20060102_150405")))
	}
	if err := os.MkdirAll(dest, 0o755); err != nil {
		return "", err
	}
	out, err := kaggleOutRetry("kernels", "output", slug, "-p", dest, "--file-pattern", "outputs/")
	if err != nil {
		return dest, fmt.Errorf("output 拉取失败: %v | %s", err, cliutil.Truncate([]byte(out)))
	}
	logx.Okf(kaggleMod, "产物已下载: %s", dest)
	kagglePrune(dest) // --file-pattern 实测不过滤: 剪掉 Wan2GP/.git 等工作目录垃圾, 只留 outputs/
	br := filepath.Join(dest, "outputs", "batch_results.json")
	b, err := os.ReadFile(br)
	if err != nil {
		return dest, fmt.Errorf("batch_results.json 未随产物下载(%s): %w", br, err)
	}
	var rows []map[string]any
	if json.Unmarshal(b, &rows) != nil {
		return dest, nil
	}
	logx.HR("Kaggle 批处理结果")
	for _, r := range rows {
		mark := "✅"
		if ok, _ := r["ok"].(bool); !ok {
			mark = "❌"
		}
		if capStr, _ := r["capability"].(string); capStr == "image" {
			fmt.Printf("%s %-18s %vx%-4v %s/%s %2vs seed %-5v %6.1fs  %s\n",
				mark, r["name"], r["w"], r["h"], r["profile"], r["mode"], r["steps"], r["seed"], r["elapsed_s"], ShortBase(r["path"]))
		} else {
			fmt.Printf("%s %-18s %vx%-4v %3vf %2vs seed %-5v %6.1fs  %s\n",
				mark, r["name"], r["w"], r["h"], r["frames"], r["steps"], r["seed"], r["elapsed_s"], ShortBase(r["path"]))
		}
	}
	return dest, nil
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
		logx.Infof(kaggleMod, "已剪枝 %.1f MB 非产物文件(只留 outputs/)", float64(removed)/1e6)
	}
}
