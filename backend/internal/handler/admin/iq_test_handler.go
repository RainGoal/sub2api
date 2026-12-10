package admin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

type IQTestHandler struct {
	tests    *service.IQTestService
	settings *service.SettingService
}

func NewIQTestHandler(tests *service.IQTestService, settings *service.SettingService) *IQTestHandler {
	return &IQTestHandler{tests: tests, settings: settings}
}

func iqTestError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, domain.ErrIQTestNotFound):
		response.NotFound(c, err.Error())
	case errors.Is(err, domain.ErrIQTestConflict), errors.Is(err, domain.ErrIQTestNotPublishable):
		response.Error(c, http.StatusConflict, err.Error())
	default:
		response.ErrorFrom(c, err)
	}
}

func bindIQTestJSON(c *gin.Context, input any) bool {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 128<<10)
	if err := c.ShouldBindJSON(input); err != nil {
		response.BadRequest(c, "Invalid IQ benchmark request")
		return false
	}
	return true
}

func iqTestID(c *gin.Context) (int64, bool) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "Invalid IQ benchmark ID")
		return 0, false
	}
	return id, true
}

func (h *IQTestHandler) GetSettings(c *gin.Context) {
	flags, err := h.settings.GetIQTestSettings(c.Request.Context())
	if !response.ErrorFrom(c, err) {
		response.Success(c, flags)
	}
}

func (h *IQTestHandler) UpdateSettings(c *gin.Context) {
	var input struct {
		Enabled           *bool `json:"iq_test_enabled" binding:"required"`
		PublicEnabled     *bool `json:"iq_test_public_enabled" binding:"required"`
		PublicRequireAuth *bool `json:"iq_test_public_require_auth" binding:"required"`
	}
	if !bindIQTestJSON(c, &input) {
		return
	}
	flags := service.IQTestSettings{Enabled: *input.Enabled, PublicEnabled: *input.PublicEnabled, PublicRequireAuth: *input.PublicRequireAuth}
	if !response.ErrorFrom(c, h.settings.UpdateIQTestSettings(c.Request.Context(), flags)) {
		response.Success(c, flags)
	}
}

func (h *IQTestHandler) ListPrompts(c *gin.Context) {
	prompts, err := h.tests.ListPrompts(c.Request.Context())
	if err != nil {
		iqTestError(c, err)
		return
	}
	response.Success(c, prompts)
}

func (h *IQTestHandler) CreatePrompt(c *gin.Context) {
	var p domain.IQTestPrompt
	if !bindIQTestJSON(c, &p) {
		return
	}
	subject, _ := middleware.GetAuthSubjectFromContext(c)
	p.ID, p.CreatedBy = 0, nil
	if subject.UserID > 0 {
		p.CreatedBy = &subject.UserID
	}
	if err := h.tests.CreatePrompt(c.Request.Context(), &p); err != nil {
		iqTestError(c, err)
		return
	}
	response.Created(c, &p)
}

func (h *IQTestHandler) UpdatePrompt(c *gin.Context) {
	id, ok := iqTestID(c)
	if !ok {
		return
	}
	var p domain.IQTestPrompt
	if !bindIQTestJSON(c, &p) {
		return
	}
	p.ID = id
	if err := h.tests.UpdatePrompt(c.Request.Context(), &p); err != nil {
		iqTestError(c, err)
		return
	}
	response.Success(c, &p)
}

func (h *IQTestHandler) DeletePrompt(c *gin.Context) {
	if id, ok := iqTestID(c); ok {
		if err := h.tests.DeletePrompt(c.Request.Context(), id); err != nil {
			iqTestError(c, err)
			return
		}
		response.Success(c, nil)
	}
}

func (h *IQTestHandler) RunGroup(c *gin.Context) {
	var input service.IQTestRequest
	if !bindIQTestJSON(c, &input) {
		return
	}
	run, err := h.tests.RunGroup(c.Request.Context(), input)
	if err != nil {
		iqTestError(c, err)
		return
	}
	response.Success(c, run)
}

type iqTestStreamData struct {
	Text    string            `json:"text,omitempty"`
	Message string            `json:"message,omitempty"`
	RunID   int64             `json:"run_id,omitempty"`
	Run     *domain.IQTestRun `json:"run,omitempty"`
}

func (h *IQTestHandler) RunAccount(c *gin.Context) {
	var input service.IQTestRequest
	if !bindIQTestJSON(c, &input) {
		return
	}
	ctx, cancel := context.WithCancel(c.Request.Context())
	defer cancel()
	started := false
	write := func(event string, data iqTestStreamData) {
		if ctx.Err() != nil {
			return
		}
		encoded, err := json.Marshal(data)
		if err != nil {
			cancel()
			return
		}
		if _, err := fmt.Fprintf(c.Writer, "event: %s\ndata: %s\n\n", event, encoded); err != nil {
			cancel()
			return
		}
		c.Writer.Flush()
	}
	run, err := h.tests.RunAccount(ctx, input, func() {
		c.Header("Content-Type", "text/event-stream")
		c.Header("Cache-Control", "no-cache")
		c.Header("X-Accel-Buffering", "no")
		started = true
		write("start", iqTestStreamData{})
	}, func(event service.TestEvent) {
		if event.Type == "content" || event.Type == "thinking" {
			write(event.Type, iqTestStreamData{Text: event.Text})
		}
	})
	if err != nil {
		if started {
			write("error", iqTestStreamData{Message: "Benchmark result could not be saved"})
		} else {
			iqTestError(c, err)
		}
		return
	}
	data := iqTestStreamData{Run: run, RunID: run.ID}
	if run.Status != domain.IQTestStatusSuccess {
		data.Message = run.ErrorMessage
		write("error", data)
		return
	}
	write("complete", data)
}

func (h *IQTestHandler) ListRuns(c *gin.Context) {
	page, size := response.ParsePagination(c)
	filter := domain.IQTestRunFilter{Page: min(page, 1_000_000), PageSize: min(size, 100), Model: strings.TrimSpace(c.Query("model")), Status: c.Query("status"), AdminVerdict: c.Query("admin_verdict"), BatchID: strings.TrimSpace(c.Query("batch_id"))}
	for key, target := range map[string]*int64{"group_id": &filter.GroupID, "account_id": &filter.AccountID, "prompt_id": &filter.PromptID, "schedule_id": &filter.ScheduleID} {
		if raw := c.Query(key); raw != "" {
			id, err := strconv.ParseInt(raw, 10, 64)
			if err != nil || id <= 0 {
				response.BadRequest(c, "Invalid IQ benchmark filter")
				return
			}
			*target = id
		}
	}
	runs, total, err := h.tests.ListRuns(c.Request.Context(), filter)
	if err != nil {
		iqTestError(c, err)
		return
	}
	response.Paginated(c, runs, total, filter.Page, filter.PageSize)
}

func (h *IQTestHandler) GetRun(c *gin.Context) {
	if id, ok := iqTestID(c); ok {
		run, err := h.tests.GetRun(c.Request.Context(), id)
		if err != nil {
			iqTestError(c, err)
			return
		}
		response.Success(c, run)
	}
}

func (h *IQTestHandler) ReviewRun(c *gin.Context) {
	id, ok := iqTestID(c)
	if !ok {
		return
	}
	var review domain.IQTestReview
	if !bindIQTestJSON(c, &review) {
		return
	}
	run, err := h.tests.ReviewRun(c.Request.Context(), id, review)
	if err != nil {
		iqTestError(c, err)
		return
	}
	response.Success(c, run)
}

func (h *IQTestHandler) DeleteRun(c *gin.Context) {
	if id, ok := iqTestID(c); ok {
		if err := h.tests.DeleteRun(c.Request.Context(), id); err != nil {
			iqTestError(c, err)
			return
		}
		response.Success(c, nil)
	}
}
