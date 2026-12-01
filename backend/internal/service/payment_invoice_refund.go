package service

import (
	"context"
	"database/sql"
	"fmt"

	dbent "github.com/Wei-Shaw/sub2api/ent"
)

func (s *PaymentService) checkInvoiceRefundAllowed(ctx context.Context, orderID int64) error {
	if s.invoiceService == nil {
		return nil
	}
	return s.invoiceService.CheckOrderRefundAllowed(ctx, orderID)
}

func (s *PaymentService) updateRefundStatus(ctx context.Context, orderID int64, update func(*dbent.Client) (int, error)) (int, error) {
	if s.invoiceService == nil {
		return update(s.entClient)
	}
	tx, err := s.entClient.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return 0, fmt.Errorf("begin refund status update: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	client := tx.Client()
	// The update locks the same payment_orders row as invoice submission. The
	// follow-up query uses a fresh statement snapshot while holding that lock.
	count, err := update(client)
	if err != nil || count == 0 {
		return count, err
	}
	if err := CheckInvoiceOrderRefundAllowed(ctx, client, orderID); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("commit refund status update: %w", err)
	}
	return count, nil
}
