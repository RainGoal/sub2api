package marketing

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"

	apperrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	_ "golang.org/x/image/webp"
)

const MaxAssetBytes = 5 << 20

var (
	ErrTooLarge = apperrors.New(413, "MARKETING_ASSET_TOO_LARGE", "Image exceeds 5 MiB")
	ErrImage    = apperrors.New(415, "MARKETING_ASSET_INVALID", "Invalid static image")
)

type Asset struct {
	ID     int64  `json:"id"`
	MIME   string `json:"mime_type"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
	Size   int    `json:"size_bytes"`
	Data   []byte `json:"-"`
}

// The PNG and WebP decoders can accept just the first frame of a container.
func staticImage(data []byte, format string) bool {
	switch format {
	case "jpeg":
		return bytes.HasSuffix(data, []byte{0xff, 0xd9})
	case "png":
		for pos := 8; pos+12 <= len(data); {
			n := int(binary.BigEndian.Uint32(data[pos:]))
			kind := string(data[pos+4 : pos+8])
			if n > len(data)-pos-12 {
				return false
			}
			pos += n + 12
			switch kind {
			case "acTL", "fcTL", "fdAT":
				return false
			case "IEND":
				return pos == len(data)
			}
		}
	case "webp":
		if len(data) < 12 || int(binary.LittleEndian.Uint32(data[4:])) != len(data)-8 {
			return false
		}
		pos := 12
		for pos+8 <= len(data) {
			n := int(binary.LittleEndian.Uint32(data[pos+4:]))
			if n > len(data)-pos-8 {
				return false
			}
			switch string(data[pos : pos+4]) {
			case "ANIM", "ANMF":
				return false
			case "VP8X":
				if n < 1 || data[pos+8]&2 != 0 {
					return false
				}
			}
			pos += 8 + n + n%2
		}
		return pos == len(data)
	}
	return false
}
func decodeAsset(data []byte) (Asset, error) {
	var a Asset
	if len(data) > MaxAssetBytes {
		return a, ErrTooLarge
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > 4096 || cfg.Height > 4096 || !staticImage(data, format) {
		return a, ErrImage
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil || img.Bounds().Dx() != cfg.Width || img.Bounds().Dy() != cfg.Height {
		return a, ErrImage
	}
	return Asset{MIME: "image/" + format, Width: cfg.Width, Height: cfg.Height, Size: len(data), Data: data}, nil
}
func (s *Service) Upload(ctx context.Context, data []byte) (Asset, error) {
	a, err := decodeAsset(data)
	if err != nil {
		return a, err
	}
	err = s.db.QueryRowContext(ctx, `INSERT INTO marketing_assets(mime_type,width,height,content) VALUES($1,$2,$3,$4) RETURNING id`, a.MIME, a.Width, a.Height, data).Scan(&a.ID)
	return a, err
}

func (s *Service) UserAsset(ctx context.Context, user Session, id int64) (Asset, error) {
	if user.SID == "" {
		return Asset{}, ErrMissing
	}
	u, err := loadAccount(ctx, s.db, user.UserID)
	if err != nil {
		return Asset{}, err
	}
	if u.optOut {
		return Asset{}, ErrMissing
	}
	now := s.now()
	rows, err := s.db.QueryContext(ctx, `SELECT `+columns+`,'active' FROM marketing_campaigns WHERE `+active+` AND
 (creative->'desktop'->>'asset_id'=$2 OR creative->'mobile'->>'asset_id'=$2 OR creative->'card'->>'asset_id'=$2)`, now, fmt.Sprint(id))
	if err != nil {
		return Asset{}, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		c, err := scanCampaign(rows)
		if err != nil {
			return Asset{}, err
		}
		if c.audienceReason(u, now) == "eligible" {
			if err = rows.Close(); err != nil {
				return Asset{}, err
			}
			return s.AdminAsset(ctx, id)
		}
	}
	if err = rows.Err(); err != nil {
		return Asset{}, err
	}
	return Asset{}, ErrMissing
}
func (s *Service) AdminAsset(ctx context.Context, id int64) (Asset, error) {
	a := Asset{ID: id}
	err := s.db.QueryRowContext(ctx, `SELECT mime_type,width,height,size_bytes,content FROM marketing_assets WHERE id=$1`, id).Scan(&a.MIME, &a.Width, &a.Height, &a.Size, &a.Data)
	if errors.Is(err, sql.ErrNoRows) {
		return a, ErrMissing
	}
	return a, err
}
