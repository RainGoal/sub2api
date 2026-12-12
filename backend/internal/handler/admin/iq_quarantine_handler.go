package admin

import (
	"strconv"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

func (h *IQTestHandler) ListQuarantines(c *gin.Context) {
	page, size := response.ParsePagination(c)
	f := domain.IQQuarantineFilter{Page: min(page, 1_000_000), PageSize: min(size, 100), Status: c.Query("status")}
	for key, target := range map[string]*int64{"account_id": &f.AccountID, "group_id": &f.GroupID} {
		if raw, ok := c.GetQuery(key); ok {
			id, err := strconv.ParseInt(raw, 10, 64)
			if err != nil || id <= 0 {
				response.BadRequest(c, "Invalid IQ quarantine filter")
				return
			}
			*target = id
		}
	}
	items, total, err := h.tests.ListIQQuarantines(c.Request.Context(), f)
	if err != nil {
		iqTestError(c, err)
		return
	}
	response.Paginated(c, items, total, f.Page, f.PageSize)
}

func (h *IQTestHandler) RetestQuarantine(c *gin.Context) {
	id, ok := iqTestID(c)
	if !ok {
		return
	}
	run, err := h.tests.RetestIQQuarantine(c.Request.Context(), id)
	if err != nil {
		iqTestError(c, err)
		return
	}
	response.Success(c, run)
}

func iqActionResult(c *gin.Context, err error) {
	if err != nil {
		iqTestError(c, err)
		return
	}
	response.Success(c, gin.H{"success": true})
}

func (h *IQTestHandler) ChangeQuarantine(c *gin.Context) {
	id, ok := iqTestID(c)
	if !ok {
		return
	}
	var input struct {
		Action string `json:"action" binding:"required"`
	}
	if !bindIQTestJSON(c, &input) {
		return
	}
	subject, _ := middleware.GetAuthSubjectFromContext(c)
	iqActionResult(c, h.tests.ChangeIQQuarantine(c.Request.Context(), id, subject.UserID, input.Action))
}

func (h *IQTestHandler) OverrideAccount(c *gin.Context) {
	id, ok := iqTestID(c)
	if !ok {
		return
	}
	var input struct {
		Action  string `json:"action" binding:"required"`
		GroupID *int64 `json:"group_id" binding:"omitempty,gt=0"`
	}
	if !bindIQTestJSON(c, &input) {
		return
	}
	subject, _ := middleware.GetAuthSubjectFromContext(c)
	eligible, err := h.tests.OverrideIQAccount(c.Request.Context(), id, subject.UserID, input.Action, input.GroupID)
	if err != nil {
		iqTestError(c, err)
		return
	}
	response.Success(c, gin.H{"success": true, "effective_schedulable": eligible})
}

func (h *IQTestHandler) ResendNotification(c *gin.Context) {
	id, ok := iqTestID(c)
	if !ok {
		return
	}
	iqActionResult(c, h.tests.ResendIQNotification(c.Request.Context(), id))
}

func (h *IQTestHandler) TestNotification(c *gin.Context) {
	var input struct {
		Emails []string `json:"emails"`
		Event  string   `json:"event" binding:"required"`
	}
	if !bindIQTestJSON(c, &input) {
		return
	}
	emails, err := service.NormalizeIQEmails(input.Emails)
	if err != nil {
		iqTestError(c, err)
		return
	}
	iqActionResult(c, h.tests.TestIQNotification(c.Request.Context(), input.Event, emails))
}
