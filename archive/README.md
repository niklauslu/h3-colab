# 归档目录（archive/）

> 本目录存放历史兜底脚本与退役代码，**不再维护、不再参与现行流程**；新流程统一使用 `h3ctl` + `runtime/`。

- `archive/colab/` — 退役的 Colab 远端组件（Drive/GCS 时代权重搬运脚本 `download_to_drive.py`、`gcs_setup.py`，以及已被 `runtime/colab/h3api.py` 取代的 DiffSynth 推理服务 `server_h3.py`）
- `archive/scripts/` — v0.1 时代的本地 Shell/Python 兜底脚本（`h3_up.sh` / `h3_down.sh` / `h3_status.sh` / `h3_tunnel.sh` / `h3_usage.sh` / `h3_generate.py` / `h3_up_wait.sh`）以及 T4 超分首轮冒烟验证脚本 `vsr_seedvr2_colab.py`（已被 `h3ctl upscale` + `runtime/colab/vsr_engine.py` 取代）
- `archive/workflows/` — 早期异家族生图（Qwen-Image-2.1 / Z-Image）初版工作流 JSON（现行精简版在 `runtime/workflows/`）
