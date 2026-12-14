// Package marketing owns campaign configuration and account-scoped delivery.
package marketing

import (
	"math"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode"

	apperrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

var (
	ErrMissing  = apperrors.NotFound("MARKETING_NOT_FOUND", "Marketing resource not found")
	ErrConflict = apperrors.Conflict("MARKETING_CONFLICT", "Campaign or delivery has changed")
	shanghai    = time.FixedZone("Asia/Shanghai", 8*60*60)
)

func Invalid(field string) error {
	return apperrors.BadRequest("MARKETING_INVALID", "Invalid marketing input").WithMetadata(map[string]string{"field": field})
}

type Text struct {
	ZH string `json:"zh-CN"`
	EN string `json:"en-US"`
}
type Action struct {
	Type string `json:"type"`
	URL  string `json:"url,omitempty"`
}
type Element struct {
	ID     string  `json:"id"`
	Type   string  `json:"type"`
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	W      float64 `json:"w"`
	H      float64 `json:"h"`
	Label  *Text   `json:"label,omitempty"`
	Action Action  `json:"action"`
}
type Layout struct {
	Width       int       `json:"width"`
	Height      int       `json:"height"`
	Radius      int       `json:"radius"`
	AssetID     *int64    `json:"asset_id"`
	ImageAction *Action   `json:"image_action"`
	Elements    []Element `json:"elements"`
}
type Card struct {
	Title   Text   `json:"title"`
	Summary Text   `json:"summary"`
	AssetID *int64 `json:"asset_id"`
}
type Creative struct {
	Card        *Card   `json:"card,omitempty"`
	Template    string  `json:"template"`
	Title       Text    `json:"title"`
	Body        Text    `json:"body"`
	MaskOpacity float64 `json:"mask_opacity"`
	Animation   string  `json:"animation"`
	Desktop     Layout  `json:"desktop"`
	Mobile      Layout  `json:"mobile"`
}
type Audience struct {
	Type         string     `json:"type"`
	From         *time.Time `json:"registered_from"`
	To           *time.Time `json:"registered_to"`
	AllowEnabled bool       `json:"allowlist_enabled"`
	Allow        []int64    `json:"allow_user_ids"`
	Exclude      []int64    `json:"exclude_user_ids"`
}
type Trigger struct {
	Type  string   `json:"type"`
	Paths []string `json:"paths"`
	Delay int      `json:"delay_ms"`
}
type Frequency struct {
	Type string `json:"type"`
	Days *int   `json:"interval_days"`
	Max  *int   `json:"max_impressions"`
}
type Input struct {
	Name      string     `json:"name"`
	Priority  int        `json:"priority"`
	Starts    *time.Time `json:"starts_at"`
	Ends      *time.Time `json:"ends_at"`
	Audience  Audience   `json:"audience"`
	Trigger   Trigger    `json:"trigger"`
	Frequency Frequency  `json:"frequency"`
	Creative  Creative   `json:"creative"`
}
type Campaign struct {
	Input
	ID      int64     `json:"id"`
	Version int64     `json:"version"`
	Status  string    `json:"status"`
	Created time.Time `json:"created_at"`
	Updated time.Time `json:"updated_at"`
}
type Scene struct {
	Path  string `json:"path"`
	Login bool   `json:"login"`
}

func consolePath(p string) bool {
	switch p {
	case "/dashboard", "/keys", "/group-monitor", "/model-tests", "/claude-pool", "/usage", "/errors", "/model-plaza", "/image-lab", "/video-lab", "/wallet", "/subscriptions", "/affiliate", "/sales", "/orders", "/invoices", "/profile":
		return true
	}
	return false
}

func (a Action) valid() bool {
	switch a.Type {
	case "community":
		return a.URL == ""
	case "internal":
		return consolePath(a.URL) || a.URL == "/docs" || a.URL == "/"
	case "external":
		u, err := url.Parse(a.URL)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Opaque != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
			return false
		}
		decoded, err := url.PathUnescape(a.URL)
		return err == nil && !strings.ContainsAny(decoded, "\\?#<>") && strings.IndexFunc(decoded, unicode.IsControl) < 0 && strings.IndexFunc(a.URL, unicode.IsSpace) < 0
	}
	return false
}

func (t Text) valid(publish bool) bool {
	return !strings.ContainsAny(t.ZH+t.EN, "<>\x00") && (!publish || strings.TrimSpace(t.ZH) != "" && strings.TrimSpace(t.EN) != "")
}

func (l Layout) valid(publish, requireAsset bool) bool {
	if l.Width <= 0 || l.Height <= 0 || l.Radius < 0 || l.Elements == nil || (l.AssetID != nil && *l.AssetID <= 0) || (requireAsset && l.AssetID == nil) || (l.ImageAction != nil && !l.ImageAction.valid()) {
		return false
	}
	seen := map[string]bool{"image": true, "invite": true, "copy": true}
	for _, e := range l.Elements {
		if strings.TrimSpace(e.ID) == "" || strings.ContainsAny(e.ID, "<>\x00") || seen[e.ID] || !e.Action.valid() || e.X < 0 || e.Y < 0 || e.W <= 0 || e.H <= 0 || e.X+e.W > 1+1e-9 || e.Y+e.H > 1+1e-9 {
			return false
		}
		seen[e.ID] = true
		if e.Label != nil && !e.Label.valid(publish) {
			return false
		}
		switch e.Type {
		case "qr":
			if math.Abs(e.W*float64(l.Width)-e.H*float64(l.Height)) > 0.01 {
				return false
			}
		case "button", "hotspot":
			if publish && e.Label == nil {
				return false
			}
		default:
			return false
		}
	}
	return true
}

func (in Input) validate(publish bool) error {
	if strings.TrimSpace(in.Name) == "" || strings.ContainsAny(in.Name, "<>\x00") {
		return Invalid("name")
	}
	if publish && in.Starts == nil {
		return Invalid("starts_at")
	}
	if in.Starts != nil && in.Ends != nil && !in.Starts.Before(*in.Ends) {
		return Invalid("ends_at")
	}
	a, t, f, c := in.Audience, in.Trigger, in.Frequency, in.Creative
	if a.Allow == nil || a.Exclude == nil {
		return Invalid("audience")
	}
	switch a.Type {
	case "all", "new":
	case "registered_range":
		if a.From == nil || a.To == nil || !a.From.Before(*a.To) {
			return Invalid("audience.registered_from")
		}
	default:
		return Invalid("audience.type")
	}
	if t.Delay < 0 || t.Paths == nil || (t.Type == "page") != (len(t.Paths) > 0) || !slices.Contains([]string{"page", "login", "first_entry"}, t.Type) || (t.Type == "first_entry" && f.Type != "once") {
		return Invalid("trigger")
	}
	for _, p := range t.Paths {
		if !consolePath(p) {
			return Invalid("trigger.paths")
		}
	}
	if !slices.Contains([]string{"once", "daily", "interval"}, f.Type) || (f.Max != nil && *f.Max <= 0) || (f.Type == "once" && (f.Max == nil || *f.Max != 1)) || (f.Type == "interval") != (f.Days != nil) || (f.Days != nil && *f.Days <= 0) {
		return Invalid("frequency")
	}
	if !slices.Contains([]string{"ticket", "poster", "image_text", "notice", "custom", "cutout"}, c.Template) {
		return Invalid("creative.template")
	}
	if c.MaskOpacity < 0 || c.MaskOpacity > 1 || !slices.Contains([]string{"none", "scale", "fade", "slide"}, c.Animation) {
		return Invalid("creative.animation")
	}
	requireText := publish && (c.Template == "ticket" || c.Template == "notice" || c.Template == "image_text")
	if !c.Title.valid(requireText) {
		return Invalid("creative.title")
	}
	if !c.Body.valid(requireText) {
		return Invalid("creative.body")
	}
	if card := c.Card; card != nil && (!card.Title.valid(false) || !card.Summary.valid(false) || (card.AssetID != nil && *card.AssetID <= 0)) {
		return Invalid("creative.card")
	}
	needsImage := publish && c.Template != "ticket" && c.Template != "notice"
	if !c.Desktop.valid(publish, needsImage) {
		return Invalid("creative.desktop")
	}
	if !c.Mobile.valid(publish, needsImage) {
		return Invalid("creative.mobile")
	}
	return nil
}

type account struct {
	id         int64
	registered time.Time
	optOut     bool
}

func (in Input) audienceReason(u account, now time.Time) string {
	a := in.Audience
	switch {
	case u.optOut:
		return "opt_out"
	case slices.Contains(a.Exclude, u.id):
		return "excluded"
	case in.Starts == nil:
		return "missing_start"
	case now.Before(*in.Starts):
		return "not_started"
	case in.Ends != nil && !now.Before(*in.Ends):
		return "ended"
	case a.Type == "new" && u.registered.Before(*in.Starts), a.Type == "registered_range" && (u.registered.Before(*a.From) || !u.registered.Before(*a.To)):
		return "audience_mismatch"
	case a.AllowEnabled && len(a.Allow) == 0:
		return "allowlist_empty"
	case a.AllowEnabled && !slices.Contains(a.Allow, u.id):
		return "not_allowlisted"
	}
	return "eligible"
}

func day(t time.Time) time.Time {
	y, m, d := t.In(shanghai).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, shanghai)
}

type history struct {
	count int
	last  *time.Time
}

func (in Input) reason(u account, now time.Time, scene Scene, h history) string {
	if r := in.audienceReason(u, now); r != "eligible" {
		return r
	}
	return in.triggerReason(now, scene, h)
}
func (in Input) triggerReason(now time.Time, scene Scene, h history) string {
	t := in.Trigger
	if !consolePath(scene.Path) || t.Type == "login" && !scene.Login || t.Type == "page" && !slices.Contains(t.Paths, scene.Path) {
		return "trigger_mismatch"
	}
	return in.frequencyReason(now, h)
}
func (in Input) frequencyReason(now time.Time, h history) string {
	f := in.Frequency
	if f.Max != nil && h.count >= *f.Max {
		return "cap_reached"
	}
	if h.last != nil {
		days := 1
		if f.Days != nil {
			days = *f.Days
		}
		if f.Type == "once" || int(day(now).Sub(day(*h.last))/(24*time.Hour)) < days {
			return "frequency_limited"
		}
	}
	return "eligible"
}

func (c Creative) clickTargets() []string {
	ids := []string{}
	if c.Template == "ticket" {
		ids = append(ids, "copy", "invite")
	}
	for _, l := range []Layout{c.Desktop, c.Mobile} {
		if l.ImageAction != nil {
			ids = append(ids, "image")
		}
		for _, e := range l.Elements {
			ids = append(ids, e.ID)
		}
	}
	return ids
}
