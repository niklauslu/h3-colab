package main

// dashboard.go — 本地 Web 实时看板(只读): Kaggle T4×2 批处理线 + Colab VM 线一页看全。
// 前端按 原型/h3-dashboard.html 设计稿实现(dashboard.html, go:embed 内嵌)。
//
// 设计铁律(2026-12-01 任务书 + 补充稿):
//   - 纯 stdlib 零第三方依赖; 前端单 HTML go:embed, 无构建无 CDN(离线可用)
//   - 端口 18080 起顺延探测(避开 8188/8189 隧道、7860 Gradio、8080 开发服务器号段)
//   - 只读: 不碰在途任务, 不发任何写操作(仅读自家缓存/状态文件)
//   - 外部 API 全在后台 goroutine, /api/state 只读内存 —— 请求路径零外部调用(防 429)
//   - Kaggle 轮询 60s 起 + 429 指数退避(前端显示「N 秒后重试」), 终态降 5min;
//     Colab /state 走本地隧道 2s 轮询(真实百分比, 不花外部配额)
//
// 事件流规则(补充稿):
//   - Kaggle 侧只有「完成」可靠(RUNNING 期平台日志 API 空)。「开始生成」用上一条完成
//     时刻推算, 文案标「(推算)」—— 不伪造更细的条内进度。
//   - Colab 侧 /state 真实状态 diff: 入队/开始生成/完成/失败 四类。
//
// 数据源:
//   Kaggle: ~/.h3ctl/dashboard_state.json(gen 推送写, 含 timeout/refs) +
//           ~/.h3ctl/dashboard_runs.json(gen 追加的 run 历史 → 补做 kernel 以新阶段卡追加) +
//           kernels status / datasets files / datasets download -f / quota
//           条内进度拿不到 —— 用已完成条目实测 elapsed_s 均值(按帧数折算)外推 ETA
//   Colab:  ~/.h3ctl/*.tunnel.json 会话扫描(死隧道 pidfile 被 readTunnel 清掉, 用 *.tunnel.log
//           痕迹补全历史会话标「离线」) → GET /state(契约外壳) → phase/机器/权重/job 全量
//   预览:   每条完成后拉回 mp4 → ffmpeg 抽中段帧(55% 处) → ~/.h3ctl/dashboard_preview/ 缓存,
//           不用等全集跑完就能审片; 点开预览帧可直看缓存 mp4

import (
	"archive/zip"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	dashMod     = "dashboard"
	dashKagTick = 60 * time.Second // Kaggle 外部 API 轮询下限(429 时指数退避)
	dashColTick = 2 * time.Second  // Colab 本地隧道轮询
	dashQuotaN  = 10               // 每 N 个 Kaggle tick 查一次配额(~10min)
	dashRunsCap = 100              // run 历史软上限(超过丢最旧): dashboard_runs.json 与 /api/state 全量下发, 无限追加会无界膨胀
)

// ---------- 数据模型(/api/state 载荷, 前端按 原型/h3-dashboard.html 消费) ----------

type dashEvent struct {
	T    string `json:"t"`    // HH:MM:SS
	Side string `json:"side"` // kaggle|colab(右栏随 Tab 切换)
	Cls  string `json:"cls"`  // ok|bad|acc|""(中性)
	Text string `json:"text"` // 主行
	Sub  string `json:"sub"`  // 小字副行
}

type dashCapability struct {
	Platform   string `json:"platform"`   // kaggle | colab
	Capability string `json:"capability"` // video | image | vsr
	Status     string `json:"status"`     // ready | planned
	Label      string `json:"label"`
	Note       string `json:"note"`
}

type dashJob struct {
	Name       string  `json:"name"`
	Capability string  `json:"capability"` // 能力维度: video | image
	Profile    string  `json:"profile"`    // zimage | qwen21t | fused 等
	Mode       string  `json:"mode"`       // t2i | edit | ""
	Seed       int64   `json:"seed"`
	Duration   string  `json:"duration"`
	Resolution string  `json:"resolution"`
	Aspect     string  `json:"aspect"`
	Width      int     `json:"width"`
	Height     int     `json:"height"`
	Frames     int     `json:"frames"`
	State      string  `json:"state"` // done|failed|running|queued
	ElapsedS   float64 `json:"elapsed_s"`
	SizeB      int64   `json:"size_b"`
	ErrText    string  `json:"err_text"` // 失败原因摘要(batch_results status 前 30 字)
	DoneAt     string  `json:"done_at"`  // 完成时刻 HH:MM(产物 Dataset creationDate UTC→本地)
	StartAt    string  `json:"start_at"` // running: 推算开始时刻 HH:MM
	Pct        float64 `json:"pct"`      // running: 估进度(自推算开始/本条估时长)
	EstS       float64 `json:"est_s"`    // running: 本条估总时长(帧数折算条均)
	Preview    string  `json:"preview"`  // jpg/png 相对缓存路径(/preview/ 直出)
	Mp4        string  `json:"mp4"`      // 缓存 mp4 相对路径(点开审片)
}

// kaggleRun — 阶段卡(hero)。最新 run 全量轮询; 被补做接棒的老 run 冻结成摘要卡。
type kaggleRun struct {
	Slug       string    `json:"slug"`
	Name       string    `json:"name"`
	Capability string    `json:"capability"` // video | image
	Profile    string    `json:"profile"`    // zimage | qwen21t | fused 等
	PushedAt   string    `json:"pushed_at"`
	Timeout    int       `json:"timeout"` // kernel 执行上限秒(gen 推送时记录)
	Refs       int       `json:"refs"`    // 参考图张数(unique)
	Total      int       `json:"total"`
	Status     string    `json:"status"`
	ElapsedSec float64   `json:"elapsed_sec"`
	StartedAt  string    `json:"started_at"` // RUNNING 时刻 HH:MM
	Done       int       `json:"done"`
	Failed     int       `json:"failed"`
	AvgS       float64   `json:"avg_s"`
	EtaSec     float64   `json:"eta_sec"`
	Err        string    `json:"err"`
	Jobs       []dashJob `json:"jobs"`
	// 冻结(被接棒的历史 run):
	Frozen  bool   `json:"frozen"`
	Trunc   bool   `json:"trunc"` // CANCEL_* 被截断
	Summary string `json:"summary"`
}

type quotaView struct {
	Used    string `json:"used"` // "4.32h"
	Total   string `json:"total"`
	Left    string `json:"left"`
	Refresh string `json:"refresh"` // 2026-12-05
	Width   int    `json:"width"`   // 进度条宽 %
}

type kaggleView struct {
	Runs     []kaggleRun `json:"runs"`
	Quota    *quotaView  `json:"quota"`
	QuotaAt  string      `json:"quota_at"`
	Err      string      `json:"err"`
	RetrySec int         `json:"retry_sec"` // 429 退避(「N 秒后重试」)
}

type colabJob struct {
	ID         string  `json:"id"`
	Name       string  `json:"name"`
	Mode       string  `json:"mode"`
	Capability string  `json:"capability"` // video | image | vsr (由 mode 推导)
	State      string  `json:"state"`
	Seed       int64   `json:"seed"`
	Seconds    float64 `json:"seconds"`
	Width      int     `json:"width"`
	Height     int     `json:"height"`
	SrcWidth   int     `json:"src_width"`  // 超分源片宽(0=非超分/未知)
	SrcHeight  int     `json:"src_height"` // 超分源片高
	Prompt     string  `json:"prompt"` // 前 40 字摘要
	Pct        float64 `json:"pct"`
	ElapsedS   float64 `json:"elapsed_s"`
	Frames     int     `json:"frames"`
	SizeB      int64   `json:"size_b"`
	Error      string  `json:"error"`
	Preview    string  `json:"preview"`
	Mp4        string  `json:"mp4"`
}

type colabView struct {
	Session     string     `json:"session"`
	Capability  string     `json:"capability"` // 会话内最近任务的能力, 无任务时为空
	Port        int        `json:"port"`
	TunnelUp    bool       `json:"tunnel_up"`
	Phase       string     `json:"phase"`
	PhaseDetail string     `json:"phase_detail"`
	GPU         string     `json:"gpu"`     // "A100-SXM4-40GB"
	Load        int        `json:"load"`    // 显存负载 %
	Weights     string     `json:"weights"` // "3 份 · 14.2 GB"
	Started     string     `json:"started"` // 隧道开时刻 RFC3339
	CUEst       float64    `json:"cu_est"`  // 计算单元估算
	CUText      string     `json:"cu_text"` // 分解文案
	Err         string     `json:"err"`
	Jobs        []colabJob `json:"jobs"`
	UpdatedAt   string     `json:"updated_at"`
}

type dashState struct {
	mu        sync.Mutex
	port      int
	caps      []dashCapability // 平台×能力目录(只读, 启动时初始化)
	kag       kaggleView
	colab     []colabView
	events    []dashEvent // 新的在前, 上限 50
	updatedAt time.Time
	ts        int64 // unix, 前端算「N 秒前同步」
}

var dash = &dashState{}

// dashCapabilityOfMode — 从外壳 mode 推导能力维度(唯一可靠信号, 不依赖档案名)。
func dashCapabilityOfMode(mode string) string {
	switch mode {
	case "t2v", "i2v", "fl2v", "ref2v":
		return "video"
	case "t2i", "edit":
		return "image"
	case "upscale":
		return "vsr"
	}
	return ""
}

// ---------- 预览帧缓存 ----------

// 预览注册表: key → 缓存相对路径(jpg)。worker 写成功才注册; 失败记 15min 冷却,
// 防止重复拉大文件。mp4 本体与 jpg 同缓存, 点开预览帧即审片。
var (
	previewMu     sync.Mutex
	previewReg    = map[string]string{}
	previewQueued = map[string]bool{}
	previewFailAt = map[string]time.Time{}
	previewCh     = make(chan previewReq, 32)
)

type previewReq struct {
	Key   string // 注册 key(kaggle:<slug>:<name> / colab:<session>:<jobid>)
	Mp4   string // 本地缓存 mp4 落点(绝对)
	Jpg   string // 抽帧输出(绝对); Still 模式下为静帧落点(扩展名随源图, 可为 .png/.jpg/.webp)
	DurS  float64
	Pull  func() error // 源不在缓存时拉源(闭包): 视频写 Mp4, Still 模式写 Jpg
	Still bool         // true=生图静帧直出, 跳过 ffmpeg 抽帧
	Label string       // 日志用
}

func previewRoot() string { return filepath.Join(h3ctlDir(), "dashboard_preview") }

func dashEnqueuePreview(r previewReq) {
	previewMu.Lock()
	defer previewMu.Unlock()
	if previewQueued[r.Key] {
		return
	}
	if t, bad := previewFailAt[r.Key]; bad && time.Since(t) < 15*time.Minute {
		return
	}
	select {
	case previewCh <- r:
		previewQueued[r.Key] = true
	default: // 队列满: 下轮扫描再入队
	}
}

func dashRegisterPreview(key, rel string) {
	previewMu.Lock()
	previewReg[key] = rel
	delete(previewQueued, key)
	previewMu.Unlock()
}

func dashPreviewLookup(key string) string {
	previewMu.Lock()
	defer previewMu.Unlock()
	return previewReg[key]
}

// dashPreviewWorker — 串行抽帧(ffmpeg 一次一个, 拉源也一次一个: 避免并发打 Kaggle 配额)
func dashPreviewWorker() {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		warnf(dashMod, "无 ffmpeg, 预览帧不可用(mp4 缓存仍可拉)")
	}
	for req := range previewCh {
		if _, err := os.Stat(req.Jpg); err == nil { // 已有缓存直接注册(重启免重拉)
			dashRegisterPreview(req.Key, dashRelPreview(req.Jpg))
			continue
		}
		if req.Still { // 生成图: 直接落盘即可, 无需 ffmpeg(可能未安装)
			os.MkdirAll(filepath.Dir(req.Jpg), 0o755)
			if err := req.Pull(); err != nil {
				warnf(dashMod, "预览图拉取失败 %s: %v", req.Label, err)
				previewMu.Lock()
				previewFailAt[req.Key] = time.Now()
				delete(previewQueued, req.Key)
				previewMu.Unlock()
				continue
			}
			okf(dashMod, "预览图就绪: %s", req.Label)
			dashRegisterPreview(req.Key, dashRelPreview(req.Jpg))
			continue
		}
		os.MkdirAll(filepath.Dir(req.Mp4), 0o755)
		if _, err := os.Stat(req.Mp4); err != nil {
			if err := req.Pull(); err != nil {
				warnf(dashMod, "预览源拉取失败 %s: %v", req.Label, err)
				previewMu.Lock()
				previewFailAt[req.Key] = time.Now()
				delete(previewQueued, req.Key)
				previewMu.Unlock()
				continue
			}
		}
		seek := req.DurS * 0.55
		if seek < 1 {
			seek = 1
		}
		os.MkdirAll(filepath.Dir(req.Jpg), 0o755)
		extract := func(at float64) bool {
			cmd := exec.Command("ffmpeg", "-y", "-loglevel", "error",
				"-ss", strconv.FormatFloat(at, 'f', 1, 64),
				"-i", req.Mp4, "-frames:v", "1", "-q:v", "4",
				"-strict", "unofficial", // mjpeg 需 full-range YUV, ffmpeg 8+ 默认拒绝 limited-range(实测 exit 234)
				req.Jpg)
			if out, err := cmd.CombinedOutput(); err != nil {
				warnf(dashMod, "抽帧失败 %s: %v | %s", filepath.Base(req.Mp4), err, truncate(out))
				return false
			}
			return true
		}
		if !extract(seek) {
			previewMu.Lock()
			previewFailAt[req.Key] = time.Now()
			delete(previewQueued, req.Key)
			previewMu.Unlock()
			continue
		}
		// 静默空出防护: -ss 超出片长时 ffmpeg 退出 0 但零帧输出、不落盘(实测)——回退片头重抽一次
		if fi, serr := os.Stat(req.Jpg); serr != nil || fi.Size() == 0 {
			warnf(dashMod, "抽帧无输出 %s(-ss %.1fs 疑似超片长), 回退片头重抽", filepath.Base(req.Mp4), seek)
			if !extract(1.0) {
				previewMu.Lock()
				previewFailAt[req.Key] = time.Now()
				delete(previewQueued, req.Key)
				previewMu.Unlock()
				continue
			}
			if fi, serr := os.Stat(req.Jpg); serr != nil || fi.Size() == 0 {
				previewMu.Lock()
				previewFailAt[req.Key] = time.Now()
				delete(previewQueued, req.Key)
				previewMu.Unlock()
				continue
			}
		}
		okf(dashMod, "预览帧就绪: %s", req.Label)
		dashRegisterPreview(req.Key, dashRelPreview(req.Jpg))
	}
}

func dashRelPreview(abs string) string {
	rel, err := filepath.Rel(previewRoot(), abs)
	if err != nil {
		return ""
	}
	return rel
}

// ---------- gen 侧状态文件 ----------

// dashBoardState — gen/image 推送后写给看板的当前 run 快照(剥掉 prompt/refs 只留元数据)
type dashBoardState struct {
	Slug       string           `json:"slug"`
	Name       string           `json:"name"`
	Capability string           `json:"capability"` // video | image
	Profile    string           `json:"profile"`    // zimage | qwen21t | fused 等
	PushedAt   string           `json:"pushed_at"`
	Timeout    int              `json:"timeout"`
	Refs       int              `json:"refs"` // 参考图 unique 张数
	JobsFile   string           `json:"jobs_file"`
	Jobs       []map[string]any `json:"jobs"`
}

// dashRunMeta — run 历史(补做 kernel 接棒后, 老 run 冻结成阶段卡)
type dashRunMeta struct {
	Slug       string `json:"slug"`
	Name       string `json:"name"`
	Capability string `json:"capability"` // video | image
	Profile    string `json:"profile"`
	PushedAt   string `json:"pushed_at"`
	Timeout    int    `json:"timeout"`
	Refs       int    `json:"refs"`
	Total      int    `json:"total"`
}

func dashBoardStateLoad() (dashBoardState, bool) {
	b, err := os.ReadFile(filepath.Join(h3ctlDir(), "dashboard_state.json"))
	if err != nil {
		return dashBoardState{}, false
	}
	var st dashBoardState
	if json.Unmarshal(b, &st) != nil {
		return dashBoardState{}, false
	}
	return st, true
}

func dashRunsLoad() []dashRunMeta {
	b, err := os.ReadFile(filepath.Join(h3ctlDir(), "dashboard_runs.json"))
	if err != nil {
		return nil
	}
	var runs []dashRunMeta
	if json.Unmarshal(b, &runs) != nil {
		return nil
	}
	return runs
}

// dashSaveBoardState — kaggle gen/image 推送成功后调用:
// 覆写 dashboard_state.json(当前 run) + 追加 dashboard_runs.json(run 历史, 补做接棒用)
func dashSaveBoardState(name, slug, jobsFile string, timeout int, jobs []map[string]any, capability, profile string) {
	if capability == "" {
		capability = "video"
	}
	refs := map[string]bool{}
	slim := make([]map[string]any, 0, len(jobs))
	for _, j := range jobs {
		item := map[string]any{
			"name": j["name"], "seed": j["seed"], "steps": j["steps"],
			"capability": capability, "profile": profile,
		}
		if capability == "image" {
			item["mode"] = j["mode"]
			item["width"] = j["width"]
			item["height"] = j["height"]
		} else {
			dur, _ := j["duration"].(string)
			item["duration"] = dur
			item["resolution"] = j["resolution"]
			item["aspect"] = j["aspect"]
			item["frames"] = kaggleFramesOf(dur)
		}
		slim = append(slim, item)
		for _, r := range kaggleRefsOf(j) {
			refs[filepath.Base(r)] = true
		}
	}
	pushedAt := time.Now().Format("2006-01-02 15:04:05")
	st := dashBoardState{Slug: slug, Name: name, Capability: capability, Profile: profile,
		PushedAt: pushedAt, Timeout: timeout, Refs: len(refs), JobsFile: jobsFile, Jobs: slim}
	if b, err := json.MarshalIndent(st, "", "  "); err == nil {
		os.MkdirAll(h3ctlDir(), 0o755)
		os.WriteFile(filepath.Join(h3ctlDir(), "dashboard_state.json"), b, 0o644)
	}
	// runs 历史追加(软上限 dashRunsCap=100, 超过丢最旧 —— 历史页分页展示用,
	// 上限防 dashboard_runs.json 随 gen 次数无界膨胀; 与看板侧 dashAssembleRuns 同一口径)
	runs := dashRunsLoad()
	runs = append(runs, dashRunMeta{Slug: slug, Name: name, Capability: capability, Profile: profile,
		PushedAt: pushedAt, Timeout: timeout, Refs: len(refs), Total: len(jobs)})
	if len(runs) > dashRunsCap {
		runs = runs[len(runs)-dashRunsCap:]
	}
	if b, err := json.MarshalIndent(runs, "", "  "); err == nil {
		os.WriteFile(filepath.Join(h3ctlDir(), "dashboard_runs.json"), b, 0o644)
	}
}

func dashJobFromMap(j map[string]any) dashJob {
	capStr := fstr(j, "capability")
	if capStr == "" {
		capStr = "video"
	}
	dur, _ := j["duration"].(string)
	d := dashJob{Name: fstr(j, "name"), Capability: capStr, Profile: fstr(j, "profile"), Mode: fstr(j, "mode"),
		Duration: dur, Resolution: fstr(j, "resolution"), Aspect: fstr(j, "aspect"), State: "queued"}
	if w := fnum(j["width"]); w > 0 {
		d.Width = int(w)
	}
	if h := fnum(j["height"]); h > 0 {
		d.Height = int(h)
	}
	if capStr != "image" {
		if f, ok := j["frames"].(float64); ok && f > 0 {
			d.Frames = int(f)
		} else if dur != "" {
			d.Frames = kaggleFramesOf(dur)
		}
	}
	if s, ok := j["seed"].(float64); ok {
		d.Seed = int64(s)
	}
	return d
}

// dashLoadJobsFile — --jobs 显式清单(只要元数据, prompt 不展开)
func dashLoadJobsFile(path string) ([]dashJob, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var raw []map[string]any
	if err := json.Unmarshal(b, &raw); err != nil {
		return nil, fmt.Errorf("jobs 文件解析失败: %w", err)
	}
	out := make([]dashJob, 0, len(raw))
	for _, j := range raw {
		out = append(out, dashJobFromMap(j))
	}
	return out, nil
}

// ---------- 入口 ----------

func cmdDashboard(args []string) error {
	fs := flag.NewFlagSet("dashboard", flag.ExitOnError)
	port := fs.Int("port", 18080, "起始端口(被占用自动顺延)")
	jobsFile := fs.String("jobs", "", "Kaggle 任务清单 JSON(缺省读 gen 写的 ~/.h3ctl/dashboard_state.json)")
	slug := fs.String("slug", "", "只盯这个 kernel(user/slug; 缺省取最新推送)")
	noOpen := fs.Bool("no-open", false, "不自动开浏览器")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if err := guardPositional(fs, 0); err != nil {
		return err
	}
	os.MkdirAll(previewRoot(), 0o755)

	// 能力目录: 与 docs/CAPABILITIES.md 同步。Kaggle 超分未评估, 不造数据。
	dash.caps = []dashCapability{
		{"colab", "video", "ready", "生视频", "h3pika / h3turbo / h3omni"},
		{"colab", "image", "ready", "生图", "zimage / qwen21t / h3image"},
		{"colab", "vsr", "ready", "视频超分", "vsr 档案 · h3ctl upscale"},
		{"kaggle", "video", "ready", "生视频", "T4×2 H3 批处理线"},
		{"kaggle", "image", "ready", "生图", "ComfyUI 批处理 · zimage / qwen21t"},
		{"kaggle", "vsr", "planned", "视频超分", "未评估 · docs/TODO.md"},
	}

	dash.mu.Lock()
	if *slug != "" {
		// 显式盯单 kernel: 只渲染这一张阶段卡
		dash.kag.Runs = []kaggleRun{{Slug: *slug, Jobs: []dashJob{}}}
		if *jobsFile != "" {
			jobs, err := dashLoadJobsFile(*jobsFile)
			if err != nil {
				dash.mu.Unlock()
				return err
			}
			dash.kag.Runs[0].Jobs = jobs
			dash.kag.Runs[0].Total = len(jobs)
		}
	} else {
		runs := dashRunsLoad()
		active := kaggleRun{Jobs: []dashJob{}}
		if st, ok := dashBoardStateLoad(); ok && st.Slug != "" { // dashboard_state 是当前 run 的权威(含 jobs 明细)
			active = dashRunFromState(st)
		} else if n := len(runs); n > 0 { // 无 state 文件回退 runs 历史
			m := runs[n-1]
			active = kaggleRun{Slug: m.Slug, Name: m.Name, PushedAt: m.PushedAt,
				Timeout: m.Timeout, Refs: m.Refs, Total: m.Total, Jobs: []dashJob{}}
		}
		dash.kag.Runs = dashAssembleRuns(runs, active, nil)
	}
	dash.updatedAt = time.Now()
	dash.ts = time.Now().Unix()
	nRuns := len(dash.kag.Runs)
	lastSlug := ""
	lastTotal := 0
	if nRuns > 0 {
		lastSlug = dash.kag.Runs[nRuns-1].Slug
		lastTotal = dash.kag.Runs[nRuns-1].Total
	}
	dash.mu.Unlock()

	if lastSlug != "" {
		dash.event("kaggle", "", "看板启动 · 盯 "+lastSlug, fmt.Sprintf("%d 条任务", lastTotal))
	} else {
		dash.event("kaggle", "", "看板启动", "尚无批量任务")
	}

	ln, chosen := dashListen(*port)
	dash.mu.Lock()
	dash.port = chosen
	dash.mu.Unlock()
	go dashPreviewWorker()
	go dashKaggleLoop()
	go dashColabLoop()

	target := fmt.Sprintf("http://127.0.0.1:%d", chosen)
	startf(dashMod, "%s (Ctrl-C 停; 只读不改在途任务)", target)
	infof(dashMod, "数据目录 %s (state/runs/cache/preview 固定于此, 与启动目录无关)", h3ctlDir())
	if outDir, src := resolveOutputDir(""); outDir != "" {
		infof(dashMod, "产物目录 %s (来源: %s; h3ctl config set output_dir 可修改)", outDir, src)
	}
	if !*noOpen {
		go dashOpenBrowser(target)
	}
	srv := &http.Server{Handler: dashMux()}
	return srv.Serve(ln)
}

// dashRunFromState — dashboard_state.json → active run
func dashRunFromState(st dashBoardState) kaggleRun {
	capStr := st.Capability
	if capStr == "" {
		capStr = "video"
	}
	r := kaggleRun{Slug: st.Slug, Name: st.Name, Capability: capStr, Profile: st.Profile,
		PushedAt: st.PushedAt, Timeout: st.Timeout, Refs: st.Refs, Jobs: []dashJob{}}
	for _, j := range st.Jobs {
		dj := dashJobFromMap(j)
		if dj.Capability == "" {
			dj.Capability = capStr
		}
		if dj.Profile == "" {
			dj.Profile = st.Profile
		}
		r.Jobs = append(r.Jobs, dj)
	}
	r.Total = len(r.Jobs)
	return r
}

// dashAssembleRuns — runs 历史 + active → 阶段卡列表(老的冻结在前, active 收尾)
func dashAssembleRuns(runs []dashRunMeta, active kaggleRun, superseded *kaggleRun) []kaggleRun {
	// 软上限: 只保留最近 dashRunsCap 条, 超过丢最旧(runs 按 push 时间追加, 尾部最新)。
	// 防 dashboard_runs.json 被外部塞大 / 长年累月后, /api/state 全量下发与前端历史页无界膨胀。
	if len(runs) > dashRunsCap {
		runs = runs[len(runs)-dashRunsCap:]
	}
	out := []kaggleRun{}
	seenActive := false
	for _, m := range runs {
		if m.Slug == active.Slug {
			out = append(out, active)
			seenActive = true
			continue
		}
		mCap := m.Capability
		if mCap == "" {
			mCap = "video"
		}
		out = append(out, kaggleRun{Slug: m.Slug, Name: m.Name, Capability: mCap, Profile: m.Profile,
			PushedAt: m.PushedAt, Timeout: m.Timeout, Refs: m.Refs, Total: m.Total,
			Jobs: []dashJob{}, Frozen: true, Status: "—", Summary: "已结束"})
	}
	if !seenActive {
		out = append(out, active)
	}
	if superseded != nil { // 接棒时刻的最后已知状态回填
		for i := range out {
			if out[i].Slug == superseded.Slug {
				out[i] = *superseded
				out[i].Frozen = true
			}
		}
	}
	return out
}

// ---------- 端口 / 浏览器 ----------

// dashListen — 从 start 起顺延探测(最多 20 个, 全占兜底随机端口)
func dashListen(start int) (net.Listener, int) {
	for p := start; p < start+20; p++ {
		ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", p))
		if err == nil {
			if p != start {
				warnf(dashMod, "端口 %d 被占用, 顺延到 %d", start, p)
			}
			return ln, p
		}
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		errf(dashMod, "端口探测全失败: %v", err)
		os.Exit(1)
	}
	return ln, ln.Addr().(*net.TCPAddr).Port
}

func dashOpenBrowser(target string) {
	bin := "xdg-open"
	if runtime.GOOS == "darwin" {
		bin = "open"
	}
	time.Sleep(500 * time.Millisecond) // 等 HTTP 起来, 免浏览器先撞拒连
	if err := exec.Command(bin, target).Start(); err != nil {
		infof(dashMod, "自动开浏览器失败(%v), 手动访问 %s", err, target)
	}
}

// ---------- 事件 ----------

// dash.event — 追加事件(新在前, 上限 50)
func (d *dashState) event(side, cls, text, sub string) {
	d.mu.Lock()
	d.events = append([]dashEvent{{time.Now().Format("15:04:05"), side, cls, text, sub}}, d.events...)
	if len(d.events) > 50 {
		d.events = d.events[:50]
	}
	d.mu.Unlock()
}

// ---------- Kaggle 轮询(后台, 60s 起, 429 指数退避, 终态降 5min) ----------

// dashKagTry — 单次 kaggle CLI 调用; 429 报成可识别错误由轮询层统一退避
// (不复用 kaggleOutRetry: 其 60s×3 内联重试会把后台轮询卡成分钟级串行)
func dashKagTry(args ...string) (string, error) {
	out, err := kaggleOut(args...)
	if err != nil && strings.Contains(out, "429") {
		return out, fmt.Errorf("429 限流")
	}
	if err != nil {
		return out, fmt.Errorf("%v | %s", err, truncate([]byte(out)))
	}
	return out, err
}

var dashSeen = map[string]bool{} // 已发过事件的对象(slug:name / slug:status), 防重复刷屏

// runWatch — active run 的内存态(推算用, 不落盘)
type runWatch struct {
	startedAt  string    // kernel RUNNING 时刻 HH:MM
	runStart   time.Time // 当前正在跑那条的推算开始时刻
	lastDoneAt time.Time // 最近一次观察到「完成」的时刻
	prevRun    string    // 上次外推到的 running 条名(变化才发事件)
}

var runWatches = map[string]*runWatch{} // slug → watch

func dashKaggleLoop() {
	backoff := 0
	quotaTick := 0
	// 启动即查一轮(主循环先睡 60s 才首轮, 已 COMPLETE 的 run 会干等一分钟仍显示 0/9 等待 —— 12/02 EP08 实测)。
	// 首轮 reconcile 会拉 status + batch_results + 产物清单, 终态 run 的 done/failed/预览立即落位。
	dash.mu.Lock()
	firstSlug := ""
	if n := len(dash.kag.Runs); n > 0 {
		firstSlug = dash.kag.Runs[n-1].Slug
	}
	dash.mu.Unlock()
	if firstSlug != "" {
		if err := dashKagglePoll(firstSlug, 0); err != nil {
			debugf(dashMod, "启动首轮轮询失败(主循环重试): %v", err)
		}
	}
	for {
		wait := dashKagTick << backoff // 60s→120s→240s…
		if wait > 10*time.Minute {
			wait = 10 * time.Minute
		}
		time.Sleep(wait)
		dash.mu.Lock()
		runs := dash.kag.Runs
		dash.mu.Unlock()
		if len(runs) == 0 || runs[len(runs)-1].Slug == "" {
			// 无在途任务: 重读 dashboard_state.json, 捕获看板启动后才推送的新 batch
			// (实测坑: 只在启动时读一次, 先起看板后 gen 的 batch 永远不被盯, 12/01 EP07 重 roll 实测)
			if st, ok := dashBoardStateLoad(); ok && st.Slug != "" {
				// state 文件由 gen 在推送时写(status 空=尚未被别处接管), 组装为 active run
				active := dashRunFromState(st)
				dash.mu.Lock()
				dash.kag.Runs = dashAssembleRuns(dashRunsLoad(), active, nil)
				dash.mu.Unlock()
				dash.event("kaggle", "acc", "发现新推送 batch", shortSlug(st.Slug)+" · "+strconv.Itoa(active.Total)+" 条")
				continue // 下一轮(60s 后)开始正常轮询
			}
			continue // 无在途任务不打 API
		}
		activeSlug := runs[len(runs)-1].Slug
		err := dashKagglePoll(activeSlug, quotaTick)
		if err != nil {
			if strings.Contains(err.Error(), "429") {
				if backoff == 0 {
					warnf(dashMod, "Kaggle 429, 轮询退避 → 下一轮 %v", dashKagTick<<(backoff+1))
				}
				if backoff < 6 {
					backoff++
				}
				dash.mu.Lock() // 前端「Kaggle 限流,N 秒后重试」
				dash.kag.Err = "429 限流"
				dash.kag.RetrySec = int((dashKagTick << backoff).Seconds())
				dash.mu.Unlock()
			} else {
				debugf(dashMod, "kaggle 轮询异常(下轮重试): %v", err)
				dash.mu.Lock()
				dash.kag.Err = truncate([]byte(err.Error()))
				dash.mu.Unlock()
			}
			continue
		}
		backoff = 0
		quotaTick++
		dash.mu.Lock()
		dash.kag.Err, dash.kag.RetrySec = "", 0
		st := ""
		if n := len(dash.kag.Runs); n > 0 {
			st = dash.kag.Runs[n-1].Status
		}
		dash.mu.Unlock()
		if st == "COMPLETE" || st == "ERROR" || strings.HasPrefix(st, "CANCEL") {
			time.Sleep(4 * time.Minute) // 终态降频(只盯补做 kernel 是否接棒)
		}
	}
}

// dashKagglePoll — 单轮: runs 文件查接棒 → status → files → batch_results → 对账 →
// 推算/事件 → 预览入队 → ETA → 配额
func dashKagglePoll(activeSlug string, quotaTick int) error {
	// 0) 接棒检测: runs 文件出现新 slug(补做 gen 推送时追加) → 老 run 冻结
	runsMeta := dashRunsLoad()
	dash.mu.Lock()
	old := kaggleRun{}
	if n := len(dash.kag.Runs); n > 0 {
		old = dash.kag.Runs[n-1]
	}
	dash.mu.Unlock()
	var superseded *kaggleRun
	if len(runsMeta) > 0 && runsMeta[len(runsMeta)-1].Slug != activeSlug {
		newSlug := runsMeta[len(runsMeta)-1].Slug
		if strings.HasPrefix(old.Status, "CANCEL") {
			old.Trunc = true
		}
		old.Summary = fmt.Sprintf("%d/%d 完成 · 已由 %s 接棒", old.Done, old.Total, shortSlug(newSlug))
		superseded = &old
		activeSlug = newSlug
		dash.event("kaggle", "acc", "补做 kernel 接棒", shortSlug(old.Slug)+" → "+shortSlug(newSlug))
		delete(runWatches, old.Slug) // watch 态随 run 走
		// jobs 明细从新 state 文件来(补做 gen 推送时已覆写)
		var newActive kaggleRun
		if st, ok := dashBoardStateLoad(); ok && st.Slug == newSlug {
			newActive = dashRunFromState(st)
		} else {
			m := runsMeta[len(runsMeta)-1]
			newActive = kaggleRun{Slug: m.Slug, Name: m.Name, PushedAt: m.PushedAt,
				Timeout: m.Timeout, Refs: m.Refs, Total: m.Total, Jobs: []dashJob{}}
		}
		dash.mu.Lock()
		dash.kag.Runs = dashAssembleRuns(runsMeta, newActive, superseded)
		dash.mu.Unlock()
	}

	// 1) active run 取出改
	dash.mu.Lock()
	var run kaggleRun
	found := false
	for i := range dash.kag.Runs {
		if dash.kag.Runs[i].Slug == activeSlug && !dash.kag.Runs[i].Frozen {
			run = dash.kag.Runs[i]
			found = true
		}
	}
	dash.mu.Unlock()
	if !found {
		return fmt.Errorf("active run %s 不在快照中", activeSlug)
	}
	i := strings.Index(activeSlug, "/")
	if i <= 0 {
		return fmt.Errorf("slug 非法: %s", activeSlug)
	}
	user, short := activeSlug[:i], activeSlug[i+1:]
	outDS := user + "/out-" + short
	w := runWatches[activeSlug]
	if w == nil {
		w = &runWatch{}
		runWatches[activeSlug] = w
	}

	// 2) kernel 状态
	out, err := dashKagTry("kernels", "status", activeSlug)
	if err != nil {
		return err
	}
	st := kaggleStatusOf(out)
	if st != "" && st != run.Status && !dashSeen[activeSlug+":st:"+st] {
		dashSeen[activeSlug+":st:"+st] = true
		cls := ""
		if st == "RUNNING" {
			cls = "acc"
			w.startedAt = time.Now().Format("15:04")
		} else if st == "COMPLETE" {
			cls = "ok"
		} else if st == "ERROR" || strings.HasPrefix(st, "CANCEL") {
			cls = "bad"
		}
		dash.event("kaggle", cls, "kernel "+st, shortSlug(activeSlug))
	}
	run.Status = st
	if t, err := time.ParseInLocation("2006-01-02 15:04:05", run.PushedAt, time.Local); err == nil { // Parse 默认 UTC 的坑(实测 elapsed 差 -8h)
		run.ElapsedSec = time.Since(t).Seconds()
	}

	// 3) 产物 Dataset 文件清单(mp4 名含 seed → 对回 job; creationDate → 完成时刻)
	filesOut, err := dashKagTry("datasets", "files", outDS)
	if err != nil {
		return err
	}
	type fileInfo struct {
		size int64
		at   string // 本地 HH:MM
	}
	files := map[string]fileInfo{}
	for _, m := range dashFileRe.FindAllStringSubmatch(filesOut, -1) {
		n, _ := strconv.ParseInt(m[2], 10, 64)
		fi := fileInfo{size: n}
		if t, err := time.ParseInLocation("2006-01-02 15:04:05", m[3], time.UTC); err == nil { // Kaggle 返回 UTC
			fi.at = t.Local().Format("15:04")
		}
		files[m[1]] = fi
	}
	mp4OfSeed := func(seed int64) string {
		want := fmt.Sprintf("seed%d.mp4", seed)
		for name := range files {
			if strings.HasSuffix(name, want) {
				return name
			}
		}
		return ""
	}
	imgOfJob := func(j dashJob, r map[string]any) string {
		if r != nil {
			if p := kaggleShortBase(r["path"]); p != "" {
				if _, ok := files[p]; ok {
					return p
				}
			}
		}
		for _, ext := range []string{".png", ".jpg", ".jpeg", ".webp"} {
			cand := fmt.Sprintf("%s_seed%d%s", j.Name, j.Seed, ext)
			if _, ok := files[cand]; ok {
				return cand
			}
		}
		want := fmt.Sprintf("seed%d.", j.Seed)
		for name := range files {
			if strings.Contains(name, want) && dashStillImage(name) {
				return name
			}
		}
		return ""
	}

	// 4) batch_results.json(单文件下载; CLI 落盘名固定 batch_results.json, 拉回后归位为 per-run 名;
	//    老版 CLI 会裹 <name>.zip, 两种都认)
	// 实测坑(12/01): kernel 刚推送时产物 Dataset 只有 README, 该文件要等首条任务完成才出现 ——
	// 下载失败属正常阶段, 跳过(留空 rows)而不是中断整轮轮询(否则连已成功的 status 都不落盘)
	cacheDir := filepath.Join(h3ctlDir(), "dashboard_cache")
	os.MkdirAll(cacheDir, 0o755)
	brPath := filepath.Join(cacheDir, "batch_results_"+short+".json")
	if _, has := files["batch_results.json"]; has {
		if _, err := os.Stat(brPath); err != nil || quotaTick%5 == 0 {
			if _, dErr := dashKagTry("datasets", "download", outDS, "-f", "batch_results.json",
				"-p", cacheDir, "--force"); dErr != nil {
				warnf(dashMod, "batch_results 下载失败(下轮重试): %v", dErr)
			} else {
				landed := filepath.Join(cacheDir, "batch_results.json")
				if _, err := os.Stat(landed); err == nil {
					if err := os.Rename(landed, brPath); err != nil {
						return err
					}
				} else if _, ez := os.Stat(landed + ".zip"); ez == nil {
					if uzErr := dashUnzipOne(landed+".zip", brPath); uzErr != nil {
						return uzErr
					}
				} else if _, ez := os.Stat(brPath + ".zip"); ez == nil {
					if uzErr := dashUnzipOne(brPath+".zip", brPath); uzErr != nil {
						return uzErr
					}
				}
			}
		}
	}
	rows := dashReadBatchResults(brPath)
	doneByName := map[string]map[string]any{}
	for _, r := range rows {
		if n, _ := r["name"].(string); n != "" {
			doneByName[n] = r
		}
	}

	// 5) 条均(供 running 条估时长与 ETA)
	doneN, failN := 0, 0
	sumElapsed, sumFrames := 0.0, 0
	for _, j := range run.Jobs {
		if r, ok := doneByName[j.Name]; ok {
			if okb, _ := r["ok"].(bool); okb {
				doneN++
				sumElapsed += fnum(r["elapsed_s"])
				sumFrames += int(fnum(r["frames"]))
			} else {
				failN++
			}
		}
	}
	avgS, avgFrames := 0.0, 0.0
	if doneN > 0 {
		avgS = sumElapsed / float64(doneN)
		avgFrames = float64(sumFrames) / float64(doneN)
	}
	jobEst := func(j dashJob) float64 { // 帧数折算的条估时长(生图直接用条均)
		if avgS <= 0 {
			if j.Capability == "image" {
				return 90
			}
			return 600
		}
		if j.Capability != "image" && avgFrames > 0 && j.Frames > 0 {
			return avgS * float64(j.Frames) / avgFrames
		}
		return avgS
	}

	// 6) 对账 + 事件; running 条 = 第一条未见结果的(引擎顺序执行)
	runningIdx := -1
	active := st == "RUNNING" || st == "QUEUED"
	for idx := range run.Jobs {
		j := &run.Jobs[idx]
		r, ok := doneByName[j.Name]
		if !ok {
			if runningIdx < 0 {
				runningIdx = idx
			}
			continue
		}
		if okb, _ := r["ok"].(bool); okb {
			j.State = "done"
			j.ElapsedS = fnum(r["elapsed_s"])
			if f := fnum(r["frames"]); f > 0 {
				j.Frames = int(f)
			}
			if w := fnum(r["w"]); w > 0 {
				j.Width = int(w)
			}
			if h := fnum(r["h"]); h > 0 {
				j.Height = int(h)
			}
			if s := fnum(r["seed"]); s > 0 {
				j.Seed = int64(s)
			}
			if j.Capability == "image" {
				if img := imgOfJob(*j, r); img != "" {
					j.SizeB = files[img].size
					j.DoneAt = files[img].at
				}
			} else if mp4 := mp4OfSeed(j.Seed); mp4 != "" {
				j.SizeB = files[mp4].size
				j.DoneAt = files[mp4].at
			}
			if active && !dashSeen[activeSlug+":j:"+j.Name] {
				dashSeen[activeSlug+":j:"+j.Name] = true
				w.lastDoneAt = time.Now()
				if j.Capability == "image" {
					dash.event("kaggle", "ok", j.Name+" 完成 · "+dashHum(j.ElapsedS),
						fmt.Sprintf("%dx%d · %s → 已推 Dataset", j.Width, j.Height, mbLabel(j.SizeB)))
				} else {
					dash.event("kaggle", "ok", j.Name+" 完成 · "+dashHum(j.ElapsedS),
						fmt.Sprintf("%s · %df · %s → 已推 Dataset",
							resLabel(j.Resolution, j.Aspect), j.Frames, mbLabel(j.SizeB)))
				}
			}
		} else {
			j.State = "failed"
			errTxt := fstr(r, "status")
			if errTxt == "" {
				errTxt = fstr(r, "error")
			}
			j.ErrText = truncate([]byte(errTxt))
			if active && !dashSeen[activeSlug+":j:"+j.Name] {
				dashSeen[activeSlug+":j:"+j.Name] = true
				dash.event("kaggle", "bad", j.Name+" 失败", j.ErrText+"(终态后自动补做)")
			}
		}
	}
	if st == "RUNNING" && runningIdx >= 0 {
		j := &run.Jobs[runningIdx]
		j.State = "running"
		if w.prevRun != j.Name { // 新一条开跑(推算: 上一条完成时刻起算)
			if w.lastDoneAt.IsZero() {
				w.runStart = time.Now() // 首条: 以观察时刻起算(无更早依据)
			} else {
				w.runStart = w.lastDoneAt
			}
			w.prevRun = j.Name
			if j.Capability == "image" {
				dash.event("kaggle", "acc", j.Name+" 开始生图(推算)",
					fmt.Sprintf("seed %d · %dx%d · 估 %s", j.Seed, j.Width, j.Height, dashHum(jobEst(*j))))
			} else {
				dash.event("kaggle", "acc", j.Name+" 开始生成(推算)",
					fmt.Sprintf("seed %d · %s · 估 %s", j.Seed, resLabel(j.Resolution, j.Aspect), dashHum(jobEst(*j))))
			}
		}
		if !w.runStart.IsZero() {
			j.StartAt = w.runStart.Format("15:04")
			j.EstS = jobEst(*j)
			j.ElapsedS = time.Since(w.runStart).Seconds()
			j.Pct = math.Min(99, j.ElapsedS/j.EstS*100)
		}
	}

	// 7) 预览: done 且产物已外推 → 生图静帧直出 / 视频拉回抽帧
	for idx := range run.Jobs {
		j := &run.Jobs[idx]
		if j.State != "done" {
			continue
		}
		key := "kaggle:" + activeSlug + ":" + j.Name
		if j.Capability == "image" {
			imgFile := imgOfJob(*j, doneByName[j.Name])
			if imgFile == "" {
				continue
			}
			if reg := dashPreviewLookup(key); reg != "" {
				j.Preview = reg
				continue
			}
			j.Preview = filepath.Join("kaggle-"+short, imgFile)
			imgPath := filepath.Join(previewRoot(), "kaggle-"+short, imgFile)
			name := j.Name
			dashEnqueuePreview(previewReq{
				Key: key, Jpg: imgPath, Still: true,
				Label: fmt.Sprintf("kaggle %s %s 生图", short, name),
				Pull: func() error {
					if _, dErr := dashKagTry("datasets", "download", outDS, "-f", imgFile,
						"-p", filepath.Dir(imgPath), "--force"); dErr != nil {
						return dErr
					}
					if _, err := os.Stat(imgPath); err != nil {
						if _, ez := os.Stat(imgPath + ".zip"); ez == nil {
							return dashUnzipOne(imgPath+".zip", imgPath)
						}
						return fmt.Errorf("下载后无 %s", filepath.Base(imgPath))
					}
					return nil
				},
			})
			continue
		}
		if j.Seed <= 0 {
			continue
		}
		mp4 := mp4OfSeed(j.Seed)
		if mp4 == "" {
			continue
		}
		base := strings.TrimSuffix(mp4, ".mp4")
		if reg := dashPreviewLookup(key); reg != "" {
			j.Preview = reg
			j.Mp4 = strings.TrimSuffix(reg, ".jpg") + ".mp4"
			continue
		}
		j.Preview = filepath.Join("kaggle-"+short, base+".jpg")
		j.Mp4 = filepath.Join("kaggle-"+short, mp4)
		mp4Path := filepath.Join(previewRoot(), "kaggle-"+short, mp4)
		jpgPath := filepath.Join(previewRoot(), "kaggle-"+short, base+".jpg")
		durS := float64(j.Frames) / 24
		name := j.Name
		dashEnqueuePreview(previewReq{
			Key: key, Mp4: mp4Path, Jpg: jpgPath, DurS: durS,
			Label: fmt.Sprintf("kaggle %s %s", short, name),
			Pull: func() error {
				if _, dErr := dashKagTry("datasets", "download", outDS, "-f", mp4,
					"-p", filepath.Dir(mp4Path), "--force"); dErr != nil {
					return dErr
				}
				if _, err := os.Stat(mp4Path); err != nil {
					if _, ez := os.Stat(mp4Path + ".zip"); ez == nil {
						return dashUnzipOne(mp4Path+".zip", mp4Path)
					}
					return fmt.Errorf("下载后无 %s", filepath.Base(mp4Path))
				}
				return nil
			},
		})
	}

	// 8) ETA(正在跑那条只补剩余; 排队条按帧数折算; Total 与 Jobs 数防御性钳制——
	//    --slug 单盯模式无 jobs 明细时 Total 以实际清单为准, 防越界)
	if run.Total > len(run.Jobs) {
		run.Total = len(run.Jobs)
	}
	run.Done, run.Failed, run.AvgS = doneN, failN, avgS
	remain := run.Total - doneN - failN
	if remain > 0 {
		eta := 0.0
		if runningIdx >= 0 && runningIdx < len(run.Jobs) {
			eta += math.Max(0, jobEst(run.Jobs[runningIdx])-run.Jobs[runningIdx].ElapsedS)
			remain--
		}
		for idx := runningIdx + 1; idx < run.Total && idx < len(run.Jobs); idx++ {
			eta += jobEst(run.Jobs[idx])
		}
		run.EtaSec = eta
	} else {
		run.EtaSec = 0
	}
	if w.startedAt != "" {
		run.StartedAt = w.startedAt
	}

	// 9) 配额(每 dashQuotaN 轮一次)
	var qv *quotaView
	if quotaTick%dashQuotaN == 0 {
		if qOut, qErr := dashKagTry("quota"); qErr == nil {
			qv = dashParseQuota(qOut)
		}
	}

	dash.mu.Lock()
	for i := range dash.kag.Runs {
		if dash.kag.Runs[i].Slug == activeSlug && !dash.kag.Runs[i].Frozen {
			dash.kag.Runs[i] = run
		}
	}
	if qv != nil {
		if old := dash.kag.Quota; old != nil && old.Used != qv.Used {
			dash.event("kaggle", "", "GPU 配额刷新", qv.Used+" / "+qv.Total+" · "+qv.Refresh+" 刷新")
		}
		dash.kag.Quota, dash.kag.QuotaAt = qv, time.Now().Format("15:04")
	}
	dash.updatedAt = time.Now()
	dash.ts = time.Now().Unix()
	dash.mu.Unlock()
	return nil
}

func shortSlug(slug string) string {
	if i := strings.Index(slug, "/"); i >= 0 {
		return slug[i+1:]
	}
	return slug
}

func fnum(v any) float64 {
	n, _ := v.(float64)
	return n
}

// resLabel — "480p · 9:16"
func resLabel(res, aspect string) string {
	parts := []string{}
	if res != "" {
		parts = append(parts, res)
	}
	if aspect != "" {
		parts = append(parts, aspect)
	}
	return strings.Join(parts, " · ")
}

func mbLabel(b int64) string {
	if b <= 0 {
		return "?MB"
	}
	return fmt.Sprintf("%.1fMB", float64(b)/1048576)
}

var dashFileRe = regexp.MustCompile(`(?m)^(\S+)\s+(\d+)\s+(\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2})`)

// dashParseQuota — `kaggle quota` 表格 → 结构化(进度条宽 = used/total)
func dashParseQuota(out string) *quotaView {
	re := regexp.MustCompile(`GPU\s+([\d.]+)h\s+([\d.]+)h\s+([\d.]+)h\s+(\S+)`)
	if m := re.FindStringSubmatch(out); len(m) > 4 {
		refresh := strings.TrimSuffix(m[4], "+00:00")
		refresh = strings.TrimSuffix(refresh, "T00:00:00")
		used, _ := strconv.ParseFloat(m[1], 64)
		total, _ := strconv.ParseFloat(m[3], 64)
		w := 0
		if total > 0 {
			w = int(math.Round(used / total * 100))
		}
		return &quotaView{Used: m[1] + "h", Total: m[3] + "h", Left: m[2] + "h",
			Refresh: refresh, Width: w}
	}
	return nil
}

// dashReadBatchResults — 读缓存 batch_results(缺文件/坏 JSON 返回空, 下轮重拉)
func dashReadBatchResults(path string) []map[string]any {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var rows []map[string]any
	if json.Unmarshal(b, &rows) != nil {
		return nil
	}
	return rows
}

// dashUnzipOne — 老版 kaggle CLI 单文件下载会裹 zip, 解出唯一成员
func dashUnzipOne(zpath, dest string) error {
	zr, err := zip.OpenReader(zpath)
	if err != nil {
		return err
	}
	defer zr.Close()
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			return err
		}
		b, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			return err
		}
		if err := os.WriteFile(dest, b, 0o644); err != nil {
			return err
		}
		return nil // 只取第一个成员
	}
	return fmt.Errorf("zip 无成员: %s", zpath)
}

// ---------- Colab 轮询(后台, 2s, 只打本地隧道) ----------

// colabWatch — 会话事件 diff 态(首见静默, 变化才发事件)
type colabWatch struct {
	jobs map[string]string // job id → 上次 state
	up   bool
	seen bool // 已建 watch(首次隧道状态不发事件)
}

var colabWatches = map[string]*colabWatch{}

func dashColabLoop() {
	for {
		dashColabScan()
		time.Sleep(dashColTick)
	}
}

// dashColabScan — 会话清单 = *.tunnel.json(活隧道, pid 探活) ∪ *.tunnel.log(历史痕迹);
// 没活隧道的会话标「离线」。活隧道排前。
func dashColabScan() {
	sessions := map[string]bool{}
	entries, _ := os.ReadDir(h3ctlDir())
	for _, e := range entries {
		name := e.Name()
		if s := strings.TrimSuffix(name, ".tunnel.log"); s != name && s != "" {
			sessions[s] = true
		}
		if s := strings.TrimSuffix(name, ".tunnel.json"); s != name && s != "" {
			sessions[s] = true
		}
	}
	names := make([]string, 0, len(sessions))
	for s := range sessions {
		names = append(names, s)
	}
	sort.Strings(names)
	var views []colabView
	for _, s := range names {
		v := colabView{Session: s, Phase: "offline"}
		if t := readTunnel(s); t != nil {
			v.TunnelUp, v.Port, v.Started = true, t.Port, t.Started
			dashColabPoll(&v)
		}
		views = append(views, v)
	}
	sort.SliceStable(views, func(i, k int) bool {
		if views[i].TunnelUp != views[k].TunnelUp {
			return views[i].TunnelUp
		}
		return views[i].Session < views[k].Session
	})
	dash.mu.Lock()
	dash.colab = views
	dash.updatedAt = time.Now()
	dash.ts = time.Now().Unix()
	dash.mu.Unlock()
}

// colabCUPerHour — CU 费率估算(CU/h; A100 与 updown.go 的 High-RAM 实测口径同源,
// T4 ~1.15 与 11 月 Colab 实测吻合; L4 档位官方未公布取 ~2.5 中值 —— 均「估算」口径)
func colabCUPerHour(gpu string) (float64, string) {
	switch {
	case strings.Contains(gpu, "A100"):
		return 8.44, "A100 8.44 CU/h"
	case strings.Contains(gpu, "L4"):
		return 2.5, "L4 ~2.5 CU/h"
	case strings.Contains(gpu, "T4"):
		return 1.15, "T4 ~1.15 CU/h"
	}
	return 0, ""
}

// dashColabPoll — GET /state → phase/机器/权重/job 全量; 状态 diff → 事件; CU 估算
func dashColabPoll(v *colabView) {
	stCode, data, err := httpReq("GET", "/state", v.Port, nil, "", 3*time.Second)
	if err != nil || stCode != 200 {
		v.Phase, v.Err = "外壳无响应", truncate(data)
		if err != nil {
			v.Err = truncate([]byte(err.Error()))
		}
		return
	}
	v.Err = ""
	var st map[string]any
	if json.Unmarshal(data, &st) != nil {
		v.Phase, v.Err = "state 解析失败", truncate(data)
		return
	}
	v.Phase = fstr(st, "phase")
	v.PhaseDetail = fstr(st, "phase_detail")
	if m, ok := st["machine"].(map[string]any); ok {
		raw := fstr(m, "raw") // nvidia-smi csv: "name, mem_used, mem_total"
		if raw != "" {
			parts := strings.Split(raw, ",")
			v.GPU = strings.TrimSpace(strings.TrimPrefix(parts[0], "NVIDIA "))
			if len(parts) >= 3 {
				used, e1 := strconv.ParseFloat(strings.TrimSuffix(strings.TrimSpace(parts[1]), " MiB"), 64)
				total, e2 := strconv.ParseFloat(strings.TrimSuffix(strings.TrimSpace(parts[2]), " MiB"), 64)
				if e1 == nil && e2 == nil && total > 0 {
					v.Load = int(math.Round(used / total * 100))
				}
			}
		}
	}
	if w, ok := st["weights"].(map[string]any); ok {
		if arr, ok := w["done"].([]any); ok {
			v.Weights = fmt.Sprintf("%d 份 · %.1f GB", len(arr), fnum(w["bytes"])/1e9)
		}
	}
	// CU 估算: 隧道开时长 × 费率
	if t, err := time.Parse(time.RFC3339, v.Started); err == nil {
		if rate, label := colabCUPerHour(v.GPU); rate > 0 {
			el := time.Since(t)
			v.CUEst = math.Round(el.Hours()*rate*10) / 10
			v.CUText = fmt.Sprintf("%s × 已开 %s", label, dashHum(el.Seconds()))
		}
	}

	// jobs + diff 事件
	wv := colabWatches[v.Session]
	if wv == nil {
		wv = &colabWatch{jobs: map[string]string{}}
		colabWatches[v.Session] = wv
	}
	if up := v.TunnelUp; up != wv.up {
		if wv.seen { // 首次建 watch 不发
			if up {
				dash.event("colab", "acc", "会话 隧道 UP", v.Session+" :"+strconv.Itoa(v.Port))
			} else {
				dash.event("colab", "bad", "会话 隧道断开", v.Session)
			}
		}
		wv.up, wv.seen = up, true
	}
	if jm, ok := st["jobs"].(map[string]any); ok {
		for id, jv := range jm {
			jmap, ok := jv.(map[string]any)
			if !ok {
				continue
			}
			cj := colabJob{
				ID: id, Name: fstr(jmap, "name"), Mode: fstr(jmap, "mode"),
				Capability: dashCapabilityOfMode(fstr(jmap, "mode")),
				State:      fstr(jmap, "state"), Error: fstr(jmap, "error"),
			}
			if cj.Name == "" {
				cj.Name = id
			}
			cj.Seed = int64(fnum(jmap["seed"]))
			cj.Seconds = fnum(jmap["seconds"])
			cj.Width, cj.Height = int(fnum(jmap["width"])), int(fnum(jmap["height"]))
			cj.SrcWidth, cj.SrcHeight = int(fnum(jmap["src_width"])), int(fnum(jmap["src_height"]))
			cj.ElapsedS = fnum(jmap["elapsed_s"])
			if p, ok := jmap["progress"].(map[string]any); ok {
				cj.Pct = fnum(p["pct_est"])
			}
			// 帧数只对视频生成有意义: 生图按张、超分按输入视频, 都不套视频帧格点。
			switch cj.Capability {
			case "video":
				cj.Frames = colabFramesFor(cj.Seconds)
			default: // image / vsr
				cj.Frames = 0
			}
			cj.Prompt = clipRunes(fstr(jmap, "prompt"), 40)
			if cj.State == "done" {
				if arr, ok := jmap["outputs"].([]any); ok && len(arr) > 0 {
					if o, ok := arr[0].(map[string]any); ok {
						fname := fstr(o, "filename")
						key := "colab:" + v.Session + ":" + cj.ID
						if reg := dashPreviewLookup(key); reg != "" {
							cj.Preview = reg
							if cj.Capability != "image" { // 静帧预览无 mp4 本体
								cj.Mp4 = strings.TrimSuffix(reg, ".jpg") + ".mp4"
							}
						} else if cj.Capability == "image" && dashStillImage(fname) {
							dashEnqueueColabStill(v.Session, v.Port, cj,
								fname, fstr(o, "subfolder"), fstr(o, "type"))
						} else if strings.HasSuffix(fname, ".mp4") {
							dashEnqueueColabPreview(v.Session, v.Port, cj,
								fname, fstr(o, "subfolder"), fstr(o, "type"))
						}
					}
				}
			}
			if cj.Mp4 != "" {
				if fi, err := os.Stat(filepath.Join(previewRoot(), filepath.FromSlash(cj.Mp4))); err == nil {
					cj.SizeB = fi.Size()
				}
			}
			// diff 事件(首见静默)
			if prev, seen := wv.jobs[cj.ID]; seen && prev != cj.State {
				action := "生成"
				if cj.Capability == "vsr" {
					action = "超分"
				} else if cj.Capability == "image" {
					action = "生图"
				}
				switch cj.State {
				case "running":
					dash.event("colab", "acc", cj.Name+" 开始"+action,
						strings.TrimSpace(cj.Mode+" · "+clipRunes(cj.Prompt, 24)))
				case "done":
					detail := fmt.Sprintf("%dx%d · %df", cj.Width, cj.Height, cj.Frames)
					switch cj.Capability {
					case "vsr":
						detail = fmt.Sprintf("%dx%d → %dx%d · 音轨已回混",
							cj.SrcWidth, cj.SrcHeight, cj.Width, cj.Height)
					case "image":
						detail = fmt.Sprintf("%dx%d · 1 张", cj.Width, cj.Height)
					}
					dash.event("colab", "ok", cj.Name+" "+action+"完成 · "+dashHum(cj.ElapsedS), detail)
				case "failed":
					dash.event("colab", "bad", cj.Name+" 失败", clipRunes(cj.Error, 30))
				case "cancelled":
					dash.event("colab", "", cj.Name+" 已取消", cj.Mode)
				}
			}
			wv.jobs[cj.ID] = cj.State
			v.Jobs = append(v.Jobs, cj)
		}
	}
	// 旧→新(job id 字典序即时间序)
	sort.Slice(v.Jobs, func(i, k int) bool { return v.Jobs[i].ID < v.Jobs[k].ID })
	if v.Jobs == nil {
		v.Jobs = []colabJob{}
	}
	if len(v.Jobs) > 0 && v.Jobs[len(v.Jobs)-1].Capability != "" {
		v.Capability = v.Jobs[len(v.Jobs)-1].Capability
	}
	v.UpdatedAt = time.Now().Format("15:04:05")
}

// colabFramesFor — h3api frames_for 同源(官方帧格点 17k+5 向上取整, 上限 362)
func colabFramesFor(seconds float64) int {
	if seconds <= 0 {
		return 0
	}
	frames := math.Round(seconds * 24)
	k := math.Ceil((frames - 5) / 17)
	if k < 4 {
		k = 4
	}
	f := int(k*17 + 5)
	if f > 362 {
		f = 362
	}
	return f
}

// clipRunes — 前 n 个 rune(中文安全)
func clipRunes(s string, n int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= n {
		return string(r)
	}
	return string(r[:n]) + "…"
}

// dashStillImage — 判断是否生图静帧产物(与视频抽帧链路区分)
func dashStillImage(name string) bool {
	ext := strings.ToLower(filepath.Ext(name))
	return ext == ".png" || ext == ".jpg" || ext == ".jpeg" || ext == ".webp"
}

// dashEnqueueColabStill — /files 拉生成图 → 直接落盘作缩略图(不抽帧, 不依赖 ffmpeg)
func dashEnqueueColabStill(session string, port int, cj colabJob, fname, subfolder, ftype string) {
	dir := filepath.Join(previewRoot(), "colab-"+session)
	base := strings.TrimSuffix(fname, filepath.Ext(fname))
	img := filepath.Join(dir, fmt.Sprintf("%s_%s%s", cj.Name, base, filepath.Ext(fname)))
	qs := url.Values{}
	qs.Set("job_id", cj.ID)
	qs.Set("name", fname)
	qs.Set("subfolder", subfolder)
	qs.Set("type", ftype)
	dashEnqueuePreview(previewReq{
		Key: "colab:" + session + ":" + cj.ID, Jpg: img, Still: true,
		Label: fmt.Sprintf("colab %s %s 生图", session, cj.Name),
		Pull: func() error {
			code, blob, err := httpReq("GET", "/files?"+qs.Encode(), port, nil, "", 10*time.Minute)
			if err != nil {
				return err
			}
			if code != 200 || len(blob) < 1024 {
				return fmt.Errorf("下载失败(%d): %s", code, truncate(blob))
			}
			return os.WriteFile(img, blob, 0o644)
		},
	})
}

// dashEnqueueColabPreview — /files 拉 mp4 → 抽帧
func dashEnqueueColabPreview(session string, port int, cj colabJob, fname, subfolder, ftype string) {
	dir := filepath.Join(previewRoot(), "colab-"+session)
	base := strings.TrimSuffix(fname, filepath.Ext(fname))
	mp4 := filepath.Join(dir, fmt.Sprintf("%s_%s.mp4", cj.Name, base))
	jpg := filepath.Join(dir, fmt.Sprintf("%s_%s.jpg", cj.Name, base))
	qs := url.Values{}
	qs.Set("job_id", cj.ID)
	qs.Set("name", fname)
	qs.Set("subfolder", subfolder)
	qs.Set("type", ftype)
	dur := cj.Seconds
	if dur <= 0 {
		dur = 5
	}
	dashEnqueuePreview(previewReq{
		Key: "colab:" + session + ":" + cj.ID, Mp4: mp4, Jpg: jpg, DurS: dur,
		Label: fmt.Sprintf("colab %s %s", session, cj.Name),
		Pull: func() error {
			code, blob, err := httpReq("GET", "/files?"+qs.Encode(), port, nil, "", 10*time.Minute)
			if err != nil {
				return err
			}
			if code != 200 || len(blob) < 1024 {
				return fmt.Errorf("下载失败(%d): %s", code, truncate(blob))
			}
			return os.WriteFile(mp4, blob, 0o644)
		},
	})
}

// ---------- HTTP ----------

func dashMux() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("/", dashHandleIndex)
	mux.HandleFunc("/api/state", dashHandleState)
	mux.HandleFunc("/preview", dashHandlePreviewQ)
	mux.HandleFunc("/preview/", dashHandlePreviewP)
	return mux
}

func dashHandleIndex(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	io.WriteString(w, dashHTML)
}

func dashHandleState(w http.ResponseWriter, _ *http.Request) {
	dash.mu.Lock()
	payload := map[string]any{
		"now":          time.Now().Format("15:04:05"),
		"ts":           dash.ts,
		"version":      version,
		"port":         dash.port,
		"kaggle":       dash.kag,
		"colab":        dash.colab,
		"capabilities": dash.caps,
		"events":       dash.events,
	}
	b, err := json.Marshal(payload)
	dash.mu.Unlock()
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Write(b)
}

// dashPreviewAbs — 校验 rel 在 previewRoot 内(防越界), 返回绝对路径
func dashPreviewAbs(rel string) (string, bool) {
	if rel == "" || strings.Contains(rel, "..") || strings.HasPrefix(rel, "/") {
		return "", false
	}
	absRoot, err := filepath.Abs(previewRoot())
	if err != nil {
		return "", false
	}
	absP, err := filepath.Abs(filepath.Join(absRoot, filepath.FromSlash(rel)))
	if err != nil || !strings.HasPrefix(absP, absRoot+string(os.PathSeparator)) {
		return "", false
	}
	return absP, true
}

// dashHandlePreviewQ — /preview?f=kaggle-xxx/y.jpg
func dashHandlePreviewQ(w http.ResponseWriter, r *http.Request) {
	absP, ok := dashPreviewAbs(r.URL.Query().Get("f"))
	if !ok {
		http.Error(w, "bad f", 400)
		return
	}
	if _, err := os.Stat(absP); err != nil {
		http.Error(w, "尚未生成", 404)
		return
	}
	http.ServeFile(w, r, absP)
}

// dashHandlePreviewP — /preview/kaggle-xxx/y.jpg(路径式, 设计稿映射 /preview/<name>)
func dashHandlePreviewP(w http.ResponseWriter, r *http.Request) {
	absP, ok := dashPreviewAbs(strings.TrimPrefix(r.URL.Path, "/preview/"))
	if !ok {
		http.Error(w, "bad path", 400)
		return
	}
	if _, err := os.Stat(absP); err != nil {
		http.Error(w, "尚未生成", 404)
		return
	}
	http.ServeFile(w, r, absP)
}

// ---------- 杂项 ----------

// dashHum — 秒数人性化: 561 → 9m21s; 40 → 40s; 7200 → 2h0m
func dashHum(sec float64) string {
	s := int(sec)
	if s < 0 {
		s = 0
	}
	switch {
	case s < 60:
		return fmt.Sprintf("%ds", s)
	case s < 3600:
		return fmt.Sprintf("%dm%02ds", s/60, s%60)
	default:
		return fmt.Sprintf("%dh%dm", s/3600, (s%3600)/60)
	}
}
