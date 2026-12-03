package config

// config — h3ctl 持久化配置(~/.h3ctl/config.json)、状态目录与仓库运行时路径解析。
//
// 产物根目录优先级(高 → 低):
//   1. 命令行 --out <dir>
//   2. 环境变量 H3CTL_OUTPUT_DIR
//   3. ~/.h3ctl/config.json 的 output_dir
//   4. 默认值 ~/.h3ctl/outputs

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"h3ctl/internal/cliutil"
	"h3ctl/internal/logx"
)

const cfgMod = "配置"

type H3Config struct {
	OutputDir string `json:"output_dir,omitempty"`
}

// H3ctlDir — 固定用户态数据目录(~/.h3ctl), 与当前工作目录无关
func H3ctlDir() string {
	home, _ := os.UserHomeDir()
	d := filepath.Join(home, ".h3ctl")
	os.MkdirAll(d, 0o755)
	return d
}

// PreviewRoot — 看板抽帧与静帧缓存目录(~/.h3ctl/dashboard_preview)
func PreviewRoot() string { return filepath.Join(H3ctlDir(), "dashboard_preview") }

// CacheRoot — 看板远端状态缓存目录(~/.h3ctl/dashboard_cache)
func CacheRoot() string { return filepath.Join(H3ctlDir(), "dashboard_cache") }

// ConfigPath — 持久化配置文件路径(~/.h3ctl/config.json)
func ConfigPath() string { return filepath.Join(H3ctlDir(), "config.json") }

// DefaultOutputDir — 默认统一产物根目录(~/.h3ctl/outputs)
func DefaultOutputDir() string { return filepath.Join(H3ctlDir(), "outputs") }

// ProjRoot — 定位仓库根目录: 优先查找 runtime/colab/bootstrap_h3.py(兼容回退旧 colab/bootstrap_h3.py)
func ProjRoot() string {
	hasSentinel := func(d string) bool {
		if _, err := os.Stat(filepath.Join(d, "runtime", "colab", "bootstrap_h3.py")); err == nil {
			return true
		}
		if _, err := os.Stat(filepath.Join(d, "colab", "bootstrap_h3.py")); err == nil {
			return true
		}
		return false
	}
	if ex, err := os.Executable(); err == nil {
		for d := filepath.Dir(ex); d != "/" && d != "."; d = filepath.Dir(d) {
			if hasSentinel(d) {
				return d
			}
		}
	}
	wd, _ := os.Getwd()
	for d := wd; d != "/" && d != "."; d = filepath.Dir(d) {
		if hasSentinel(d) {
			return d
		}
	}
	return wd
}

// RuntimePath — 解析仓库 runtime/<parts...> 路径(兼容回退旧顶层路径)
func RuntimePath(root string, parts ...string) string {
	rt := filepath.Join(append([]string{root, "runtime"}, parts...)...)
	if _, err := os.Stat(rt); err == nil {
		return rt
	}
	legacy := filepath.Join(append([]string{root}, parts...)...)
	if _, err := os.Stat(legacy); err == nil {
		return legacy
	}
	return rt
}

// ExpandPath — 展开 ~ 前缀并 Clean; 空串原样返回
func ExpandPath(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}
	if p == "~" || strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			if p == "~" {
				return home
			}
			return filepath.Clean(filepath.Join(home, p[2:]))
		}
	}
	return filepath.Clean(p)
}

func Load() H3Config {
	b, err := os.ReadFile(ConfigPath())
	if err != nil {
		return H3Config{}
	}
	var cfg H3Config
	if json.Unmarshal(b, &cfg) != nil {
		return H3Config{}
	}
	return cfg
}

func Save(cfg H3Config) error {
	if err := os.MkdirAll(H3ctlDir(), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	return os.WriteFile(ConfigPath(), b, 0o644)
}

// ResolveOutputDir — 按优先级解析产物根目录, 同时返回来源标签
func ResolveOutputDir(flagOut string) (string, string) {
	if p := ExpandPath(flagOut); p != "" {
		return p, "--out"
	}
	if p := ExpandPath(os.Getenv("H3CTL_OUTPUT_DIR")); p != "" {
		return p, "env:H3CTL_OUTPUT_DIR"
	}
	if p := ExpandPath(Load().OutputDir); p != "" {
		return p, "config.json"
	}
	return DefaultOutputDir(), "default"
}

// OutputRoot — 快捷返回生效的产物根目录
func OutputRoot(flagOut string) string {
	dir, _ := ResolveOutputDir(flagOut)
	return dir
}

const configUsage = `用法: h3ctl config [子命令]

  h3ctl config                         查看当前生效配置与来源
  h3ctl config show [--json]           同上(支持 --json 机读输出)
  h3ctl config get output_dir          只输出当前生效的 output_dir 路径(脚本/agent 用)
  h3ctl config set output_dir <目录>   设置统一产物根目录(自动转绝对路径并写入 ~/.h3ctl/config.json)
  h3ctl config unset output_dir        清除配置项, 恢复默认(~/.h3ctl/outputs)

优先级: 命令行 --out > 环境变量 H3CTL_OUTPUT_DIR > ~/.h3ctl/config.json > 默认 ~/.h3ctl/outputs
`

func CmdConfig(args []string) error {
	if len(args) == 0 {
		return cmdConfigShow(nil)
	}
	switch args[0] {
	case "show":
		return cmdConfigShow(args[1:])
	case "get":
		return cmdConfigGet(args[1:])
	case "set":
		return cmdConfigSet(args[1:])
	case "unset":
		return cmdConfigUnset(args[1:])
	case "help", "-h", "--help":
		fmt.Print(configUsage)
		return nil
	default:
		return fmt.Errorf("未知 config 子命令 %q\n\n%s", args[0], configUsage)
	}
}

func cmdConfigShow(args []string) error {
	fs := flag.NewFlagSet("config show", flag.ExitOnError)
	asJSON := fs.Bool("json", false, "以 JSON 输出")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if err := cliutil.GuardPositional(fs, 0); err != nil {
		return err
	}
	dir, src := ResolveOutputDir("")
	cfg := Load()
	if *asJSON {
		out := map[string]any{
			"config_file":       ConfigPath(),
			"output_dir":        dir,
			"output_dir_source": src,
			"configured":        cfg,
			"default_output":    DefaultOutputDir(),
		}
		b, _ := json.MarshalIndent(out, "", "  ")
		fmt.Println(string(b))
		return nil
	}
	logx.HR("h3ctl 配置")
	fmt.Printf("  配置文件:   %s\n", ConfigPath())
	fmt.Printf("  output_dir: %s  (来源: %s)\n", dir, src)
	if cfg.OutputDir != "" && src != "config.json" {
		fmt.Printf("  (config.json 中保存值: %s, 当前被 %s 覆盖)\n", cfg.OutputDir, src)
	}
	fmt.Printf("  默认目录:   %s\n", DefaultOutputDir())
	return nil
}

func cmdConfigGet(args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("用法: h3ctl config get <key> (当前支持: output_dir)")
	}
	switch args[0] {
	case "output_dir":
		fmt.Println(OutputRoot(""))
		return nil
	default:
		return fmt.Errorf("未知配置项 %q (当前支持: output_dir)", args[0])
	}
}

func cmdConfigSet(args []string) error {
	if len(args) != 2 {
		return fmt.Errorf("用法: h3ctl config set <key> <value> (当前支持: output_dir)")
	}
	key, val := args[0], strings.TrimSpace(args[1])
	switch key {
	case "output_dir":
		if val == "" {
			return fmt.Errorf("output_dir 不能为空(如需恢复默认请用 h3ctl config unset output_dir)")
		}
		p := ExpandPath(val)
		abs, err := filepath.Abs(p)
		if err != nil {
			return fmt.Errorf("解析路径失败: %w", err)
		}
		if abs == string(filepath.Separator) {
			return fmt.Errorf("拒绝将根目录 %s 设为 output_dir", abs)
		}
		cfg := Load()
		cfg.OutputDir = abs
		if err := Save(cfg); err != nil {
			return fmt.Errorf("写入配置失败: %w", err)
		}
		logx.Okf(cfgMod, "output_dir = %s (已写入 %s)", abs, ConfigPath())
		if env := strings.TrimSpace(os.Getenv("H3CTL_OUTPUT_DIR")); env != "" {
			logx.Warnf(cfgMod, "当前环境设置了 H3CTL_OUTPUT_DIR=%s, 将优先于 config.json", env)
		}
		return nil
	default:
		return fmt.Errorf("未知配置项 %q (当前支持: output_dir)", key)
	}
}

func cmdConfigUnset(args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("用法: h3ctl config unset <key> (当前支持: output_dir)")
	}
	switch args[0] {
	case "output_dir":
		cfg := Load()
		cfg.OutputDir = ""
		if err := Save(cfg); err != nil {
			return fmt.Errorf("写入配置失败: %w", err)
		}
		logx.Okf(cfgMod, "已清除 output_dir, 恢复默认: %s", DefaultOutputDir())
		return nil
	default:
		return fmt.Errorf("未知配置项 %q (当前支持: output_dir)", args[0])
	}
}
