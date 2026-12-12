package service

import (
	"context"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/domain"
)

// IQPublicSample is the complete public allowlist. Do not embed the admin run,
// prompt snapshot, internal scoring, judge output or quarantine in this DTO.
type IQPublicSample struct {
	ID           int64     `json:"id"`
	GroupID      int64     `json:"group_id"`
	GroupName    string    `json:"group_name"`
	Model        string    `json:"model"`
	PromptID     int64     `json:"prompt_id"`
	PromptName   string    `json:"prompt_name"`
	FinishedAt   time.Time `json:"finished_at"`
	Verdict      string    `json:"verdict"`
	Protection   string    `json:"protection"`
	Stale        bool      `json:"stale"`
	UserPrompt   string    `json:"user_prompt,omitempty"`
	ResponseText string    `json:"response_text,omitempty"`
	Artifact     string    `json:"artifact,omitempty"`
	ArtifactMIME string    `json:"artifact_mime,omitempty"`
	Explanation  string    `json:"explanation,omitempty"`
}

// Only the detail query loads optional fields. The flags below are current
// permissions, never a substitute for the permissions at the time of the run.
type IQPublicRow struct {
	ID, GroupID, PromptID                                   int64
	Model, Protection, Cron                                 string
	FinishedAt, Due                                         time.Time
	Prompt                                                  domain.IQTestPrompt
	Score, JudgeScore                                       *float64
	AutoVerdict, AdminVerdict, JudgeStatus                  string
	FormatValid, ScheduleEnabled                            bool
	ShowPrompt, ShowResponse, ShowArtifact, ShowExplanation bool
	Response, Artifact, ArtifactMIME                        string
}

type IQPublicFilter struct {
	GroupID, PromptID, RunID int64
	Model                    string
	Limit                    int
}

// PublicIQResults receives a fresh permission set for this request. A single
// record ID must satisfy the same group and model restrictions as the list.
func (s *IQTestService) PublicIQResults(ctx context.Context, groups []Group, f IQPublicFilter, lang string) ([]IQPublicSample, error) {
	visible := make(map[int64]*Group, len(groups))
	ids := make([]int64, 0, len(groups))
	for i := range groups {
		g := &groups[i]
		if !g.IsActive() || f.GroupID != 0 && f.GroupID != g.ID {
			continue
		}
		visible[g.ID] = g
		ids = append(ids, g.ID)
	}
	out := []IQPublicSample{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := s.ReadIQPublic(ctx, ids, f)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	for i := range rows {
		x := &rows[i]
		g := visible[x.GroupID]
		if g == nil || !g.ModelAllowlist.Allows(x.Model) || !x.Prompt.AllowPublic {
			continue
		}
		sample := projectIQSample(x, now, s.scheduleLocation, f.RunID > 0)
		sample.GroupName, _ = g.I18n.Localize(lang, g.Name, g.Description)
		out = append(out, sample)
	}
	return out, nil
}

func projectIQSample(x *IQPublicRow, now time.Time, loc *time.Location, detail bool) IQPublicSample {
	p := &x.Prompt
	v := IQPublicSample{ID: x.ID, GroupID: x.GroupID, PromptID: x.PromptID, PromptName: p.Name,
		Model: x.Model, FinishedAt: x.FinishedAt, Protection: x.Protection, Stale: true}
	// Use the actual cron (including irregular intervals) instead of elapsed hours.
	if spec, err := parseIQSchedule(x.Cron, loc); err == nil && x.ScheduleEnabled {
		if next := nextIQScheduleRun(spec, x.Due); next != nil {
			if expiry := nextIQScheduleRun(spec, *next); expiry != nil {
				v.Stale = !now.Before(*expiry)
			}
		}
	}
	verdict, explanation := publicIQVerdict(x)
	v.Verdict = verdict
	if !detail || !p.AllowPublic {
		return v
	}
	if x.ShowPrompt && p.PublicShowPrompt {
		v.UserPrompt = p.UserPrompt
	}
	if x.ShowResponse && p.PublicShowResponse {
		v.ResponseText = x.Response
	}
	if x.ShowExplanation && p.PublicShowExplanation {
		v.Explanation = explanation
	}
	if x.ShowArtifact && p.PublicShowArtifact && x.FormatValid && x.Artifact != "" {
		var err error
		switch {
		case p.RenderMode == "svg" && x.ArtifactMIME == "image/svg+xml":
			v.Artifact, err = sanitizeIQTestSVG(x.Artifact)
		case p.RenderMode == "html" && x.ArtifactMIME == "text/html":
			v.Artifact, err = sanitizeIQTestHTML(x.Artifact)
		}
		if err != nil {
			v.Artifact = ""
		}
		if v.Artifact != "" {
			v.ArtifactMIME = x.ArtifactMIME
		}
	}
	return v
}

func publicIQVerdict(x *IQPublicRow) (string, string) {
	switch x.AdminVerdict {
	case "excellent", "normal":
		return "normal", "reviewed"
	case "degraded":
		return "suspected", "reviewed"
	case "abnormal":
		return "unknown", "reviewed"
	}
	if !x.FormatValid {
		return "unknown", "invalid_format"
	}
	if x.Score == nil || !validIQScore(*x.Score) {
		return "unknown", "unconfirmed"
	}
	// A pending/failed judge must not turn a provisional rule score into a claim.
	if x.Prompt.JudgeEnabled || x.JudgeStatus != domain.IQTestJudgeSkipped {
		if x.JudgeStatus != domain.IQTestJudgeCompleted || x.JudgeScore == nil || !validIQScore(*x.JudgeScore) {
			return "unknown", "unconfirmed"
		}
	} else if !iqHasBusinessRules(&x.Prompt) {
		return "unknown", "unconfirmed"
	}
	switch x.AutoVerdict {
	case "excellent", "normal":
		return "normal", "passed"
	case "degraded":
		if *x.Score < x.Prompt.PassScore {
			return "suspected", "below_standard"
		}
		return "suspected", "below_baseline"
	}
	return "unknown", "unconfirmed"
}
