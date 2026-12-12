package service

import (
	"context"
	"database/sql"
	"errors"
	"net/textproto"
	"strconv"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

type iqMailRepository interface {
	ClaimIQQuarantineMail(context.Context) (*domain.IQQuarantineDelivery, error)
	FinishIQQuarantineMail(context.Context, int64, string, time.Duration) error
	RetryIQQuarantineMail(context.Context, int64) error
}

func (s *IQTestService) ResendIQNotification(ctx context.Context, quarantineID int64) error {
	repo, ok := s.IQTestRepository.(iqMailRepository)
	if !ok {
		return errors.New("IQ notification store unavailable")
	}
	err := repo.RetryIQQuarantineMail(ctx, quarantineID)
	if errors.Is(err, sql.ErrNoRows) {
		return iqTestBadRequest("No failed notifications to resend")
	}
	return err
}

func (s *IQTestService) TestIQNotification(ctx context.Context, event string, emails []string) error {
	event = strings.TrimPrefix(event, "iq_test.")
	a := &Account{Status: StatusActive, Schedulable: true}
	sample := iqMailSample(event)
	switch event {
	case "quarantined", "released":
	case "manual", "restricted":
		sample.Event = "released"
		sample.Manual = true
		a.Schedulable = event != "restricted"
	default:
		return iqTestBadRequest("Invalid IQ notification event")
	}
	recipients, err := NormalizeIQEmails(emails)
	if err != nil {
		return err
	}
	if len(recipients) == 0 {
		return iqTestBadRequest("Missing IQ notification recipients")
	}
	var result error
	for _, addr := range recipients {
		if err := s.sendIQNotification(ctx, sample, addr, a, true); err != nil {
			result = infraerrors.ServiceUnavailable("IQ_TEST_NOTIFICATION_FAILED", "Test delivery failed. Check SMTP and recipients.")
		}
	}
	return result
}

func (s *IQTestService) sendIQNotification(ctx context.Context, m domain.IQQuarantineMail, recipient string, a *Account, test bool) error {
	svc := s.notificationEmailService
	if svc == nil {
		return notificationEmailConfigErr(ErrEmailNotConfigured)
	}
	locale := svc.ResolveRecipientLocale(ctx, 0, recipient)
	base := svc.baseURL(ctx)
	if s.settings != nil && s.settings.cfg != nil {
		if front := s.settings.GetFrontendURL(ctx); front != "" {
			base = front
		}
	}
	input := NotificationEmailSendInput{Event: "iq_test." + m.Event, Locale: locale, RecipientEmail: recipient, Variables: iqMailVariables(m, locale, s.scheduleLocation, base, a, test)}
	if !test {
		input.SourceType = "iq_quarantine"
		input.SourceID = strconv.FormatInt(m.CycleID, 10)
	}
	return svc.Send(ctx, input)
}

func (s *IQTestService) DrainIQNotifications(ctx context.Context) error {
	repo, ok := s.IQTestRepository.(iqMailRepository)
	if !ok {
		return nil
	}
	for i := 0; i < 32; i++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		d, err := repo.ClaimIQQuarantineMail(ctx)
		if err != nil || d == nil {
			return err
		}
		var account *Account
		if d.Mail.Event == "released" && s.accounts != nil {
			if current, lookupErr := s.accounts.GetByID(ctx, d.Mail.AccountID); lookupErr == nil {
				account = current
			}
		}
		sendErr := s.sendIQNotification(ctx, d.Mail, d.Recipient, account, false)
		status, delay := iqMailOutcome(sendErr, d.Attempts)
		// Persist the outcome even when SMTP finishes after the scheduler deadline.
		saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		err = repo.FinishIQQuarantineMail(saveCtx, d.ID, status, delay)
		cancel()
		if err != nil {
			return err
		}
	}
	return nil
}

func iqMailOutcome(err error, attempt int) (string, time.Duration) {
	if err == nil {
		return "sent", 0
	}
	var closeErr smtpDataCloseError
	var rejection *textproto.Error
	// SMTP can reject DATA explicitly. A lost response cannot prove rejection.
	if errors.As(err, &closeErr) && (!errors.As(err, &rejection) || rejection.Code < 400 || rejection.Code >= 600) {
		return "unknown", 0
	}
	// Untyped storage errors may follow successful submission of a message.
	if !isNotificationEmailDeliveryError(err) && !shouldFallbackNotificationEmail(err) {
		return "unknown", 0
	}
	delays := [...]time.Duration{time.Minute, 5 * time.Minute, 15 * time.Minute}
	if attempt > 0 && attempt <= len(delays) {
		return "retry", delays[attempt-1]
	}
	return "failed", 0
}
