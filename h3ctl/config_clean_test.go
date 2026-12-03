package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestResolveOutputDirPriority(t *testing.T) {
	tmpHome := t.TempDir()
	t.Setenv("HOME", tmpHome)
	t.Setenv("H3CTL_OUTPUT_DIR", "")

	// 1. Default -> ~/.h3ctl/outputs
	wantDefault := filepath.Join(tmpHome, ".h3ctl", "outputs")
	if got, src := resolveOutputDir(""); got != wantDefault || src != "default" {
		t.Fatalf("default: got (%q, %q), want (%q, default)", got, src, wantDefault)
	}

	// 2. config.json overrides default
	cfgOut := filepath.Join(tmpHome, "custom-out")
	if err := saveConfig(H3Config{OutputDir: cfgOut}); err != nil {
		t.Fatalf("saveConfig: %v", err)
	}
	if got, src := resolveOutputDir(""); got != cfgOut || src != "config.json" {
		t.Fatalf("config: got (%q, %q), want (%q, config.json)", got, src, cfgOut)
	}

	// 3. Env overrides config.json
	envOut := "~/env-out"
	t.Setenv("H3CTL_OUTPUT_DIR", envOut)
	wantEnv := filepath.Join(tmpHome, "env-out")
	if got, src := resolveOutputDir(""); got != wantEnv || src != "env:H3CTL_OUTPUT_DIR" {
		t.Fatalf("env: got (%q, %q), want (%q, env:H3CTL_OUTPUT_DIR)", got, src, wantEnv)
	}

	// 4. --out flag overrides env
	flagOut := filepath.Join(tmpHome, "flag-out")
	if got, src := resolveOutputDir(flagOut); got != flagOut || src != "--out" {
		t.Fatalf("flag: got (%q, %q), want (%q, --out)", got, src, flagOut)
	}
}

func TestConfigSetAndUnset(t *testing.T) {
	tmpHome := t.TempDir()
	t.Setenv("HOME", tmpHome)
	t.Setenv("H3CTL_OUTPUT_DIR", "")

	target := filepath.Join(tmpHome, "my-outputs")
	if err := cmdConfigSet([]string{"output_dir", target}); err != nil {
		t.Fatalf("cmdConfigSet: %v", err)
	}
	if got, src := resolveOutputDir(""); got != target || src != "config.json" {
		t.Fatalf("after set: got (%q, %q), want (%q, config.json)", got, src, target)
	}
	if err := cmdConfigUnset([]string{"output_dir"}); err != nil {
		t.Fatalf("cmdConfigUnset: %v", err)
	}
	wantDefault := filepath.Join(tmpHome, ".h3ctl", "outputs")
	if got, src := resolveOutputDir(""); got != wantDefault || src != "default" {
		t.Fatalf("after unset: got (%q, %q), want (%q, default)", got, src, wantDefault)
	}
}

func TestParseCleanDuration(t *testing.T) {
	d, err := parseCleanDuration("7d")
	if err != nil || d != 7*24*time.Hour {
		t.Fatalf("7d: got (%v, %v)", d, err)
	}
	d, err = parseCleanDuration("24h")
	if err != nil || d != 24*time.Hour {
		t.Fatalf("24h: got (%v, %v)", d, err)
	}
	if _, err := parseCleanDuration("0d"); err == nil {
		t.Fatalf("expected error for 0d")
	}
	if _, err := parseCleanDuration("abc"); err == nil {
		t.Fatalf("expected error for abc")
	}
}

func TestGuardSafeCleanDir(t *testing.T) {
	tmpHome := t.TempDir()
	t.Setenv("HOME", tmpHome)

	for _, bad := range []string{
		"/",
		tmpHome,
		filepath.Join(tmpHome, "Downloads"),
		filepath.Join(tmpHome, ".h3ctl"),
	} {
		if err := guardSafeCleanDir(bad); err == nil {
			t.Errorf("expected guard to reject %q", bad)
		}
	}

	gitRepo := filepath.Join(tmpHome, "repo")
	if err := os.MkdirAll(filepath.Join(gitRepo, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := guardSafeCleanDir(gitRepo); err == nil {
		t.Errorf("expected guard to reject git repo %q", gitRepo)
	}

	if err := guardSafeCleanDir(filepath.Join(tmpHome, ".h3ctl", "outputs")); err != nil {
		t.Errorf("expected guard to allow default outputs dir: %v", err)
	}
}

func TestCleanDirectoryOlderThanAndDryRun(t *testing.T) {
	dir := t.TempDir()
	oldDir := filepath.Join(dir, "old_job")
	newDir := filepath.Join(dir, "new_job")
	os.MkdirAll(oldDir, 0o755)
	os.MkdirAll(newDir, 0o755)
	oldFile := filepath.Join(oldDir, "a.mp4")
	newFile := filepath.Join(newDir, "b.mp4")
	os.WriteFile(oldFile, make([]byte, 1024), 0o644)
	os.WriteFile(newFile, make([]byte, 2048), 0o644)

	oldTime := time.Now().Add(-10 * 24 * time.Hour)
	os.Chtimes(oldFile, oldTime, oldTime)
	os.Chtimes(oldDir, oldTime, oldTime)

	// dry-run should report 1 item without removing it
	n, sz, err := cleanDirectory("测试", dir, 7*24*time.Hour, true)
	if err != nil || n != 1 || sz != 1024 {
		t.Fatalf("dry-run: got (%d, %d, %v), want (1, 1024, nil)", n, sz, err)
	}
	if _, err := os.Stat(oldDir); err != nil {
		t.Fatalf("dry-run should not remove oldDir: %v", err)
	}

	// actual clean should remove oldDir and keep newDir
	n, sz, err = cleanDirectory("测试", dir, 7*24*time.Hour, false)
	if err != nil || n != 1 || sz != 1024 {
		t.Fatalf("clean: got (%d, %d, %v), want (1, 1024, nil)", n, sz, err)
	}
	if _, err := os.Stat(oldDir); !os.IsNotExist(err) {
		t.Fatalf("expected oldDir removed")
	}
	if _, err := os.Stat(newDir); err != nil {
		t.Fatalf("expected newDir preserved: %v", err)
	}
}
