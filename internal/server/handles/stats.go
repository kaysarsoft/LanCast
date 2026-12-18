package handles

// 观看端状态接口 GET /api/stats（以及 /api/v1/stats）。

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

// Stats 返回当前运行状态（受观看访问码保护，由路由中间件校验）。
func Stats(c *gin.Context) {
	jsonOK(c, http.StatusOK, buildStats())
}
