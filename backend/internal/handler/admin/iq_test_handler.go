package admin

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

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
	case errors.Is(err, domain.ErrIQTestNotSuccessful):
		response.BadRequest(c, err.Error())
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
		flags.Timezone = h.tests.IQTimezone()
		response.Success(c, flags)
	}
}

func (h *IQTestHandler) UpdateSettings(c *gin.Context) {
	var input struct {
		Enabled              *bool     `json:"iq_test_enabled" binding:"required"`
		PublicEnabled        *bool     `json:"iq_test_public_enabled" binding:"required"`
		PublicRequireAuth    *bool     `json:"iq_test_public_require_auth" binding:"required"`
		JudgeEnabled         *bool     `json:"iq_test_judge_enabled"`
		JudgeAccountID       *int64    `json:"iq_test_judge_account_id"`
		JudgeModelID         *string   `json:"iq_test_judge_model_id"`
		JudgeTimeoutSeconds  *int      `json:"iq_test_judge_timeout_seconds"`
		JudgeReasoningEffort *string   `json:"iq_test_judge_reasoning_effort"`
		NotifyEmails         *[]string `json:"iq_test_notify_emails"`
	}
	if !bindIQTestJSON(c, &input) {
		return
	}
	ctx := c.Request.Context()
	flags, err := h.settings.GetIQTestSettings(ctx)
	if response.ErrorFrom(c, err) {
		return
	}
	flags.Enabled, flags.PublicEnabled, flags.PublicRequireAuth = *input.Enabled, *input.PublicEnabled, *input.PublicRequireAuth
	if input.JudgeEnabled != nil {
		flags.JudgeEnabled = *input.JudgeEnabled
	}
	if input.JudgeAccountID != nil {
		flags.JudgeAccountID = *input.JudgeAccountID
	}
	if input.JudgeModelID != nil {
		flags.JudgeModelID = *input.JudgeModelID
	}
	if input.JudgeTimeoutSeconds != nil {
		flags.JudgeTimeoutSeconds = *input.JudgeTimeoutSeconds
	}
	if input.JudgeReasoningEffort != nil {
		flags.JudgeReasoningEffort = *input.JudgeReasoningEffort
	}
	if input.NotifyEmails != nil {
		flags.NotifyEmails = *input.NotifyEmails
	}
	flags, err = h.tests.UpdateIQTestSettings(ctx, flags)
	flags.Timezone = h.tests.IQTimezone()
	if !response.ErrorFrom(c, err) {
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
	p := domain.IQTestPrompt{PassScore: service.IQTestDefaultPassScore, ExcellentScore: service.IQTestDefaultExcellentScore}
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
	var input struct {
		domain.IQTestPrompt
		JudgeEnabled          *bool    `json:"judge_enabled"`
		JudgeRubric           *string  `json:"judge_rubric"`
		PassScore             *float64 `json:"pass_score"`
		ExcellentScore        *float64 `json:"excellent_score"`
		PublicShowPrompt      *bool    `json:"public_show_prompt"`
		PublicShowResponse    *bool    `json:"public_show_response"`
		PublicShowArtifact    *bool    `json:"public_show_artifact"`
		PublicShowExplanation *bool    `json:"public_show_explanation"`
	}
	if !bindIQTestJSON(c, &input) {
		return
	}
	ctx := c.Request.Context()
	p := input.IQTestPrompt
	p.ID = id
	if input.JudgeEnabled == nil || input.JudgeRubric == nil || input.PassScore == nil || input.ExcellentScore == nil ||
		input.PublicShowPrompt == nil || input.PublicShowResponse == nil || input.PublicShowArtifact == nil || input.PublicShowExplanation == nil {
		current, err := h.tests.GetPrompt(ctx, id)
		if err != nil {
			iqTestError(c, err)
			return
		}
		p.JudgeEnabled, p.JudgeRubric = current.JudgeEnabled, current.JudgeRubric
		p.PassScore, p.ExcellentScore = current.PassScore, current.ExcellentScore
		p.PublicShowPrompt, p.PublicShowResponse = current.PublicShowPrompt, current.PublicShowResponse
		p.PublicShowArtifact, p.PublicShowExplanation = current.PublicShowArtifact, current.PublicShowExplanation
	}
	if input.PublicShowPrompt != nil {
		p.PublicShowPrompt = *input.PublicShowPrompt
	}
	if input.PublicShowResponse != nil {
		p.PublicShowResponse = *input.PublicShowResponse
	}
	if input.PublicShowArtifact != nil {
		p.PublicShowArtifact = *input.PublicShowArtifact
	}
	if input.PublicShowExplanation != nil {
		p.PublicShowExplanation = *input.PublicShowExplanation
	}
	if input.JudgeEnabled != nil {
		p.JudgeEnabled = *input.JudgeEnabled
	}
	if input.JudgeRubric != nil {
		p.JudgeRubric = *input.JudgeRubric
	}
	if input.PassScore != nil {
		p.PassScore = *input.PassScore
	}
	if input.ExcellentScore != nil {
		p.ExcellentScore = *input.ExcellentScore
	}
	if err := h.tests.UpdatePrompt(ctx, &p); err != nil {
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
	ctx := c.Request.Context()
	task, err := h.tests.RunGroup(ctx, input)
	if err != nil {
		iqTestError(c, err)
		return
	}
	if strings.Contains(strings.ToLower(c.GetHeader("Accept")), "text/event-stream") {
		writeIQTestStream(c, task)
		return
	}
	run, err := task.Wait(ctx)
	if ctx.Err() != nil {
		return
	}
	if err != nil {
		iqTestError(c, err)
		return
	}
	response.Success(c, run)
}

const iqTestHeartbeatInterval = 15 * time.Second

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
	task, err := h.tests.RunAccount(c.Request.Context(), input)
	if err != nil {
		iqTestError(c, err)
		return
	}
	writeIQTestStream(c, task)
}

func writeIQTestStream(c *gin.Context, task *service.IQTestRunTask) {
	ctx := c.Request.Context()
	c.Header("Content-Type", "text/event-stream")
	c.Header("Cache-Control", "no-cache")
	c.Header("X-Accel-Buffering", "no")
	write := func(event string, data iqTestStreamData) bool {
		if ctx.Err() != nil {
			return false
		}
		encoded, err := json.Marshal(data)
		if err != nil {
			return false
		}
		if _, err := fmt.Fprintf(c.Writer, "event: %s\ndata: %s\n\n", event, encoded); err != nil {
			return false
		}
		c.Writer.Flush()
		return true
	}
	if !write("start", iqTestStreamData{RunID: task.Initial.ID, Run: &task.Initial}) {
		return
	}
	ticker := time.NewTicker(iqTestHeartbeatInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if ctx.Err() != nil {
				return
			}
			if _, err := fmt.Fprint(c.Writer, ": keepalive\n\n"); err != nil {
				return
			}
			c.Writer.Flush()
		case event, ok := <-task.Events:
			if !ok {
				run, err := task.Wait(ctx)
				data := iqTestStreamData{RunID: task.Initial.ID, Run: run}
				if err != nil {
					data.Message = "Benchmark result could not be saved"
					write("error", data)
				} else if run.Status != domain.IQTestStatusSuccess {
					data.Message = run.ErrorMessage
					write("error", data)
				} else {
					write("complete", data)
				}
				return
			}
			switch event.Type {
			case "retry", "thinking", "content":
				if !write(event.Type, iqTestStreamData{RunID: task.Initial.ID, Text: event.Text}) {
					return
				}
			}
		}
	}
}

func (h *IQTestHandler) ListRuns(c *gin.Context) {
	page, size := response.ParsePagination(c)
	filter := domain.IQTestRunFilter{
		Page: min(page, 1_000_000), PageSize: min(size, 100), Model: strings.TrimSpace(c.Query("model")),
		Status: c.Query("status"), AdminVerdict: c.Query("admin_verdict"), AutoVerdict: c.Query("auto_verdict"), BatchID: strings.TrimSpace(c.Query("batch_id")),
	}
	for key, target := range map[string]*int64{"group_id": &filter.GroupID, "account_id": &filter.AccountID, "prompt_id": &filter.PromptID, "schedule_id": &filter.ScheduleID, "quarantine_id": &filter.QuarantineID} {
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

func (h *IQTestHandler) RejudgeRun(c *gin.Context) {
	id, ok := iqTestID(c)
	if !ok {
		return
	}
	run, err := h.tests.RejudgeRun(c.Request.Context(), id)
	if err != nil {
		iqTestError(c, err)
		return
	}
	response.Accepted(c, run)
}

func (h *IQTestHandler) GetOverview(c *gin.Context) {
	items, err := h.tests.GetOverview(c.Request.Context())
	if err != nil {
		iqTestError(c, err)
		return
	}
	response.Success(c, items)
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
