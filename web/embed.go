// Package web 内嵌前端静态资源。
package web

import "embed"

// Files 包含全部前端文件，由 server 直接托管。
//go:embed index.html app.js styles.css
var Files embed.FS
