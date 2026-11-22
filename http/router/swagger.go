package router

import (
	"net/http"

	"github.com/gin-gonic/gin"
	swaggerFiles "github.com/swaggo/files"
	ginSwagger "github.com/swaggo/gin-swagger"

	_ "multi-tenant-hybrid-search/docs/swagger" // registers the generated spec (make swagger)
)

// RegisterSwagger serves the Swagger UI at /swagger/index.html and the spec at /swagger/doc.json, without auth.
// cmd/api calls it only when SWAGGER_ENABLED=true.
func RegisterSwagger(r *gin.Engine) {
	r.GET("/swagger", func(c *gin.Context) { c.Redirect(http.StatusFound, "/swagger/index.html") })
	r.GET("/swagger/*any", ginSwagger.WrapHandler(swaggerFiles.Handler))
}
