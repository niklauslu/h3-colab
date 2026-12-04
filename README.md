# MiniMax H3 Colab/Kaggle Production Pipeline

[中文文档](README.zh-CN.md) · [Capabilities](docs/CAPABILITIES.md) · [Samples](samples/README.md)

Turn open-source **MiniMax H3** video generation, budget image generation, and **SeedVR2** video super-resolution into a local-first production line across **Google Colab** and **Kaggle (free weekly T4×2 quota)** — driven by one zero-dependency Go CLI (`h3ctl`) with an embedded web dashboard.

![license](https://img.shields.io/badge/license-Apache--2.0-green) ![platform](https://img.shields.io/badge/platform-Google%20Colab%20%7C%20Kaggle-lightgrey) ![stack](https://img.shields.io/badge/stack-Go%20%2B%20Vite%2FVue%20%2B%20ComfyUI-orange)

| ![Live board — Kaggle batch progress](docs/assets/dashboard-main.png) | ![/history page](docs/assets/dashboard-history.png) |
|---|---|
| **Live board** — Kaggle hero card + shot grid, Colab sessions, event feed | **`/history`** — paginated past runs with expandable shot grids |

## Capability Matrix (Function × Platform)

| Function | Google Colab | Kaggle T4×2 (0 CU · 45 h/wk) |
|---|---|---|
| 🎬 **Video** | **A100**: `h3pika` ref2v workhorse (~107 s ⭐) · `h3turbo` fl2v 4-step (~92 s ⭐) · `h3omni` (~139 s); 9:16 up to 15 s on `17k+5` grid; **~¥0.2/clip (~1/12 API)**<br>Entry: `h3ctl up h3pika h3 && h3ctl gen --mode t2v\|fl2v\|ref2v …` | **Wan2GP H3** batch line: 480p–720p draft & volume clips at **0 CU** with per-clip Dataset push & auto-resume<br>Entry: `h3ctl kaggle gen --jobs tasks.json …` |
| 🖼️ **Image** | **`qwen21t` × L4** (~21 s, ~0.01 CU; CJK text / edit / RGBA / multi-ref) · **`zimage` × T4** (~53 s) · **`h3image` × A100** (~16 s edit); **multi-`--lora` + `--upscale 2x\|4x` + standalone 2× upscale (28 s)**<br>Entry: `h3ctl up qwen21t h3img && h3ctl gen --mode t2i\|edit\|iupscale …` | **Headless ComfyUI (0 CU)**: **`qwen21t` T4×2 split-VRAM** (**26 s/img ⭐** warm; CJK poster / native RGBA / single & multi-ref edit) · **`zimage`** (32 s single / ~25 s dual / 36–40 s LoRA); supports `--upscale 2x\|4x` & `--mode upscale`<br>Entry: `h3ctl kaggle image --profile qwen21t\|zimage …` |
| 🔍 **Upscale (VSR)** | **`vsr` × L4** (SeedVR2 3B FP8, **chosen primary**): 124f 2× full-clip **9m53s / CU≈0.52**, lossless audio remux; T4 fallback<br>Entry: `h3ctl upscale --input clip.mp4 --resolution 896 --batch-size 9 --tiled --tile-size 512 --blocks 16` | 🟡 Planned (not yet evaluated) |
| 🗣️ **Talking Avatar** | ⚠️ **L4 measured not production-ready**: `havatar` ~4h/clip no output; `longcat` produced a clip but ~1h/clip, first 93-frame window only (sample `samples/avatar/longcat_l4_probe.mp4`). Needs A100 for minute-level delivery (untested). Image + audio → lip-synced video<br>Entry: `h3ctl gen --mode avatar --ref person.jpg --audio speech.wav --seconds 12` | 🟢 **InfiniteTalk I2V** (WanGP headless + lightx2v 4-step, 0 CU): image + audio → lip-synced 480p (~40s max). Real test: 10s/48min/≈1.09h GPU, sample `samples/avatar/infinitetalk_kaggle_probe.mp4`; not minute-level production<br>Entry: `h3ctl kaggle avatar --ref person.jpg --audio speech.wav` |

> Full Colab station specs (VRAM floors, cold-start deltas, cost estimates): **[docs/CAPABILITIES.md](docs/CAPABILITIES.md)** or run `h3ctl stations`.

## Quick Start

```bash
# 0) One-time setup (single self-contained binary — no repo clone or Node.js required)
uv tool install google-colab-cli && export PATH="$HOME/.local/bin:$PATH"
colab status -s h3                       # first run triggers OAuth; check balance via `colab usage`
go install github.com/niklauslu/h3-colab/h3ctl/cmd/h3ctl@latest
# Optional — install the reusable Agent Skill into any workspace:
npx skills add niklauslu/h3-colab
# Or build from a local clone: make install

# 1) Bring up a station (bare VM + incremental HF weight load)
h3ctl up h3turbo h3

# 2) Generate / upscale (outputs land in ~/.h3ctl/outputs by default; customize via `h3ctl config`)
h3ctl gen --mode t2v --prompt "an orange cat running through snow, cinematic" --seed 42 --name demo
h3ctl upscale --input clip.mp4 --resolution 896 --batch-size 9 --tiled --tile-size 512 --blocks 16

# 3) Observe / clean / wrap up (VM teardown only on explicit command)
h3ctl dashboard                          # read-only local web UI (embedded Vite + Vue 3 + Tailwind)
h3ctl clean --outputs --older-than 7d    # clean staged downloads after archiving
h3ctl down h3
```

## Architecture

```text
go.mod     Root Go module (github.com/niklauslu/h3-colab) — enables `go install .../h3ctl/cmd/h3ctl`
h3ctl/     Go CLI control plane (cmd/h3ctl + internal/*, pure stdlib)
web/       Dashboard frontend (Vite + Vue 3 + Tailwind CSS → embedded into h3ctl/internal/dashboard/dist)
runtime/   Remote GPU payloads (colab/, kaggle/, workflows/) — embedded into h3ctl via runtime/embed.go
skills/    Open-source agent skill (skills/h3-colab/, Apache-2.0)
docs/      Guides, benchmarks, research, design prototypes
samples/   Curated measured outputs (video, image, Kaggle zimage + LoRA, VSR)
```

**Why Go locally + Python remotely?** Local orchestration (CLI, SSH tunnels, polling, config/clean, web server) runs as one zero-dependency Go binary, while remote GPU execution stays in Python to integrate natively with PyTorch/CUDA, ComfyUI, HuggingFace Hub, and Kaggle Jupyter kernels. Both `web/` static assets and `runtime/` Python/JSON payloads (~200 KB) are compiled into `h3ctl` via `go:embed`, so the binary runs standalone from any directory with zero external files. Developers iterating on `runtime/` can override at runtime with `H3CTL_RUNTIME_DIR=./runtime` (HF tokens are never embedded; put optional gated tokens in `~/.h3ctl/hf_token.txt`).

Core principles: fire-and-poll execution · direct HF CDN weights (no Drive/GCS) · `127.0.0.1` SSH tunnel only (zero public exposure) · hard machine×profile preflight gating · unified configurable output dir (`~/.h3ctl/outputs`) · explicit-only VM teardown.

## Documentation

| Entry | What's inside |
|---|---|
| [`docs/CAPABILITIES.md`](docs/CAPABILITIES.md) | Complete capability & 9-profile station matrix (single source of truth) |
| [`docs/guides/agent-manual.md`](docs/guides/agent-manual.md) | Quick command map, HTTP contract & troubleshooting |
| [`docs/guides/cookbook.md`](docs/guides/cookbook.md) | Full `h3ctl` command recipes (video, image, VSR, `config` / `clean`) |
| [`runtime/kaggle/README.md`](runtime/kaggle/README.md) | Kaggle T4×2 batch line (video + image + LoRA), `jobs.json` schema & pitfalls |
| [`skills/README.md`](skills/README.md) | Reusable Agent Skill (`npx skills add niklauslu/h3-colab`) |
| [`AGENTS.md`](AGENTS.md) | Engineering & contribution guidelines for coding agents |

📚 Full index (benchmarks, cost analysis, setup pitfalls, research): **[docs/README.md](docs/README.md)** · Changelog: **[docs/CHANGELOG.md](docs/CHANGELOG.md)** · Curated outputs: **[samples/README.md](samples/README.md)**.

## License

Apache-2.0 — see [LICENSE](LICENSE). Upstream model weights & component credits: [docs/data/credits.md](docs/data/credits.md).
