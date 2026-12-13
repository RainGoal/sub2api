package marketing

import (
	"context"
	"time"
)

type Metrics struct {
	Impressions     int64   `json:"impressions"`
	Clicks          int64   `json:"clicks"`
	Closes          int64   `json:"closes"`
	ImpressionUsers int64   `json:"impression_users"`
	ClickUsers      int64   `json:"click_users"`
	CloseUsers      int64   `json:"close_users"`
	ClickRate       float64 `json:"click_rate"`
	CloseRate       float64 `json:"close_rate"`
}
type Daily struct {
	Date string `json:"date"`
	Metrics
}
type Stats struct {
	Summary Metrics `json:"summary"`
	Daily   []Daily `json:"daily"`
}

func (s *Service) Stats(ctx context.Context, id int64, from, to string) (Stats, error) {
	var out Stats
	if _, err := s.Get(ctx, id); err != nil {
		return out, err
	}
	end := day(s.now())
	var err error
	if to != "" {
		end, err = time.ParseInLocation(time.DateOnly, to, shanghai)
		if err != nil {
			return out, Invalid("to")
		}
	}
	start := end.AddDate(0, 0, -29)
	if from != "" {
		start, err = time.ParseInLocation(time.DateOnly, from, shanghai)
		if err != nil || start.After(end) {
			return out, Invalid("from")
		}
	}
	rows, err := s.db.QueryContext(ctx, `WITH exposures AS (
 SELECT (d.impressed_at AT TIME ZONE 'Asia/Shanghai')::date AS dt,d.user_id,
 click.delivery_id IS NOT NULL AS clicked,closed.delivery_id IS NOT NULL AS closed
 FROM marketing_deliveries d
 LEFT JOIN marketing_events click ON click.delivery_id=d.id AND click.kind='click'
 LEFT JOIN marketing_events closed ON closed.delivery_id=d.id AND closed.kind='close'
 WHERE d.campaign_id=$1 AND d.impressed_at >= $2 AND d.impressed_at < $3)
 SELECT coalesce(to_char(dt,'YYYY-MM-DD'),''),count(*),count(*) FILTER(WHERE clicked),count(*) FILTER(WHERE closed),
 count(DISTINCT user_id),count(DISTINCT user_id) FILTER(WHERE clicked),count(DISTINCT user_id) FILTER(WHERE closed)
 FROM exposures GROUP BY GROUPING SETS ((dt),())`, id, start, end.AddDate(0, 0, 1))
	if err != nil {
		return out, err
	}
	defer func() { _ = rows.Close() }()
	days := map[string]Metrics{}
	for rows.Next() {
		var key string
		var m Metrics
		if err = rows.Scan(&key, &m.Impressions, &m.Clicks, &m.Closes, &m.ImpressionUsers, &m.ClickUsers, &m.CloseUsers); err != nil {
			return out, err
		}
		if m.Impressions > 0 {
			m.ClickRate = float64(m.Clicks) / float64(m.Impressions)
			m.CloseRate = float64(m.Closes) / float64(m.Impressions)
		}
		days[key] = m
	}
	out.Summary = days[""]
	for t := start; !t.After(end); t = t.AddDate(0, 0, 1) {
		key := t.Format(time.DateOnly)
		out.Daily = append(out.Daily, Daily{key, days[key]})
	}
	return out, rows.Err()
}
