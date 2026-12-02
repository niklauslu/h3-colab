# MiniMax H3 Colab/Kaggle Production Pipeline

![version](https://img.shields.io/badge/version-0.2.1-blue) ![license](https://img.shields.io/badge/license-Apache--2.0-green) ![platform](https://img.shields.io/badge/platform-Google%20Colab%20%7C%20Kaggle-lightgrey)

**v0.2.1** (2026-12-02) · Changelog: [docs/CHANGELOG.md](docs/CHANGELOG.md) · 中文文档: [README.zh-CN.md](README.zh-CN.md)

A production pipeline for running the open-source **MiniMax H3** video/image generation models on
Google Colab (AI Pro subscription, standard A100 / monthly CU packs) and Kaggle (T4×2, free weekly
GPU quota): **profile-driven station bootstrap, on-demand weight loading, three video modes at
~100 s/clip, and budget image generation (L4/T4) at ~0.01–0.02 CU per image**.

> 📖 **Start here: [`docs/guides/agent-manual.md`](docs/guides/agent-manual.md)** (agent contract quick reference) ·
> Full manual: [`docs/guides/manual.md`](docs/guides/manual.md) · Benchmarks: [`docs/data/test-log.md`](docs/data/test-log.md) ·
> Pitfalls log: [`docs/data/setup-log.md`](docs/data/setup-log.md)

## Architecture (v0.1.2 · three layers)

```
L1 VM lifecycle     h3ctl vm <session>          bare VM: station + bootstrap + ComfyUI + contract shell (no weights)
L2 On-demand load   h3ctl load <profile> [s]    diff-incremental download (HF pulls only what's missing) → symlink → rescan → swap template table
L3 Generation       h3ctl gen …                 unified contract: t2v / fl2v / ref2v / t2i / edit
Sugar  h3ctl up <profile> [session]             = vm + load one-shot
```

- **Control layer (local)**: `h3ctl` (single Go binary, stdlib only) orchestrates colab-cli / ssh / HTTP; agents can also talk to the tunnel + HTTP contract directly
- **Runtime layer (Colab A100 / Kaggle T4×2)**: ComfyUI + shared base (TE + dual VAE) + dual base models (fl2va/ref2va) + LoRA drawers + daemon loop
- **Weights**: direct HF CDN (52–156 MB/s), incremental per profile; `h3ctl loaded` lists what's on disk
- **Console**: none needed — the tunnel forwards the **native ComfyUI UI** at `http://127.0.0.1:8189`

## Station matrix (machine × profile)

| Profile | Machine | Purpose | Hot-run benchmarks |
|---|---|---|---|
| `h3pika` | A100 | Video · ref2v workhorse (Pika 6-step, 1–3 refs, 3–15 s official frame grid) | ref2v 107 s ⭐ / t2v 102 s ⭐ |
| `h3turbo` | A100 | Video · official turbo drawer (t2v 8-step / fl2v 4-step / ref2v 4-step) + Pika dual LoRA | fl2v 92 s ⭐ / t2v 134 s / ref2v 134 s |
| `h3omni` | A100 | Video · all-in-one single DiT (OmniRef, t2v+ref2v) | ref2v 139 s |
| `h3image` | A100 | Image · H3 omni-modal (6-step CFG-free + edit + 16 refs) | t2i 1024² 95 s / edit 16 s ⭐ |
| `qwen21t` | L4 | Budget image · Qwen2.1-Turbo 20B int8 (8-step + edit + CJK text) | t2i/edit 21 s ⭐ ~0.01 CU |
| `zimage` | T4 | Cheapest image · Z-Image-Turbo 6B (8-step, runs in official 16 GB) | t2i hot 53 s |
| `h3core` | A100 | Shared base preload (TE + dual VAE) | — |
| `h3tao` | A100 | fl2v experiment (TaoMate 3-step, shelved) | — |

**Task routing** (benchmark-driven): t2v → pika · fl2v → turbo 4-step · ref2v → pika ·
image / CJK text / edit → qwen21t × L4 (cheapest for batches) · fallbacks: h3image × A100 / zimage × T4

## Quick start

```bash
# 0) One-time setup
uv tool install google-colab-cli && export PATH="$HOME/.local/bin:$PATH"
colab status -s h3     # first run triggers OAuth (check all permission boxes); check balance anytime with `colab usage`
brew install go && cd h3ctl && go build -o /usr/local/bin/h3ctl .   # or just `go run .`

# 1) Bring up a station (one-shot: bare VM + on-demand load, ~13 min fully cold; ~1–2 min hot profile switch)
h3ctl up h3turbo h3        # = h3ctl vm h3 + h3ctl load h3turbo

# 2) Generate (three video modes / image modes, via tunnel 8188; native ComfyUI UI on 8189)
h3ctl gen --mode t2v  --prompt "an orange cat running through snow, cinematic" --seed 42 --name demo
h3ctl gen --mode fl2v --keyframe first.jpg=0 --keyframe last.jpg=-1 --prompt "…"
h3ctl gen --mode ref2v --ref person.jpg=image --ref scene.jpg=image --prompt "subject_definitions: …"
h3ctl gen --mode t2i  --prompt "…" --width 1024 --height 1024          # requires load h3image/qwen21t/zimage
h3ctl gen --mode edit --ref source.png=image --prompt "replace the background, keep the subject"
h3ctl gen --mode ref2v --width 768 --height 1344 --seconds 12.25 \
    --ref character.jpg=image --ref actress.png=image --ref set.jpg=image --prompt "subject_definitions: …"
#   Portrait 9:16 long clips: any duration 3–15 s, the shell auto-aligns to the official frame grid 17k+5; ref2v takes up to 3 refs

# Budget image generation (L4/T4, ~0.01–0.02 CU each, keeps the A100 free):
h3ctl up qwen21t h3q21                          # second VM: --port 8288 --comfy-port 8289 to offset tunnels
h3ctl gen --port 8288 --mode t2i --prompt "poster with CJK headline…"   # CJK text rendering is a strength
h3ctl gen --port 8288 --mode edit --ref person.png=image --prompt "Remove the background, output a PNG image"   # transparent cutout (RGBA)
h3ctl gen --port 8288 --mode edit --ref scene.jpg=image --ref person.jpg=image \
    --prompt "put the person from <image2> into the scene of <image1>, keep appearance"   # multi-ref: 1st = canvas, 2nd = material
# Local edit: paint color markers on the canvas (PIL/paint pen), name the colored regions in the prompt
# ⚠️ Multi-ref compositing has limited face fidelity (clothing/composition are good); see docs/data/test-log.md for tuning knobs (resolution/PE)

# 3) Recipe variants (swap LoRA/sampling within a profile, zero downloads)
h3ctl gen --mode t2v --recipe pika …      # inside h3turbo: official turbo ↔ pika

# 4) Observe / wrap up (teardown only happens on your explicit command)
h3ctl status h3 && h3ctl logs h3 --follow && h3ctl down h3
h3ctl dashboard                               # local web dashboard (Kaggle+Colab, read-only): http://127.0.0.1:18080
```

### Kaggle T4×2 line (0 CU, 45 h GPU/week; requires kaggle CLI + auth login, see kaggle/README.md)

```bash
h3ctl kaggle gen --name demo --prompt-file prompts.txt --ref sheet.jpg --seed 42 --resolution 480p --seconds 5
h3ctl kaggle status && h3ctl kaggle quota
h3ctl dashboard                               # ~2 h black-box window after push → watch N/9 done + per-clip frame previews live
```

Script fallback (without Go): `MACHINE=A100 WEIGHTS=h3turbo bash scripts/h3_up.sh h3` →
`bash scripts/h3_tunnel.sh h3` → `python3 scripts/h3_generate.py --mode t2v --prompt …`

## Project layout

```
h3ctl/      main program (single Go binary: vm/load/gen/kaggle/dashboard/logs/down…) — the ever-growing workhorse
colab/      VM-side pair: bootstrap_h3.py (bootstrap + profiles) + h3api.py (contract shell) [archived/ = retired]
scripts/    script fallback (h3_up/tunnel/down/generate) + batch examples [archived/]
workflows/  API templates referenced by the shell (agents don't touch these) [archived/ = retired families]
samples/    v0.4 benchmark clips (three-mode mp4 + image/edit before-after)
docs/       guides/ (onboarding) data/ (benchmarks + costs) archive/ (history) + CHANGELOG
kaggle/     Kaggle T4×2 batch line: notebook assembly + run_batch + pitfalls
inputs/     test assets (watermarks cropped)
```

## Design principles

fire-and-poll (exec only submits/polls) · direct HF, no Drive/GCS · ComfyUI bound to 127.0.0.1, zero public exposure ·
A100 INT8 (NVFP4 only on Blackwell) · hard machine×profile gating (wrong picks stop early and save CU) ·
VM teardown only on explicit command.

## Cost cheat sheet (measured, A100 5.4 CU/h)

> The only authoritative balance source is `colab usage` (native CLI support; estimates are for
> in-flight reference only — idle VMs burn non-trivial CU).

| Item | Data |
|---|---|
| **Budget image** | **qwen21t × L4 21 s ≈ 0.01 CU/clip** · zimage × T4 53 s ≈ 0.02 CU/clip |
| Video hot runs | pika ~102–107 s (t2v/ref2v) · turbo4 fl2v 92 s ≈ 0.14–0.20 CU/clip |
| Portrait long ref2v | 8–13 s/clip: 384×704 draft 39–90 s · **768×1344 HD 3.5–8 min** (294 frames ≈ 0.6 CU) |
| Fresh cold start | A100 video station ≈1.2 CU (bare VM 7.5 min + load 85 GB 6.5 min) · T4/L4 image station ≈0.4–0.5 CU |
| Recipe swap (on disk) | ~1–3 min ≈ 0.1 CU |
| Image (A100) | t2i 1024² 95 s / edit 16 s (cache hit) |
