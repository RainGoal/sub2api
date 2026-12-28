package service

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"
)

// CipherRecoverySettings is independent of legacy (lossy) collaboration recovery.
// A target is an administrator's explicit attestation for this upstream shape.
type CipherRecoverySettings struct {
	Channels          map[int64]int64        `json:"verified_channels,omitempty"`
	Mode              string                 `json:"mode"`
	GroupIDs          []int64                `json:"group_ids"`
	APIKeyIDs         []int64                `json:"api_key_ids"`
	Targets           []CipherRecoveryTarget `json:"targets"`
	AllowEmptySummary bool                   `json:"allow_empty_summary"`
}
type CipherRecoveryTarget struct {
	Route     string `json:"verified_route,omitempty"`
	AccountID int64  `json:"account_id"`
	Model     string `json:"model"`
	Store     string `json:"store"`
}

var cipherModes = []string{"off", "observe", "protect", "restore", "single", "multiple", "mixed"}

const (
	cipherObserve  = 1
	cipherProtect  = 2
	cipherRestore  = 3
	cipherSingle   = 4
	cipherMultiple = 5
	cipherMixed    = 6
)

func (p *CipherRecoverySettings) level() int {
	if p == nil {
		return 0
	}
	return slices.Index(cipherModes, p.Mode)
}
func (p *CipherRecoverySettings) validate() error {
	if p == nil {
		return nil
	}
	level := p.level()
	if level < 0 {
		return fmt.Errorf("invalid cipher_recovery mode")
	}
	if level > 0 && len(p.GroupIDs) == 0 {
		return fmt.Errorf("cipher_recovery.group_ids must not be empty")
	}
	for name, ids := range map[string][]int64{"group_ids": p.GroupIDs, "api_key_ids": p.APIKeyIDs} {
		seen := map[int64]bool{}
		for _, id := range ids {
			if id <= 0 || seen[id] {
				return fmt.Errorf("cipher_recovery.%s must contain unique positive IDs", name)
			}
			seen[id] = true
		}
	}
	if level >= cipherSingle && len(p.Targets) == 0 {
		return fmt.Errorf("cipher_recovery requires a verified target")
	}
	if level < cipherSingle && p.AllowEmptySummary {
		return fmt.Errorf("allow_empty_summary requires reasoning recovery")
	}
	seen := map[CipherRecoveryTarget]bool{}
	for _, v := range p.Targets {
		v.Route = ""
		if v.AccountID <= 0 || len(v.Model) == 0 || len(v.Model) > 256 || strings.TrimSpace(v.Model) != v.Model || strings.ContainsAny(v.Model, "*\r\n\t ") || (v.Store != "false" && v.Store != "true" && v.Store != "unset") || seen[v] {
			return fmt.Errorf("invalid or duplicate cipher_recovery target")
		}
		seen[v] = true
	}
	return nil
}
func (p *CipherRecoverySettings) allows(key *APIKey) bool {
	return p.level() > 0 && key != nil && key.ID > 0 && key.UserID > 0 &&
		key.GroupID != nil && *key.GroupID > 0 && slices.Contains(p.GroupIDs, *key.GroupID) &&
		(len(p.APIKeyIDs) == 0 || slices.Contains(p.APIKeyIDs, key.ID))
}

// Process-local, bounded labels only. Never publish body, identity or history hashes.
type CipherRecoveryStats struct {
	Eligible     uint64            `json:"eligible"`
	Failures     uint64            `json:"failures"`
	Retries      uint64            `json:"retries"`
	Delivered    uint64            `json:"delivered"`
	Restored     uint64            `json:"restored"`
	EmptySummary uint64            `json:"empty_summary"`
	Rejected     uint64            `json:"rejected"`
	Decisions    map[string]uint64 `json:"decisions"`
}

type cipherRecoveryRuntime struct {
	mu       sync.Mutex
	stats    CipherRecoveryStats
	revision string
	window   uint64
	failures map[string]map[string]time.Time
	rejected map[CipherRecoveryTarget]bool
}

func (s *SettingService) CipherRecoveryStats() *CipherRecoveryStats {
	if s == nil {
		return nil
	}
	r := &s.cipherRecovery
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.stats.Failures == 0 {
		return nil
	}
	v := r.stats
	v.Decisions = maps.Clone(v.Decisions)
	return &v
}
func (r *cipherRecoveryRuntime) currentWindow() uint64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.window
}
func (r *cipherRecoveryRuntime) decision(window uint64, reason string, eligible bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.window != window {
		return
	}
	if eligible {
		r.stats.Eligible++
	}
	if r.stats.Decisions == nil {
		r.stats.Decisions = make(map[string]uint64)
	}
	r.stats.Failures++
	r.stats.Decisions[reason]++
}

func (r *cipherRecoveryRuntime) stopped(window uint64, reason string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.window == window && r.stats.Decisions[reason] > 0 {
		r.stats.Decisions[reason]--
		r.stats.Decisions["policy_or_budget"]++
	}
}

func (r *cipherRecoveryRuntime) suppressed(scope, key string) bool {
	if scope == "" {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return time.Now().Before(r.failures[scope][key])
}

func (r *cipherRecoveryRuntime) remember(scope, key string) {
	if scope == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.failures == nil {
		r.failures = make(map[string]map[string]time.Time)
	}
	entries := r.failures[scope]
	if entries == nil {
		if len(r.failures) >= 2048 {
			for id := range r.failures {
				delete(r.failures, id)
				break
			}
		}
		entries = make(map[string]time.Time)
		r.failures[scope] = entries
	}
	now := time.Now()
	for id, expires := range entries {
		if !now.Before(expires) {
			delete(entries, id)
		}
	}
	if len(entries) >= 32 {
		for id := range entries {
			delete(entries, id)
			break
		}
	}
	entries[key] = now.Add(time.Minute)
}

// A confirmed schema rejection disables further downgrades for this target.
// Retire a block only after the operator removes the target from the policy.
func (r *cipherRecoveryRuntime) targetRejected(target CipherRecoveryTarget) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.rejected[target]
}

func (r *cipherRecoveryRuntime) rejectTarget(window uint64, target CipherRecoveryTarget) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.rejected == nil {
		r.rejected = make(map[CipherRecoveryTarget]bool)
	}
	r.rejected[target] = true
	if window == r.window {
		r.stats.Rejected++
	}
}

func (r *cipherRecoveryRuntime) refreshTargets(settings OpenAICollaborationSettings) {
	p := settings.CipherRecovery
	revision := settings.Revision()
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.revision != revision {
		r.stats = CipherRecoveryStats{}
		r.window++
		r.revision = revision
	}
	for target := range r.rejected {
		if p == nil || !slices.Contains(p.Targets, target) {
			delete(r.rejected, target)
		}
	}
}
