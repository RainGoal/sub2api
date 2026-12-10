package service

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/stretchr/testify/require"
)

func TestIQTestSVG(t *testing.T) {
	raw := "```svg\n" + `<svg viewBox="0 0 20 20" xmlns="http://www.w3.org/2000/svg" onload="ignored"><defs><linearGradient id="g"><stop offset="0" stop-color="#fff"/></linearGradient></defs><script>discard</script><foreignObject><text>discard</text></foreignObject><rect width="20" height="20" fill="url(#g)" stroke="url(https://example.invalid/image)" style="display:none" href="data:text/html,ignored"/><text>&lt;path&gt;</text></svg>` + "\n```"
	got, err := sanitizeIQTestSVG(raw)
	require.NoError(t, err)
	require.Contains(t, got, `fill="url(#g)"`)
	require.Contains(t, got, "&lt;path&gt;")
	for _, fragment := range []string{"onload", "discard", "example.invalid", "foreignObject", "style=", "data:text/html"} {
		require.NotContains(t, got, fragment)
	}
	for _, invalid := range []string{`<svg><g></svg>`, `<svg><!DOCTYPE svg></svg>`, `<svg xmlns="urn:unknown"></svg>`, "<svg>" + strings.Repeat("x", iqSVGSizeLimit) + "</svg>"} {
		_, err := sanitizeIQTestSVG(invalid)
		require.Error(t, err)
	}
}

type iqSelectionGroupRepo struct {
	GroupRepository
	group *Group
}

func (s iqSelectionGroupRepo) GetByIDLite(context.Context, int64) (*Group, error) {
	return s.group, nil
}

type iqSelectionAccountRepo struct {
	AccountRepository
	accounts []Account
}

func (s iqSelectionAccountRepo) ListSchedulableByGroupIDAndPlatforms(context.Context, int64, []string) ([]Account, error) {
	return s.accounts, nil
}

type iqTestExecutionFunc func(int64) (IQTestExecution, error)

func (f iqTestExecutionFunc) RunIQTest(_ context.Context, id int64, _, _ string, _ AccountTestOptions, _ func(TestEvent)) (IQTestExecution, error) {
	return f(id)
}

func TestIQTestGroupSelectionAndFailover(t *testing.T) {
	const groupID int64 = 12
	group := &Group{ID: groupID, Platform: PlatformAnthropic, Status: StatusActive, ModelRoutingEnabled: true, ModelRouting: map[string][]int64{"claude-sonnet-4-6": {2}}}
	mk := func(id int64, global, local int) Account {
		return Account{ID: id, Platform: PlatformAnthropic, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true, Priority: global, AccountGroups: []AccountGroup{{GroupID: groupID, Priority: local}}}
	}
	unhealthy := mk(4, 1, 1)
	unhealthy.Schedulable = false
	scheduler := &GatewayService{groupRepo: iqSelectionGroupRepo{group: group}, accountRepo: iqSelectionAccountRepo{accounts: []Account{mk(1, 100, 2), mk(3, 1, 3), mk(2, 100, 5), unhealthy}}}
	ctx := context.Background()
	accounts, model, err := scheduler.iqTestCandidates(ctx, groupID, "claude-sonnet-4-6", nil)
	require.NoError(t, err)
	require.Len(t, accounts, 3)
	require.Equal(t, []int64{2, 1, 3}, []int64{accounts[0].ID, accounts[1].ID, accounts[2].ID})
	for _, success := range []bool{true, false} {
		var attempted []int64
		svc := &IQTestService{executor: iqTestExecutionFunc(func(id int64) (IQTestExecution, error) {
			attempted = append(attempted, id)
			if success && id == 1 {
				return IQTestExecution{ResponseText: "答案"}, nil
			}
			return IQTestExecution{}, errors.New("upstream test failed")
		})}
		run := &domain.IQTestRun{StartedAt: time.Now()}
		svc.executeRun(ctx, run, accounts, model, &domain.IQTestPrompt{RenderMode: "text", TimeoutSeconds: 1}, nil)
		require.Equal(t, []int64{2, 1}, attempted)
		require.EqualValues(t, 1, *run.AccountID)
		if success {
			require.Equal(t, domain.IQTestStatusSuccess, run.Status)
			require.Equal(t, 2, run.OutputChars)
			require.True(t, run.FormatValid)
		} else {
			require.Equal(t, domain.IQTestStatusFailed, run.Status)
		}
	}
}
