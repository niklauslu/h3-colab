# ComfyUI 工作流模板（`runtime/workflows/`）

> 全部 13 个文件均为 ComfyUI API 格式 JSON，由 `h3ctl` 在运行期自动读取/上传：
> - Colab 线：`h3ctl` 上传全部 `*_api.json` 到 VM `/content/h3/workflows/`，由 `runtime/colab/h3api.py` 的 `TEMPLATES` 表按档案引用并注入。
> - Kaggle 生图线：`h3ctl kaggle image` 直接读取 `zimage_t2i_api.json`、`qwen21t_t2i_api.json`、`qwen21t_edit_api.json` 组装远端无头 ComfyUI 批处理 notebook。
> - 节点寻址已全部封装，agent 与用户不直接手改本目录；契约见 `docs/guides/agent-manual.md`。

## H3 视频（`h3turbo` / `h3pika` / `h3omni` / `h3tao`）

| 文件 | 配方 | 档案 |
|---|---|---|
| `turbo_t2v_api.json` | 官方 turbo 8步 LoRA @ fl2va | `h3turbo` |
| `turbo_fl2v_api.json` | 官方 turbo 4步/8步（`lora_name` 可注入切档） | `h3turbo` |
| `turbo_ref2v_api.json` | 官方 ref2v turbo 4步 @ ref2va | `h3turbo` |
| `pika_t2v_api.json` | Pika fl2va LoRA（lcm + 专用 sigma） | `h3turbo` / `h3pika` |
| `pika_fl2v_api.json` | Pika fl2v | `h3turbo` / `h3pika` |
| `pika_ref2v_api.json` | Pika ref2va LoRA（ref2v 主力） | `h3turbo` / `h3pika` |
| `omni_ref2v_api.json` | FastH3 OmniRef 单 DiT | `h3omni` |
| `fl2v_tao_api.json` | TaoMate 3步（实验挂起） | `h3tao` |

## 生图（Colab + Kaggle 共享）

| 文件 | 能力 | 使用方 |
|---|---|---|
| `image_t2i_api.json` | H3 全模态文生图（6步 CFG-free） | Colab `h3image` |
| `image_edit_api.json` | H3 全模态图生图编辑 | Colab `h3image` |
| `zimage_t2i_api.json` | Z-Image-Turbo 6B 文生图（8步，支持动态串联 LoRA） | Colab `zimage` + **Kaggle `h3ctl kaggle image --profile zimage`** |
| `qwen21t_t2i_api.json` | Qwen-Image-2.1-Turbo 20B INT8 文生图（中文文字/透明） | Colab `qwen21t` + **Kaggle `h3ctl kaggle image --profile qwen21t`** |
| `qwen21t_edit_api.json` | Qwen-Image-2.1-Turbo 编辑/多参考合成（画布 + 材料） | Colab `qwen21t` + **Kaggle `h3ctl kaggle image --profile qwen21t --mode edit`** |

## 归档

- 早期异家族初版模板已统一收归根目录 [`archive/workflows/`](../../archive/workflows/)。
