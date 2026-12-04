// h3ctl — H3 管线本地控制端
//
// 工程结构: cmd/h3ctl (CLI 入口) + internal/{logx,cliutil,jsonx,config,clean,stations,boardstate,colab,kaggle,dashboard}
// 纯 Go stdlib 零第三方依赖；运行时远端负载位于仓库 runtime/{colab,kaggle,workflows}。
package main

import (
	"fmt"
	"os"

	"github.com/niklauslu/h3-colab/h3ctl/internal/clean"
	"github.com/niklauslu/h3-colab/h3ctl/internal/colab"
	"github.com/niklauslu/h3-colab/h3ctl/internal/config"
	"github.com/niklauslu/h3-colab/h3ctl/internal/dashboard"
	"github.com/niklauslu/h3-colab/h3ctl/internal/kaggle"
	"github.com/niklauslu/h3-colab/h3ctl/internal/logx"
	"github.com/niklauslu/h3-colab/h3ctl/internal/stations"
)

const version = "0.3.10"

const usage = `h3ctl — H3 生产管线控制端 v` + version + `

  h3ctl stations                       站点矩阵(机型×档案)一览
  ── 三层架构: VM 独立 / 方案按需加载 / 生成独立 ──
  h3ctl vm --machine A100 <会话>       层1 裸 VM(建站+环境+服务, 不装权重)
  h3ctl load <档案> [会话]             层2 按需挂载(差异增量下载→重扫→换模板表)
  h3ctl loaded [会话]                  层2 盘上方案清单
  h3ctl up <档案> [会话]               糖 = vm + load 一键流
                                       例: h3ctl up h3omni h3ref
                                       ⚠ flag 必须放在位置参数之前(flag 包遇位置参数即停解析)
                                       选项: --machine A100 覆盖矩阵默认机型 | --high-mem
                                            --force 跳过本地机型预检(VM gate 仍会拦)
                                            --dry-run 只出计划不建资源
  h3ctl status [会话]                  站内状态(setup 进度/外壳 phase/队列)
  h3ctl tunnel [会话]                  前台开 SSH 隧道(Ctrl-C 断开; up 会自动后台开)
  h3ctl gen --mode t2v --prompt "…"    生成(经隧道): 支持 t2v/fl2v/ref2v/t2i/edit/avatar
                                       avatar: --ref 人像.jpg --audio 语音.mp3 [--profile havatar|longcat]
                                       (首用自动建 L4 站并加载权重；--dry-run 只出计划)
  h3ctl upscale --input X.mp4          视频超分(vsr站/SeedVR2, 自动回混音轨)
                                       [--resolution 1080] [--batch-size 17] [--model …]
                                       [--tiled] [--tile-size 512] [--tile-overlap 64] [--blocks 16]
  h3ctl switch <档案> [会话]           同 VM 热切换权重档案(免重建, 共享 TE/VAE 不重拉)
  h3ctl down [会话]                    收工: 停隧道 + 释放 runtime
  h3ctl logs -n 30 [会话]              VM 侧日志直出(setup|comfy|api|err|daemon|all)
  h3ctl kaggle <子命令>                Kaggle T4×2 批处理线(gen/image/avatar/upscale/status/logs/output/quota/list)
                                       --follow 持续跟踪; h3ctl -v <命令> 开 DEBUG
  h3ctl dashboard [--port 18080]       本地 Web 实时看板(Kaggle 批处理线 + Colab VM 线, 只读)
                                       [--jobs X.json] 显式盯某清单 | --slug 盯某 kernel | --no-open
  h3ctl config [show|get|set|unset]    配置管理(如 output_dir 统一产物目录, 默认 ~/.h3ctl/outputs)
  h3ctl clean [--outputs|--preview]    清理已取走的产物目录与看板预览缓存(无参仅看占用, 支持 --older-than/--dry-run)
  ※ 控制台已由 ComfyUI 原生界面透传替代: 隧道自带 http://127.0.0.1:8189
  h3ctl version                        版本
`

func main() {
	logx.InitVerbose() // 全局 -v/--verbose: 开 DEBUG 日志(并从 args 剥离)
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(1)
	}
	rest := os.Args[2:]
	var err error
	switch os.Args[1] {
	case "stations":
		err = stations.CmdStations(rest)
	case "up":
		err = colab.CmdUp(rest)
	case "status":
		err = colab.CmdStatus(rest)
	case "tunnel":
		err = colab.CmdTunnel(rest)
	case "gen":
		err = colab.CmdGen(rest)
	case "upscale":
		err = colab.CmdUpscale(rest)
	case "down":
		err = colab.CmdDown(rest)
	case "switch":
		err = colab.CmdSwitch(rest)
	case "vm":
		err = colab.CmdVm(rest)
	case "load":
		err = colab.CmdLoad(rest)
	case "loaded":
		err = colab.CmdLoaded(rest)
	case "kaggle":
		err = kaggle.CmdKaggle(rest)
	case "logs":
		err = colab.CmdLogs(rest)
	case "dashboard":
		err = dashboard.CmdDashboard(rest, version)
	case "config":
		err = config.CmdConfig(rest)
	case "clean":
		err = clean.CmdClean(rest)
	case "version", "-v", "--version":
		fmt.Println("h3ctl", version)
	case "help", "-h", "--help":
		fmt.Print(usage)
	default:
		fmt.Fprintf(os.Stderr, "未知命令: %s\n\n%s", os.Args[1], usage)
		os.Exit(1)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "✗", err)
		os.Exit(1)
	}
}
