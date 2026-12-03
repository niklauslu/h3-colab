package cliutil

// cliutil — CLI 通用参数校验、二进制检查与输出裁剪辅助。

import (
	"flag"
	"fmt"
	"os/exec"
	"strings"
)

// StrSlice — 可重复传入的 string flag（实现 flag.Value）
type StrSlice []string

func (s *StrSlice) String() string { return strings.Join(*s, " ") }
func (s *StrSlice) Set(v string) error {
	*s = append(*s, v)
	return nil
}

// Truncate — 截断长字节切片为最多 200 字节字符串
func Truncate(b []byte) string {
	s := string(b)
	if len(s) > 200 {
		s = s[:200] + "…"
	}
	return s
}

// LastLine — 长输出取最后非空行（报错时避免贴完整 traceback）
func LastLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.LastIndex(s, "\n"); i >= 0 {
		s = s[i+1:]
	}
	if len(s) > 200 {
		s = s[:200] + "…"
	}
	return s
}

// HasBinary — 依赖存在性检查（colab-cli / kaggle / ssh-keygen）
func HasBinary(name string) error {
	if _, err := exec.LookPath(name); err != nil {
		switch name {
		case "colab":
			return fmt.Errorf("未安装 google-colab-cli: uv tool install google-colab-cli")
		default:
			return fmt.Errorf("缺少 %s", name)
		}
	}
	return nil
}

// FirstArg — 从 flag.Args 里取第一个位置参数
func FirstArg(fs *flag.FlagSet, what string) (string, error) {
	rest := fs.Args()
	if len(rest) == 0 {
		return "", fmt.Errorf("缺少 %s", what)
	}
	return strings.TrimSpace(rest[0]), nil
}

// GuardPositional — flag 包在首个位置参数后停止解析；所有命令 Parse 后必须过这道闸
func GuardPositional(fs *flag.FlagSet, maxPos int) error {
	for _, a := range fs.Args() {
		if strings.HasPrefix(a, "-") {
			return fmt.Errorf("flag %q 放在了位置参数之后(flag 包停止解析) — "+
				"所有 flag 必须在最前: 例 h3ctl up --machine L4 <档案>", a)
		}
	}
	if len(fs.Args()) > maxPos {
		return fmt.Errorf("多余的位置参数: %v", fs.Args()[maxPos:])
	}
	return nil
}

// ValidSession — 会话名 sanity（防把 flag/路径当会话名传给 colab）
func ValidSession(s string) error {
	if s == "" {
		return fmt.Errorf("会话名为空")
	}
	if strings.HasPrefix(s, "-") {
		return fmt.Errorf("非法会话名 %q (以 - 开头)", s)
	}
	for _, r := range s {
		ok := r == '-' || r == '.' || r == '_' ||
			(r >= '0' && r <= '9') || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')
		if !ok {
			return fmt.Errorf("非法会话名 %q (含字符 %q)", s, r)
		}
	}
	return nil
}
