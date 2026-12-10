package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

type opsAdvancedSettingsCAS interface {
	CompareAndSwapOpsAdvancedSettings(ctx context.Context, expected *string, value string) (bool, error)
}

type OpsGroupView struct {
	ID       string  `json:"id"`
	Name     string  `json:"name"`
	GroupIDs []int64 `json:"group_ids"`
	Platform string  `json:"platform,omitempty"`
}

type OpsGroupViewsSettings struct {
	GroupViews         []OpsGroupView `json:"group_views,omitempty"`
	DefaultGroupViewID string         `json:"default_group_view_id,omitempty"`
	PinnedGroupIDs     []int64        `json:"pinned_group_ids,omitempty"`
}

type OpsGroupViewsPatch struct {
	GroupViews         *[]OpsGroupView `json:"group_views"`
	DefaultGroupViewID *string         `json:"default_group_view_id"`
	PinnedGroupIDs     *[]int64        `json:"pinned_group_ids"`
}

var opsGroupViewIDPattern = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,64}$`)

func (s *OpsService) UpdateOpsGroupViews(ctx context.Context, patch OpsGroupViewsPatch) (*OpsGroupViewsSettings, error) {
	var updated OpsGroupViewsSettings
	err := s.mutateOpsAdvancedSettings(ctx, func(cfg *OpsAdvancedSettings) error {
		var err error
		updated, err = normalizeOpsGroupViews(patch.apply(cfg.OpsGroupViewsSettings))
		if err != nil {
			return infraerrors.BadRequest("OPS_GROUP_VIEWS_INVALID", err.Error())
		}
		cfg.OpsGroupViewsSettings = updated
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &updated, nil
}

// Serialize local writes with refresh and retry stale writes across instances.
func (s *OpsService) mutateOpsAdvancedSettings(ctx context.Context, mutate func(*OpsAdvancedSettings) error) error {
	if s == nil || s.settingRepo == nil {
		return errors.New("setting repository not initialized")
	}
	s.runtimeSettingsMu.Lock()
	defer s.runtimeSettingsMu.Unlock()
	cas, supportsCAS := s.settingRepo.(opsAdvancedSettingsCAS)
	for attempt := 0; attempt < 5; attempt++ {
		cfg := defaultOpsAdvancedSettingsForConfig(s.cfg)
		raw, err := s.settingRepo.GetValue(ctx, SettingKeyOpsAdvancedSettings)
		var expected *string
		switch {
		case err == nil:
			expected = &raw
			if err := json.Unmarshal([]byte(raw), cfg); err != nil {
				cfg = defaultOpsAdvancedSettingsForConfig(s.cfg)
			}
		case errors.Is(err, ErrSettingNotFound):
		default:
			return err
		}
		if err := mutate(cfg); err != nil {
			return err
		}
		normalizeOpsAdvancedSettings(cfg)
		encoded, err := json.Marshal(cfg)
		if err != nil {
			return err
		}
		if supportsCAS {
			swapped, err := cas.CompareAndSwapOpsAdvancedSettings(ctx, expected, string(encoded))
			if err != nil {
				return err
			}
			if !swapped {
				continue
			}
		} else if err := s.settingRepo.Set(ctx, SettingKeyOpsAdvancedSettings, string(encoded)); err != nil {
			return err
		}
		s.storeAdvancedSettingsSnapshotLocked(cfg)
		return nil
	}
	return infraerrors.Conflict("OPS_ADVANCED_SETTINGS_CONFLICT", "Ops settings were updated concurrently. Please retry.")
}

func (cfg OpsGroupViewsSettings) clone() OpsGroupViewsSettings {
	cfg.GroupViews = slices.Clone(cfg.GroupViews)
	for i := range cfg.GroupViews {
		cfg.GroupViews[i].GroupIDs = slices.Clone(cfg.GroupViews[i].GroupIDs)
	}
	cfg.PinnedGroupIDs = slices.Clone(cfg.PinnedGroupIDs)
	return cfg
}

func (patch OpsGroupViewsPatch) apply(cfg OpsGroupViewsSettings) OpsGroupViewsSettings {
	if patch.GroupViews != nil {
		cfg.GroupViews = *patch.GroupViews
	}
	if patch.DefaultGroupViewID != nil {
		cfg.DefaultGroupViewID = *patch.DefaultGroupViewID
	}
	if patch.PinnedGroupIDs != nil {
		cfg.PinnedGroupIDs = *patch.PinnedGroupIDs
	}
	return cfg
}

func normalizeOpsGroupViews(cfg OpsGroupViewsSettings) (OpsGroupViewsSettings, error) {
	if len(cfg.GroupViews) > 30 {
		return cfg, errors.New("group_views must contain at most 30 views")
	}
	cfg = cfg.clone()
	ids := make(map[string]struct{}, len(cfg.GroupViews))
	for i := range cfg.GroupViews {
		view := &cfg.GroupViews[i]
		view.ID = strings.TrimSpace(view.ID)
		view.Name = strings.TrimSpace(view.Name)
		view.Platform = strings.ToLower(strings.TrimSpace(view.Platform))
		if !opsGroupViewIDPattern.MatchString(view.ID) {
			return cfg, fmt.Errorf("group_views[%d].id is invalid", i)
		}
		if _, exists := ids[view.ID]; exists {
			return cfg, errors.New("group view IDs must be unique")
		}
		ids[view.ID] = struct{}{}
		if n := utf8.RuneCountInString(view.Name); n < 1 || n > 80 {
			return cfg, fmt.Errorf("group_views[%d].name must have 1 to 80 characters", i)
		}
		if view.Platform != "" && !domain.IsGroupPlatform(view.Platform) {
			return cfg, fmt.Errorf("group_views[%d].platform is invalid", i)
		}
		if err := validateOpsViewGroupIDs(view.GroupIDs, OpsMaxSelectedGroups); err != nil {
			return cfg, fmt.Errorf("group_views[%d].group_ids: %w", i, err)
		}
		slices.Sort(view.GroupIDs)
		view.GroupIDs = slices.Compact(view.GroupIDs)
		if view.GroupIDs == nil {
			view.GroupIDs = []int64{}
		}
	}
	cfg.DefaultGroupViewID = strings.TrimSpace(cfg.DefaultGroupViewID)
	if _, ok := ids[cfg.DefaultGroupViewID]; cfg.DefaultGroupViewID != "" && !ok {
		return cfg, errors.New("default_group_view_id must match a saved view")
	}
	if err := validateOpsViewGroupIDs(cfg.PinnedGroupIDs, 500); err != nil {
		return cfg, fmt.Errorf("pinned_group_ids: %w", err)
	}
	slices.Sort(cfg.PinnedGroupIDs)
	cfg.PinnedGroupIDs = slices.Compact(cfg.PinnedGroupIDs)
	return cfg, nil
}

func validateOpsViewGroupIDs(ids []int64, maxCount int) error {
	if len(ids) > maxCount {
		return fmt.Errorf("must contain at most %d group IDs", maxCount)
	}
	for _, id := range ids {
		if id <= 0 {
			return errors.New("group IDs must be positive")
		}
	}
	return nil
}
