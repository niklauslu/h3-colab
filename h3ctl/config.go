package main

// config.go — h3ctl 持久化配置(~/.h3ctl/config.json)与产物根目录解析。
//
// 优先级(高 → 低):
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
)

const cfgMod = "配置"

type H3Config struct {
	OutputDir string `json:"output_dir,omitempty"`
}

func configPath() string { return filepath.Join(h3ctlDir(), "config.json") }

func defaultOutputDir() string { return filepath.Join(h3ctlDir(), "outputs") }

// expandPath — 展开 ~ 前缀并 Clean; 空串原样返回
func expandPath(p string) string {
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

func loadConfig() H3Config {
	b, err := os.ReadFile(configPath())
	if err != nil {
		return H3Config{}
	}
	var cfg H3Config
	if json.Unmarshal(b, &cfg) != nil {
		return H3Config{}
	}
	return cfg
}

func saveConfig(cfg H3Config) error {
	if err := os.MkdirAll(h3ctlDir(), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	return os.WriteFile(configPath(), b, 0o644)
}

// resolveOutputDir — 按优先级解析产物根目录, 同时返回来源标签
func resolveOutputDir(flagOut string) (string, string) {
	if p := expandPath(flagOut); p != "" {
		return p, "--out"
	}
	if p := expandPath(os.Getenv("H3CTL_OUTPUT_DIR")); p != "" {
		return p, "env:H3CTL_OUTPUT_DIR"
	}
	if p := expandPath(loadConfig().OutputDir); p != "" {
		return p, "config.json"
	}
	return defaultOutputDir(), "default"
}

// outputRoot — 快捷返回生效的产物根目录
func outputRoot(flagOut string) string {
	dir, _ := resolveOutputDir(flagOut)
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

func cmdConfig(args []string) error {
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
	if err := guardPositional(fs, 0); err != nil {
		return err
	}
	dir, src := resolveOutputDir("")
	cfg := loadConfig()
	if *asJSON {
		out := map[string]any{
			"config_file":       configPath(),
			"output_dir":        dir,
			"output_dir_source": src,
			"configured":        cfg,
			"default_output":    defaultOutputDir(),
		}
		b, _ := json.MarshalIndent(out, "", "  ")
		fmt.Println(string(b))
		return nil
	}
	hr("h3ctl 配置")
	fmt.Printf("  配置文件:   %s\n", configPath())
	fmt.Printf("  output_dir: %s  (来源: %s)\n", dir, src)
	if cfg.OutputDir != "" && src != "config.json" {
		fmt.Printf("  (config.json 中保存值: %s, 当前被 %s 覆盖)\n", cfg.OutputDir, src)
	}
	fmt.Printf("  默认目录:   %s\n", defaultOutputDir())
	return nil
}

func cmdConfigGet(args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("用法: h3ctl config get <key> (当前支持: output_dir)")
	}
	switch args[0] {
	case "output_dir":
		fmt.Println(outputRoot(""))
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
		p := expandPath(val)
		abs, err := filepath.Abs(p)
		if err != nil {
			return fmt.Errorf("解析路径失败: %w", err)
		}
		if abs == string(filepath.Separator) {
			return fmt.Errorf("拒绝将根目录 %s 设为 output_dir", abs)
		}
		cfg := loadConfig()
		cfg.OutputDir = abs
		if err := saveConfig(cfg); err != nil {
			return fmt.Errorf("写入配置失败: %w", err)
		}
		okf(cfgMod, "output_dir = %s (已写入 %s)", abs, configPath())
		if env := strings.TrimSpace(os.Getenv("H3CTL_OUTPUT_DIR")); env != "" {
			warnf(cfgMod, "当前环境设置了 H3CTL_OUTPUT_DIR=%s, 将优先于 config.json", env)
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
		cfg := loadConfig()
		cfg.OutputDir = ""
		if err := saveConfig(cfg); err != nil {
			return fmt.Errorf("写入配置失败: %w", err)
		}
		okf(cfgMod, "已清除 output_dir, 恢复默认: %s", defaultOutputDir())
		return nil
	default:
		return fmt.Errorf("未知配置项 %q (当前支持: output_dir)", args[0])
	}
}
