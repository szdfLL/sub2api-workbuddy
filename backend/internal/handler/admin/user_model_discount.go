package admin

import (
	"net/http"
	"strconv"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

func (h *UserHandler) ModelDiscount(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "Invalid user ID")
		return
	}
	if _, err = h.adminService.GetUser(c.Request.Context(), id); err != nil {
		response.ErrorFrom(c, err)
		return
	}
	if c.Request.Method == http.MethodPut {
		d := service.DefaultModelDiscount()
		if err = c.ShouldBindJSON(&d); err != nil {
			response.BadRequest(c, "Invalid model discount")
			return
		}
		if err = h.userService.SaveModelDiscount(c.Request.Context(), id, d); err != nil {
			response.ErrorFrom(c, err)
			return
		}
		response.Success(c, gin.H{"saved": true})
		return
	}
	view, err := h.userService.ModelDiscount(c.Request.Context(), id, true)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	response.Success(c, view)
}
