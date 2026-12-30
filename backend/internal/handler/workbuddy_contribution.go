package handler

import (
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/gin-gonic/gin"
)

func (h *UserHandler) workBuddyOwner(c *gin.Context) (int64, bool) {
	c.Header("Cache-Control", "no-store")
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok || subject.UserID <= 0 {
		response.Unauthorized(c, "User not authenticated")
		return 0, false
	}
	if h.workBuddy == nil {
		response.BadRequest(c, "WorkBuddy unavailable")
		return 0, false
	}
	return subject.UserID, true
}

func (h *UserHandler) WorkBuddyPoints(c *gin.Context) {
	owner, ok := h.workBuddyOwner(c)
	if !ok {
		return
	}
	points, err := h.workBuddy.WorkBuddyPoints(c.Request.Context(), owner)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"points": points})
}

func (h *UserHandler) WorkBuddyContributionLogin(c *gin.Context) {
	owner, ok := h.workBuddyOwner(c)
	if !ok {
		return
	}
	var req struct {
		Region string `json:"region"`
		ID     string `json:"session_id"`
	}
	if c.ShouldBindJSON(&req) != nil {
		response.BadRequest(c, "Invalid request")
		return
	}
	result, err := h.workBuddy.ContributionLogin(c.Request.Context(), owner, c.Param("action"), req.Region, req.ID)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, result)
}

func (h *UserHandler) ContributeWorkBuddy(c *gin.Context) {
	owner, ok := h.workBuddyOwner(c)
	if !ok {
		return
	}
	var req struct {
		ID      string `json:"session_id" binding:"required"`
		Consent bool   `json:"consent" binding:"required"`
	}
	if c.ShouldBindJSON(&req) != nil || !req.Consent {
		response.BadRequest(c, "Account sharing consent required")
		return
	}
	if err := h.workBuddy.ContributeWorkBuddy(c.Request.Context(), owner, req.ID); err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"awarded": 1})
}
