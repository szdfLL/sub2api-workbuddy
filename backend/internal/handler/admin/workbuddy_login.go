package admin

import (
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

func (h *AccountHandler) prepareWorkBuddyPreview(c *gin.Context, account *service.Account, ticket, region string) bool {
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok || h.workBuddyLogin == nil || account.Platform != service.PlatformWorkBuddy {
		response.BadRequest(c, "Invalid WorkBuddy preview")
		return false
	}
	account.Credentials["account_mode"] = region
	if err := h.workBuddyLogin.PrepareWorkBuddyPreview(c.Request.Context(), subject.UserID, ticket, account); err != nil {
		response.ErrorFrom(c, err)
		return false
	}
	return true
}

func (h *AccountHandler) SetWorkBuddyLogin(provider *CNProviderHandler) {
	if provider != nil {
		h.workBuddyLogin = provider.quotaService
	}
}

func (h *CNProviderHandler) WorkBuddyLogin(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	var input service.WorkBuddyLoginInput
	if !ok || subject.UserID <= 0 || c.ShouldBindJSON(&input) != nil {
		response.BadRequest(c, "Invalid WorkBuddy authorization request")
		return
	}
	out, err := h.quotaService.WorkBuddyLogin(c.Request.Context(), subject.UserID, c.Param("action"), input)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, out)
}

func (h *AccountHandler) bindWorkBuddyLogin(c *gin.Context, platform string, accountID int64, credentials map[string]any) error {
	raw, exists := credentials["workbuddy_login_ticket"]
	if !exists {
		return nil
	}
	id, ok := raw.(string)
	subject, authenticated := middleware.GetAuthSubjectFromContext(c)
	if !ok || !authenticated || platform != service.PlatformWorkBuddy {
		return infraerrors.BadRequest("WORKBUDDY_LOGIN_INVALID", "Invalid WorkBuddy authorization request")
	}
	return h.workBuddyLogin.BindWorkBuddyLogin(c.Request.Context(), subject.UserID, accountID, id, credentials)
}
