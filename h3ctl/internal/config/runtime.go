package config

// runtime.go — 远端运行时资产访问层(内嵌 go:embed + 开发者 H3CTL_RUNTIME_DIR 覆盖)。
//
// 默认直接读取编进二进制的 runtimeassets.FS, 使 h3ctl 在任意机器/任意目录
// 均可独立运行(无需克隆仓库); 开发者调试修改本地 .py/.json 时可设
// H3CTL_RUNTIME_DIR=/path/to/runtime 覆盖读取。

import (
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	runtimeassets "github.com/niklauslu/h3-colab/runtime"
)

func runtimeOverrideDir() string {
	return ExpandPath(os.Getenv("H3CTL_RUNTIME_DIR"))
}

// ReadRuntimeFile — 按相对路径读取远端资产(如 "kaggle/engine/run_h3_batch.py"、"workflows/zimage_t2i_api.json")。
// 优先从 H3CTL_RUNTIME_DIR 覆盖目录读取，否则读取内嵌 runtimeassets.FS。
func ReadRuntimeFile(rel string) ([]byte, string, error) {
	cleanRel := strings.TrimPrefix(path.Clean("/"+filepath.ToSlash(rel)), "/")
	if ov := runtimeOverrideDir(); ov != "" {
		diskPath := filepath.Join(ov, filepath.FromSlash(cleanRel))
		if b, err := os.ReadFile(diskPath); err == nil {
			return b, "override:" + diskPath, nil
		}
	}
	b, err := fs.ReadFile(runtimeassets.FS, cleanRel)
	if err != nil {
		return nil, "", fmt.Errorf("运行时资产缺失 %s: %w", cleanRel, err)
	}
	return b, "embedded", nil
}

// ListRuntimeFiles — 按 glob 列出资产相对路径(如 "workflows/*_api.json")。
// 当设置 H3CTL_RUNTIME_DIR 且该目录下存在匹配文件时返回覆盖目录结果，否则列内嵌资产。
func ListRuntimeFiles(pattern string) ([]string, error) {
	cleanPat := strings.TrimPrefix(path.Clean("/"+filepath.ToSlash(pattern)), "/")
	if ov := runtimeOverrideDir(); ov != "" {
		diskPat := filepath.Join(ov, filepath.FromSlash(cleanPat))
		if matches, err := filepath.Glob(diskPat); err == nil && len(matches) > 0 {
			out := make([]string, 0, len(matches))
			for _, m := range matches {
				if rel, err := filepath.Rel(ov, m); err == nil {
					out = append(out, filepath.ToSlash(rel))
				}
			}
			sort.Strings(out)
			return out, nil
		}
	}
	matches, err := fs.Glob(runtimeassets.FS, cleanPat)
	if err != nil {
		return nil, err
	}
	sort.Strings(matches)
	return matches, nil
}

// MaterializeRuntimeFile — 为需要本地文件路径的外部 CLI(如 colab upload)提供实体文件路径。
// 若命中 H3CTL_RUNTIME_DIR 覆盖文件则直接返回其路径；否则把内嵌字节写入临时文件并在 cleanup 删除。
func MaterializeRuntimeFile(rel string) (string, func(), error) {
	cleanRel := strings.TrimPrefix(path.Clean("/"+filepath.ToSlash(rel)), "/")
	if ov := runtimeOverrideDir(); ov != "" {
		diskPath := filepath.Join(ov, filepath.FromSlash(cleanRel))
		if fi, err := os.Stat(diskPath); err == nil && !fi.IsDir() {
			return diskPath, func() {}, nil
		}
	}
	b, err := fs.ReadFile(runtimeassets.FS, cleanRel)
	if err != nil {
		return "", func() {}, fmt.Errorf("运行时资产缺失 %s: %w", cleanRel, err)
	}
	tmp, err := os.CreateTemp("", "h3rt-*-"+path.Base(cleanRel))
	if err != nil {
		return "", func() {}, err
	}
	name := tmp.Name()
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		os.Remove(name)
		return "", func() {}, err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(name)
		return "", func() {}, err
	}
	return name, func() { os.Remove(name) }, nil
}

// FindHFToken — 定位可选的本地 HF token 文件(绝不内嵌进二进制)。
// 优先级: ~/.h3ctl/hf_token.txt > $H3CTL_RUNTIME_DIR/colab/hf_token.txt > ./runtime/colab/hf_token.txt > ./colab/hf_token.txt
func FindHFToken() string {
	candidates := []string{
		filepath.Join(H3ctlDir(), "hf_token.txt"),
	}
	if ov := runtimeOverrideDir(); ov != "" {
		candidates = append(candidates, filepath.Join(ov, "colab", "hf_token.txt"))
	}
	if wd, err := os.Getwd(); err == nil && wd != "" {
		candidates = append(candidates,
			filepath.Join(wd, "runtime", "colab", "hf_token.txt"),
			filepath.Join(wd, "colab", "hf_token.txt"),
		)
	}
	for _, p := range candidates {
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
			return p
		}
	}
	return ""
}
