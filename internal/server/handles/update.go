package handles

// 软件版本与更新检查接口（路由已挂 AdminAuth 中间件）。

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"lancast/internal/conf"
	"lancast/internal/update"
)

// AdminUpdate GET /api/admin/update 返回当前版本与最近一次检查结果（读取缓存，不联网）。
func AdminUpdate(c *gin.Context) {
	jsonOK(c, http.StatusOK, update.Get(conf.Version))
}

// AdminUpdateCheck POST /api/admin/update/check 立即联网检查是否为最新版本。
func AdminUpdateCheck(c *gin.Context) {
	jsonOK(c, http.StatusOK, update.Check(conf.Version))
}
