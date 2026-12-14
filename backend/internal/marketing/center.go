package marketing

import (
	"context"
	"time"
)

// The center lists active campaigns for this audience. Trigger and frequency
// affect automatic openings, not an explicit visit to the center.
type CenterItem struct {
	Candidate
	Automatic bool `json:"automatic"`
}

type Center struct {
	Enabled bool         `json:"enabled"`
	Items   []CenterItem `json:"items"`
}

func (s *Service) Center(ctx context.Context, user Session, scene Scene) (Center, error) {
	return collect(ctx, s.db, user, scene, s.now(), false)
}

func collect(ctx context.Context, q queryer, user Session, scene Scene, now time.Time, firstOnly bool) (Center, error) {
	out := Center{Items: []CenterItem{}}
	if user.SID == "" || !consolePath(scene.Path) {
		return out, nil
	}
	u, err := loadAccount(ctx, q, user.UserID)
	if err != nil || u.optOut {
		return out, err
	}
	out.Enabled = true
	blocked, err := reserved(ctx, q, u.id, now)
	if err != nil || blocked && firstOnly {
		return out, err
	}
	rows, err := q.QueryContext(ctx, `SELECT `+columns+`,'active',h.impressions,h.last_seen
 FROM marketing_campaigns c CROSS JOIN LATERAL (
   SELECT count(*) AS impressions,max(impressed_at) AS last_seen
   FROM marketing_deliveries WHERE user_id=$2 AND campaign_id=c.id AND impressed_at IS NOT NULL
 ) h WHERE `+active+` ORDER BY priority DESC,id`, now, u.id)
	if err != nil {
		return out, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var h history
		c, err := scanCampaign(rows, &h.count, &h.last)
		if err != nil {
			return out, err
		}

		if c.audienceReason(u, now) != "eligible" {
			continue
		}
		auto := !blocked && c.triggerReason(now, scene, h) == "eligible"
		if firstOnly && !auto {
			continue
		}
		out.Items = append(out.Items, CenterItem{candidate(c), auto})
		if firstOnly {
			break
		}
	}
	return out, rows.Err()
}

func candidate(c Campaign) Candidate {
	return Candidate{ID: c.ID, Version: c.Version, Delay: c.Trigger.Delay, Creative: c.Creative}
}

func reserved(ctx context.Context, q queryer, userID int64, now time.Time) (bool, error) {
	var blocked bool
	err := q.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM marketing_deliveries WHERE user_id=$1
 AND impressed_at IS NULL AND expires_at>$2)`, userID, now).Scan(&blocked)
	return blocked, err
}

// A center selection is checked again under the account lock. A capped
// campaign can still be revisited without reserving another impression.
func centerChoice(ctx context.Context, q queryer, user Session, in Claim, now time.Time) (*Candidate, bool, error) {
	if !consolePath(in.Path) {
		return nil, false, nil
	}
	u, err := loadAccount(ctx, q, user.UserID)
	if err != nil || u.optOut {
		return nil, false, err
	}
	c, err := getCampaign(ctx, q, in.CampaignID, now)
	if err == ErrMissing {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	if c.Status != "active" || c.Version != in.Version || c.audienceReason(u, now) != "eligible" {
		return nil, false, nil
	}
	var h history
	err = q.QueryRowContext(ctx, `SELECT count(*),max(impressed_at) FROM marketing_deliveries
 WHERE user_id=$1 AND campaign_id=$2 AND impressed_at IS NOT NULL`, u.id, c.ID).Scan(&h.count, &h.last)
	if err != nil {
		return nil, false, err
	}
	if in.Mode == "auto" && c.triggerReason(now, in.Scene, h) != "eligible" {
		return nil, false, nil
	}
	if in.Mode == "manual" && c.frequencyReason(now, h) != "eligible" {
		return nil, true, nil
	}
	blocked, err := reserved(ctx, q, u.id, now)
	if err != nil || blocked {
		return nil, false, err
	}
	selected := candidate(c)
	return &selected, false, nil
}
