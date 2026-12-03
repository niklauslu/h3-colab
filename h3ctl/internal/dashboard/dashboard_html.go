package dashboard

import "embed"

// 前端静态产物(由仓库根目录 web/ 的 Vite + Vue 3 + Tailwind CSS 构建至 ./dist):
// 离线可用、零运行时 Node 依赖, 通过 go:embed 编译进 h3ctl 单二进制。

//go:embed all:dist
var distFS embed.FS
