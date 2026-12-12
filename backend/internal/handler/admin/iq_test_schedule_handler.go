package admin

import (
	"strconv"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

type iqTestScheduleInput struct {
	Quarantine      *domain.IQQuarantinePolicy `json:"quarantine"`
	Name            string                     `json:"name"`
	GroupID         int64                      `json:"group_id"`
	PromptID        int64                      `json:"prompt_id"`
	ModelID         string                     `json:"model_id"`
	CronExpression  string                     `json:"cron_expression"`
	Enabled         *bool                      `json:"enabled"`
	PublishToPublic bool                       `json:"publish_to_public"`
	MaxResults      *int                       `json:"max_results"`
}

func bindIQTestSchedule(c *gin.Context) (*domain.IQTestSchedule, bool) {
	var input iqTestScheduleInput
	if !bindIQTestJSON(c, &input) {
		return nil, false
	}
	schedule := &domain.IQTestSchedule{
		Quarantine: input.Quarantine,
		Name:       input.Name, GroupID: input.GroupID, PromptID: input.PromptID, ModelID: input.ModelID,
		CronExpression: input.CronExpression, Enabled: input.Enabled == nil || *input.Enabled,
		PublishToPublic: input.PublishToPublic, MaxResults: 30,
	}
	if input.MaxResults != nil {
		if *input.MaxResults < 1 || *input.MaxResults > 200 {
			response.BadRequest(c, "Benchmark schedule retention must be between 1 and 200")
			return nil, false
		}
		schedule.MaxResults = *input.MaxResults
	}
	return schedule, true
}

func (h *IQTestHandler) ListSchedules(c *gin.Context) {
	var filter domain.IQTestScheduleFilter
	if raw, exists := c.GetQuery("group_id"); exists {
		id, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || id <= 0 {
			response.BadRequest(c, "Invalid IQ benchmark group filter")
			return
		}
		filter.GroupID = id
	}
	if raw, exists := c.GetQuery("enabled"); exists {
		enabled, err := strconv.ParseBool(raw)
		if err != nil {
			response.BadRequest(c, "Invalid IQ benchmark enabled filter")
			return
		}
		filter.Enabled = &enabled
	}
	schedules, err := h.tests.ListSchedules(c.Request.Context(), filter)
	if err != nil {
		iqTestError(c, err)
		return
	}
	response.Success(c, schedules)
}

func (h *IQTestHandler) CreateSchedule(c *gin.Context) {
	schedule, ok := bindIQTestSchedule(c)
	if !ok {
		return
	}
	subject, _ := middleware.GetAuthSubjectFromContext(c)
	if subject.UserID > 0 {
		schedule.CreatedBy = &subject.UserID
	}
	if err := h.tests.CreateSchedule(c.Request.Context(), schedule); err != nil {
		iqTestError(c, err)
		return
	}
	response.Created(c, schedule)
}

func (h *IQTestHandler) UpdateSchedule(c *gin.Context) {
	id, ok := iqTestID(c)
	if !ok {
		return
	}
	schedule, ok := bindIQTestSchedule(c)
	if !ok {
		return
	}
	schedule.ID = id
	if err := h.tests.UpdateSchedule(c.Request.Context(), schedule); err != nil {
		iqTestError(c, err)
		return
	}
	response.Success(c, schedule)
}

func (h *IQTestHandler) DeleteSchedule(c *gin.Context) {
	id, ok := iqTestID(c)
	if !ok {
		return
	}
	if err := h.tests.DeleteSchedule(c.Request.Context(), id); err != nil {
		iqTestError(c, err)
		return
	}
	response.Success(c, nil)
}

func (h *IQTestHandler) RunScheduleNow(c *gin.Context) {
	id, ok := iqTestID(c)
	if !ok {
		return
	}
	run, err := h.tests.RunScheduleNow(c.Request.Context(), id)
	if err != nil {
		iqTestError(c, err)
		return
	}
	response.Success(c, run)
}

func (h *IQTestHandler) RunGroupBatch(c *gin.Context) {
	var input service.IQTestBatchRequest
	if !bindIQTestJSON(c, &input) {
		return
	}
	result, err := h.tests.RunGroupBatch(c.Request.Context(), input)
	if err != nil {
		iqTestError(c, err)
		return
	}
	response.Success(c, result)
}

func (h *IQTestHandler) GetBatchRuns(c *gin.Context) {
	runs, err := h.tests.GetBatchRuns(c.Request.Context(), c.Param("batch_id"))
	if err != nil {
		iqTestError(c, err)
		return
	}
	response.Success(c, runs)
}
