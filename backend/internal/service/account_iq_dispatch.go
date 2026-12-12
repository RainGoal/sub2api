package service

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
)

// IQDispatchFencer invalidates the shared dispatch decision while the IQ
// transaction still holds the account row lock.
type IQDispatchFencer interface {
	FenceIQDispatch(context.Context, int64) error
}

type iqQuarantineReader interface {
	IsIQQuarantined(context.Context, int64) (bool, error)
}

var errAccountIQQuarantined = errors.New("account is IQ quarantined")

func checkIQDispatch(ctx context.Context, repo AccountRepository, id int64) error {
	reader, ok := repo.(iqQuarantineReader)
	if !ok || id <= 0 {
		return nil
	}
	blocked, err := reader.IsIQQuarantined(ctx, id)
	if err != nil {
		return fmt.Errorf("checking IQ quarantine: %w", err)
	}
	if blocked {
		return errAccountIQQuarantined
	}
	return nil
}

// Wrap gateway traffic only. AccountTestService keeps its own direct transport
// so targeted IQ retests can still run while normal requests are blocked.
type iqGuardedUpstream struct {
	HTTPUpstream
	repo AccountRepository
}

func guardIQUpstream(upstream HTTPUpstream, repo AccountRepository) HTTPUpstream {
	if _, ok := repo.(iqQuarantineReader); !ok || upstream == nil {
		return upstream
	}
	return &iqGuardedUpstream{HTTPUpstream: upstream, repo: repo}
}

func (u *iqGuardedUpstream) Do(req *http.Request, proxy string, id int64, concurrency int) (*http.Response, error) {
	if err := checkIQDispatch(req.Context(), u.repo, id); err != nil {
		return nil, err
	}
	return u.HTTPUpstream.Do(req, proxy, id, concurrency)
}

func (u *iqGuardedUpstream) DoWithTLS(req *http.Request, proxy string, id int64, concurrency int, profile *tlsfingerprint.Profile) (*http.Response, error) {
	if err := checkIQDispatch(req.Context(), u.repo, id); err != nil {
		return nil, err
	}
	return u.HTTPUpstream.DoWithTLS(req, proxy, id, concurrency, profile)
}
