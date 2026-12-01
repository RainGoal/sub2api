package service

import (
	"context"
	"net/mail"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestInvoiceNotificationsSendToReceiverAndRenderDetails(t *testing.T) {
	ctx := context.Background()
	repo := newNotificationEmailMemorySettingRepo()
	server := startNotificationEmailTestSMTPServer(t)
	require.NoError(t, repo.SetMultiple(ctx, server.settings()))
	require.NoError(t, repo.Set(ctx, SettingKeyFrontendURL, "https://portal.example.com"))
	notifications := NewNotificationEmailService(repo, NewEmailService(repo, nil))
	app := &InvoiceApplication{
		ID: 42, UserID: 3, UserEmail: "account@example.com", ApplicationNo: "INV20261201ABCD",
		InvoiceNumber: "26123456789012345678", TotalAmountCNY: 122.5, RevisionReason: "<check> Tax ID", UpdatedAt: time.Now(),
		InvoiceTitleFields: InvoiceTitleFields{TitleName: "Example Company", ReceiverEmail: "accounts@example.net"},
	}
	notifications.NotifyInvoiceIssued(ctx, app)
	require.Eventually(t, func() bool { return server.messageCount() == 1 }, 3*time.Second, 10*time.Millisecond)
	message, err := mail.ReadMessage(strings.NewReader(server.lastMessage()))
	require.NoError(t, err)
	require.Contains(t, message.Header.Get("To"), app.ReceiverEmail)
	require.Contains(t, server.lastMessageBody(t), app.ApplicationNo)
	require.Contains(t, server.lastMessageBody(t), app.InvoiceNumber)
	require.Contains(t, server.lastMessageBody(t), "122.50")
	require.Contains(t, server.lastMessageBody(t), "https://portal.example.com/invoices")
	notifications.NotifyInvoiceRevisionRequired(ctx, app)
	require.Eventually(t, func() bool { return server.messageCount() == 2 }, 3*time.Second, 10*time.Millisecond)
	message, err = mail.ReadMessage(strings.NewReader(server.lastMessage()))
	require.NoError(t, err)
	require.Contains(t, message.Header.Get("To"), app.ReceiverEmail)
	require.Contains(t, server.lastMessageBody(t), "&lt;check&gt; Tax ID")

	for _, event := range []string{NotificationEmailEventInvoiceIssued, NotificationEmailEventInvoiceRevisionRequired} {
		preview, err := notifications.PreviewTemplate(ctx, NotificationEmailPreviewInput{Event: event, Locale: "zh"})
		require.NoError(t, err)
		require.Contains(t, preview.HTML, "https://example.com/invoices")
	}
}
