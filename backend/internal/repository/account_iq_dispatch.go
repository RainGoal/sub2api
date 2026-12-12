package repository

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	dbaccount "github.com/Wei-Shaw/sub2api/ent/account"
	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/redis/go-redis/v9"
)

func iqDispatchKey(id int64) string {
	return "sched:iq:dispatch:v2:" + strconv.FormatInt(id, 10)
}

// Use a separate key: old scheduler buckets or unrelated account mutations
// must never republish an earlier decision. A unique fence, unlike DEL, also
// invalidates a concurrent cache fill which initially saw a missing key.
func (r *accountRepository) FenceIQDispatch(ctx context.Context, id int64) error {
	cache, ok := r.schedulerCache.(*schedulerCache)
	if !ok || cache.rdb == nil {
		return nil
	}
	return cache.rdb.Set(ctx, iqDispatchKey(id), newSchedulerAccountMetaRevision(), time.Minute).Err()
}

var publishIQDispatch = redis.NewScript(`
if (redis.call("GET", KEYS[1]) or "") ~= ARGV[1] then return 0 end
redis.call("SET", KEYS[1], ARGV[2], "EX", 60)
return 1
`)

type iqDispatchState struct {
	Global bool    `json:"global"`
	Groups []int64 `json:"groups"`
}

func (r *accountRepository) IsIQQuarantined(ctx context.Context, id, groupID int64) (bool, error) {
	read := func() (iqDispatchState, error) {
		// During a transition wait for the account writer to commit or roll
		// back before caching a new decision.
		row, err := r.client.Account.Query().Where(dbaccount.IDEQ(id)).
			ForShare().Select(dbaccount.FieldIqQuarantined, dbaccount.FieldIqQuarantinedGroupIds).Only(ctx)
		if err != nil {
			return iqDispatchState{}, err
		}
		return iqDispatchState{Global: row.IqQuarantined, Groups: row.IqQuarantinedGroupIds}, nil
	}
	var state iqDispatchState
	var err error
	if cache, ok := r.schedulerCache.(*schedulerCache); ok && cache.rdb != nil {
		state, err = cache.iqDispatchState(ctx, id, read)
	} else {
		state, err = read()
	}
	account := service.Account{IQQuarantined: state.Global, IQQuarantinedGroupIDs: state.Groups}
	return account.IsIQQuarantinedForGroup(groupID), err
}

func (c *schedulerCache) iqDispatchState(ctx context.Context, id int64, read func() (iqDispatchState, error)) (iqDispatchState, error) {
	key := iqDispatchKey(id)
	previous, err := c.rdb.Get(ctx, key).Result()
	if err != nil && !errors.Is(err, redis.Nil) {
		return read()
	}
	var cached iqDispatchState
	if len(previous) > 0 && previous[0] == '{' && json.Unmarshal([]byte(previous), &cached) == nil {
		return cached, nil
	}
	state, err := read()
	if err != nil {
		return iqDispatchState{}, err
	}
	payload, err := json.Marshal(state)
	if err != nil {
		return iqDispatchState{}, err
	}
	published, err := publishIQDispatch.Run(ctx, c.rdb, []string{key}, previous, payload).Int()
	if err != nil || published == 0 {
		// A second writer may have changed the flag after the database read.
		return read()
	}
	return state, nil
}

// RefreshIQSchedulerAccount is called after commit. The transactional outbox
// rebuilds candidate buckets and retries propagation if Redis is unavailable.
func (r *accountRepository) RefreshIQSchedulerAccount(ctx context.Context, id int64) error {
	if r.schedulerCache == nil {
		return nil
	}
	var err error
	for attempt := 1; attempt <= 2; attempt++ {
		refreshCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
		var account *service.Account
		account, err = r.GetByID(refreshCtx, id)
		if err == nil {
			err = r.schedulerCache.SetAccount(refreshCtx, account)
		}
		cancel()
		if err == nil {
			return nil
		}
		logger.LegacyPrintf("repository.account", "[Scheduler] IQ snapshot refresh failed: id=%d attempt=%d err=%v", id, attempt, err)
	}
	return err
}
