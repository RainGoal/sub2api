package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/lib/pq"
)

func enqueueIQQuarantineMail(ctx context.Context, tx *sql.Tx, mail domain.IQQuarantineMail) error {
	if mail.Event == "released" {
		// A live SMTP call cannot be recalled. Keep its claim, but never retry it.
		_, err := tx.ExecContext(ctx, `UPDATE iq_quarantine_mail SET superseded=true,
   status=CASE WHEN status IN ('pending','retry','failed') THEN 'cancelled' ELSE status END,
   updated_at=NOW() WHERE cycle_id=$1 AND event='quarantined' AND NOT superseded`, mail.CycleID)
		if err != nil {
			return err
		}
	}
	recipients := make([]string, 0, len(mail.Emails))
	seen := map[string]bool{}
	for _, raw := range mail.Emails {
		address := strings.ToLower(strings.TrimSpace(raw))
		if address != "" && !seen[address] {
			seen[address] = true
			recipients = append(recipients, address)
		}
	}
	if len(recipients) == 0 {
		return nil
	}
	payload, err := json.Marshal(mail)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO iq_quarantine_mail(cycle_id,event,payload,recipient)
 SELECT $1,$2,$3::jsonb,unnest($4::text[])
 ON CONFLICT (cycle_id,event,recipient) DO NOTHING`, mail.CycleID, mail.Event, string(payload), pq.Array(recipients))
	return err
}

// A process may have died after SMTP accepted DATA. Never reclaim an expired send blindly.
func (r *IQTestRepository) ClaimIQQuarantineMail(ctx context.Context) (*domain.IQQuarantineDelivery, error) {
	if _, err := r.db.ExecContext(ctx, `UPDATE iq_quarantine_mail SET status='unknown',updated_at=NOW()
 WHERE status='sending' AND due_at<=NOW()`); err != nil {
		return nil, err
	}
	var d domain.IQQuarantineDelivery
	var payload []byte
	err := r.db.QueryRowContext(ctx, `WITH candidate AS (
 SELECT m.id FROM iq_quarantine_mail m
 WHERE m.status IN ('pending','retry') AND m.due_at<=NOW() AND NOT m.superseded
 AND (m.event='quarantined' OR NOT EXISTS (
 SELECT 1 FROM iq_quarantine_mail prior WHERE prior.cycle_id=m.cycle_id
 AND prior.event='quarantined' AND prior.status='sending'))
 ORDER BY m.due_at,m.id LIMIT 1 FOR UPDATE OF m SKIP LOCKED
 )
 UPDATE iq_quarantine_mail m SET status='sending',attempts=attempts+1,updated_at=NOW(),due_at=NOW()+interval '5 minutes'
 FROM candidate c WHERE m.id=c.id RETURNING m.id,m.recipient,m.attempts,m.payload`).Scan(&d.ID, &d.Recipient, &d.Attempts, &payload)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if err = json.Unmarshal(payload, &d.Mail); err != nil {
		return nil, err
	}
	return &d, nil
}

func (r *IQTestRepository) FinishIQQuarantineMail(ctx context.Context, id int64, status string, delay time.Duration) error {
	_, err := r.db.ExecContext(ctx, `UPDATE iq_quarantine_mail
 SET status=CASE WHEN superseded AND $2 IN ('failed','retry') THEN 'cancelled' ELSE $2 END,
 due_at=NOW()+$3 * interval '1 second',updated_at=NOW()
 WHERE id=$1 AND status='sending'`, id, status, int64(delay/time.Second))
	return err
}

func (r *IQTestRepository) RetryIQQuarantineMail(ctx context.Context, quarantineID int64) error {
	result, err := r.db.ExecContext(ctx, `UPDATE iq_quarantine_mail
 SET status='pending',attempts=0,due_at=NOW(),updated_at=NOW()
 WHERE cycle_id=(SELECT cycle_id FROM iq_test_quarantines WHERE id=$1)
 AND status='failed' AND NOT superseded`, quarantineID)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err == nil && n == 0 {
		return sql.ErrNoRows
	}
	return err
}
