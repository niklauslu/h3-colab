package runtimeassets

import "embed"

// 显式列出嵌入的远端运行时负载(约 200KB)，使 h3ctl 成为真正独立的单二进制。
// ⚠ 严禁改用 colab/* 通配符，防止本地开发时误将 hf_token.txt 等凭据打进二进制。

//go:embed colab/bootstrap_h3.py colab/h3api.py colab/vsr_engine.py colab/avatar_engine.py
//go:embed kaggle/engine/run_h3_batch.py kaggle/engine/run_seedvr2.py kaggle/engine/run_infinitetalk.py kaggle/notebook/step1_download.py kaggle/notebook/step2_batch.py kaggle/notebook/step1_infinitetalk.py kaggle/notebook/step2_infinitetalk.py
//go:embed workflows/*_api.json
var FS embed.FS
