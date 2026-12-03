package colab

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseColabLoraSpec(t *testing.T) {
	// 1. HuggingFace 来源 + 自定义强度
	sp, err := parseColabLoraSpec("hf:tarn59/pixel_art_style_lora_z_image_turbo:pixel_art_style_z_image_turbo.safetensors@0.85", 0.8)
	if err != nil {
		t.Fatalf("hf parse failed: %v", err)
	}
	if sp.Kind != "hf" || sp.Repo != "tarn59/pixel_art_style_lora_z_image_turbo" || sp.File != "pixel_art_style_z_image_turbo.safetensors" || sp.Strength != 0.85 {
		t.Fatalf("unexpected hf spec: %+v", sp)
	}
	if !strings.HasSuffix(sp.Name, "__pixel_art_style_z_image_turbo.safetensors") {
		t.Fatalf("unexpected hf target name: %s", sp.Name)
	}

	// 2. HTTPS URL + 默认强度
	sp, err = parseColabLoraSpec("https://example.com/models/style_v2.safetensors", 0.8)
	if err != nil {
		t.Fatalf("url parse failed: %v", err)
	}
	if sp.Kind != "url" || sp.Strength != 0.8 || !strings.HasSuffix(sp.Name, "__style_v2.safetensors") {
		t.Fatalf("unexpected url spec: %+v", sp)
	}

	// 3. 本地文件 → 内容 SHA1 前 8 位命名
	tmp := t.TempDir()
	localPath := filepath.Join(tmp, "hero_char.safetensors")
	if err := os.WriteFile(localPath, []byte("mock-lora-bytes"), 0o644); err != nil {
		t.Fatal(err)
	}
	sp, err = parseColabLoraSpec(localPath+"@0.9", 0.8)
	if err != nil {
		t.Fatalf("local parse failed: %v", err)
	}
	if sp.Kind != "local" || sp.Strength != 0.9 || !strings.HasSuffix(sp.Name, "__hero_char.safetensors") {
		t.Fatalf("unexpected local spec: %+v", sp)
	}
	if len(strings.SplitN(sp.Name, "__", 2)[0]) != 8 {
		t.Fatalf("expected 8-char sha1 prefix, got %s", sp.Name)
	}

	// 4. 远端已有文件名
	sp, err = parseColabLoraSpec("existing_style.safetensors@0.7", 0.8)
	if err != nil {
		t.Fatalf("remote file parse failed: %v", err)
	}
	if sp.Kind != "file" || sp.Name != "existing_style.safetensors" || sp.Strength != 0.7 {
		t.Fatalf("unexpected remote file spec: %+v", sp)
	}

	// 5. Kaggle Dataset 语法在 Colab 应清晰报错
	if _, err := parseColabLoraSpec("ds:user/slug:hero.safetensors", 0.8); err == nil {
		t.Fatal("expected error for ds: syntax on Colab")
	}

	// 6. 不存在的本地路径应报错
	if _, err := parseColabLoraSpec("/nonexistent/path/missing.safetensors", 0.8); err == nil {
		t.Fatal("expected error for nonexistent local path")
	}
}

func TestParseImageUpscaleSpec(t *testing.T) {
	sc, cfg, err := parseImageUpscaleSpec("2x", "4x-UltraSharp")
	if err != nil || sc != 2 || cfg["repo"] != "Kim2091/UltraSharp" || cfg["name"] != "4x-UltraSharp.safetensors" {
		t.Fatalf("unexpected default 2x upscale: sc=%d cfg=%v err=%v", sc, cfg, err)
	}
	sc, cfg, err = parseImageUpscaleSpec("4x", "hf:Kim2091/UltraSharp:Interpolations/4x-UltraMix_Balanced.pth")
	if err != nil || sc != 4 || cfg["kind"] != "hf" || !strings.HasSuffix(cfg["name"], "__4x-UltraMix_Balanced.pth") {
		t.Fatalf("unexpected custom hf 4x upscale: sc=%d cfg=%v err=%v", sc, cfg, err)
	}
	if _, _, err := parseImageUpscaleSpec("3x", "4x-UltraSharp"); err == nil {
		t.Fatal("expected error for unsupported 3x scale")
	}
}
