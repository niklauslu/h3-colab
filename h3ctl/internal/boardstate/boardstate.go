package boardstate

// boardstate — ~/.h3ctl/dashboard_state.json 与 dashboard_runs.json 读写。
// 独立成基础包以解开 kaggle ↔ dashboard 的循环依赖。

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	"github.com/niklauslu/h3-colab/h3ctl/internal/config"
)

// RunsCap — runs 历史软上限(与看板组装同一口径, 防止 JSON 无界膨胀)
const RunsCap = 100

// BoardState — kaggle gen/image 推送后写给看板的当前 run 快照(剥掉 prompt/refs 只留元数据)
type BoardState struct {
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

// RunMeta — run 历史(补做 kernel 接棒后, 老 run 冻结成阶段卡)
type RunMeta struct {
	Slug       string `json:"slug"`
	Name       string `json:"name"`
	Capability string `json:"capability"` // video | image
	Profile    string `json:"profile"`
	PushedAt   string `json:"pushed_at"`
	Timeout    int    `json:"timeout"`
	Refs       int    `json:"refs"`
	Total      int    `json:"total"`
}

func LoadState() (BoardState, bool) {
	b, err := os.ReadFile(filepath.Join(config.H3ctlDir(), "dashboard_state.json"))
	if err != nil {
		return BoardState{}, false
	}
	var st BoardState
	if json.Unmarshal(b, &st) != nil {
		return BoardState{}, false
	}
	return st, true
}

func LoadRuns() []RunMeta {
	b, err := os.ReadFile(filepath.Join(config.H3ctlDir(), "dashboard_runs.json"))
	if err != nil {
		return nil
	}
	var runs []RunMeta
	if json.Unmarshal(b, &runs) != nil {
		return nil
	}
	return runs
}

// Save — kaggle gen/image 推送成功后调用:
// 覆写 dashboard_state.json(当前 run) + 追加 dashboard_runs.json(run 历史)
func Save(
	name, slug, jobsFile string,
	timeout int,
	jobs []map[string]any,
	capability, profile string,
	framesOf func(string) int,
	refsOf func(map[string]any) []string,
) {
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
			if framesOf != nil {
				item["frames"] = framesOf(dur)
			}
		}
		slim = append(slim, item)
		if refsOf != nil {
			for _, r := range refsOf(j) {
				refs[filepath.Base(r)] = true
			}
		}
	}
	pushedAt := time.Now().Format("2006-01-02 15:04:05")
	st := BoardState{
		Slug: slug, Name: name, Capability: capability, Profile: profile,
		PushedAt: pushedAt, Timeout: timeout, Refs: len(refs), JobsFile: jobsFile, Jobs: slim,
	}
	if b, err := json.MarshalIndent(st, "", "  "); err == nil {
		os.MkdirAll(config.H3ctlDir(), 0o755)
		os.WriteFile(filepath.Join(config.H3ctlDir(), "dashboard_state.json"), b, 0o644)
	}
	runs := LoadRuns()
	runs = append(runs, RunMeta{
		Slug: slug, Name: name, Capability: capability, Profile: profile,
		PushedAt: pushedAt, Timeout: timeout, Refs: len(refs), Total: len(jobs),
	})
	if len(runs) > RunsCap {
		runs = runs[len(runs)-RunsCap:]
	}
	if b, err := json.MarshalIndent(runs, "", "  "); err == nil {
		os.WriteFile(filepath.Join(config.H3ctlDir(), "dashboard_runs.json"), b, 0o644)
	}
}
