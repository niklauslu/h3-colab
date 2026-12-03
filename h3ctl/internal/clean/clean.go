package clean

// clean — h3ctl clean 清理已取走的落地产物与看板预览缓存。
//
// 安全原则:
//   - 无目标参数时只展示各目录体积概览, 不删除任何文件
//   - 显式传 --outputs / --preview / --all 才执行清理
//   - 支持 --older-than 7d / 24h 与 --dry-run 预览
//   - 对 output_dir 做敏感目录保护(/、$HOME、含 .git 的仓库等拒绝清理)

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/niklauslu/h3-colab/h3ctl/internal/cliutil"
	"github.com/niklauslu/h3-colab/h3ctl/internal/config"
	"github.com/niklauslu/h3-colab/h3ctl/internal/logx"
)

const cleanMod = "清理"

const cleanUsage = `用法: h3ctl clean [选项]

  无目标参数时仅展示产物目录与看板预览缓存的当前占用, 不删除任何文件。

  --outputs              清理统一产物目录(h3ctl config get output_dir, 默认 ~/.h3ctl/outputs)
  --preview              清理看板预览缓存(~/.h3ctl/dashboard_preview, 不影响 run 历史记录)
  --all                  同时清理 --outputs 与 --preview
  --older-than <时长>    仅清理修改时间早于该时长的条目(如 7d / 24h / 30m; 缺省清理全部)
  --dry-run              只列出将删除的条目与预计释放空间, 不实际删除
`

func CmdClean(args []string) error {
	fs := flag.NewFlagSet("clean", flag.ExitOnError)
	fs.Usage = func() { fmt.Fprint(os.Stderr, cleanUsage) }
	cleanOut := fs.Bool("outputs", false, "清理统一产物目录")
	cleanPrev := fs.Bool("preview", false, "清理看板预览缓存")
	cleanAll := fs.Bool("all", false, "同时清理产物目录与预览缓存")
	olderStr := fs.String("older-than", "", "仅清理修改时间早于该时长的条目(如 7d / 24h)")
	dryRun := fs.Bool("dry-run", false, "只预览不删除")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if err := cliutil.GuardPositional(fs, 0); err != nil {
		return err
	}

	var olderThan time.Duration
	if strings.TrimSpace(*olderStr) != "" {
		d, err := parseCleanDuration(*olderStr)
		if err != nil {
			return err
		}
		olderThan = d
	}

	outDir, outSrc := config.ResolveOutputDir("")
	prevDir := config.PreviewRoot()

	if !*cleanOut && !*cleanPrev && !*cleanAll {
		logx.HR("空间占用概览(未传清理目标, 仅展示)")
		printDirSummary("产物目录", outDir, fmt.Sprintf("来源: %s", outSrc))
		printDirSummary("预览缓存", prevDir, "看板抽帧/视频缓存, 删除不影响历史记录")
		fmt.Println("\n清理示例:")
		fmt.Println("  h3ctl clean --outputs --dry-run")
		fmt.Println("  h3ctl clean --outputs --older-than 7d")
		fmt.Println("  h3ctl clean --preview")
		fmt.Println("  h3ctl clean --all")
		return nil
	}

	doOut := *cleanOut || *cleanAll
	doPrev := *cleanPrev || *cleanAll

	var totalCount int
	var totalBytes int64

	if doOut {
		if err := guardSafeCleanDir(outDir); err != nil {
			return err
		}
		n, sz, err := cleanDirectory("产物目录", outDir, olderThan, *dryRun)
		if err != nil {
			return err
		}
		totalCount += n
		totalBytes += sz
	}
	if doPrev {
		if err := guardSafeCleanDir(prevDir); err != nil {
			return err
		}
		n, sz, err := cleanDirectory("预览缓存", prevDir, olderThan, *dryRun)
		if err != nil {
			return err
		}
		totalCount += n
		totalBytes += sz
	}

	if *dryRun {
		logx.Infof(cleanMod, "dry-run 汇总: 预计清理 %d 项, 释放 %s", totalCount, humanBytes(totalBytes))
	} else {
		logx.Okf(cleanMod, "清理完成: 共删除 %d 项, 释放 %s", totalCount, humanBytes(totalBytes))
	}
	return nil
}

// parseCleanDuration — 支持 "7d" / "1.5d" 以及 Go 标准 duration ("24h" / "30m")
func parseCleanDuration(raw string) (time.Duration, error) {
	s := strings.TrimSpace(strings.ToLower(raw))
	if strings.HasSuffix(s, "d") {
		num := strings.TrimSuffix(s, "d")
		days, err := strconv.ParseFloat(num, 64)
		if err != nil || days <= 0 {
			return 0, fmt.Errorf("无效 --older-than %q (示例: 7d, 24h, 30m)", raw)
		}
		return time.Duration(days * float64(24*time.Hour)), nil
	}
	d, err := time.ParseDuration(s)
	if err != nil || d <= 0 {
		return 0, fmt.Errorf("无效 --older-than %q (示例: 7d, 24h, 30m)", raw)
	}
	return d, nil
}

// guardSafeCleanDir — 防止把敏感目录或 git 仓库配成 output_dir 后被 clean 误删
func guardSafeCleanDir(dir string) error {
	abs, err := filepath.Abs(config.ExpandPath(dir))
	if err != nil {
		return err
	}
	abs = filepath.Clean(abs)
	if abs == string(filepath.Separator) || abs == "." {
		return fmt.Errorf("安全拦截: 拒绝清理目录 %s", abs)
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		home = filepath.Clean(home)
		protected := []string{
			home,
			filepath.Join(home, "Desktop"),
			filepath.Join(home, "Documents"),
			filepath.Join(home, "Downloads"),
			config.H3ctlDir(),
		}
		for _, p := range protected {
			if abs == p {
				return fmt.Errorf("安全拦截: 拒绝直接清理受保护目录 %s (请使用专用子目录)", abs)
			}
		}
	}
	if _, err := os.Stat(filepath.Join(abs, ".git")); err == nil {
		return fmt.Errorf("安全拦截: %s 是 Git 仓库根目录, 拒绝清理", abs)
	}
	return nil
}

func printDirSummary(label, dir, note string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			fmt.Printf("  %-8s %s  (不存在, 0 B)  [%s]\n", label+":", dir, note)
			return
		}
		fmt.Printf("  %-8s %s  (读取失败: %v)\n", label+":", dir, err)
		return
	}
	var sz int64
	var count int
	for _, e := range entries {
		if e.Name() == ".DS_Store" {
			continue
		}
		count++
		sz += pathSize(filepath.Join(dir, e.Name()))
	}
	fmt.Printf("  %-8s %s  (%d 项, %s)  [%s]\n", label+":", dir, count, humanBytes(sz), note)
}

func cleanDirectory(label, dir string, olderThan time.Duration, dryRun bool) (int, int64, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			logx.Infof(cleanMod, "%s 不存在, 跳过: %s", label, dir)
			return 0, 0, nil
		}
		return 0, 0, fmt.Errorf("读取 %s 失败: %w", dir, err)
	}
	cutoff := time.Now().Add(-olderThan)
	var removedCount int
	var removedBytes int64
	var skippedNew int
	for _, e := range entries {
		full := filepath.Join(dir, e.Name())
		mtime := latestModTime(full)
		if olderThan > 0 && !mtime.IsZero() && mtime.After(cutoff) {
			skippedNew++
			continue
		}
		sz := pathSize(full)
		if dryRun {
			logx.Infof(cleanMod, "[dry-run] 将删除 %s/%s (%s, 更新于 %s)", label, e.Name(), humanBytes(sz), mtime.Format("2006-01-02 15:04"))
		} else {
			if err := os.RemoveAll(full); err != nil {
				return removedCount, removedBytes, fmt.Errorf("删除 %s 失败: %w", full, err)
			}
			logx.Infof(cleanMod, "已删除 %s/%s (%s)", label, e.Name(), humanBytes(sz))
		}
		removedCount++
		removedBytes += sz
	}
	if removedCount == 0 {
		if skippedNew > 0 {
			logx.Infof(cleanMod, "%s 无满足条件的旧条目(%d 项未超过保留期)", label, skippedNew)
		} else {
			logx.Infof(cleanMod, "%s 已为空: %s", label, dir)
		}
	}
	return removedCount, removedBytes, nil
}

func pathSize(p string) int64 {
	var total int64
	filepath.Walk(p, func(_ string, fi os.FileInfo, err error) error {
		if err == nil && !fi.IsDir() {
			total += fi.Size()
		}
		return nil
	})
	return total
}

func latestModTime(p string) time.Time {
	var latest time.Time
	filepath.Walk(p, func(_ string, fi os.FileInfo, err error) error {
		if err == nil && fi.ModTime().After(latest) {
			latest = fi.ModTime()
		}
		return nil
	})
	return latest
}

func humanBytes(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.2f GB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.1f KB", float64(n)/(1<<10))
	default:
		return fmt.Sprintf("%d B", n)
	}
}
