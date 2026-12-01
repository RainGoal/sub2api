package service

import (
	"context"
	"fmt"
	"log/slog"
	"net/url"
	"strconv"
	"strings"
	"time"
)

func (s *NotificationEmailService) NotifyInvoiceIssued(ctx context.Context, app *InvoiceApplication) {
	s.sendInvoiceNotification(ctx, app, NotificationEmailEventInvoiceIssued, "", map[string]string{
		"title_name": app.TitleName, "invoice_amount_cny": fmt.Sprintf("%.2f", app.TotalAmountCNY),
		"invoice_number": app.InvoiceNumber,
	})
}

func (s *NotificationEmailService) NotifyInvoiceRevisionRequired(ctx context.Context, app *InvoiceApplication) {
	s.sendInvoiceNotification(ctx, app, NotificationEmailEventInvoiceRevisionRequired, app.UpdatedAt.UTC().Format(time.RFC3339Nano), map[string]string{
		"revision_reason": app.RevisionReason,
	})
}

func (s *NotificationEmailService) sendInvoiceNotification(ctx context.Context, app *InvoiceApplication, event, reminder string, variables map[string]string) {
	variables["application_no"] = app.ApplicationNo
	appID := app.ID
	input := NotificationEmailSendInput{
		Event: event, RecipientEmail: app.ReceiverEmail, RecipientName: app.TitleName, UserID: app.UserID,
		SourceType: "invoice_application", SourceID: strconv.FormatInt(appID, 10), ReminderKey: reminder,
		Variables: variables,
	}
	go func() {
		sendCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), emailSendTimeout)
		defer cancel()
		variables["invoices_url"] = s.invoicePortalURL(sendCtx)
		err := s.Send(sendCtx, input)
		if err != nil {
			slog.WarnContext(sendCtx, "invoice notification email failed", "application_id", appID, "event", event, "error", err)
		}
	}()
}

func (s *NotificationEmailService) invoicePortalURL(ctx context.Context) string {
	for _, key := range []string{SettingKeyFrontendURL, SettingKeyAPIBaseURL} {
		value, err := s.settingRepo.GetValue(ctx, key)
		if err != nil {
			continue
		}
		target, err := url.Parse(strings.TrimSpace(value))
		if err == nil && target.Hostname() != "" && (target.Scheme == "https" || target.Scheme == "http") {
			return target.JoinPath("invoices").String()
		}
	}
	return "/invoices"
}

func fillInvoiceEmailSampleVariables(event, locale string, values map[string]string) {
	switch event {
	case NotificationEmailEventInvoiceIssued:
		values["application_no"] = "INV20261201ABCD"
		values["title_name"] = "Example Company"
		values["invoice_amount_cny"] = "120.00"
		values["invoice_number"] = "26123456789012345678"
		values["invoices_url"] = "https://example.com/invoices"
	case NotificationEmailEventInvoiceRevisionRequired:
		values["application_no"] = "INV20261201ABCD"
		values["invoices_url"] = "https://example.com/invoices"
		values["revision_reason"] = "Please check the taxpayer identification number."
		if locale == notificationEmailLocaleChinese {
			values["revision_reason"] = "请核对纳税人识别号。"
		}
	}
}

var invoiceIssuedEmailTemplates = map[string]notificationEmailOfficialTemplate{
	notificationEmailDefaultLocale: {
		Subject: "[{{site_name}}] Invoice issued ({{application_no}})",
		HTML: notificationEmailCard("#0f766e", "Invoice issued", `
<p>Application <strong>{{application_no}}</strong> has been issued.</p>
<p>Invoice title: {{title_name}}<br>Amount: CNY {{invoice_amount_cny}}<br>Invoice number: {{invoice_number}}</p>
<p><a class="button" href="{{invoices_url}}">View invoice records</a></p>`),
	},
	notificationEmailLocaleChinese: {
		Subject: "[{{site_name}}] 发票已开具（{{application_no}}）",
		HTML: notificationEmailCard("#0f766e", "发票已开具", `
<p>申请单 <strong>{{application_no}}</strong> 的发票已开具。</p>
<p>发票抬头：{{title_name}}<br>金额：¥{{invoice_amount_cny}}<br>发票号码：{{invoice_number}}</p>
<p><a class="button" href="{{invoices_url}}">查看开票记录</a></p>`),
	},
}

var invoiceRevisionEmailTemplates = map[string]notificationEmailOfficialTemplate{
	notificationEmailDefaultLocale: {
		Subject: "[{{site_name}}] Invoice revision required ({{application_no}})",
		HTML: notificationEmailCard("#a16207", "Invoice revision required", `
<p>Application <strong>{{application_no}}</strong> needs changes.</p>
<p>{{revision_reason}}</p>
<p><a class="button" href="{{invoices_url}}">Update invoice application</a></p>`),
	},
	notificationEmailLocaleChinese: {
		Subject: "[{{site_name}}] 开票信息需修改（{{application_no}}）",
		HTML: notificationEmailCard("#a16207", "开票信息需修改", `
<p>请修改开票申请 <strong>{{application_no}}</strong> 并重新提交。</p>
<p>{{revision_reason}}</p>
<p><a class="button" href="{{invoices_url}}">修改开票申请</a></p>`),
	},
}
