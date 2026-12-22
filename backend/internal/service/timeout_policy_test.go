package service

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestTimeoutPolicyBindingOverrides(t *testing.T) {
	p := DefaultTimeoutPolicy(7)
	p.Overrides[12] = "allow"
	require.False(t, p.Allows(12))
	require.Zero(t, p.Limit("high"))
	p.Enabled = true
	p.MaxSwitches = 0
	require.NoError(t, p.validate(time.UTC))
	require.True(t, p.Allows(12))
	require.False(t, p.Allows(13))
	p.Isolate = true
	p.Overrides[12] = "deny"
	require.False(t, p.Allows(12))
	require.True(t, p.Allows(13))
	require.Equal(t, 120*time.Second, p.Limit("XHIGH"))
	require.Equal(t, 30*time.Second, p.Limit("medium"))
	other := DefaultTimeoutPolicy(8)
	other.Enabled = true
	other.Isolate = true
	require.True(t, other.Allows(12))
}

func TestTimeoutPolicyRejectsUnreachableRecovery(t *testing.T) {
	for _, mutate := range []func(*TimeoutPolicy){
		func(p *TimeoutPolicy) { p.MaxSwitches = -1 },
		func(p *TimeoutPolicy) { p.LargeRequestReplayMode = "always" },
		func(p *TimeoutPolicy) { p.HighTimeoutSeconds = -1 },
		func(p *TimeoutPolicy) { p.Overrides[-1] = "allow" },
		func(p *TimeoutPolicy) { p.Overrides[111] = "yes" },
		func(p *TimeoutPolicy) { p.RecoveryCron = "0 0 31 2 *" },
		func(p *TimeoutPolicy) { p.RecoveryCron = "* * * * * *" },
		func(p *TimeoutPolicy) { p.MaxProbes = p.Passes - 1 },
		func(p *TimeoutPolicy) { p.MaxMinutes = p.CooldownMinutes },
	} {
		p := DefaultTimeoutPolicy(4)
		mutate(&p)
		require.ErrorIs(t, p.validate(time.UTC), ErrTimeoutInvalid)
	}
	p := DefaultTimeoutPolicy(4)
	p.RecoveryCron = "* * * * *"
	require.NoError(t, p.validate(time.UTC))
}
