package dashboard

import _ "embed"

// 前端单文件(dashboard.html, 按 docs/prototypes/h3-dashboard.html 设计稿实现):
// 无构建无 CDN 离线可用; go:embed 编译进二进制。

//go:embed dashboard.html
var dashHTML string
