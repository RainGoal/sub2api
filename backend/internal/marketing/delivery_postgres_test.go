//go:build integration

package marketing

import (
	"database/sql"
	"encoding/json"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func marketingDB(t *testing.T) *sql.DB {
	t.Helper()
	dsn := os.Getenv("SUB2API_MARKETING_TEST_DSN")
	if dsn == "" {
		t.Skip("set SUB2API_MARKETING_TEST_DSN to a disposable local PostgreSQL URL")
	}
	u, err := url.Parse(dsn)
	require.NoError(t, err)
	require.Contains(t, []string{"127.0.0.1", "localhost", "::1"}, u.Hostname())
	schema := "marketing_test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	db, err := sql.Open("postgres", u.String())
	require.NoError(t, err)
	_, err = db.Exec("CREATE SCHEMA " + schema)
	require.NoError(t, err)
	t.Cleanup(func() {
		_, err := db.Exec("DROP SCHEMA " + schema + " CASCADE")
		require.NoError(t, err)
		require.NoError(t, db.Close())
	})
	_, err = db.Exec(`CREATE TABLE users(id bigint PRIMARY KEY,email text,created_at timestamptz,deleted_at timestamptz)`)
	require.NoError(t, err)
	for range 2 {
		for _, name := range []string{"274_marketing_campaigns.sql", "275_marketing_campaigns_deleted_at.sql", "276_marketing_campaign_frequency.sql"} {
			migration, err := migrations.FS.ReadFile(name)
			require.NoError(t, err)
			_, err = db.Exec(string(migration))
			require.NoError(t, err)
		}
	}
	return db
}

func TestMarketingPostgres(t *testing.T) {
	ctx := t.Context()
	db := marketingDB(t)
	s := NewService(db)
	start := time.Date(2026, 6, 1, 15, 58, 0, 0, time.UTC)
	now := start.Add(-time.Minute)
	s.now = func() time.Time { return now }
	_, err := db.Exec(`INSERT INTO users VALUES (1,'one@example.invalid',$1,NULL),(2,'two@example.invalid',$1,NULL)`, start)
	require.NoError(t, err)
	res, err := s.ResolveUsers(ctx, []string{"1", "ONE@example.invalid", "bad", "3"})
	require.NoError(t, err)
	require.Len(t, res.Users, 1)
	require.Equal(t, []IdentifierError{{"bad", "invalid"}, {"3", "not_found"}}, res.Errors)
	asset, err := s.Upload(ctx, testPNG(t, 4))
	require.NoError(t, err)
	in := ticket(t, start)
	in.Audience.AllowEnabled = true
	in.Audience.Allow = []int64{1}
	in.Creative.Mobile.AssetID = &asset.ID
	in.Trigger.Type = "page"
	in.Trigger.Paths = []string{"/dashboard"}
	in.Frequency = Frequency{Type: "daily"}
	save := func(e Edit) Campaign {
		item, err := s.Save(ctx, e)
		require.NoError(t, err)
		return item
	}
	draft := save(Edit{Input: &in})
	require.Equal(t, "draft", draft.Status)
	c := save(Edit{ID: draft.ID, Version: 1, Action: "publish"})
	require.Equal(t, "scheduled", c.Status)
	_, err = s.Save(ctx, Edit{ID: c.ID, Version: 1, Action: "pause"})
	require.ErrorIs(t, err, ErrConflict)
	dupe := save(Edit{ID: c.ID, Version: c.Version, Action: "copy", Name: "clone"})
	require.Nil(t, dupe.Starts)
	require.Equal(t, "draft", dupe.Status)
	require.Equal(t, c.Audience.Allow, dupe.Audience.Allow)
	scene := Scene{Path: "/dashboard"}
	user := Session{1, "A"}
	_, err = s.UserAsset(ctx, user, asset.ID)
	require.ErrorIs(t, err, ErrMissing)
	now = start
	_, err = s.SetOptOuts(ctx, []int64{1, 99}, true)
	require.Error(t, err)
	flags, err := s.OptOutFlags(ctx, []int64{1})
	require.NoError(t, err)
	require.Empty(t, flags)
	_, err = s.SetOptOuts(ctx, []int64{1, 1}, true)
	require.NoError(t, err)
	people, total, err := s.OptOuts(ctx, Page{Number: 1, Size: 10, Search: "one@"})
	require.NoError(t, err)
	require.Len(t, people, 1)
	require.EqualValues(t, 1, total)
	sim := Simulation{Scene: scene, At: start, UserID: 1, Config: dupe.Input, CampaignID: &dupe.ID}
	d, err := s.Simulate(ctx, sim)
	require.NoError(t, err)
	require.Equal(t, "opt_out", d.Reason)
	_, err = s.SetOptOuts(ctx, []int64{1}, false)
	require.NoError(t, err)
	d, err = s.Simulate(ctx, sim)
	require.NoError(t, err)
	require.Equal(t, "missing_start", d.Reason)
	sim.Config = in
	d, err = s.Simulate(ctx, sim)
	require.NoError(t, err)
	require.True(t, d.Eligible)
	var count int
	require.NoError(t, db.QueryRow("SELECT count(*) FROM marketing_deliveries").Scan(&count))
	require.Zero(t, count)
	dupe = save(Edit{ID: dupe.ID, Version: dupe.Version, Input: &in})
	dupe = save(Edit{ID: dupe.ID, Version: dupe.Version, Action: "publish"})
	items, total, err := s.List(ctx, Page{Number: 1, Size: 10}, "active")
	require.NoError(t, err)
	require.EqualValues(t, 2, total)
	require.Equal(t, dupe.ID, items[0].ID)
	_, err = s.Save(ctx, Edit{ID: c.ID, Version: c.Version, Action: "delete"})
	require.ErrorIs(t, err, ErrConflict)
	_, err = s.UserAsset(ctx, Session{2, "A"}, asset.ID)
	require.ErrorIs(t, err, ErrMissing)
	img, err := s.UserAsset(ctx, user, asset.ID)
	require.NoError(t, err)
	require.Equal(t, asset.Data, img.Data)
	candidate, err := s.Resolve(ctx, user, scene)
	require.NoError(t, err)
	require.NotNil(t, candidate)
	require.Equal(t, c.ID, candidate.ID)
	body, err := json.Marshal(candidate)
	require.NoError(t, err)
	var output map[string]any
	require.NoError(t, json.Unmarshal(body, &output))
	require.Len(t, output, 4)
	require.Contains(t, output, "creative")
	require.Contains(t, output, "delay_ms")
	require.NotContains(t, string(body), "allow_user_ids")
	input := Claim{Scene: scene, CampaignID: c.ID, Version: c.Version, RequestID: uuid.NewString()}
	expired, err := s.Claim(ctx, user, input)
	require.NoError(t, err)
	require.NotNil(t, expired.ID)
	now = now.Add(30 * time.Second)
	_, err = s.Record(ctx, user, Event{ID: *expired.ID, Type: "impression"})
	require.ErrorIs(t, err, ErrConflict)
	stale, err := s.Claim(ctx, user, input)
	require.NoError(t, err)
	require.Nil(t, stale.ID)
	stats, err := s.Stats(ctx, c.ID, "", "")
	require.NoError(t, err)
	require.Len(t, stats.Daily, 30)
	require.Equal(t, Metrics{}, stats.Summary)

	sessions := []Session{user, {1, "B"}}
	claims := []Claim{input, input}
	results := make([]Reservation, 2)
	errs := make([]error, 2)
	var wg sync.WaitGroup
	for i := range sessions {
		claims[i].RequestID = uuid.NewString()
		wg.Go(func() {
			results[i], errs[i] = s.Claim(ctx, sessions[i], claims[i])
		})
	}
	wg.Wait()
	require.NoError(t, errs[0])
	require.NoError(t, errs[1])
	require.NotEqual(t, results[0].ID == nil, results[1].ID == nil)
	win := 0
	if results[0].ID == nil {
		win = 1
	}
	user = sessions[win]
	r := results[win]
	require.EqualValues(t, 30000, r.RemainingMS)
	now = now.Add(2 * time.Second)
	again, err := s.Claim(ctx, user, claims[win])
	require.NoError(t, err)
	require.EqualValues(t, 28000, again.RemainingMS)
	require.Equal(t, *r.ID, *again.ID)
	require.True(t, r.Expires.Equal(*again.Expires))
	ev := Event{ID: *r.ID, Type: "close"}
	_, err = s.Record(ctx, user, ev)
	require.ErrorIs(t, err, ErrConflict)
	for _, other := range []Session{sessions[1-win], {2, user.SID}} {
		_, err = s.Record(ctx, other, ev)
		require.ErrorIs(t, err, ErrMissing)
	}
	record := func(e Event) {
		for _, want := range []bool{true, false} {
			ok, err := s.Record(ctx, user, e)
			require.NoError(t, err)
			require.Equal(t, want, ok)
		}
	}
	record(Event{ID: ev.ID, Type: "impression"})
	candidate, err = s.Resolve(ctx, sessions[1-win], scene)
	require.NoError(t, err)
	require.NotNil(t, candidate)
	require.Equal(t, dupe.ID, candidate.ID)
	// A different campaign can reach the same session, but not repeat on another device.
	other := Claim{Scene: scene, CampaignID: dupe.ID, Version: dupe.Version, RequestID: uuid.NewString()}
	second, err := s.Claim(ctx, user, other)
	require.NoError(t, err)
	require.NotNil(t, second.ID)
	record(Event{ID: *second.ID, Type: "impression"})
	for _, session := range sessions {
		candidate, err = s.Resolve(ctx, session, scene)
		require.NoError(t, err)
		require.Nil(t, candidate)
	}
	now = now.Add(24 * time.Hour)
	candidate, err = s.Resolve(ctx, user, scene)
	require.NoError(t, err)
	require.NotNil(t, candidate)
	require.Equal(t, c.ID, candidate.ID)
	join := "join"
	record(Event{ID: ev.ID, Type: "click", Element: &join})
	record(ev)
	input.RequestID = uuid.NewString()
	next, err := s.Claim(ctx, user, input)
	require.NoError(t, err)
	require.NotNil(t, next.ID)
	record(Event{ID: *next.ID, Type: "impression"})
	stats, err = s.Stats(ctx, c.ID, "2026-06-01", "2026-06-03")
	require.NoError(t, err)
	require.Equal(t, Metrics{2, 1, 1, 1, 1, 1, 0.5, 0.5}, stats.Summary)
	require.EqualValues(t, 1, stats.Daily[0].Clicks)
	require.EqualValues(t, 0, stats.Daily[1].Clicks)
	require.Equal(t, Metrics{}, stats.Daily[2].Metrics)
	end := now.Add(time.Minute)
	in.Ends = &end
	c = save(Edit{ID: c.ID, Version: c.Version, Input: &in})
	c = save(Edit{ID: c.ID, Version: c.Version, Action: "pause"})
	now = end
	c, err = s.Get(ctx, c.ID)
	require.NoError(t, err)
	require.Equal(t, "ended", c.Status)
	_, err = s.Save(ctx, Edit{ID: c.ID, Version: c.Version, Action: "publish"})
	require.ErrorIs(t, err, ErrConflict)
	_, err = s.Save(ctx, Edit{ID: c.ID, Version: c.Version - 1, Action: "delete"})
	require.ErrorIs(t, err, ErrConflict)
	save(Edit{ID: c.ID, Version: c.Version, Action: "delete"})
	_, err = s.Get(ctx, c.ID)
	require.ErrorIs(t, err, ErrMissing)
	_, total, err = s.List(ctx, Page{Number: 1, Size: 10}, "")
	require.NoError(t, err)
	require.EqualValues(t, 1, total)
	require.NoError(t, db.QueryRow("SELECT count(*) FROM marketing_deliveries WHERE campaign_id=$1", c.ID).Scan(&count))
	require.Positive(t, count)
}

func TestMarketingCenter(t *testing.T) {
	ctx := t.Context()
	db := marketingDB(t)
	s := NewService(db)
	now := s.now()
	s.now = func() time.Time { return now }
	_, err := db.Exec(`INSERT INTO users VALUES (1,'one@example.invalid',$1,NULL),(2,'two@example.invalid',$1,NULL)`, now)
	require.NoError(t, err)
	user, scene := Session{1, "A"}, Scene{Path: "/dashboard"}
	in := ticket(t, now)
	in.Audience.AllowEnabled = true
	in.Audience.Allow = []int64{1}
	asset, err := s.Upload(ctx, testPNG(t, 5))
	require.NoError(t, err)
	in.Creative.Card = &Card{Title: Text{ZH: "领取"}, AssetID: &asset.ID}
	publish := func(priority int) Campaign {
		in.Priority = priority
		c, err := s.Save(ctx, Edit{Input: &in})
		require.NoError(t, err)
		c, err = s.Save(ctx, Edit{ID: c.ID, Version: c.Version, Action: "publish"})
		require.NoError(t, err)
		return c
	}
	a, b := publish(1), publish(9)
	in.Trigger.Type = "login"
	login := publish(15)
	list := func(who Session) Center {
		v, err := s.Center(ctx, who, scene)
		require.NoError(t, err)
		return v
	}
	center := list(user)
	require.True(t, center.Enabled)
	require.Len(t, center.Items, 3)
	require.Equal(t, login.ID, center.Items[0].ID)
	require.False(t, center.Items[0].Automatic)
	require.True(t, center.Items[1].Automatic)
	require.Equal(t, b.ID, center.Items[1].ID)
	require.Equal(t, a.ID, center.Items[2].ID)
	require.Empty(t, list(Session{2, "B"}).Items)
	_, err = s.UserAsset(ctx, user, asset.ID)
	require.NoError(t, err)
	_, err = s.UserAsset(ctx, Session{2, "B"}, asset.ID)
	require.ErrorIs(t, err, ErrMissing)
	claim := func(c Campaign, mode string) Reservation {
		v, err := s.Claim(ctx, user, Claim{Scene: scene, CampaignID: c.ID, Version: c.Version, RequestID: uuid.NewString(), Mode: mode})
		require.NoError(t, err)
		return v
	}
	require.Nil(t, claim(login, "auto").ID)
	require.Nil(t, claim(a, "").ID)
	r := claim(a, "manual")
	require.NotNil(t, r.ID)
	require.Nil(t, claim(b, "auto").ID)
	_, err = s.Record(ctx, user, Event{ID: *r.ID, Type: "impression"})
	require.NoError(t, err)
	require.True(t, claim(a, "manual").ViewOnly)
	require.Nil(t, claim(a, "auto").ID)
	stats, err := s.Stats(ctx, b.ID, "", "")
	require.NoError(t, err)
	require.Zero(t, stats.Summary.Impressions)
	_, err = s.SetOptOuts(ctx, []int64{1}, true)
	require.NoError(t, err)
	require.False(t, list(user).Enabled)
	require.Empty(t, list(user).Items)
	require.Equal(t, Reservation{}, claim(a, "manual"))
	_, err = s.UserAsset(ctx, user, asset.ID)
	require.ErrorIs(t, err, ErrMissing)
}
