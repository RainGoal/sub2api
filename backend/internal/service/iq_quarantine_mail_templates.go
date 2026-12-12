package service

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/domain"
)

const (
	NotificationEmailEventIQQuarantined = "iq_test.quarantined"
	NotificationEmailEventIQReleased    = "iq_test.released"
)

func iqMailDefinition(event, label, desc string) NotificationEmailEventInfo {
	return NotificationEmailEventInfo{Event: event, Label: label, Description: desc, Category: "ops",
		Placeholders: append(append([]string{}, notificationEmailCommonPlaceholders...), "account_name", "group_name", "model_id", "prompt_name", "score", "baseline_score", "pass_score", "reason", "started_at", "next_run_at", "recovery_passes", "released_at", "duration", "scores", "release_mode", "schedule_status", "restrictions", "record_url", "run_id", "test_prefix")}
}

var iqQuarantinedTemplates = map[string]notificationEmailOfficialTemplate{
	"zh": {
		Subject: "{{test_prefix}}【降智停调】{{group_name}} · {{account_name}} · {{reason}}",
		HTML: `<h2>{{test_prefix}}{{site_name}} · 降智停调</h2><p>{{started_at}} 已暂停 {{group_name}} 中 {{account_name}} 的新请求。</p>
<p>模型 {{model_id}} · 题目「{{prompt_name}}」</p><p>{{reason}}。原基线 {{baseline_score}} 分，及格线 {{pass_score}} 分。</p>
<p>下次定向复测时间为 {{next_run_at}}，连续 {{recovery_passes}} 次达标后自动解除隔离。</p>
<a href="{{record_url}}">登录管理端查看检测记录 #{{run_id}}</a>`,
	},
	"en": {
		Subject: "{{test_prefix}}[IQ quarantine] {{group_name}} · {{account_name}} · {{reason}}",
		HTML: `<h2>{{test_prefix}}{{site_name}} · IQ quarantine</h2><p>New requests to {{account_name}} in {{group_name}} were suspended at {{started_at}}.</p>
<p>Model {{model_id}} · Prompt “{{prompt_name}}”</p><p>{{reason}}. Baseline {{baseline_score}}, passing score {{pass_score}}.</p>
<p>Next retest at {{next_run_at}}. Quarantine ends after {{recovery_passes}} consecutive passes.</p>
<a href="{{record_url}}">Sign in to view test #{{run_id}}</a>`,
	},
}
var iqReleasedTemplates = map[string]notificationEmailOfficialTemplate{
	"zh": {
		Subject: "{{test_prefix}}【{{release_mode}}】{{group_name}} · {{account_name}} · {{schedule_status}}",
		HTML: `<h2>{{test_prefix}}{{site_name}} · {{release_mode}}</h2><p>{{released_at}} 已解除 {{group_name}} 中 {{account_name}} 的 IQ 隔离，历时 {{duration}}。</p>
<p>{{schedule_status}}。{{restrictions}}</p><p>停调时间 {{started_at}}，原因 {{reason}}。最近复测分数 {{scores}}。</p>
<a href="{{record_url}}">登录管理端查看记录 #{{run_id}}</a>`,
	},
	"en": {
		Subject: "{{test_prefix}}[{{release_mode}}] {{group_name}} · {{account_name}} · {{schedule_status}}",
		HTML: `<h2>{{test_prefix}}{{site_name}} · {{release_mode}}</h2><p>IQ quarantine for {{account_name}} in {{group_name}} ended at {{released_at}} after {{duration}}.</p>
<p>{{schedule_status}}. {{restrictions}}</p><p>Suspended at {{started_at}}. Reason: {{reason}}. Recent retest scores: {{scores}}.</p>
<a href="{{record_url}}">Sign in to view record #{{run_id}}</a>`,
	},
}

func iqMailSample(event string) domain.IQQuarantineMail {
	start := time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)
	next, end := start.Add(15*time.Minute), start.Add(45*time.Minute)
	baseline := 90.0
	return domain.IQQuarantineMail{Event: event, AccountName: "B", GroupName: "GPT", SourceRunID: 3812, ModelID: "M", PromptName: "SVG", Score: 68, PassScore: 60, BaselineScore: &baseline, StartedAt: start, NextRunAt: &next, RecoveryPasses: 2, ReleasedAt: &end, Scores: []float64{87, 83}}
}

func fillIQMailSampleVariables(event, locale string, vars map[string]string) {
	if event != NotificationEmailEventIQQuarantined && event != NotificationEmailEventIQReleased {
		return
	}
	for k, v := range iqMailVariables(iqMailSample(event), locale, time.UTC, "https://example.com", &Account{Status: StatusActive, Schedulable: true}, false) {
		vars[k] = v
	}
}

func iqMailVariables(m domain.IQQuarantineMail, locale string, loc *time.Location, base string, a *Account, test bool) map[string]string {
	tr := func(zh, en string) string {
		if locale == "zh" {
			return zh
		}
		return en
	}
	if loc == nil {
		loc = time.Local
	}
	stamp := func(t *time.Time) string {
		if t == nil || t.IsZero() {
			return "—"
		}
		return t.In(loc).Format("2006-01-02 15:04 MST (-07:00)")
	}
	num := func(n float64) string { return strconv.FormatFloat(n, 'f', -1, 64) }
	if m.AccountName == "" {
		m.AccountName = fmt.Sprintf("#%d", m.AccountID)
	}
	if m.GroupName == "" {
		m.GroupName = fmt.Sprintf("#%d", m.GroupID)
	}
	vars := map[string]string{"account_name": m.AccountName, "group_name": m.GroupName, "prompt_name": m.PromptName, "model_id": m.ModelID,
		"score": num(m.Score), "pass_score": num(m.PassScore), "baseline_score": "—", "reason": tr(num(m.Score)+" 分", "Score "+num(m.Score)),
		"started_at": stamp(&m.StartedAt), "next_run_at": stamp(m.NextRunAt), "recovery_passes": strconv.Itoa(m.RecoveryPasses),
		"released_at": stamp(m.ReleasedAt), "duration": "—", "scores": "—", "release_mode": tr("自动恢复", "Automatic release"), "restrictions": "", "test_prefix": "",
		"record_url": fmt.Sprintf("%s/admin/iq-tests?run_id=%d", strings.TrimRight(base, "/"), m.SourceRunID), "run_id": strconv.FormatInt(m.SourceRunID, 10)}
	if test {
		vars["test_prefix"] = tr("【测试】", "[Test] ")
	}
	if m.Manual {
		vars["release_mode"] = tr("人工恢复", "Manual release")
	}
	if m.ReleasedAt != nil {
		vars["duration"] = m.ReleasedAt.Sub(m.StartedAt).Round(time.Second).String()
	}
	if m.BaselineScore != nil {
		vars["baseline_score"] = num(*m.BaselineScore)
		if delta := *m.BaselineScore - m.Score; delta > 0 {
			vars["reason"] += tr(fmt.Sprintf("，低于基线 %.2f 分", delta), fmt.Sprintf(", %.2f below baseline", delta))
		}
	}
	if m.Score < m.PassScore {
		vars["reason"] += tr("，未及格", ", below passing score")
	}
	var scores []string
	// The outbox stores the latest N scores newest first.
	for i := len(m.Scores) - 1; i >= 0; i-- {
		scores = append(scores, num(m.Scores[i]))
	}
	if len(scores) > 0 {
		vars["scores"] = strings.Join(scores, ", ")
	}
	switch {
	case a == nil:
		vars["schedule_status"] = tr("调度状态待确认", "Scheduling status unconfirmed")
	case a.IsSchedulable():
		vars["schedule_status"] = tr("已恢复调度", "Scheduling resumed")
	default:
		vars["schedule_status"] = tr("IQ 隔离已解除，仍不可调度", "IQ quarantine lifted, still unavailable")
		now := time.Now()
		var reasons []string
		if a.IQQuarantined {
			reasons = append(reasons, tr("新一轮 IQ 隔离", "New IQ quarantine"))
		}
		if !a.Schedulable {
			reasons = append(reasons, tr("人工停调", "Manually disabled"))
		}
		if !a.IsActive() {
			reasons = append(reasons, tr("账号未启用", "Inactive account"))
		}
		if a.AutoPauseOnExpired && a.ExpiresAt != nil && !now.Before(*a.ExpiresAt) {
			reasons = append(reasons, tr("账号过期", "Expired account"))
		}
		if a.OverloadUntil != nil && now.Before(*a.OverloadUntil) {
			reasons = append(reasons, tr("过载", "Overloaded"))
		}
		if a.RateLimitResetAt != nil && now.Before(*a.RateLimitResetAt) {
			reasons = append(reasons, tr("限流", "Rate limited"))
		}
		if a.TempUnschedulableUntil != nil && now.Before(*a.TempUnschedulableUntil) {
			reasons = append(reasons, tr("临时冷却", "Temporary cooldown"))
		}
		if a.SupportsAccountQuota() && a.IsQuotaExceeded() {
			reasons = append(reasons, tr("额度耗尽", "Quota exceeded"))
		}
		vars["restrictions"] = strings.Join(reasons, " · ")
	}
	return vars
}
