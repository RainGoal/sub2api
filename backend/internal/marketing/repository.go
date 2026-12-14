package marketing

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/mail"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/lib/pq"
)

type Service struct {
	db  *sql.DB
	now func() time.Time
}

func NewService(db *sql.DB) *Service {
	return &Service{db: db, now: func() time.Time { return time.Now().UTC().Truncate(time.Microsecond) }}
}

type queryer interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func transaction[T any](ctx context.Context, db *sql.DB, fn func(*sql.Tx) (T, error)) (T, error) {
	var zero T
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return zero, err
	}
	defer func() { _ = tx.Rollback() }()
	result, err := fn(tx)
	if err != nil {
		return zero, err
	}
	return result, tx.Commit()
}

const columns = `id,version,name,priority,starts_at,ends_at,audience,trigger_config,frequency,creative,created_at,updated_at`
const statusExpr = `CASE WHEN state IN ('draft','ended') THEN state
 WHEN ends_at <= $1 THEN 'ended' WHEN state='paused' THEN 'paused'
 WHEN starts_at > $1 THEN 'scheduled' ELSE 'active' END`
const active = `deleted_at IS NULL AND state='published' AND starts_at <= $1 AND (ends_at IS NULL OR ends_at > $1)`

func scanCampaign(row interface{ Scan(...any) error }, extra ...any) (Campaign, error) {
	var c Campaign
	var a, t, f, v []byte
	fields := []any{&c.ID, &c.Version, &c.Name, &c.Priority, &c.Starts, &c.Ends, &a, &t, &f, &v, &c.Created, &c.Updated, &c.Status}
	err := row.Scan(append(fields, extra...)...)
	if errors.Is(err, sql.ErrNoRows) {
		return c, ErrMissing
	}
	if err != nil {
		return c, err
	}
	for _, part := range []struct {
		raw []byte
		out any
	}{{a, &c.Audience}, {t, &c.Trigger}, {f, &c.Frequency}, {v, &c.Creative}} {
		if err = json.Unmarshal(part.raw, part.out); err != nil {
			return c, err
		}
	}
	return c, nil
}
func getCampaign(ctx context.Context, q queryer, id int64, at time.Time) (Campaign, error) {
	return scanCampaign(q.QueryRowContext(ctx, `SELECT `+columns+","+statusExpr+` FROM marketing_campaigns WHERE id=$2 AND deleted_at IS NULL`, at, id))
}
func (s *Service) Get(ctx context.Context, id int64) (Campaign, error) {
	return getCampaign(ctx, s.db, id, s.now())
}

type Page struct {
	Search       string
	Number, Size int
}

func (s *Service) List(ctx context.Context, p Page, status string) ([]Campaign, int64, error) {
	if !slices.Contains([]string{"", "active", "scheduled", "ended", "paused", "draft"}, status) {
		return nil, 0, Invalid("status")
	}
	const filter = ` FROM marketing_campaigns WHERE deleted_at IS NULL AND strpos(lower(name),lower($2))>0 AND ($3='' OR (` + statusExpr + `)=$3)`
	now := s.now()
	var total int64
	if err := s.db.QueryRowContext(ctx, "SELECT count(*)"+filter, now, p.Search, status).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.db.QueryContext(ctx, "SELECT "+columns+","+statusExpr+filter+` ORDER BY created_at DESC,id DESC LIMIT $4 OFFSET $5`, now, p.Search, status, p.Size, (p.Number-1)*p.Size)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = rows.Close() }()
	items := []Campaign{}
	for rows.Next() {
		c, err := scanCampaign(rows)
		if err != nil {
			return nil, 0, err
		}
		items = append(items, c)
	}
	return items, total, rows.Err()
}

func distinct(ids []int64) []int64 {
	out := slices.Clone(ids)
	slices.Sort(out)
	return slices.Compact(out)
}

func references(ctx context.Context, q queryer, in Input) error {
	users := distinct(slices.Concat(in.Audience.Allow, in.Audience.Exclude))
	if len(users) > 0 {
		var n int
		if err := q.QueryRowContext(ctx, `SELECT count(*) FROM users WHERE deleted_at IS NULL AND id=ANY($1)`, pq.Array(users)).Scan(&n); err != nil {
			return err
		}
		if n != len(users) {
			return Invalid("audience")
		}
	}
	ids := []*int64{in.Creative.Desktop.AssetID, in.Creative.Mobile.AssetID}
	if card := in.Creative.Card; card != nil {
		ids = append(ids, card.AssetID)
	}
	for _, id := range ids {
		if id != nil {
			var ok bool
			if err := q.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM marketing_assets WHERE id=$1)`, *id).Scan(&ok); err != nil {
				return err
			}
			if !ok {
				return Invalid("creative.asset_id")
			}
		}
	}
	return nil
}

func stateChange(status, action string) (string, error) {
	switch action {
	case "publish":
		if status == "draft" || status == "paused" {
			return "published", nil
		}
	case "pause":
		if status == "scheduled" || status == "active" {
			return "paused", nil
		}
	case "end":
		if status == "scheduled" || status == "active" || status == "paused" {
			return "ended", nil
		}
	default:
		return "", Invalid("action")
	}
	return "", ErrConflict
}

type Edit struct {
	ID, Version  int64
	Action, Name string
	Input        *Input
}

func (s *Service) Save(ctx context.Context, e Edit) (Campaign, error) {
	return transaction(ctx, s.db, func(tx *sql.Tx) (Campaign, error) {
		var c Campaign
		state := "draft"
		if e.ID != 0 {
			var version int64
			err := tx.QueryRowContext(ctx, `SELECT version,state FROM marketing_campaigns WHERE id=$1 AND deleted_at IS NULL FOR UPDATE`, e.ID).Scan(&version, &state)
			if errors.Is(err, sql.ErrNoRows) {
				return c, ErrMissing
			}
			if err != nil {
				return c, err
			}
			if version != e.Version {
				return c, ErrConflict
			}
		}
		now := s.now()
		if e.ID != 0 {
			var err error
			c, err = getCampaign(ctx, tx, e.ID, now)
			if err != nil {
				return c, err
			}
			switch {
			case e.Input != nil:
				if c.Status == "ended" {
					return c, ErrConflict
				}
			case e.Action == "delete":
				if c.Status != "ended" {
					return c, ErrConflict
				}
				err = tx.QueryRowContext(ctx, `UPDATE marketing_campaigns SET state='ended',deleted_at=$1,
 updated_at=$1,version=version+1 WHERE id=$2 RETURNING version,updated_at`, now, c.ID).Scan(&c.Version, &c.Updated)
				return c, err
			case e.Action == "copy":
				c.ID, c.Name, c.Starts, c.Ends, state = 0, e.Name, nil, nil, "draft"
			default:
				state, err = stateChange(c.Status, e.Action)
				if err != nil {
					return c, err
				}
			}
		}
		if e.Input != nil {
			c.Input = *e.Input
		}
		if e.Input != nil || e.Action == "publish" || e.Action == "copy" {
			if err := c.validate(state != "draft"); err != nil {
				return c, err
			}
			if state != "draft" && c.Ends != nil && !now.Before(*c.Ends) {
				return c, Invalid("ends_at")
			}
			c.Audience.Allow = distinct(c.Audience.Allow)
			c.Audience.Exclude = distinct(c.Audience.Exclude)
			if err := references(ctx, tx, c.Input); err != nil {
				return c, err
			}
		}
		args := []any{state, c.Name, c.Priority, c.Starts, c.Ends}
		for _, part := range []any{c.Audience, c.Trigger, c.Frequency, c.Creative} {
			raw, err := json.Marshal(part)
			if err != nil {
				return c, err
			}
			args = append(args, string(raw))
		}
		args = append(args, now)
		stmt := `INSERT INTO marketing_campaigns(state,name,priority,starts_at,ends_at,audience,trigger_config,frequency,creative,created_at,updated_at)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$10) RETURNING id`
		if c.ID != 0 {
			stmt = `UPDATE marketing_campaigns SET state=$1,name=$2,priority=$3,starts_at=$4,ends_at=$5,audience=$6,trigger_config=$7,frequency=$8,creative=$9,updated_at=$10,version=version+1 WHERE id=$11 RETURNING id`
			args = append(args, c.ID)
		}
		if err := tx.QueryRowContext(ctx, stmt, args...).Scan(&c.ID); err != nil {
			return c, err
		}
		return getCampaign(ctx, tx, c.ID, now)
	})
}

type User struct {
	ID    int64  `json:"id"`
	Email string `json:"email"`
}
type IdentifierError struct {
	Identifier string `json:"identifier"`
	Reason     string `json:"reason"`
}
type Resolution struct {
	Users  []User            `json:"users"`
	Errors []IdentifierError `json:"errors"`
}

func (s *Service) ResolveUsers(ctx context.Context, identifiers []string) (Resolution, error) {
	result := Resolution{[]User{}, []IdentifierError{}}
	if len(identifiers) == 0 {
		return result, Invalid("identifiers")
	}
	ids, emails := []int64{}, []string{}
	keys := make([]string, len(identifiers))
	for i, raw := range identifiers {
		key := strings.ToLower(strings.TrimSpace(raw))
		if id, err := strconv.ParseInt(key, 10, 64); err == nil && id > 0 && !strings.HasPrefix(key, "+") {
			ids = append(ids, id)
			keys[i] = strconv.FormatInt(id, 10)
		} else if a, err := mail.ParseAddress(key); err == nil && a.Address == key {
			emails = append(emails, key)
			keys[i] = key
		}
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id,email FROM users WHERE deleted_at IS NULL AND (id=ANY($1) OR lower(trim(email))=ANY($2))`, pq.Array(ids), pq.Array(emails))
	if err != nil {
		return result, err
	}
	defer func() { _ = rows.Close() }()
	matches := map[string]User{}
	for rows.Next() {
		var u User
		if err = rows.Scan(&u.ID, &u.Email); err != nil {
			return result, err
		}
		matches[strconv.FormatInt(u.ID, 10)] = u
		k := strings.ToLower(strings.TrimSpace(u.Email))
		if _, dup := matches[k]; dup {
			matches[k] = User{}
		} else {
			matches[k] = u
		}
	}
	seen := map[int64]bool{}
	for i, k := range keys {
		u, ok := matches[k]
		if !ok || u.ID == 0 {
			reason := "not_found"
			if k == "" || ok {
				reason = "invalid"
			}
			result.Errors = append(result.Errors, IdentifierError{identifiers[i], reason})
		} else if !seen[u.ID] {
			result.Users = append(result.Users, u)
			seen[u.ID] = true
		}
	}
	return result, rows.Err()
}

func (s *Service) OptOutFlags(ctx context.Context, ids []int64) (map[int64]bool, error) {
	flags := map[int64]bool{}
	if len(ids) == 0 {
		return flags, nil
	}
	rows, err := s.db.QueryContext(ctx, `SELECT user_id FROM marketing_opt_outs WHERE user_id=ANY($1)`, pq.Array(ids))
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id int64
		if err = rows.Scan(&id); err != nil {
			return nil, err
		}
		flags[id] = true
	}
	return flags, rows.Err()
}

func (s *Service) OptOuts(ctx context.Context, p Page) ([]User, int64, error) {
	const filter = ` FROM users u JOIN marketing_opt_outs o ON o.user_id=u.id
 WHERE u.deleted_at IS NULL AND (u.id::text=$1 OR strpos(lower(u.email),lower($1))>0)`
	var total int64
	if err := s.db.QueryRowContext(ctx, "SELECT count(*)"+filter, p.Search).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.db.QueryContext(ctx, "SELECT u.id,u.email"+filter+" ORDER BY u.id LIMIT $2 OFFSET $3", p.Search, p.Size, (p.Number-1)*p.Size)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = rows.Close() }()
	users := []User{}
	for rows.Next() {
		var u User
		if err = rows.Scan(&u.ID, &u.Email); err != nil {
			return nil, 0, err
		}
		users = append(users, u)
	}
	return users, total, rows.Err()
}

func (s *Service) SetOptOuts(ctx context.Context, ids []int64, value bool) ([]int64, error) {
	ids = distinct(ids)
	if len(ids) == 0 {
		return nil, Invalid("user_ids")
	}
	return transaction(ctx, s.db, func(tx *sql.Tx) ([]int64, error) {
		// Lock in ID order, using the same account lock as claim and impression.
		var n int
		err := tx.QueryRowContext(ctx, `SELECT count(*) FROM (SELECT id FROM users WHERE id=ANY($1) AND deleted_at IS NULL ORDER BY id FOR UPDATE) locked`, pq.Array(ids)).Scan(&n)
		if err != nil {
			return nil, err
		}
		if n != len(ids) {
			return nil, Invalid("user_ids")
		}
		stmt := `DELETE FROM marketing_opt_outs WHERE user_id=ANY($1)`
		if value {
			stmt = `INSERT INTO marketing_opt_outs(user_id) SELECT unnest($1::bigint[]) ON CONFLICT DO NOTHING`
		}
		_, err = tx.ExecContext(ctx, stmt, pq.Array(ids))
		return ids, err
	})
}
