package marketing

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/lib/pq"
)

type Session struct {
	UserID int64
	SID    string
}
type Simulation struct {
	Scene
	UserID     int64     `json:"user_id"`
	CampaignID *int64    `json:"campaign_id"`
	Config     Input     `json:"config"`
	At         time.Time `json:"at"`
}
type Decision struct {
	Eligible bool      `json:"eligible"`
	Reason   string    `json:"reason"`
	Creative *Creative `json:"creative"`
}
type Candidate struct {
	ID       int64    `json:"id"`
	Version  int64    `json:"version"`
	Delay    int      `json:"delay_ms"`
	Creative Creative `json:"creative"`
}
type Claim struct {
	Scene
	CampaignID int64  `json:"campaign_id"`
	Version    int64  `json:"version"`
	RequestID  string `json:"request_id"`
}
type Reservation struct {
	ID          *string    `json:"delivery_id"`
	Expires     *time.Time `json:"expires_at"`
	RemainingMS int64      `json:"remaining_ms,omitempty"`
}

func reservation(id string, expires, now time.Time) Reservation {
	return Reservation{ID: &id, Expires: &expires, RemainingMS: expires.Sub(now).Milliseconds()}
}

type Event struct {
	ID      string  `json:"delivery_id"`
	Type    string  `json:"type"`
	Element *string `json:"element_id"`
}

func loadAccount(ctx context.Context, q queryer, id int64) (account, error) {
	u := account{id: id}
	err := q.QueryRowContext(ctx, `SELECT created_at,EXISTS(SELECT 1 FROM marketing_opt_outs WHERE user_id=$1)
 FROM users WHERE id=$1 AND deleted_at IS NULL`, id).Scan(&u.registered, &u.optOut)
	if errors.Is(err, sql.ErrNoRows) {
		return u, ErrMissing
	}
	return u, err
}

func lockAccount(ctx context.Context, tx *sql.Tx, id int64) error {
	// Read the opt-out and reservation state in fresh statements AFTER obtaining the lock.
	err := tx.QueryRowContext(ctx, `SELECT id FROM users WHERE id=$1 AND deleted_at IS NULL FOR UPDATE`, id).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrMissing
	}
	return err
}

func (s *Service) Simulate(ctx context.Context, in Simulation) (Decision, error) {
	var d Decision
	if in.At.IsZero() {
		return d, Invalid("at")
	}
	if err := in.Config.validate(false); err != nil {
		return d, err
	}
	u, err := loadAccount(ctx, s.db, in.UserID)
	if err != nil {
		return d, err
	}
	var h history
	if in.CampaignID != nil {
		if _, err = s.Get(ctx, *in.CampaignID); err != nil {
			return d, err
		}
		err = s.db.QueryRowContext(ctx, `SELECT count(*),max(impressed_at) FROM marketing_deliveries
 WHERE user_id=$1 AND campaign_id=$2 AND impressed_at IS NOT NULL`, u.id, *in.CampaignID).Scan(&h.count, &h.last)
		if err != nil {
			return d, err
		}
	}
	d.Reason = in.Config.reason(u, in.At, in.Scene, h)
	d.Eligible = d.Reason == "eligible"
	if d.Eligible {
		d.Creative = &in.Config.Creative
	}
	return d, nil
}

func selectCandidate(ctx context.Context, q queryer, user Session, scene Scene, now time.Time) (*Candidate, error) {
	if user.SID == "" || !consolePath(scene.Path) {
		return nil, nil
	}
	u, err := loadAccount(ctx, q, user.UserID)
	if err != nil || u.optOut {
		return nil, err
	}
	var blocked bool
	// Only competing reservations block all campaigns. Exposure history is per campaign.
	err = q.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM marketing_deliveries WHERE user_id=$1
 AND impressed_at IS NULL AND expires_at>$2)`, u.id, now).Scan(&blocked)
	if err != nil || blocked {
		return nil, err
	}
	rows, err := q.QueryContext(ctx, `SELECT `+columns+`,'active',h.impressions,h.last_seen
 FROM marketing_campaigns c CROSS JOIN LATERAL (
   SELECT count(*) AS impressions,max(impressed_at) AS last_seen
   FROM marketing_deliveries WHERE user_id=$2 AND campaign_id=c.id AND impressed_at IS NOT NULL
 ) h WHERE `+active+` ORDER BY priority DESC,id`, now, u.id)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var h history
		c, err := scanCampaign(rows, &h.count, &h.last)
		if err != nil {
			return nil, err
		}
		if c.reason(u, now, scene, h) == "eligible" {
			return &Candidate{c.ID, c.Version, c.Trigger.Delay, c.Creative}, nil
		}
	}
	return nil, rows.Err()
}
func (s *Service) Resolve(ctx context.Context, user Session, scene Scene) (*Candidate, error) {
	return selectCandidate(ctx, s.db, user, scene, s.now())
}

func validUUID(s string) bool {
	id, err := uuid.Parse(s)
	return len(s) == 36 && err == nil && id != uuid.Nil
}

func (s *Service) Claim(ctx context.Context, user Session, in Claim) (Reservation, error) {
	none := Reservation{}
	if user.SID == "" {
		return none, nil
	}
	if !validUUID(in.RequestID) || in.CampaignID <= 0 || in.Version <= 0 {
		return none, Invalid("claim")
	}
	return transaction(ctx, s.db, func(tx *sql.Tx) (Reservation, error) {
		if err := lockAccount(ctx, tx, user.UserID); err != nil {
			return none, err
		}
		now := s.now()
		var id string
		var expires time.Time
		var impressed *time.Time
		var campaignID, version int64
		err := tx.QueryRowContext(ctx, `SELECT id,expires_at,impressed_at,campaign_id,version FROM marketing_deliveries
 WHERE user_id=$1 AND session_id=$2 AND request_id=$3`, user.UserID, user.SID, in.RequestID).Scan(&id, &expires, &impressed, &campaignID, &version)
		if err == nil {
			if impressed != nil || !now.Before(expires) || campaignID != in.CampaignID || version != in.Version {
				return none, nil
			}
			u, err := loadAccount(ctx, tx, user.UserID)
			if err != nil {
				return none, err
			}
			c, err := getCampaign(ctx, tx, campaignID, now)
			if err != nil || c.Version != version || c.Status != "active" || c.audienceReason(u, now) != "eligible" {
				return none, err
			}
			return reservation(id, expires, now), nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return none, err
		}
		winner, err := selectCandidate(ctx, tx, user, in.Scene, now)
		if err != nil || winner == nil || winner.ID != in.CampaignID || winner.Version != in.Version {
			return none, err
		}
		id = uuid.NewString()
		expires = now.Add(30 * time.Second)
		_, err = tx.ExecContext(ctx, `INSERT INTO marketing_deliveries(id,user_id,session_id,request_id,campaign_id,version,element_ids,expires_at)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, id, user.UserID, user.SID, in.RequestID, in.CampaignID, in.Version, pq.Array(winner.Creative.clickTargets()), expires)
		return reservation(id, expires, now), err
	})
}

func (s *Service) Record(ctx context.Context, user Session, in Event) (bool, error) {
	if user.SID == "" || !validUUID(in.ID) {
		return false, ErrMissing
	}
	if !slices.Contains([]string{"impression", "click", "close"}, in.Type) {
		return false, Invalid("type")
	}
	if (in.Type == "click") != (in.Element != nil) {
		return false, Invalid("element_id")
	}
	return transaction(ctx, s.db, func(tx *sql.Tx) (bool, error) {
		if err := lockAccount(ctx, tx, user.UserID); err != nil {
			return false, err
		}
		var expires time.Time
		var impressed *time.Time
		var targets []string
		var duplicate bool
		err := tx.QueryRowContext(ctx, `SELECT expires_at,impressed_at,element_ids,
 EXISTS(SELECT 1 FROM marketing_events WHERE delivery_id=d.id AND kind=$4)
 FROM marketing_deliveries d WHERE id=$1 AND user_id=$2 AND session_id=$3`, in.ID, user.UserID, user.SID, in.Type).Scan(&expires, &impressed, pq.Array(&targets), &duplicate)
		if errors.Is(err, sql.ErrNoRows) {
			return false, ErrMissing
		}
		if err != nil {
			return false, err
		}
		if in.Element != nil && !slices.Contains(targets, *in.Element) {
			return false, Invalid("element_id")
		}
		if duplicate {
			return false, nil
		}
		now := s.now()
		if impressed == nil {
			if in.Type != "impression" || !now.Before(expires) {
				return false, ErrConflict
			}
			if _, err = tx.ExecContext(ctx, `UPDATE marketing_deliveries SET impressed_at=$1 WHERE id=$2`, now, in.ID); err != nil {
				return false, err
			}
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO marketing_events(delivery_id,kind,element_id,created_at) VALUES($1,$2,$3,$4)`, in.ID, in.Type, in.Element, now)
		return err == nil, err
	})
}
