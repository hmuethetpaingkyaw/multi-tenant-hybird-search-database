package controller

import (
	"context"
	"net/http"

	"github.com/gin-gonic/gin"

	"multi-tenant-hybrid-search/domain"
	"multi-tenant-hybrid-search/http/response"
	"multi-tenant-hybrid-search/usecase"
)

// TenantUsecasePort is what TenantController needs from the use case layer.
type TenantUsecasePort interface {
	Me(ctx context.Context, id domain.Identity) (usecase.TenantProfile, error)
}

type TenantController struct{ tenantUsecase TenantUsecasePort }

func NewTenantController(tenantUsecase TenantUsecasePort) *TenantController {
	return &TenantController{tenantUsecase: tenantUsecase}
}

// Me returns the caller's tenant and user (GET /api/v1/me).
//
//	@Summary	Current tenant and user
//	@Tags		Tenant
//	@Produce	json
//	@Security	BearerAuth
//	@Success	200	{object}	response.MeResponse
//	@Failure	401	{object}	response.ErrorResponse
//	@Failure	404	{object}	response.ErrorResponse
//	@Failure	500	{object}	response.ErrorResponse
//	@Router		/api/v1/me [get]
func (co *TenantController) Me(c *gin.Context) {
	id, err := identityOf(c)
	if err != nil {
		fail(c, err)
		return
	}
	p, err := co.tenantUsecase.Me(c.Request.Context(), id)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, response.ToMeResponse(p.Tenant, p.User))
}
