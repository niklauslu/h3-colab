package logx

// logx — 模块化分级日志（分模块、等级、中文 + emoji，VM 日志可直出）
//
// 格式: HH:MM:SS [模块] <emoji> 消息
// 等级: 🔍DEBUG ℹ️INFO ✅OK ⚠️WARN ❌ERROR 🚀START ⏳WAIT
// DEBUG 仅 --verbose 或 H3CTL_VERBOSE=1 时输出；ERROR 同时落 stderr。

import (
	"fmt"
	"os"
	"strings"
	"time"
)

type Level int

const (
	LDebug Level = iota
	LInfo
	LOk
	LWarn
	LErr
	LStart
	LWait
)

func (l Level) emoji() string {
	switch l {
	case LDebug:
		return "🔍"
	case LInfo:
		return "ℹ️ "
	case LOk:
		return "✅"
	case LWarn:
		return "⚠️ "
	case LErr:
		return "❌"
	case LStart:
		return "🚀"
	case LWait:
		return "⏳"
	}
	return "·"
}

var verbose = false

func InitVerbose() {
	for _, a := range os.Args {
		if a == "-v" || a == "--verbose" {
			verbose = true
		}
	}
	if os.Getenv("H3CTL_VERBOSE") == "1" {
		verbose = true
	}
	// 从 args 里剥掉, 免得污染各命令的 flag 解析
	out := os.Args[:1]
	for _, a := range os.Args[1:] {
		if a != "-v" && a != "--verbose" {
			out = append(out, a)
		}
	}
	os.Args = out
}

func LogM(mod string, lv Level, format string, a ...any) {
	msg := fmt.Sprintf(format, a...)
	line := fmt.Sprintf("%s [%s] %s %s", time.Now().Format("15:04:05"), mod, lv.emoji(), msg)
	if lv == LDebug && !verbose {
		return
	}
	if lv == LErr {
		fmt.Fprintln(os.Stderr, line)
		return
	}
	fmt.Println(line)
}

func Debugf(mod, format string, a ...any) { LogM(mod, LDebug, format, a...) }
func Infof(mod, format string, a ...any)  { LogM(mod, LInfo, format, a...) }
func Okf(mod, format string, a ...any)    { LogM(mod, LOk, format, a...) }
func Warnf(mod, format string, a ...any)  { LogM(mod, LWarn, format, a...) }
func Errf(mod, format string, a ...any)   { LogM(mod, LErr, format, a...) }
func Startf(mod, format string, a ...any) { LogM(mod, LStart, format, a...) }
func Waitf(mod, format string, a ...any)  { LogM(mod, LWait, format, a...) }

// HR: 分隔线（阶段性小结用）
func HR(title string) {
	bar := strings.Repeat("─", 46)
	if title == "" {
		fmt.Println(bar)
		return
	}
	fmt.Println(bar + "\n  「" + title + "」\n" + bar)
}
