package colab

// gen — 生成客户端。
// 契约(h3api 外壳): /health → /upload → POST /generate → GET /status 轮询 → /result → /files 下载。

import (
	"crypto/sha1"
	"encoding/hex"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/niklauslu/h3-colab/h3ctl/internal/cliutil"
	"github.com/niklauslu/h3-colab/h3ctl/internal/config"
	"github.com/niklauslu/h3-colab/h3ctl/internal/jsonx"
	"github.com/niklauslu/h3-colab/h3ctl/internal/logx"
)

type colabLoraSpec struct {
	Src      string  `json:"src"`
	Kind     string  `json:"kind"`           // hf | url | local | file
	Repo     string  `json:"repo,omitempty"` // hf: owner/repo
	File     string  `json:"file,omitempty"` // hf 相对路径; local 本地路径(不随 spec 发送时也可留存)
	URL      string  `json:"url,omitempty"`  // url 来源
	Name     string  `json:"name"`           // VM ComfyUI/models/loras/ 目标文件名
	Strength float64 `json:"strength"`
}

func HTTPReq(method, path string, port int, body []byte, ctype string, timeout time.Duration) (int, []byte, error) {
	u := fmt.Sprintf("http://127.0.0.1:%d%s", port, path)
	var rd io.Reader
	if body != nil {
		rd = strings.NewReader(string(body))
	}
	req, err := http.NewRequest(method, u, rd)
	if err != nil {
		return 0, nil, err
	}
	if ctype != "" {
		req.Header.Set("Content-Type", ctype)
	}
	cl := &http.Client{Timeout: timeout}
	resp, err := cl.Do(req)
	if err != nil {
		return 0, nil, fmt.Errorf("连不上 %s (隧道开着? h3ctl tunnel): %s", u, err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, data, nil
}

func uploadForGen(port int, local string) (string, error) {
	b, err := os.ReadFile(local)
	if err != nil {
		return "", fmt.Errorf("读文件失败 %s: %s", local, err)
	}
	name := url.QueryEscape(filepath.Base(local))
	st, data, err := HTTPReq("POST", "/upload?name="+name, port, b, "application/octet-stream", 5*time.Minute)
	if err != nil {
		return "", err
	}
	if st != 200 {
		return "", fmt.Errorf("上传失败(%d): %s", st, cliutil.Truncate(data))
	}
	p := jsonx.String(string(data), "path")
	logx.Okf("生成", "上传 %s → %s (%dB)", filepath.Base(local), p, len(b))
	return p, nil
}

func colabLoraUniqueName(key, rawBase string) string {
	h := sha1.Sum([]byte(key))
	prefix := hex.EncodeToString(h[:4])
	base := strings.TrimSpace(filepath.Base(rawBase))
	if base == "" || base == "." || base == "/" {
		base = "lora.safetensors"
	}
	ext := strings.ToLower(filepath.Ext(base))
	if ext != ".safetensors" && ext != ".pt" && ext != ".pth" && ext != ".ckpt" && ext != ".bin" {
		base += ".safetensors"
	}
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

func fileSHA1Hex8(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha1.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)[:4]), nil
}

// parseColabLoraSpec — 解析 Colab 生图 LoRA 声明(对齐 Kaggle 语法):
//   - hf:owner/repo:path/to/file.safetensors[@0.8]
//   - https://.../file.safetensors[@0.8]
//   - /local/path/to/file.safetensors[@0.8] (按文件内容 SHA1 去重上传到 VM models/loras/)
//   - existing_on_vm.safetensors[@0.8] (直接引用 VM models/loras/ 已有文件名)
func parseColabLoraSpec(raw string, defaultStrength float64) (colabLoraSpec, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return colabLoraSpec{}, fmt.Errorf("LoRA 来源不能为空")
	}
	strength := defaultStrength
	if idx := strings.LastIndex(s, "@"); idx > 0 && idx < len(s)-1 {
		if v, err := strconv.ParseFloat(strings.TrimSpace(s[idx+1:]), 64); err == nil {
			strength = v
			s = strings.TrimSpace(s[:idx])
		}
	}
	sp := colabLoraSpec{Src: s, Strength: strength}
	switch {
	case strings.HasPrefix(s, "ds:"):
		return sp, fmt.Errorf("Colab 不支持 Kaggle Dataset 语法 %q，请改用 hf:owner/repo:file、https://... 或本地 .safetensors 路径", raw)
	case strings.HasPrefix(s, "hf:"):
		rest := strings.TrimPrefix(s, "hf:")
		parts := strings.SplitN(rest, ":", 2)
		if len(parts) != 2 || !strings.Contains(parts[0], "/") || strings.TrimSpace(parts[1]) == "" {
			return sp, fmt.Errorf("hf 格式应为 hf:owner/repo:path/to/lora.safetensors，收到 %q", raw)
		}
		sp.Kind = "hf"
		sp.Repo = strings.TrimSpace(parts[0])
		sp.File = strings.TrimSpace(parts[1])
		sp.Name = colabLoraUniqueName("hf:"+sp.Repo+":"+sp.File, sp.File)
		return sp, nil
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
		sp.Name = colabLoraUniqueName("url:"+s, base)
		return sp, nil
	default:
		p := s
		if strings.HasPrefix(p, "~/") {
			if home, err := os.UserHomeDir(); err == nil {
				p = filepath.Join(home, p[2:])
			}
		}
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
			abs, err := filepath.Abs(p)
			if err != nil {
				return sp, err
			}
			hash8, err := fileSHA1Hex8(abs)
			if err != nil {
				return sp, fmt.Errorf("读取本地 LoRA 失败 %s: %w", abs, err)
			}
			base := filepath.Base(abs)
			var sb strings.Builder
			for _, r := range base {
				if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '_' || r == '-' {
					sb.WriteRune(r)
				} else {
					sb.WriteByte('_')
				}
			}
			sp.Kind = "local"
			sp.File = abs
			sp.Name = hash8 + "__" + sb.String()
			return sp, nil
		}
		// 包含路径分隔符但本地不存在 → 明确报错; 否则视作远端 models/loras/ 已有文件名
		if strings.ContainsAny(s, "/\\") || strings.HasPrefix(s, ".") {
			return sp, fmt.Errorf("本地 LoRA 文件不存在: %s", s)
		}
		sp.Kind = "file"
		sp.Name = s
		return sp, nil
	}
}

func uploadLoraForGen(port int, sp colabLoraSpec) error {
	// 先查远端是否已按内容哈希缓存，命中则跳过上传
	st, data, err := HTTPReq("GET", "/lora_exists?name="+url.QueryEscape(sp.Name), port, nil, "", 15*time.Second)
	if err == nil && st == 200 && strings.Contains(string(data), `"exists":true`) || (err == nil && st == 200 && strings.Contains(string(data), `"exists": true`)) {
		logx.Infof("生成", "LoRA 远端已缓存(跳过上传): %s", sp.Name)
		return nil
	}
	f, err := os.Open(sp.File)
	if err != nil {
		return fmt.Errorf("打开本地 LoRA 失败 %s: %w", sp.File, err)
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return err
	}
	u := fmt.Sprintf("http://127.0.0.1:%d/upload?kind=lora&name=%s", port, url.QueryEscape(sp.Name))
	req, err := http.NewRequest("POST", u, f)
	if err != nil {
		return err
	}
	req.ContentLength = fi.Size()
	req.Header.Set("Content-Type", "application/octet-stream")
	logx.Startf("生成", "上传本地 LoRA %s → %s (%.1f MB)…", filepath.Base(sp.File), sp.Name, float64(fi.Size())/(1024*1024))
	cl := &http.Client{Timeout: 15 * time.Minute}
	resp, err := cl.Do(req)
	if err != nil {
		return fmt.Errorf("上传 LoRA 失败: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 {
		return fmt.Errorf("上传 LoRA 被拒(%d): %s", resp.StatusCode, cliutil.Truncate(body))
	}
	logx.Okf("生成", "LoRA 上传完成 → %s (%.1f MB)", sp.Name, float64(fi.Size())/(1024*1024))
	return nil
}

func parseImageUpscaleSpec(scaleRaw, modelRaw string) (int, map[string]string, error) {
	s := strings.ToLower(strings.TrimSpace(scaleRaw))
	if s == "" {
		return 0, nil, nil
	}
	var scale int
	switch s {
	case "2", "2x":
		scale = 2
	case "4", "4x":
		scale = 4
	default:
		return 0, nil, fmt.Errorf("--upscale 仅支持 2x|4x，收到 %q", scaleRaw)
	}
	m := strings.TrimSpace(modelRaw)
	if m == "" || strings.EqualFold(m, "4x-ultrasharp") {
		return scale, map[string]string{
			"kind": "hf",
			"repo": "Kim2091/UltraSharp",
			"file": "4x-UltraSharp.safetensors",
			"name": "4x-UltraSharp.safetensors",
		}, nil
	}
	if strings.HasPrefix(m, "hf:") {
		rest := strings.TrimPrefix(m, "hf:")
		parts := strings.SplitN(rest, ":", 2)
		if len(parts) != 2 || !strings.Contains(parts[0], "/") || strings.TrimSpace(parts[1]) == "" {
			return 0, nil, fmt.Errorf("--upscale-model hf 格式应为 hf:owner/repo:file，收到 %q", modelRaw)
		}
		repo, file := strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1])
		return scale, map[string]string{
			"kind": "hf",
			"repo": repo,
			"file": file,
			"name": colabLoraUniqueName("up:"+repo+":"+file, file),
		}, nil
	}
	return scale, map[string]string{
		"kind": "file",
		"name": m,
	}, nil
}

func CmdGen(args []string) error {
	fs := flag.NewFlagSet("gen", flag.ExitOnError)
	mode := fs.String("mode", "t2v", "t2v|fl2v|ref2v|t2i|edit|iupscale|avatar")
	recipe := fs.String("recipe", "", "配方变体(如 pika; 空=档案默认)")
	var loras cliutil.StrSlice
	fs.Var(&loras, "lora", "LoRA 权重(可重复): 生图支持 hf:repo:file[@0.8] | https://...[@0.8] | /local/file.safetensors[@0.8] | 远端文件名[@0.8]; 视频 turbo fl2v 传文件名切 4步/8步")
	upscaleFlag := fs.String("upscale", "", "生图/图片超分倍率: 2x|4x (仅 t2i|edit|iupscale 生效; iupscale 默认 2x)")
	upscaleModel := fs.String("upscale-model", "4x-UltraSharp", "图片超分模型: 4x-UltraSharp | hf:owner/repo:file | 远端文件名")
	prompt := fs.String("prompt", "", "提示词(iupscale 外必填)")
	seed := fs.Int64("seed", 42, "种子")
	seconds := fs.Float64("seconds", 5, "时长 3~15s")
	width := fs.Int("width", 0, "宽(默认模板值)")
	height := fs.Int("height", 0, "高")
	name := fs.String("name", "", "产出目录名")
	outDir := fs.String("out", "", "产物根目录(默认读 h3ctl config get output_dir, 缺省 ~/.h3ctl/outputs)")
	port := fs.Int("port", 8188, "本地隧道端口")
	pollSec := fs.Float64("poll", 5, "轮询间隔(s)")
	timeout := fs.Float64("timeout", 3600, "等待上限(s)")
	steps := fs.Int("steps", 0, "步数(0=模板默认; TaoMate 实验档: 基线 8 / tao 3)")
	loraStrength := fs.Float64("lora-strength", 1.0, "LoRA 默认强度(生图不传默认 0.8; TaoMate A/B: 基线 0 / tao 1)")
	dumpJSON := fs.Bool("json", false, "结束时打印完整 job JSON")
	var keyframes, refs cliutil.StrSlice
	fs.Var(&keyframes, "keyframe", "fl2v: 路径=0|-1, 可重复")
	fs.Var(&refs, "ref", "ref2v/edit/iupscale: 路径=image|video|audio, 可重复")
	// avatar 专用(口播数字人): 与 t2v/ref2v 同走 gen 入口, 不新增面向用户的 Python 脚本
	audio := fs.String("audio", "", "avatar: 驱动音频路径(必填)")
	avatarProfile := fs.String("profile", "havatar", "avatar 档案: havatar(L4 主力)|longcat(L4 探针)")
	avatarResolution := fs.String("resolution", "720p", "avatar 输出分辨率")
	avatarKVCache := fs.String("kv-cache", "Q4_RAM", "longcat KV 缓存: Disabled|INT8|Q4|INT8_RAM|Q4_RAM")
	avatarSession := fs.String("session", "", "avatar 会话名(默认同档案)")
	avatarMachine := fs.String("machine", "", "avatar 机型(默认矩阵 L4)")
	avatarForce := fs.Bool("force", false, "avatar: 跳过本地机型预检")
	avatarSkipLoad := fs.Bool("skip-load", false, "avatar: 档案已加载时跳过挂载")
	avatarDryRun := fs.Bool("dry-run", false, "avatar: 只出计划不建资源/不提交")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if err := cliutil.GuardPositional(fs, 0); err != nil {
		return err
	}
	if *mode == "avatar" {
		if len(refs) == 0 {
			return fmt.Errorf("avatar 需要一张人像: --ref 人像.jpg[=image]")
		}
		if len(refs) > 1 {
			return fmt.Errorf("avatar 只吃一张人像, 收到 %d 张 --ref", len(refs))
		}
		return runAvatarGen(avatarOpts{
			Session: *avatarSession, Machine: *avatarMachine, Profile: *avatarProfile,
			Port: *port, ComfyPort: 8189,
			Ref: refs[0], Audio: *audio, Prompt: *prompt, Resolution: *avatarResolution,
			Steps: *steps, KVCache: *avatarKVCache, Seed: *seed, Seconds: *seconds,
			Name: *name, OutDir: *outDir, PollSec: *pollSec, Timeout: *timeout,
			Force: *avatarForce, SkipLoad: *avatarSkipLoad, DryRun: *avatarDryRun, JSON: *dumpJSON,
		})
	}
	isImgMode := *mode == "t2i" || *mode == "edit"
	isImgUpscale := *mode == "iupscale"
	if !isImgUpscale && *prompt == "" {
		return fmt.Errorf("--prompt 必填")
	}
	if isImgUpscale && strings.TrimSpace(*upscaleFlag) == "" {
		*upscaleFlag = "2x"
	}
	upScale, upModelCfg, err := parseImageUpscaleSpec(*upscaleFlag, *upscaleModel)
	if err != nil {
		return err
	}
	if upScale > 0 && !isImgMode && !isImgUpscale {
		return fmt.Errorf("--upscale 仅支持生图/图片超分模式(t2i|edit|iupscale)，视频超分请用 h3ctl upscale")
	}
	loraStrengthExplicit := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "lora-strength" {
			loraStrengthExplicit = true
		}
	})
	var imgLoras []colabLoraSpec
	if isImgMode && len(loras) > 0 {
		defStrength := 0.8
		if loraStrengthExplicit {
			defStrength = *loraStrength
		}
		for _, raw := range loras {
			sp, err := parseColabLoraSpec(raw, defStrength)
			if err != nil {
				return fmt.Errorf("--lora %q 解析失败: %w", raw, err)
			}
			imgLoras = append(imgLoras, sp)
		}
	} else if !isImgMode && len(loras) > 1 {
		return fmt.Errorf("模式 %s 仅支持单个 --lora 文件名覆盖", *mode)
	}

	// 0) 就绪检查
	st, data, err := HTTPReq("GET", "/health", *port, nil, "", 15*time.Second)
	if err != nil {
		return err
	}
	if st != 200 || !strings.Contains(jsonx.String(string(data), "phase"), "ready") {
		return fmt.Errorf("外壳未就绪: %s", cliutil.Truncate(data))
	}

	// 1) 素材上传 + spec 组装
	type kv struct {
		Path  string `json:"path"`
		Index int    `json:"index,omitempty"`
		Type  string `json:"type,omitempty"`
	}
	var kfs, rfs []kv
	for _, kf := range keyframes {
		lhs, val, ok := strings.Cut(kf, "=")
		if !ok {
			return fmt.Errorf("--keyframe 格式 路径=0|-1, 收到 %s", kf)
		}
		idx := 0
		if val == "-1" {
			idx = -1
		}
		p, err := uploadForGen(*port, lhs)
		if err != nil {
			return err
		}
		kfs = append(kfs, kv{Path: p, Index: idx})
	}
	for _, r := range refs {
		lhs, typ, ok := strings.Cut(r, "=")
		if !ok || (typ != "image" && typ != "video" && typ != "audio") {
			return fmt.Errorf("--ref 格式 路径=image|video|audio, 收到 %s", r)
		}
		p, err := uploadForGen(*port, lhs)
		if err != nil {
			return err
		}
		rfs = append(rfs, kv{Path: p, Type: typ})
	}
	if *mode == "fl2v" && len(kfs) == 0 {
		return fmt.Errorf("fl2v 模式至少一个 --keyframe")
	}
	if *mode == "ref2v" && len(rfs) == 0 {
		return fmt.Errorf("ref2v 模式至少一个 --ref")
	}
	if *mode == "edit" && len(rfs) == 0 {
		return fmt.Errorf("edit 模式需要一张源图: --ref 源图.png=image")
	}
	if *mode == "edit" && len(rfs) > 2 {
		return fmt.Errorf("edit 模式最多 2 张(--ref 画布=image 可再加 --ref 材料=image; qwen21t 用 <image2> 引用)")
	}
	if isImgUpscale && len(rfs) != 1 {
		return fmt.Errorf("iupscale 模式需要 1 张源图: --ref 原图.png=image")
	}
	spec := map[string]any{"mode": *mode, "prompt": *prompt, "seed": *seed,
		"seconds": *seconds, "name": *name}
	if *width > 0 {
		spec["width"] = *width
	}
	if *height > 0 {
		spec["height"] = *height
	}
	if len(kfs) > 0 {
		spec["keyframes"] = kfs
	}
	if len(rfs) > 0 {
		spec["references"] = rfs
	}
	if *steps > 0 {
		spec["steps"] = *steps
	}
	if *loraStrength != 1.0 && !isImgMode {
		spec["lora_strength"] = *loraStrength
	}
	if *recipe != "" {
		spec["recipe"] = *recipe
	}
	if isImgMode && len(imgLoras) > 0 {
		for _, sp := range imgLoras {
			if sp.Kind == "local" {
				if err := uploadLoraForGen(*port, sp); err != nil {
					return err
				}
			}
		}
		spec["loras"] = imgLoras
	} else if !isImgMode && !isImgUpscale && len(loras) == 1 {
		spec["lora"] = loras[0]
	}
	if upScale > 0 {
		spec["upscale"] = upScale
		spec["upscale_model"] = upModelCfg
	}

	// 2) 提交
	submitTimeout := 60 * time.Second
	if len(imgLoras) > 0 || upScale > 0 {
		submitTimeout = 5 * time.Minute // 首次拉取 LoRA/超分模型时预留下载时间
	}
	body := jsonx.Marshal(spec)
	st, data, err = HTTPReq("POST", "/generate", *port, body, "application/json", submitTimeout)
	if err != nil {
		return err
	}
	if st != 202 {
		return fmt.Errorf("提交被拒(%d): %s", st, cliutil.Truncate(data))
	}
	jid := jsonx.String(string(data), "job_id")
	if isImgMode || isImgUpscale {
		extra := ""
		if len(imgLoras) > 0 {
			extra += fmt.Sprintf(" loras=%d", len(imgLoras))
		}
		if upScale > 0 {
			extra += fmt.Sprintf(" upscale=%dx", upScale)
		}
		logx.Startf("生成", "已入队 %s (mode=%s seed=%d%s)", jid, *mode, *seed, extra)
	} else {
		logx.Startf("生成", "已入队 %s (mode=%s seed=%d seconds=%g)", jid, *mode, *seed, *seconds)
	}

	// 3) 轮询 /status(agent 主契约)
	t0 := time.Now()
	var last, lastBody string
	for {
		time.Sleep(time.Duration(*pollSec * float64(time.Second)))
		st, data, err = HTTPReq("GET", "/status?job_id="+url.QueryEscape(jid), *port, nil, "", 30*time.Second)
		if err != nil {
			return err
		}
		if st != 200 {
			return fmt.Errorf("轮询异常(%d): %s", st, cliutil.Truncate(data))
		}
		s := string(data)
		lastBody = s
		state := jsonx.String(s, "state")
		pct := jsonx.Number(s, "progress.pct_est")
		line := fmt.Sprintf("  [%6.0fs] %s", time.Since(t0).Seconds(), state)
		if pct > 0 {
			line += fmt.Sprintf(" %.0f%%", pct)
		}
		if line != last {
			last = line
			logx.Infof("生成", "%s", strings.TrimSpace(line))
		}
		if state == "done" || state == "failed" || state == "cancelled" {
			if state != "done" {
				return fmt.Errorf("job %s — err: %s", state, jsonx.String(s, "error"))
			}
			break
		}
		if time.Since(t0).Seconds() > *timeout {
			return fmt.Errorf("超时(>%gs), 可续看: /status?job_id=%s", *timeout, jid)
		}
	}

	// 4) 下载成片
	st, data, err = HTTPReq("GET", "/result?job_id="+url.QueryEscape(jid), *port, nil, "", 60*time.Second)
	if err != nil || st != 200 {
		return fmt.Errorf("取 result 失败(%d): %v %s", st, err, cliutil.Truncate(data))
	}
	n := jsonx.String(string(data), "name")
	if n == "" {
		n = *name
	}
	if n == "" {
		n = "gen"
	}
	dest := filepath.Join(config.OutputRoot(*outDir), fmt.Sprintf("%s_%s", n, time.Now().Format("20060102_150405")))
	os.MkdirAll(dest, 0o755)
	for _, f := range jsonx.Objects(string(data), "files") {
		fn := f["name"].(string)
		qs := url.Values{}
		qs.Set("job_id", jid)
		qs.Set("name", fn)
		qs.Set("subfolder", jsonx.Fstr(f, "subfolder"))
		qs.Set("type", jsonx.Fstr(f, "type"))
		st, blob, err := HTTPReq("GET", "/files?"+qs.Encode(), *port, nil, "", 5*time.Minute)
		if err != nil || st != 200 || len(blob) < 1024 {
			return fmt.Errorf("下载失败(%d): %s → %s", st, fn, cliutil.Truncate(blob))
		}
		out := filepath.Join(dest, fn)
		os.WriteFile(out, blob, 0o644)
		logx.Okf("生成", "下载 %s (%dB)", out, len(blob))
	}
	logx.Okf("生成", "完成 %s → %s", time.Since(t0).Round(time.Second), dest)
	if *dumpJSON {
		fmt.Println(lastBody)
	}
	return nil
}
