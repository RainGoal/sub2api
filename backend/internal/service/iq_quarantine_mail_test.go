package service

import (
	"context"
	"errors"
	"io"
	"net/textproto"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/stretchr/testify/require"
)

func TestIQQuarantineMailTemplates(t *testing.T) {
	ctx := context.Background()
	svc := NewNotificationEmailService(newNotificationEmailMemorySettingRepo(), nil)
	active := &Account{Status: StatusActive, Schedulable: true}
	limited := &Account{Status: StatusActive}
	for _, tt := range []struct {
		event, locale string
		manual        bool
		account       *Account
		title, detail string
	}{
		{"quarantined", "zh", false, nil, "降智停调", "连续 2 次"},
		{"quarantined", "en", false, nil, "IQ quarantine", "22.00 below baseline"},
		{"released", "zh", false, active, "已恢复调度", "83, 87"},
		{"released", "en", true, active, "Manual release", "Scheduling resumed"},
		{"released", "zh", true, limited, "IQ 隔离已解除，仍不可调度", "人工停调"},
		{"released", "en", false, nil, "Scheduling status unconfirmed", "Score 68"},
	} {
		m := iqMailSample(tt.event)
		m.Manual = tt.manual
		m.AccountName = "<script>B</script>"
		vars := iqMailVariables(m, tt.locale, time.FixedZone("UTC+8", 8*3600), "https://example.org/", tt.account, true)
		preview, err := svc.PreviewTemplate(ctx, NotificationEmailPreviewInput{Event: "iq_test." + tt.event, Locale: tt.locale, Variables: vars})
		require.NoError(t, err)
		require.Contains(t, preview.Subject, tt.title)
		require.Contains(t, preview.HTML, tt.detail)
		require.Contains(t, preview.HTML, "https://example.org/admin/iq-tests?run_id=3812")
		require.Contains(t, preview.HTML, "2026-01-01 18:00 UTC")
		require.NotContains(t, preview.HTML, "<script>")
		require.NotContains(t, preview.HTML, "{{")
	}
}

func TestIQQuarantineMailScopeSMTP(t *testing.T) {
	ctx := context.Background()
	settings := newNotificationEmailMemorySettingRepo()
	server := startNotificationEmailTestSMTPServer(t)
	require.NoError(t, settings.SetMultiple(ctx, server.settings()))
	svc := NewNotificationEmailService(settings, NewEmailService(settings, nil))
	s := &IQTestService{notificationEmailService: svc}
	addr := "admin@example.org"
	a := &Account{Status: StatusActive, Schedulable: true, GroupIDs: []int64{12, 34}}
	m := iqMailSample("quarantined")
	m.GroupID = 12
	send := func(want ...string) {
		t.Helper()
		m.CycleID++
		before := server.messageCount()
		require.NoError(t, s.sendIQNotification(ctx, m, addr, a, false))
		require.Equal(t, before+1, server.messageCount())
		body := server.lastMessageBody(t)
		for _, part := range want {
			require.Contains(t, body, part)
		}
		require.NotContains(t, body, "{{")
	}
	send("Account-wide", "Triggering group: GPT")
	m.Scope = "group"
	send("Group GPT only")
	m.Event = "released"
	a.IQQuarantinedGroupIDs = []int64{34}
	send("Automatic release", "Scheduling resumed in this group")
	a.GroupIDs = []int64{34}
	send("still unavailable in this group", "Account no longer belongs to this group")
	a.GroupIDs = []int64{12, 34}
	a.IQQuarantinedGroupIDs = []int64{12, 34}
	send("still unavailable in this group", "Another IQ quarantine is active in this group")
	a.IQQuarantined = true
	send("still unavailable in this group", "Account-wide IQ quarantine remains active", "Another IQ quarantine is active in this group")

	svc.RememberRecipientLocale(ctx, 0, addr, "zh-CN")
	a.IQQuarantined = false
	m.Manual = true
	m.Scope = "account"
	send("人工恢复", "账号全局", "当前分组仍有其他 IQ 隔离")
	a.IQQuarantinedGroupIDs = []int64{34}
	send("全局 IQ 隔离已解除，部分分组仍受限")
	m.Scope = "group"
	a.Schedulable = false
	send("人工恢复", "仅分组 GPT", "当前分组仍不可调度", "人工停调")
	a.Schedulable = true
	send("当前分组已恢复调度")
	require.NoError(t, s.sendIQNotification(ctx, m, addr, a, false))
	require.Equal(t, m.CycleID, server.messageCount())
}

func TestIQQuarantineMailOutcomes(t *testing.T) {
	failed := notificationEmailDeliveryErr(errors.New("SMTP unavailable"))
	for i, delay := range []time.Duration{time.Minute, 5 * time.Minute, 15 * time.Minute} {
		status, actual := iqMailOutcome(failed, i+1)
		require.Equal(t, "retry", status)
		require.Equal(t, delay, actual)
	}
	for _, tt := range []struct {
		err     error
		attempt int
		status  string
	}{
		{nil, 1, "sent"}, {failed, 4, "failed"},
		{notificationEmailDeliveryErr(smtpDataCloseError{io.EOF}), 1, "unknown"},
		{notificationEmailDeliveryErr(smtpDataCloseError{&textproto.Error{Code: 450}}), 1, "retry"},
		{errors.New("delivery receipt write failed"), 1, "unknown"},
	} {
		status, _ := iqMailOutcome(tt.err, tt.attempt)
		require.Equal(t, tt.status, status)
	}
}

type iqMailTestStore struct {
	IQTestRepository
	delivery *domain.IQQuarantineDelivery
	status   string
	delay    time.Duration
}

func (r *iqMailTestStore) ClaimIQQuarantineMail(context.Context) (*domain.IQQuarantineDelivery, error) {
	d := r.delivery
	r.delivery = nil
	return d, nil
}
func (r *iqMailTestStore) FinishIQQuarantineMail(_ context.Context, _ int64, status string, delay time.Duration) error {
	r.status = status
	r.delay = delay
	return nil
}
func (r *iqMailTestStore) RetryIQQuarantineMail(context.Context, int64) error { return nil }

func TestIQQuarantineMailDrain(t *testing.T) {
	ctx := context.Background()
	settings := newNotificationEmailMemorySettingRepo()
	svc := NewNotificationEmailService(settings, nil)
	d := &domain.IQQuarantineDelivery{ID: 42, Attempts: 1, Mail: iqMailSample("released"), Recipient: "admin@example.org"}
	d.Mail.CycleID = 99
	store := &iqMailTestStore{delivery: d}
	s := &IQTestService{IQTestRepository: store, notificationEmailService: svc}
	require.NoError(t, s.DrainIQNotifications(ctx))
	require.Equal(t, "retry", store.status)
	require.Equal(t, time.Minute, store.delay)
	key := notificationEmailDeliveryKey(NotificationEmailEventIQReleased, "iq_quarantine", "99", d.Recipient, "")
	require.NoError(t, settings.Set(ctx, key, "sent"))
	store.delivery = d
	require.NoError(t, s.DrainIQNotifications(ctx))
	require.Equal(t, "sent", store.status)
	require.Error(t, s.TestIQNotification(ctx, "released", []string{"bad"}))
	require.Error(t, s.TestIQNotification(ctx, "auth.verify_code", []string{d.Recipient}))
	require.Error(t, s.TestIQNotification(ctx, "released", []string{d.Recipient}))
}
