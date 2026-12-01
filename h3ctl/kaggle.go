package main

// kaggle.go — Kaggle T4×2 H3 批处理线控制(独立于 Colab 管线)。
// 控制面只有 push/status/logs/output(无 exec/SSH), 平台坑见 kaggle/README.md。

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const (
	kaggleMod     = "kaggle"
	kagglePollSec = 60 // 状态轮询间隔
)

// kaggleFramesOf — 时长档键 → 帧数(引擎 DURATIONS 同源), 用于 timeout 自动估算
func kaggleFramesOf(durKey string) int {
	frames := map[string]int{"3": 73, "4.5": 107, "5": 124, "6.5": 158, "8": 192, "10": 243, "12": 294, "15": 362}
	if f, ok := frames[durKey]; ok {
		return f
	}
	return 124
}

// kaggleTimeoutAuto — 按任务清单估算 kernel 执行秒数(--timeout 的真实语义是执行上限, 超时被平台 SIGKILL=exit 137, 11/24 实测):
// 固定 600s(下载+加载, EP07 实测 ~720s 含权重热身) + 每条(prompt 编码+VAE ~150s + 去噪 帧数×2.2s×分辨率系数) + 收尾 300s,
// 最后整体 +33% 安全余量 —— 12/01 EP07 实测估算 7100s 与实际 7200s 几乎零余量, 末条 E09 被杀;
// 超时只废未完成条(已完成条不丢, 守望侧会自动补做缺失条), 但余量该留还是要留。
func kaggleTimeoutAuto(jobs []map[string]any) int {
	est := 600 + 300
	resCoef := map[string]float64{"360p": 0.5, "480p": 1.0, "540p": 1.3, "720p": 2.2}
	for _, j := range jobs {
		res, _ := j["resolution"].(string)
		if res == "" {
			res = "480p"
		}
		coef := resCoef[res]
		if coef == 0 {
			coef = 1.0
		}
		dur, _ := j["duration"].(string)
		est += 150 + int(float64(kaggleFramesOf(dur))*2.2*coef)
	}
	return est + est/3 // 33% 安全余量
}

// ---------- kaggle CLI 封装(惯例同 colab.go: 合并 stdout/stderr, 错误附输出) ----------

func kaggleOut(args ...string) (string, error) {
	cmd := exec.Command("kaggle", args...)
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	err := cmd.Run()
	return buf.String(), err
}

// kaggleOutRetry — 429/网络抖动 3 连试(60s 起退避)
func kaggleOutRetry(args ...string) (string, error) {
	var out string
	var err error
	for attempt := 1; attempt <= 3; attempt++ {
		out, err = kaggleOut(args...)
		if err == nil && !strings.Contains(out, "429 Client Error") {
			return out, err
		}
		if attempt < 3 {
			waitf(kaggleMod, "%s — %ds 后重试(%d/3)", truncate([]byte(out)), 60*attempt, attempt+1)
			time.Sleep(time.Duration(60*attempt) * time.Second)
		}
	}
	return out, err
}

// kaggleUser — 当前登录用户名(kaggle config view)
func kaggleUser() (string, error) {
	out, err := kaggleOut("config", "view")
	if err != nil {
		return "", err
	}
	for _, line := range strings.Split(out, "\n") {
		s := strings.TrimSpace(line)
		s = strings.TrimPrefix(s, "- ") // CLI 2.x 输出是列表项
		if strings.HasPrefix(s, "username:") {
			return strings.TrimSpace(strings.TrimPrefix(s, "username:")), nil
		}
	}
	return "", fmt.Errorf("kaggle config view 无 username 行: %s", truncate([]byte(out)))
}

// ---------- 状态文件(裸 status/logs 免 slug) ----------

type kaggleState struct {
	Slug     string `json:"slug"`
	Name     string `json:"name"`
	PushedAt string `json:"pushed_at"`
	Status   string `json:"status"`
}

func kaggleStatePath() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".h3ctl", "kaggle_state.json")
}

func kaggleStateSave(st kaggleState) {
	os.MkdirAll(filepath.Dir(kaggleStatePath()), 0o755)
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return
	}
	os.WriteFile(kaggleStatePath(), b, 0o644)
}

func kaggleStateLoad() (kaggleState, bool) {
	b, err := os.ReadFile(kaggleStatePath())
	if err != nil {
		return kaggleState{}, false
	}
	var st kaggleState
	if json.Unmarshal(b, &st) != nil {
		return kaggleState{}, false
	}
	return st, true
}

// ---------- 时长键(Wan2GP 引擎固定 8 档, 见 kaggle/README.md) ----------

var kaggleDurations = []float64{3, 4.5, 5, 6.5, 8, 10, 12, 15}

func absF(f float64) float64 {
	if f < 0 {
		return -f
	}
	return f
}

func trimF(f float64) string {
	s := fmt.Sprintf("%.2f", f)
	s = strings.TrimRight(s, "0")
	return strings.TrimSuffix(s, ".")
}

// kaggleDurationKey — 秒数 → 最近档键; 非精确命中返回提示
func kaggleDurationKey(seconds float64) (string, string) {
	best := kaggleDurations[0]
	for _, d := range kaggleDurations[1:] {
		if absF(seconds-d) < absF(seconds-best) {
			best = d
		}
	}
	key := trimF(best)
	var warn string
	if absF(seconds-best) > 0.01 {
		warn = fmt.Sprintf("时长 %.2fs 不在固定 8 档, 取最近 %ss(差 %.2fs ≈ %.0f 帧, 后期可裁)", seconds, key, absF(seconds-best), absF(seconds-best)*24)
	}
	return warn, key
}

func kaggleSafeSlug(s string) string {
	s = strings.ToLower(s)
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '-':
			b.WriteRune(r)
		case r == '_' || r == ' ' || r == '.':
			b.WriteRune('-')
		}
	}
	if b.Len() == 0 {
		return "job"
	}
	return b.String()
}

func kaggleShortBase(v any) string {
	s, _ := v.(string)
	if i := strings.LastIndex(s, "/"); i >= 0 {
		return s[i+1:]
	}
	return s
}

// ---------- 解析辅助 ----------

// kaggleSlugArg — slug 位置参数; 缺省回退状态文件
func kaggleSlugArg(fs *flag.FlagSet) (string, error) {
	if fs.NArg() > 0 {
		return fs.Arg(0), nil
	}
	if st, ok := kaggleStateLoad(); ok && st.Slug != "" {
		infof(kaggleMod, "slug 缺省用状态文件: %s (推送于 %s, %s)", st.Slug, st.PushedAt, st.Status)
		return st.Slug, nil
	}
	return "", fmt.Errorf("缺少 <slug> 且无状态文件(先跑 h3ctl kaggle gen)")
}

func kaggleStatusOf(raw string) string {
	re := regexp.MustCompile(`KernelWorkerStatus\.(\w+)`)
	if m := re.FindStringSubmatch(raw); len(m) > 1 {
		return m[1]
	}
	return strings.TrimSpace(raw)
}

// kaggleLogLines — logs 原始输出(JSON 数组 [{stream_name,time,data}])解码为净行
func kaggleLogLines(raw string) []string {
	type entry struct {
		Time float64 `json:"time"`
		Data string  `json:"data"`
	}
	var entries []entry
	if err := json.Unmarshal([]byte(raw), &entries); err != nil {
		for _, line := range strings.Split(raw, "\n") {
			line = strings.TrimSpace(strings.TrimSuffix(line, ","))
			if line == "" || line == "[" || line == "]" {
				continue
			}
			var e entry
			if json.Unmarshal([]byte(line), &e) == nil {
				entries = append(entries, e)
			}
		}
	}
	var out []string
	for _, e := range entries {
		for _, ln := range strings.Split(strings.ReplaceAll(e.Data, "\r", "\n"), "\n") {
			if s := strings.TrimSpace(ln); s != "" {
				out = append(out, fmt.Sprintf("%6.0fs  %s", e.Time, s))
			}
		}
	}
	if len(out) == 0 && strings.TrimSpace(raw) != "" {
		return []string{truncate([]byte(raw))}
	}
	return out
}
