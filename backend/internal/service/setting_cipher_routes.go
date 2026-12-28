package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
)

type cipherAccountReader interface {
	GetByIDs(context.Context, []int64) ([]*Account, error)
}
type cipherChannelReader interface {
	GetChannelIDByGroupID(context.Context, int64) (int64, error)
}

func (s *SettingService) SetCipherRouteReaders(accounts cipherAccountReader, channels cipherChannelReader) {
	s.cipherAccounts, s.cipherChannels = accounts, channels
}

// Bump on incompatible changes to native Responses normalization. Credentials
// and raw upstream/proxy addresses are never included in the settings DTO.
const cipherAdapterVersion = "native-responses-v2.1"

func cipherRoute(a *Account) string {
	if a == nil || !a.IsOpenAIApiKey() || a.IsOpenAIPassthroughEnabled() || shouldForwardOpenAIResponsesViaRawChatCompletions(a) {
		return ""
	}
	base := a.GetOpenAIBaseURL()
	if a.UsesNativeCNResponses() && a.IsAdaptiveAPIProtocol() {
		base = a.GetCNProtocolBaseURL(APIProtocolResponses)
	}
	if base == "" {
		return ""
	}
	proxy := "direct"
	if a.ProxyID != nil {
		p := a.Proxy
		if p == nil || p.ID != *a.ProxyID {
			return ""
		}
		var backup int64
		if p.BackupProxyID != nil {
			backup = *p.BackupProxyID
		}
		proxy = fmt.Sprintf("%d/%q/%q/%d/%q/%d", p.ID, p.Protocol, p.Host, p.Port, p.FallbackMode, backup)
	}
	return collaborationHash(fmt.Sprintf("%s/%q/%q/%q/%q/%q", cipherAdapterVersion, a.Platform, a.GetAPIProtocol(), a.GetAccountMode(), base, proxy))
}

func (s *SettingService) bindCipherRoutes(ctx context.Context, old, p *CipherRecoverySettings) error {
	if p == nil {
		return nil
	}
	p.Channels = nil
	if len(p.Targets) == 0 {
		return nil
	}
	// Ignore all client-provided attestations. Existing entries, including
	// unverified legacy ones, can never be renewed by an ordinary edit.
	existing := map[CipherRecoveryTarget]string{}
	if old != nil {
		for _, target := range old.Targets {
			route := target.Route
			target.Route = ""
			existing[target] = route
		}
	}
	var ids []int64
	for i, t := range p.Targets {
		t.Route = ""
		route, ok := existing[t]
		p.Targets[i].Route = route
		if !ok {
			ids = append(ids, t.AccountID)
		}
	}
	if len(ids) > 0 {
		if s.cipherAccounts == nil || s.cipherChannels == nil {
			return ErrCipherTargetUnavailable
		}
		accounts, err := s.cipherAccounts.GetByIDs(ctx, ids)
		if err != nil {
			return err
		}
		routes := map[int64]string{}
		for _, a := range accounts {
			if a != nil {
				routes[a.ID] = cipherRoute(a)
			}
		}
		for i, t := range p.Targets {
			t.Route = ""
			if _, ok := existing[t]; ok {
				continue
			}
			if routes[t.AccountID] == "" {
				return ErrCipherTargetUnavailable
			}
			p.Targets[i].Route = routes[t.AccountID]
		}
	}
	p.Channels = make(map[int64]int64)
	for _, group := range p.GroupIDs {
		if old != nil && len(old.Targets) > 0 && slices.Contains(old.GroupIDs, group) && len(ids) != len(p.Targets) {
			if id, ok := old.Channels[group]; ok {
				p.Channels[group] = id
			}
			continue
		}
		if s.cipherChannels == nil {
			return ErrCipherTargetUnavailable
		}
		id, err := s.cipherChannels.GetChannelIDByGroupID(ctx, group)
		if err != nil {
			return err
		}
		p.Channels[group] = id
	}
	return nil
}

func (s *SettingService) matchesCipherRoute(ctx context.Context, group int64, target CipherRecoveryTarget, p *CipherRecoverySettings) bool {
	if target.Route == "" || p == nil || !slices.Contains(p.Targets, target) || s.cipherChannels == nil {
		return false
	}
	expected, ok := p.Channels[group]
	if !ok {
		return false
	}
	id, err := s.cipherChannels.GetChannelIDByGroupID(ctx, group)
	return err == nil && id == expected
}

var ErrCollaborationChanged = errors.New("collaboration settings changed; reload before saving")
var ErrCipherTargetUnavailable = errors.New("unavailable native Responses recovery target")

func (p OpenAICollaborationSettings) Revision() string {
	raw, _ := json.Marshal(p.clone())
	return collaborationHash(string(raw))
}

type collaborationRevisionKey struct{}

func WithCollaborationRevision(ctx context.Context, revision string) context.Context {
	return context.WithValue(ctx, collaborationRevisionKey{}, revision)
}

type collaborationCAS interface {
	CompareAndSwapCollaborationSettings(context.Context, *string, map[string]string) (bool, error)
}

// Called under openAICollaborationMu. Keep all keys in the same transaction,
// including the compare-and-swap against the original serialized row.
func (s *SettingService) saveCollaboration(ctx context.Context, updates map[string]string, next *OpenAICollaborationSettings) error {
	const key = SettingKeyOpenAICollaborationSettings
	revision, check := ctx.Value(collaborationRevisionKey{}).(string)
	if !check && next.CipherRecovery == nil {
		return s.settingRepo.SetMultiple(ctx, updates)
	}
	raw, err := s.settingRepo.GetValue(ctx, key)
	var expected *string
	if err == nil {
		expected = &raw
	} else if !errors.Is(err, ErrSettingNotFound) {
		return err
	}
	old, err := parseOpenAICollaborationSettings(raw)
	if err != nil {
		return err
	}
	if check && revision != old.Revision() {
		return ErrCollaborationChanged
	}
	if err := s.bindCipherRoutes(ctx, old.CipherRecovery, next.CipherRecovery); err != nil {
		return err
	}
	data, err := json.Marshal(next.clone())
	if err != nil {
		return err
	}
	updates[key] = string(data)
	if repo, ok := s.settingRepo.(collaborationCAS); ok {
		written, err := repo.CompareAndSwapCollaborationSettings(ctx, expected, updates)
		if err != nil {
			return err
		}
		if !written {
			return ErrCollaborationChanged
		}
		return nil
	}
	return s.settingRepo.SetMultiple(ctx, updates)
}
