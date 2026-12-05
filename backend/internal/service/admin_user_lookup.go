package service

import (
	"context"
	"errors"
	"strconv"
	"strings"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

var (
	ErrInvalidUserLookup     = infraerrors.BadRequest("INVALID_USER_LOOKUP", "Provide exactly one non-empty lookup parameter: id, email, username, or identifier")
	ErrUserUsernameAmbiguous = infraerrors.Conflict("USER_USERNAME_AMBIGUOUS", "Multiple users match this username; use an ID or email")
)

// UserExactUsernameRepository provides the exact lookup needed by the admin user endpoint.
type UserExactUsernameRepository interface {
	GetByExactUsername(ctx context.Context, username string) (*User, error)
}

func (s *adminServiceImpl) LookupUser(ctx context.Context, field, value string) (*User, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil, ErrInvalidUserLookup
	}
	if field == "identifier" {
		if strings.Contains(value, "@") {
			field = "email"
		} else {
			if id, err := strconv.ParseInt(value, 10, 64); err == nil && id > 0 {
				user, err := s.GetUser(ctx, id)
				if !errors.Is(err, ErrUserNotFound) {
					return user, err
				}
			}
			field = "username"
		}
	}

	var user *User
	var err error
	switch field {
	case "id":
		id, parseErr := strconv.ParseInt(value, 10, 64)
		if parseErr != nil || id <= 0 {
			return nil, infraerrors.BadRequest("INVALID_USER_LOOKUP", "id must be a positive integer")
		}
		return s.GetUser(ctx, id)
	case "email":
		user, err = s.userRepo.GetByEmail(ctx, value)
	case "username":
		repo, ok := s.userRepo.(UserExactUsernameRepository)
		if !ok {
			return nil, errors.New("user repository does not support exact username lookup")
		}
		user, err = repo.GetByExactUsername(ctx, value)
	default:
		return nil, ErrInvalidUserLookup
	}
	if err != nil {
		return nil, err
	}
	s.enrichUserDetails(ctx, user)
	return user, nil
}
