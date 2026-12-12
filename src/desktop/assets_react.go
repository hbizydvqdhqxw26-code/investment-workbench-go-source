package main

import "embed"

// 带 reactui 标签构建：React 新前端（新版），见 build-react.cmd。
// 嵌入路径保持 frontend-react/dist，wails 资源服务按 dist 下的 index.html 自动定位。
//
//go:embed frontend-react/dist
var assets embed.FS
