package admin

import (
	"context"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

func (h *GroupHandler) UniversalGroup(c *gin.Context) {
	svc, ok := h.adminService.(interface {
		UniversalGroup(context.Context, *service.UniversalSelection) (*service.UniversalCatalog, error)
	})
	if !ok {
		response.Error(c, 503, "Universal groups unavailable")
		return
	}
	var input *service.UniversalSelection
	if c.Request.Method == "PUT" {
		input = new(service.UniversalSelection)
		if err := c.ShouldBindJSON(input); err != nil {
			response.Error(c, 400, "Invalid selection")
			return
		}
	}
	out, err := svc.UniversalGroup(c.Request.Context(), input)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, out)
}
