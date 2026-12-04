package colab

// avatar — 口播数字人用户入口的编排层(h3ctl gen --mode avatar)。
// 契约与 VSR 同构: /health → /upload → /generate(mode=avatar) → /status → /result → /files。
// VM 侧引擎是 runtime/colab/avatar_engine.py (WanGP headless API), 不是用户脚本。

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/niklauslu/h3-colab/h3ctl/internal/cliutil"
	"github.com/niklauslu/h3-colab/h3ctl/internal/config"
	"github.com/niklauslu/h3-colab/h3ctl/internal/jsonx"
	"github.com/niklauslu/h3-colab/h3ctl/internal/logx"
	"github.com/niklauslu/h3-colab/h3ctl/internal/stations"
)

type avatarRef struct {
	Path string `json:"path"`
	Type string `json:"type"`
}

// avatarProfileStation: 两个档案共用 kind=avatar / L4 ≥24G，CLI profile 与站点档案同名。
func avatarProfileStation(profile string) (stations.Station, error) {
	st, ok := stations.Find(profile)
	if !ok || st.Kind != "avatar" {
		return stations.Station{}, fmt.Errorf("档案 %s 不是口播数字人档案(可用 havatar|longcat)", profile)
	}
	return st, nil
}

func ensureAvatarStation(session, machine, profile string, port, comfyPort int, force, dryRun, skipLoad bool) error {
	st, err := avatarProfileStation(profile)
	if err != nil {
		return err
	}
	if machine == "" {
		machine = st.Machine
	}
	if err := stations.PreflightMachine(st, machine, force); err != nil {
		return err
	}
	if dryRun {
		logx.Okf("数字人", "dry-run: 会话=%s 机型=%s 档案=%s 端口=%d/%d — 未创建资源",
			session, machine, profile, port, comfyPort)
		return nil
	}
	if err := cliutil.HasBinary("colab"); err != nil {
		return err
	}
	exists, err := colabSessionExists(session)
	if err != nil {
		return err
	}
	if !exists {
		logx.Startf("数字人", "建站 %s × %s (档案 %s)…", session, machine, profile)
		if err := vmUp(session, machine, false, false, port, comfyPort); err != nil {
			return err
		}
	}
	if skipLoad {
		logx.Infof("数字人", "跳过档案加载(--skip-load): 复用已就绪的 %s 档案", profile)
	} else {
		logx.Startf("数字人", "挂载 %s 档案(权重 HF CDN 直连)…", profile)
		if err := loadProfile(session, profile); err != nil {
			return err
		}
	}
	if ReadTunnel(session) == nil {
		if _, err := startTunnel(session, port, comfyPort); err != nil {
			return fmt.Errorf("隧道失败: %s", err)
		}
	}
	return nil
}

func splitAvatarRef(raw string) (string, string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", "", fmt.Errorf("--ref 不能为空")
	}
	lhs, typ, ok := strings.Cut(s, "=")
	if !ok {
		return s, "image", nil // 口播场景只吃一张人像，允许省略 =image
	}
	if typ != "image" {
		return "", "", fmt.Errorf("avatar 的 --ref 必须是图片, 收到 %q", s)
	}
	return lhs, typ, nil
}

type avatarOpts struct {
	Session, Machine, Profile      string
	Port, ComfyPort                int
	Ref, Audio, Prompt, Resolution string
	Steps                          int
	KVCache                        string
	Seed                           int64
	Seconds                        float64
	Name, OutDir                   string
	PollSec, Timeout               float64
	Force, SkipLoad, DryRun, JSON  bool
}

func runAvatarGen(o avatarOpts) error {
	refPath, refType, err := splitAvatarRef(o.Ref)
	if err != nil {
		return err
	}
	if strings.TrimSpace(o.Audio) == "" {
		return fmt.Errorf("avatar 模式需要 --audio <音频路径>")
	}
	if o.Seconds < 3 || o.Seconds > 300 {
		return fmt.Errorf("--seconds 建议 3~300s (HunyuanAvatar 单条 14s 内最佳), 收到 %g", o.Seconds)
	}
	st, err := avatarProfileStation(o.Profile)
	if err != nil {
		return err
	}
	if o.Session == st.Machine || o.Session == "" {
		o.Session = o.Profile // 默认会话名同档案，避免和 h3/vsr 会话串线
	}
	if err := ensureAvatarStation(o.Session, o.Machine, o.Profile, o.Port, o.ComfyPort,
		o.Force, o.DryRun, o.SkipLoad); err != nil {
		return err
	}
	resolvedOut := config.OutputRoot(o.OutDir)
	if o.DryRun {
		fmt.Printf("  %s + %s → %s/%s_*.mp4 (profile=%s seconds=%g resolution=%s kv=%s)\n",
			refPath, o.Audio, resolvedOut, o.Name, o.Profile, o.Seconds, o.Resolution, o.KVCache)
		return nil
	}

	stHTTP, _, err := HTTPReq("GET", "/health", o.Port, nil, "", 15*time.Second)
	if err != nil || stHTTP != 200 {
		return fmt.Errorf("外壳未就绪(%d): %v — h3ctl status %s", stHTTP, err, o.Session)
	}
	logx.Startf("数字人", "上传参考图与驱动音频…")
	refRemote, err := uploadForGen(o.Port, refPath)
	if err != nil {
		return err
	}
	audioRemote, err := uploadForGen(o.Port, o.Audio)
	if err != nil {
		return err
	}
	spec := map[string]any{
		"mode": "avatar", "prompt": o.Prompt, "seed": o.Seed, "seconds": o.Seconds,
		"name": o.Name,
		"references": []avatarRef{
			{Path: refRemote, Type: refType},
			{Path: audioRemote, Type: "audio"},
		},
		"avatar": map[string]any{
			"profile": o.Profile, "resolution": o.Resolution,
			"steps": o.Steps, "kv_cache": o.KVCache,
		},
	}
	body := jsonx.Marshal(spec)
	stHTTP, data, err := HTTPReq("POST", "/generate", o.Port, body, "application/json", 60*time.Second)
	if err != nil {
		return err
	}
	if stHTTP != 202 {
		return fmt.Errorf("提交被拒(%d): %s", stHTTP, cliutil.Truncate(data))
	}
	jid := jsonx.String(string(data), "job_id")
	logx.Startf("数字人", "已入队 %s (profile=%s seconds=%g seed=%d)", jid, o.Profile, o.Seconds, o.Seed)

	t0 := time.Now()
	var last, lastBody string
	for {
		time.Sleep(time.Duration(o.PollSec * float64(time.Second)))
		stHTTP, data, err = HTTPReq("GET", "/status?job_id="+url.QueryEscape(jid), o.Port, nil, "", 30*time.Second)
		if err != nil {
			return err
		}
		if stHTTP != 200 {
			return fmt.Errorf("轮询异常(%d): %s", stHTTP, cliutil.Truncate(data))
		}
		s := string(data)
		lastBody = s
		state := jsonx.String(s, "state")
		pct := jsonx.Number(s, "progress.pct_est")
		stage := jsonx.String(s, "progress.stage")
		line := fmt.Sprintf("  [%6.0fs] %s", time.Since(t0).Seconds(), state)
		if pct > 0 || stage != "" {
			line += fmt.Sprintf(" %s %.0f%%", stage, pct)
		}
		if line != last {
			last = line
			logx.Infof("数字人", "%s", strings.TrimSpace(line))
		}
		if state == "done" || state == "failed" || state == "cancelled" {
			if state != "done" {
				return fmt.Errorf("job %s — err: %s", state, jsonx.String(s, "error"))
			}
			break
		}
		if time.Since(t0).Seconds() > o.Timeout {
			return fmt.Errorf("超时(>%gs), 可续看: /status?job_id=%s", o.Timeout, jid)
		}
	}

	stHTTP, data, err = HTTPReq("GET", "/result?job_id="+url.QueryEscape(jid), o.Port, nil, "", 60*time.Second)
	if err != nil || stHTTP != 200 {
		return fmt.Errorf("取 result 失败(%d): %v %s", stHTTP, err, cliutil.Truncate(data))
	}
	n := jsonx.String(string(data), "name")
	if n == "" {
		n = o.Name
	}
	if n == "" {
		n = "avatar"
	}
	dest := filepath.Join(resolvedOut, fmt.Sprintf("%s_%s", n, time.Now().Format("20060102_150405")))
	if err := os.MkdirAll(dest, 0o755); err != nil {
		return err
	}
	for _, f := range jsonx.Objects(string(data), "files") {
		fn := jsonx.Fstr(f, "name")
		qs := url.Values{}
		qs.Set("job_id", jid)
		qs.Set("name", fn)
		qs.Set("subfolder", jsonx.Fstr(f, "subfolder"))
		qs.Set("type", jsonx.Fstr(f, "type"))
		stHTTP, blob, err := HTTPReq("GET", "/files?"+qs.Encode(), o.Port, nil, "", 10*time.Minute)
		if err != nil || stHTTP != 200 || len(blob) < 1024 {
			return fmt.Errorf("下载失败(%d): %s → %s", stHTTP, fn, cliutil.Truncate(blob))
		}
		out := filepath.Join(dest, fn)
		if err := os.WriteFile(out, blob, 0o644); err != nil {
			return err
		}
		logx.Okf("数字人", "下载 %s (%dB)", out, len(blob))
	}
	logx.Okf("数字人", "完成 %s → %s", time.Since(t0).Round(time.Second), dest)
	if o.JSON {
		fmt.Println(lastBody)
	}
	return nil
}
