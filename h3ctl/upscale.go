package main

import (
	"flag"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// upscale — 视频超分用户入口(唯一)。契约: /upload → /generate(mode=upscale) →
// /status 轮询 → /result → /files。VM 侧引擎是 colab/vsr_engine.py, 非用户脚本。

type vsrInput struct {
	Path  string `json:"path"`
	Type  string `json:"type"`
	Index int    `json:"index,omitempty"`
}

func upscaleFiles(input string) ([]string, error) {
	info, err := os.Stat(input)
	if err != nil {
		return nil, fmt.Errorf("输入不存在: %s", input)
	}
	if !info.IsDir() {
		return []string{input}, nil
	}
	var out []string
	entries, err := os.ReadDir(input)
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		ext := strings.ToLower(filepath.Ext(e.Name()))
		switch ext {
		case ".mp4", ".mov", ".m4v", ".mkv", ".webm":
			out = append(out, filepath.Join(input, e.Name()))
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("目录里没有可超分的视频: %s", input)
	}
	return out, nil
}

func ensureVSRStation(session, machine string, port, comfyPort int, force, dryRun, skipLoad bool) error {
	st, ok := findStation("vsr")
	if !ok {
		return fmt.Errorf("站点矩阵缺少 vsr 档案")
	}
	if machine == "" {
		machine = st.Machine
	}
	if err := preflightMachine(st, machine, force); err != nil {
		return err
	}
	if dryRun {
		okf("超分", "dry-run: 会话=%s 机型=%s 档案=vsr 端口=%d/%d", session, machine, port, comfyPort)
		return nil
	}
	if err := hasBinary("colab"); err != nil {
		return err
	}
	exists, err := colabSessionExists(session)
	if err != nil {
		return err
	}
	if !exists {
		startf("超分", "建 VSR 站 %s × %s …", session, machine)
		if err := vmUp(session, machine, false, false, port, comfyPort); err != nil {
			return err
		}
	}
	// load 幂等: 权重有 per-profile done marker, 已有只做增量校验+模板切换。
	// 坑(2026-12-02 L4 实测): load 阶段 ~5min 全是 VM 侧 colab exec, 本地隧道
	// 全程无 HTTP 流量 → Colab proxy 空闲断链; 档案已就绪(单独 h3ctl load 过)时
	// 用 --skip-load 跳过, 隧道起来后立刻提交, 保活靠后续 /status 轮询。
	if skipLoad {
		infof("超分", "跳过档案加载(--skip-load): 复用已就绪的 vsr 档案")
	} else {
		startf("超分", "挂载 vsr 档案 …")
		if err := loadProfile(session, "vsr"); err != nil {
			return err
		}
	}
	if readTunnel(session) == nil {
		if _, err := startTunnel(session, port, comfyPort); err != nil {
			return fmt.Errorf("隧道失败: %s", err)
		}
	}
	return nil
}

func submitUpscaleJob(port int, local, name string, opts map[string]any) (string, error) {
	remote, err := uploadForGen(port, local)
	if err != nil {
		return "", err
	}
	spec := map[string]any{
		"mode": "upscale", "name": name,
		"references": []vsrInput{{Path: remote, Type: "video"}},
		"vsr":        opts,
	}
	st, data, err := httpReq("POST", "/generate", port, jsonMarshal(spec), "application/json", 60*time.Second)
	if err != nil {
		return "", err
	}
	if st != 202 {
		return "", fmt.Errorf("提交被拒(%d): %s", st, truncate(data))
	}
	return gjsonString(string(data), "job_id"), nil
}

func waitUpscaleJob(port int, jid string, pollSec, timeout float64) (string, error) {
	t0 := time.Now()
	var last string
	for {
		time.Sleep(time.Duration(pollSec * float64(time.Second)))
		st, data, err := httpReq("GET", "/status?job_id="+url.QueryEscape(jid), port, nil, "", 30*time.Second)
		if err != nil {
			return "", err
		}
		if st != 200 {
			return "", fmt.Errorf("轮询异常(%d): %s", st, truncate(data))
		}
		s := string(data)
		state := gjsonString(s, "state")
		pct := gjsonNumber(s, "progress.pct_est")
		stage := gjsonString(s, "progress.stage")
		line := fmt.Sprintf("  [%6.0fs] %s", time.Since(t0).Seconds(), state)
		if pct > 0 || stage != "" {
			line += fmt.Sprintf(" %s %.0f%%", stage, pct)
		}
		if line != last {
			last = line
			infof("超分", "%s", strings.TrimSpace(line))
		}
		if state == "done" || state == "failed" || state == "cancelled" {
			if state != "done" {
				return "", fmt.Errorf("job %s — err: %s", state, gjsonString(s, "error"))
			}
			return s, nil
		}
		if time.Since(t0).Seconds() > timeout {
			return "", fmt.Errorf("超时(>%gs), 可续看: /status?job_id=%s", timeout, jid)
		}
	}
}

func downloadUpscaleResult(port int, jid, dest string) error {
	st, data, err := httpReq("GET", "/result?job_id="+url.QueryEscape(jid), port, nil, "", 60*time.Second)
	if err != nil || st != 200 {
		return fmt.Errorf("取 result 失败(%d): %v %s", st, err, truncate(data))
	}
	if err := os.MkdirAll(dest, 0o755); err != nil {
		return err
	}
	for _, f := range gjsonObjects(string(data), "files") {
		fn := fstr(f, "name")
		qs := url.Values{}
		qs.Set("job_id", jid)
		qs.Set("name", fn)
		qs.Set("subfolder", fstr(f, "subfolder"))
		qs.Set("type", fstr(f, "type"))
		st, blob, err := httpReq("GET", "/files?"+qs.Encode(), port, nil, "", 10*time.Minute)
		if err != nil || st != 200 || len(blob) < 1024 {
			return fmt.Errorf("下载失败(%d): %s → %s", st, fn, truncate(blob))
		}
		out := filepath.Join(dest, fn)
		if err := os.WriteFile(out, blob, 0o644); err != nil {
			return err
		}
		okf("超分", "下载 %s (%dB)", out, len(blob))
	}
	return nil
}

func cmdUpscale(args []string) error {
	fs := flag.NewFlagSet("upscale", flag.ExitOnError)
	input := fs.String("input", "", "输入视频文件或目录(必填)")
	session := fs.String("session", "vsr", "VSR 站会话名")
	machine := fs.String("machine", "", "机型(默认矩阵 L4; T4 慢, A100 贵)")
	port := fs.Int("port", 8188, "本地隧道端口")
	comfyPort := fs.Int("comfy-port", 8189, "ComfyUI 原生界面端口")
	resolution := fs.Int("resolution", 1080, "短边目标像素(896=2× for 768x448)")
	batchSize := fs.Int("batch-size", 17, "每批帧数, 必须 4n+1")
	ditModel := fs.String("model", "", "DiT 模型名(空=3B FP8; T4 用 seedvr2_ema_3b-Q4_K_M.gguf)")
	color := fs.String("color", "wavelet", "色彩校正: lab|wavelet|wavelet_adaptive|hsv|adain|none")
	blocks := fs.Int("blocks", 0, "BlockSwap 数(3B 上限 32; T4 建议 16)")
	tileSize := fs.Int("tile-size", 1024, "VAE tile 尺寸(T4 建议 512)")
	chunkSize := fs.Int("chunk-size", 0, "长视频流式分块帧数(0=不分块)")
	temporal := fs.Int("temporal-overlap", 3, "batch/chunk 重叠帧数")
	tiled := fs.Bool("tiled", false, "VAE encode+decode tiling(T4 必开)")
	uniform := fs.Bool("uniform-batch", false, "末批补齐, 减少尾部时序伪影")
	noAudio := fs.Bool("no-audio", false, "不回混原音轨(默认回混)")
	outDir := fs.String("out", "", "产物根目录(默认读 h3ctl config output_dir, 缺省 ~/.h3ctl/outputs)")
	pollSec := fs.Float64("poll", 10, "轮询间隔(s)")
	timeout := fs.Float64("timeout", 10800, "单条等待上限(s)")
	force := fs.Bool("force", false, "跳过本地机型预检")
	skipLoad := fs.Bool("skip-load", false, "档案已加载过时跳过挂载(避免隧道空闲断链)")
	dryRun := fs.Bool("dry-run", false, "只出计划不建资源/不提交")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if err := guardPositional(fs, 0); err != nil {
		return err
	}
	if *input == "" {
		return fmt.Errorf("--input 必填")
	}
	if (*batchSize-1)%4 != 0 || *batchSize < 1 {
		return fmt.Errorf("--batch-size 必须满足 4n+1 (1,5,9,13,17,…), 收到 %d", *batchSize)
	}
	files, err := upscaleFiles(*input)
	if err != nil {
		return err
	}
	if err := ensureVSRStation(*session, *machine, *port, *comfyPort, *force, *dryRun, *skipLoad); err != nil {
		return err
	}
	resolvedOut := outputRoot(*outDir)
	if *dryRun {
		for _, f := range files {
			fmt.Printf("  %s → %s/%s_*.mp4 (short=%d batch=%d)\n",
				f, resolvedOut, strings.TrimSuffix(filepath.Base(f), filepath.Ext(f)), *resolution, *batchSize)
		}
		return nil
	}

	opts := map[string]any{
		"resolution": *resolution, "batch_size": *batchSize, "color": *color,
		"blocks": *blocks, "tile_size": *tileSize, "chunk_size": *chunkSize,
		"temporal_overlap": *temporal, "tiled": *tiled,
		"uniform_batch": *uniform, "skip_audio": *noAudio,
	}
	if *ditModel != "" {
		opts["dit_model"] = *ditModel
	}
	st, _, err := httpReq("GET", "/health", *port, nil, "", 15*time.Second)
	if err != nil || st != 200 {
		return fmt.Errorf("外壳未就绪(%d): %v — h3ctl status %s", st, err, *session)
	}

	t0 := time.Now()
	for i, f := range files {
		base := strings.TrimSuffix(filepath.Base(f), filepath.Ext(f))
		startf("超分", "[%d/%d] %s", i+1, len(files), filepath.Base(f))
		jid, err := submitUpscaleJob(*port, f, base, opts)
		if err != nil {
			return err
		}
		if _, err := waitUpscaleJob(*port, jid, *pollSec, *timeout); err != nil {
			return err
		}
		dest := filepath.Join(resolvedOut, fmt.Sprintf("%s_%s", base, time.Now().Format("20060102_150405")))
		if err := downloadUpscaleResult(*port, jid, dest); err != nil {
			return err
		}
	}
	okf("超分", "全部完成 %s → %s", time.Since(t0).Round(time.Second), resolvedOut)
	return nil
}
