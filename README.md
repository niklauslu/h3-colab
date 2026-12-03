# MiniMax H3 Colab/Kaggle Production Pipeline

![version](https://img.shields.io/badge/version-0.4.0-blue) ![license](https://img.shields.io/badge/license-Apache--2.0-green) ![platform](https://img.shields.io/badge/platform-Google%20Colab%20%7C%20Kaggle-lightgrey) ![deps](https://img.shields.io/badge/deps-stdlib--only%20%2B%20ComfyUI-orange)

**v0.4.0** (2026-12-03) · Changelog: [docs/CHANGELOG.md](docs/CHANGELOG.md) · 中文文档: [README.zh-CN.md](README.zh-CN.md)

Run the open-source **MiniMax H3** video/image generation models on Google Colab (A100) and
Kaggle (T4×2, free weekly quota) as a production line — one Go binary drives everything:
station bootstrap, on-demand weight loading, generation, batch jobs, and a live dashboard.

| | |
|---|---|
| 🎬 **Video** | t2v / fl2v / ref2v, hot runs **~100 s/clip**, portrait 9:16 up to 15 s on the official frame grid |
| 🖼️ **Image** | t2i / edit / multi-ref compositing / RGBA cutout / CJK text, **~0.01–0.02 CU per image** on L4/T4 |
| 🆓 **Kaggle line** | T4×2 batch clips at **0 CU** (45 h GPU/week), draft 480p→720p |
| 📊 **Dashboard** | read-only local web board for both lines: live progress, per-clip frame previews, run history, capability (image/video/VSR) filtering and output stats |

| ![Live board — EP08 batch 9/9 done](docs/assets/dashboard-main.png) | ![/history page](docs/assets/dashboard-history.png) |
|---|---|
| **Live board** — Kaggle hero card + shot grid, Colab sessions, event feed | **`/history`** — every past run, expandable per-clip detail |

## Architecture (three layers)

```
L1 VM lifecycle     h3ctl vm <session>          bare VM: station + bootstrap + ComfyUI + contract shell (no weights)
L2 On-demand load   h3ctl load <profile> [s]    diff-incremental HF download (only what's missing) → symlink → rescan → swap templates
L3 Generation       h3ctl gen …                 unified contract: t2v / fl2v / ref2v / t2i / edit
Sugar  h3ctl up <profile> [session]             = vm + load one-shot
```

- **Control (local)**: `h3ctl` — single Go binary (`h3ctl/cmd/h3ctl` + `h3ctl/internal/...`), stdlib only; orchestrates colab-cli / ssh / HTTP. Agents can also hit the tunnel + HTTP contract directly
- **Runtime (Colab A100 / Kaggle T4×2)**: `runtime/{colab,kaggle,workflows}` — ComfyUI + shared base (TE + dual VAE) + dual base models + LoRA drawers + daemon loop
- **Weights**: direct HF CDN (52–156 MB/s), incremental per profile; the native ComfyUI UI is forwarded at `127.0.0.1:8189`

## Station matrix (machine × profile)

| Profile | Machine | Purpose | Hot run |
|---|---|---|---|
| `h3pika` | A100 | Video · ref2v workhorse (Pika 6-step, 1–3 refs) | ref2v 107 s ⭐ / t2v 102 s ⭐ |
| `h3turbo` | A100 | Video · official turbo drawer + Pika dual LoRA | fl2v 92 s ⭐ |
| `h3omni` | A100 | Video · all-in-one DiT (OmniRef) | ref2v 139 s |
| `h3image` | A100 | Image · H3 omni-modal (edit + 16 refs) | edit 16 s ⭐ |
| `qwen21t` | L4 | Budget image · Qwen2.1-Turbo int8 + CJK text | t2i/edit 21 s ⭐ ~0.01 CU |
| `zimage` | T4 | Cheapest image · Z-Image-Turbo 6B | t2i hot 53 s |
| `h3core` | A100 | Shared base preload | — |
| `h3tao` | A100 | fl2v experiment (shelved) | — |
| `vsr` | L4 | Video super-resolution · SeedVR2 3B FP8 (480p→1080p, audio remux; **L4 chosen primary**: 124f full-clip 9m53s/CU≈0.52; T4 fallback) | `h3ctl upscale` |

**Routing**: t2v → pika · fl2v → turbo 4-step · ref2v → pika · image/CJK/edit → qwen21t × L4 (cheapest) · fallbacks h3image × A100 / zimage × T4

## Quick start

```bash
# 0) One-time setup
uv tool install google-colab-cli && export PATH="$HOME/.local/bin:$PATH"
colab status -s h3            # first run triggers OAuth; balance via `colab usage`
brew install go && make install   # or: cd h3ctl && go build -o /usr/local/bin/h3ctl ./cmd/h3ctl

# 1) Station up (bare VM + on-demand load; ~13 min cold, ~1–2 min hot profile switch)
h3ctl up h3turbo h3

# 2) Generate (tunnel 8188; native ComfyUI UI on 8189)
h3ctl gen --mode t2v  --prompt "an orange cat running through snow, cinematic" --seed 42 --name demo
h3ctl gen --mode fl2v --keyframe first.jpg=0 --keyframe last.jpg=-1 --prompt "…"
h3ctl gen --mode ref2v --ref person.jpg=image --ref scene.jpg=image --prompt "subject_definitions: …"

# 3) Observe / wrap up (teardown only on explicit command)
h3ctl status h3 && h3ctl dashboard && h3ctl down h3
```

👉 Full command catalog (portrait long clips, budget image generation, multi-ref compositing,
recipes, config/clean): **[docs/guides/cookbook.md](docs/guides/cookbook.md)** ·
Kaggle batch line: **[runtime/kaggle/README.md](runtime/kaggle/README.md)**

## Documentation

| Path | What's inside |
|---|---|
| [`docs/CAPABILITIES.md`](docs/CAPABILITIES.md) | capability matrix (platform × image/video/VSR): status, profiles, entry commands; single source of truth with the dashboard |
| [`docs/guides/agent-manual.md`](docs/guides/agent-manual.md) | 📖 start here — one-liner → `h3ctl` command table, generation contract, troubleshooting |
| [`docs/guides/cookbook.md`](docs/guides/cookbook.md) | full `h3ctl gen` catalog for humans (all modes / portrait / budget image / recipes) |
| [`docs/guides/manual.md`](docs/guides/manual.md) | detailed manual — architecture principles & troubleshooting (⚠️ v0.1.0-era workflow chapters are stale, banner inside) |
| [`docs/data/test-log.md`](docs/data/test-log.md) | benchmark log: three video modes, image profiles, prompt-engineering findings, routing table |
| [`docs/data/cost-analysis.md`](docs/data/cost-analysis.md) | self-host vs API cost model (~1/12 price for video, ~1/7 for image) + hot-run cheat sheet |
| [`docs/data/setup-log.md`](docs/data/setup-log.md) | pitfalls log ①–㉘ (OAuth, GPU classes, weight sources, mount latency) |
| [`docs/data/credits.md`](docs/data/credits.md) | upstream credits & attribution |
| [`docs/CAPABILITIES.md`](docs/CAPABILITIES.md) | **Capability matrix**: Colab/Kaggle × image/video/upscale, with entry points |
| [`docs/research/video-super-resolution.md`](docs/research/video-super-resolution.md) | VSR research & staged rollout plan (FlashVSR MLX / SeedVR2 L4) |
| [`docs/data/vsr-benchmark.md`](docs/data/vsr-benchmark.md) | VSR benchmark & decision (L4 primary 124f full-clip 9m53s/CU≈0.52, T4 fallback, comparison contract) |
| [`skills/README.md`](skills/README.md) | **Agent skill (Apache-2.0, reusable)**: how to copy it into your own workspace |
| [`skills/h3-colab/SKILL.md`](skills/h3-colab/SKILL.md) | **The single agent skill, paired with `h3ctl`**: Colab/Kaggle × image/video/VSR routing, iron rules, command map, VSR parameters & troubleshooting |
| [`docs/TODO.md`](docs/TODO.md) | roadmap |
| [`docs/CHANGELOG.md`](docs/CHANGELOG.md) | release notes |
| [`runtime/kaggle/README.md`](runtime/kaggle/README.md) | Kaggle T4×2 batch line: notebook engine, jobs.json schema, pitfalls |
| [`runtime/workflows/README.md`](runtime/workflows/README.md) | Active ComfyUI API workflow templates shared by Colab & Kaggle |
| [`archive/README.md`](archive/README.md) | Retired legacy shell/Python fallback scripts & superseded templates |

## Costs (measured)

Self-hosted video ≈ **¥0.2/clip — ~1/12 of the MiniMax API price**; images ≈ ¥0.015 each (~1/7 of API).
The only authoritative balance source is `colab usage`. Full model & hot-run cheat sheet:
[docs/data/cost-analysis.md](docs/data/cost-analysis.md).

## Design principles

fire-and-poll (exec only submits/polls) · direct HF, no Drive/GCS · ComfyUI bound to 127.0.0.1, zero public exposure ·
A100 INT8 (NVFP4 only on Blackwell) · hard machine×profile gating (wrong picks stop early and save CU) ·
VM teardown only on explicit command.

## License

Apache-2.0 — see [LICENSE](LICENSE). Model weights & upstream components: [docs/data/credits.md](docs/data/credits.md).
