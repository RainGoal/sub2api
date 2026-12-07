package payment

import (
	"context"
	"errors"
	"strconv"
	"strings"

	dbent "github.com/Wei-Shaw/sub2api/ent"
)

// ErrNoInstanceWithinLimits is returned when an allow-listed selection finds
// enabled instances but every one of them is outside its configured limits.
// Allow-listed selections never fall back to over-limit instances.
var ErrNoInstanceWithinLimits = errors.New("no allow-listed payment instance within limits")

// ErrAmountBelowInstanceMinimum is returned when the amount is below every candidate's single-payment minimum.
var ErrAmountBelowInstanceMinimum = errors.New("payment amount below instance minimum")

const instanceFilterContextKey contextKey = "payment.instance_filter"
const strictInstanceLimitsContextKey contextKey = "payment.strict_instance_limits"

// ContextWithStrictInstanceLimits enforces channel limits without changing which instances can route the method.
func ContextWithStrictInstanceLimits(ctx context.Context) context.Context {
	return context.WithValue(ctx, strictInstanceLimitsContextKey, true)
}

// HasStrictInstanceLimits reports whether selection must reject over-limit instances.
func HasStrictInstanceLimits(ctx context.Context) bool {
	return ctx != nil && ctx.Value(strictInstanceLimitsContextKey) == true
}

type instanceFilter struct {
	allowed  map[string]struct{}
	excluded map[string]struct{}
}

// ContextWithAllowedInstanceIDs restricts instance selection, method limits and
// visible-method resolution to the given provider instance IDs. An empty list
// allows no instance at all. The allow list replaces any previous allow list.
func ContextWithAllowedInstanceIDs(ctx context.Context, ids []string) context.Context {
	filter := instanceFilterFromContext(ctx)
	next := instanceFilter{allowed: instanceIDSet(ids), excluded: filter.excluded}
	if next.allowed == nil {
		next.allowed = map[string]struct{}{}
	}
	return context.WithValue(ctx, instanceFilterContextKey, next)
}

// ContextWithExcludedInstanceIDs removes the given provider instance IDs from
// instance selection, method limits and visible-method resolution. An empty
// list leaves the context unchanged.
func ContextWithExcludedInstanceIDs(ctx context.Context, ids []string) context.Context {
	excluded := instanceIDSet(ids)
	if len(excluded) == 0 {
		return ctx
	}
	filter := instanceFilterFromContext(ctx)
	return context.WithValue(ctx, instanceFilterContextKey, instanceFilter{allowed: filter.allowed, excluded: excluded})
}

// HasAllowedInstanceFilter reports whether ctx carries an allow list.
func HasAllowedInstanceFilter(ctx context.Context) bool {
	return instanceFilterFromContext(ctx).allowed != nil
}

// HasInstanceFilter reports whether the candidate set is restricted.
func HasInstanceFilter(ctx context.Context) bool {
	filter := instanceFilterFromContext(ctx)
	return filter.allowed != nil || len(filter.excluded) != 0
}

// FilterInstancesByContext applies the allow/exclude lists carried by ctx.
// Without a filter the input slice is returned unchanged.
func FilterInstancesByContext(ctx context.Context, instances []*dbent.PaymentProviderInstance) []*dbent.PaymentProviderInstance {
	filter := instanceFilterFromContext(ctx)
	if filter.allowed == nil && len(filter.excluded) == 0 {
		return instances
	}
	out := make([]*dbent.PaymentProviderInstance, 0, len(instances))
	for _, inst := range instances {
		if inst == nil {
			continue
		}
		id := strconv.FormatInt(inst.ID, 10)
		if filter.allowed != nil {
			if _, ok := filter.allowed[id]; !ok {
				continue
			}
		}
		if _, blocked := filter.excluded[id]; blocked {
			continue
		}
		out = append(out, inst)
	}
	return out
}

func instanceFilterFromContext(ctx context.Context) instanceFilter {
	if ctx == nil {
		return instanceFilter{}
	}
	filter, _ := ctx.Value(instanceFilterContextKey).(instanceFilter)
	return filter
}

func instanceIDSet(ids []string) map[string]struct{} {
	if len(ids) == 0 {
		return nil
	}
	set := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		if id = strings.TrimSpace(id); id != "" {
			set[id] = struct{}{}
		}
	}
	return set
}
