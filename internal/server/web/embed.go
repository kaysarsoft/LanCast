package web

// 内嵌前端静态资源（编译后单二进制可执行文件）。

import _ "embed"

//go:embed static/index.html
var IndexHTML []byte

//go:embed static/admin.html
var AdminHTML []byte
