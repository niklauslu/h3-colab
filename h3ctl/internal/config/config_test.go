package config

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	runtimeassets "github.com/niklauslu/h3-colab/runtime"
)

func TestResolveOutputDirPriority(t *testing.T) {
	tmpHome := t.TempDir()
	t.Setenv("HOME", tmpHome)
	t.Setenv("H3CTL_OUTPUT_DIR", "")

	// 1. Default -> ~/.h3ctl/outputs
	wantDefault := filepath.Join(tmpHome, ".h3ctl", "outputs")
	if got, src := ResolveOutputDir(""); got != wantDefault || src != "default" {
		t.Fatalf("default: got (%q, %q), want (%q, default)", got, src, wantDefault)
	}

	// 2. config.json overrides default
	cfgOut := filepath.Join(tmpHome, "custom-out")
	if err := Save(H3Config{OutputDir: cfgOut}); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if got, src := ResolveOutputDir(""); got != cfgOut || src != "config.json" {
		t.Fatalf("config: got (%q, %q), want (%q, config.json)", got, src, cfgOut)
	}

	// 3. Env overrides config.json
	t.Setenv("H3CTL_OUTPUT_DIR", "~/env-out")
	wantEnv := filepath.Join(tmpHome, "env-out")
	if got, src := ResolveOutputDir(""); got != wantEnv || src != "env:H3CTL_OUTPUT_DIR" {
		t.Fatalf("env: got (%q, %q), want (%q, env:H3CTL_OUTPUT_DIR)", got, src, wantEnv)
	}

	// 4. --out flag overrides env
	flagOut := filepath.Join(tmpHome, "flag-out")
	if got, src := ResolveOutputDir(flagOut); got != flagOut || src != "--out" {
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
	if got, src := ResolveOutputDir(""); got != target || src != "config.json" {
		t.Fatalf("after set: got (%q, %q), want (%q, config.json)", got, src, target)
	}
	if err := cmdConfigUnset([]string{"output_dir"}); err != nil {
		t.Fatalf("cmdConfigUnset: %v", err)
	}
	wantDefault := filepath.Join(tmpHome, ".h3ctl", "outputs")
	if got, src := ResolveOutputDir(""); got != wantDefault || src != "default" {
		t.Fatalf("after unset: got (%q, %q), want (%q, default)", got, src, wantDefault)
	}
}

func TestEmbeddedRuntimePayloads(t *testing.T) {
	t.Setenv("H3CTL_RUNTIME_DIR", "")

	required := []string{
		"colab/bootstrap_h3.py",
		"colab/h3api.py",
		"colab/vsr_engine.py",
		"colab/avatar_engine.py",
		"kaggle/engine/run_h3_batch.py",
		"kaggle/engine/run_infinitetalk.py",
		"kaggle/notebook/step1_download.py",
		"kaggle/notebook/step2_batch.py",
		"kaggle/notebook/step1_infinitetalk.py",
		"kaggle/notebook/step2_infinitetalk.py",
		"workflows/zimage_t2i_api.json",
		"workflows/qwen21t_t2i_api.json",
		"workflows/qwen21t_edit_api.json",
		"workflows/pika_ref2v_api.json",
	}
	for _, rel := range required {
		b, src, err := ReadRuntimeFile(rel)
		if err != nil {
			t.Errorf("ReadRuntimeFile(%q): %v", rel, err)
			continue
		}
		if src != "embedded" || len(b) == 0 {
			t.Errorf("ReadRuntimeFile(%q): got src=%q len=%d, want embedded non-empty", rel, src, len(b))
		}
	}

	wfs, err := ListRuntimeFiles("workflows/*_api.json")
	if err != nil || len(wfs) != 13 {
		t.Fatalf("ListRuntimeFiles(workflows/*_api.json): got %d (%v), want 13", len(wfs), err)
	}

	// Security check: secrets must never be embedded in runtimeassets.FS
	if _, err := fs.Stat(runtimeassets.FS, "colab/hf_token.txt"); err == nil {
		t.Fatal("security violation: colab/hf_token.txt must never be embedded")
	}
}

func TestRuntimeOverrideAndMaterialize(t *testing.T) {
	// Embedded materialization writes temp file and cleans it up
	t.Setenv("H3CTL_RUNTIME_DIR", "")
	p, cleanup, err := MaterializeRuntimeFile("colab/vsr_engine.py")
	if err != nil {
		t.Fatalf("MaterializeRuntimeFile embedded: %v", err)
	}
	if _, err := os.Stat(p); err != nil {
		t.Fatalf("materialized file missing: %v", err)
	}
	cleanup()
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Fatalf("cleanup did not remove temp file %s", p)
	}

	// H3CTL_RUNTIME_DIR overrides embedded file
	ov := t.TempDir()
	ovFile := filepath.Join(ov, "colab", "vsr_engine.py")
	if err := os.MkdirAll(filepath.Dir(ovFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ovFile, []byte("# override marker\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("H3CTL_RUNTIME_DIR", ov)

	b, src, err := ReadRuntimeFile("colab/vsr_engine.py")
	if err != nil {
		t.Fatalf("ReadRuntimeFile override: %v", err)
	}
	if !strings.HasPrefix(src, "override:") || string(b) != "# override marker\n" {
		t.Fatalf("override failed: src=%q content=%q", src, string(b))
	}
	mp, mcleanup, err := MaterializeRuntimeFile("colab/vsr_engine.py")
	if err != nil || mp != ovFile {
		t.Fatalf("MaterializeRuntimeFile override: got (%q, %v), want %q", mp, err, ovFile)
	}
	mcleanup()
	if _, err := os.Stat(ovFile); err != nil {
		t.Fatalf("override cleanup must not delete user file: %v", err)
	}
}
