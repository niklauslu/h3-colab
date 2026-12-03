package colab

// up / status / down —— 开站全流程, 分步骤计时:
//   预检 → 建 VM → 传引导 → 提交 setup → 轮询就绪(VM 日志增量直出) → 自动开隧道
// 每阶段耗时实时打印, 收官打印「启动分解」小结(数据回填 docs/data/test-log.md)。

import (
	"flag"
	"fmt"
	"strings"

	"github.com/niklauslu/h3-colab/h3ctl/internal/cliutil"
	"github.com/niklauslu/h3-colab/h3ctl/internal/config"
	"github.com/niklauslu/h3-colab/h3ctl/internal/logx"
	"github.com/niklauslu/h3-colab/h3ctl/internal/stations"
)

func CmdUp(args []string) error {
	fs := flag.NewFlagSet("up", flag.ExitOnError)
	machine := fs.String("machine", "", "覆盖站点矩阵默认机型")
	highMem := fs.Bool("high-mem", false, "A100 High-RAM(8.88 CU/h, 费 39%)")
	force := fs.Bool("force", false, "放行本地机型错配(实验; VM gate 仍拦)")
	dryRun := fs.Bool("dry-run", false, "只做预检与计划, 不建 VM 不花钱")
	// 多会话并行: 第二台 VM 本地隧道端口错开(如 --port 8288 --comfy-port 8289)
	port := fs.Int("port", 8188, "本地隧道端口(契约外壳)")
	comfyPort := fs.Int("comfy-port", 8189, "本地隧道端口(ComfyUI)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if err := cliutil.GuardPositional(fs, 2); err != nil {
		return err
	}
	profile, err := cliutil.FirstArg(fs, "档案名 (h3ctl stations 可查)")
	if err != nil {
		return err
	}
	st, ok := stations.Find(profile)
	if !ok {
		return fmt.Errorf("未知档案 %s (h3ctl stations 可查)", profile)
	}
	session := "h3"
	if fs.NArg() > 1 {
		session = fs.Args()[1]
	}
	if err := cliutil.ValidSession(session); err != nil {
		return err
	}
	m := st.Machine
	if *machine != "" {
		m = *machine
	}
	logx.Startf("预检", "站点=%s 档案=%s(%s) 机型=%s [糖: vm+load]", session, profile, st.Kind, m)
	if err := stations.PreflightMachine(st, m, *force); err != nil {
		return err
	}
	if *dryRun {
		logx.Okf("预检", "dry-run 计划: ①vm(裸, %s) → ②load %s(增量) → 就绪 — 未创建资源", m, profile)
		return nil
	}
	// 层1: 裸 VM → 层2: 按需挂载(全部日志/计时由两层自打)
	if err := vmUp(session, m, *highMem, false, *port, *comfyPort); err != nil {
		return err
	}
	return loadProfile(session, profile)
}

// summarizeStatus: 从 status 输出里抽一行最有信息量的进度
func summarizeStatus(out string) string {
	for _, key := range []string{"READY-CHECK", "SETUP FAILED", "shell: phase=", "weights]", "install]", "comfy:", "setup:"} {
		for _, ln := range strings.Split(out, "\n") {
			if strings.Contains(ln, key) {
				return strings.TrimSpace(ln)
			}
		}
	}
	return ""
}

func CmdStatus(args []string) error {
	fs := flag.NewFlagSet("status", flag.ExitOnError)
	if err := fs.Parse(args); err != nil {
		return err
	}
	if err := cliutil.GuardPositional(fs, 1); err != nil {
		return err
	}
	session := "h3"
	if fs.NArg() > 0 {
		session = fs.Args()[0]
	}
	if err := cliutil.ValidSession(session); err != nil {
		return err
	}
	out, err := colabExec(session, statusPy)
	if err != nil {
		return fmt.Errorf("exec 失败(会话在?): %s | %s", err, strings.TrimSpace(out))
	}
	fmt.Print(out)
	if t := ReadTunnel(session); t != nil {
		fmt.Printf("tunnel: UP pid=%d port=%d (since %s)\n", t.PID, t.Port, t.Started)
	} else {
		fmt.Println("tunnel: 无 (h3ctl tunnel " + session + " 开启)")
	}
	return nil
}

func CmdDown(args []string) error {
	fs := flag.NewFlagSet("down", flag.ExitOnError)
	if err := fs.Parse(args); err != nil {
		return err
	}
	if err := cliutil.GuardPositional(fs, 1); err != nil {
		return err
	}
	session := "h3"
	if fs.NArg() > 0 {
		session = fs.Args()[0]
	}
	if err := cliutil.ValidSession(session); err != nil {
		return err
	}
	if stopTunnel(session) {
		logx.Okf("隧道", "已停")
	}
	logx.Startf("VM", "释放 runtime %s …", session)
	out, err := colabOut("stop", "-s", session)
	if err != nil && !strings.Contains(strings.ToLower(out), "not found") {
		return fmt.Errorf("释放 runtime: %s | %s", err, strings.TrimSpace(out))
	}
	logx.Okf("VM", "已释放(VM 盘权重随会话销毁; 产出已即时下载到 %s)", config.OutputRoot(""))
	return nil
}
