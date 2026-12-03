package config

import (
	"os"
	"path/filepath"
	"testing"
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

func TestProjRootAndRuntimePayloads(t *testing.T) {
	root := ProjRoot()
	required := [][]string{
		{"colab", "bootstrap_h3.py"},
		{"colab", "h3api.py"},
		{"colab", "vsr_engine.py"},
		{"kaggle", "engine", "run_h3_batch.py"},
		{"kaggle", "notebook", "step1_download.py"},
		{"kaggle", "notebook", "step2_batch.py"},
		{"workflows", "zimage_t2i_api.json"},
		{"workflows", "qwen21t_t2i_api.json"},
		{"workflows", "qwen21t_edit_api.json"},
		{"workflows", "pika_ref2v_api.json"},
	}
	for _, parts := range required {
		p := RuntimePath(root, parts...)
		if _, err := os.Stat(p); err != nil {
			t.Errorf("missing runtime payload %v at %q: %v", parts, p, err)
		}
	}
}
