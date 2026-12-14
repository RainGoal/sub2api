package marketing

import (
	"bytes"
	"encoding/json"
	"image"
	"image/png"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func ticket(t *testing.T, at time.Time) Input {
	t.Helper()
	doc, err := os.ReadFile("../../../docs/marketing-campaigns-v1.md")
	require.NoError(t, err)
	_, rest, ok := bytes.Cut(doc, []byte("\x60\x60\x60json"))
	require.True(t, ok)
	raw, _, ok := bytes.Cut(rest, []byte("\x60\x60\x60"))
	require.True(t, ok)
	var in Input
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	require.NoError(t, dec.Decode(&in))
	require.NoError(t, in.validate(false))
	require.Error(t, in.validate(true))
	in.Starts = &at
	require.NoError(t, in.validate(true))
	return in
}

func TestMarketingEligibility(t *testing.T) {
	start := time.Date(2026, 1, 1, 15, 59, 59, 0, time.UTC)
	end := start.Add(time.Hour)
	in := ticket(t, start)
	in.Ends = &end
	u := account{id: 1, registered: start}
	require.Equal(t, "eligible", in.audienceReason(u, start))
	require.Equal(t, "not_started", in.audienceReason(u, start.Add(-1)))
	require.Equal(t, "ended", in.audienceReason(u, end))
	u.registered = start.Add(-1)
	in.Audience.AllowEnabled = true
	require.Equal(t, "audience_mismatch", in.audienceReason(u, start))
	in.Audience.Type = "registered_range"
	in.Audience.From, in.Audience.To = &start, &end
	u.registered = end
	require.Equal(t, "audience_mismatch", in.audienceReason(u, start))
	u.registered = start
	require.Equal(t, "allowlist_empty", in.audienceReason(u, start))
	in.Audience.Allow = []int64{2}
	require.Equal(t, "not_allowlisted", in.audienceReason(u, start))
	in.Audience.Allow = []int64{1}
	in.Audience.Exclude = []int64{1}
	require.Equal(t, "excluded", in.audienceReason(u, end))
	u.optOut = true
	require.Equal(t, "opt_out", in.audienceReason(u, end))
	u.optOut = false
	in.Audience.Exclude = []int64{}
	in.Trigger.Type = "login"
	scene := Scene{Path: "/dashboard"}
	h := history{1, &start}
	require.Equal(t, "trigger_mismatch", in.reason(u, start, scene, h))
	scene.Login = true
	require.Equal(t, "cap_reached", in.reason(u, start, scene, h))
	in.Frequency = Frequency{Type: "daily"}
	require.Equal(t, "frequency_limited", in.reason(u, start, scene, h))
	require.Equal(t, "eligible", in.reason(u, start.Add(time.Second), scene, h))
	in.Trigger = Trigger{Type: "page", Paths: []string{"/keys"}}
	days := 2
	in.Frequency = Frequency{Type: "interval", Days: &days}
	in.Ends = nil
	require.Equal(t, "trigger_mismatch", in.reason(u, start, scene, h))
	scene.Path = "/keys"
	require.Equal(t, "frequency_limited", in.reason(u, start.Add(time.Second), scene, h))
	require.Equal(t, "eligible", in.reason(u, start.Add(25*time.Hour), scene, h))
}

func TestImageOnlyMarketing(t *testing.T) {
	for _, template := range []string{"poster", "custom", "cutout", "ticket", "notice", "image_text"} {
		in := ticket(t, time.Now())
		id := int64(1)
		in.Creative.Template = template
		in.Creative.Title, in.Creative.Body = Text{}, Text{}
		for _, l := range []*Layout{&in.Creative.Desktop, &in.Creative.Mobile} {
			l.AssetID, l.Elements = &id, []Element{}
			l.ImageAction = &Action{"external", "https://example.org/"}
		}
		switch template {
		case "poster", "custom", "cutout":
			require.NoError(t, in.validate(true), template)
			in.Creative.Title.ZH = "<unsafe>"
			require.Error(t, in.validate(true))
		default:
			require.Error(t, in.validate(true), template)
		}
	}
}

func TestMarketingValidation(t *testing.T) {
	for _, a := range []Action{{"external", "//example.org"}, {"external", "http://example.org"}, {"external", "https://name@example.org"}, {"external", "https://example.org/?next=x"}, {"external", "https://example.org/%0a"}, {"internal", "/login"}, {"internal", "/dashboard?url=x"}, {"internal", "/payment/result"}, {"community", "javascript:x"}} {
		require.False(t, a.valid(), a)
	}
	require.True(t, Action{"external", "https://example.org/"}.valid())
	for _, change := range []func(*Creative){
		func(c *Creative) { c.Title.EN = "" },
		func(c *Creative) { c.Body.ZH = "<script>" },
		func(c *Creative) { c.Template = "poster" },
		func(c *Creative) { c.Desktop.Elements[0].H = 0.1 },
		func(c *Creative) { c.Mobile.Elements[0].X = 0.9 },
		func(c *Creative) { c.Mobile.Elements[1].ID = "invite" },
		func(c *Creative) { c.Mobile.Elements[1].Label = nil },
	} {
		in := ticket(t, time.Now())
		change(&in.Creative)
		require.Error(t, in.validate(true))
	}
}

func testPNG(t *testing.T, width int) []byte {
	var b bytes.Buffer
	require.NoError(t, png.Encode(&b, image.NewNRGBA(image.Rect(0, 0, width, 2))))
	return b.Bytes()
}
func TestMarketingAssetValidation(t *testing.T) {
	data := testPNG(t, 2)
	a, err := decodeAsset(data)
	require.NoError(t, err)
	require.Equal(t, "image/png", a.MIME)
	for _, bad := range [][]byte{[]byte("<svg/>"), data[:len(data)-8], append(data, 0), testPNG(t, 4097), bytes.Replace(data, []byte("IDAT"), []byte("acTL"), 1)} {
		_, err = decodeAsset(bad)
		require.ErrorIs(t, err, ErrImage)
	}
	_, err = decodeAsset(make([]byte, MaxAssetBytes+1))
	require.ErrorIs(t, err, ErrTooLarge)
}

func TestMarketingCard(t *testing.T) {
	in := ticket(t, time.Now())
	in.Creative.Card = &Card{Title: Text{ZH: "New"}}
	require.NoError(t, in.validate(true))
	in.Creative.Card.Summary.EN = "<unsafe>"
	require.Error(t, in.validate(true))
	id := int64(-1)
	in.Creative.Card = &Card{AssetID: &id}
	require.Error(t, in.validate(true))
}
