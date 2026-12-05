package repository

import (
	"context"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	dbuser "github.com/Wei-Shaw/sub2api/ent/user"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

var _ service.UserExactUsernameRepository = (*userRepository)(nil)

func (r *userRepository) GetByExactUsername(ctx context.Context, username string) (*service.User, error) {
	match, err := r.client.User.Query().Where(dbuser.UsernameEQ(username)).Only(ctx)
	if dbent.IsNotSingular(err) {
		return nil, service.ErrUserUsernameAmbiguous
	}
	if err != nil {
		return nil, translatePersistenceError(err, service.ErrUserNotFound, nil)
	}

	out := userEntityToService(match)
	groups, err := r.loadAllowedGroups(ctx, []int64{match.ID})
	if err != nil {
		return nil, err
	}
	out.AllowedGroups = groups[match.ID]
	return out, nil
}
