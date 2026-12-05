package repository

import (
	"context"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestUserRepositoryGetByExactUsername(t *testing.T) {
	repo, client := newUserEntRepo(t)
	ctx := context.Background()
	create := func(email, username string) int64 {
		user := &service.User{
			Email:        email,
			Username:     username,
			PasswordHash: "hash",
			Role:         service.RoleUser,
			Status:       service.StatusActive,
		}
		require.NoError(t, repo.Create(ctx, user))
		return user.ID
	}

	id := create("first@example.com", "Exact_Name")
	create("different@example.com", "ExactXName")
	create("case@example.com", "exact_name")
	got, err := repo.GetByExactUsername(ctx, "Exact_Name")
	require.NoError(t, err)
	require.Equal(t, id, got.ID)

	_, err = repo.GetByExactUsername(ctx, "Exact")
	require.ErrorIs(t, err, service.ErrUserNotFound)

	duplicateID := create("duplicate@example.com", "Exact_Name")
	_, err = repo.GetByExactUsername(ctx, "Exact_Name")
	require.ErrorIs(t, err, service.ErrUserUsernameAmbiguous)

	_, err = client.User.UpdateOneID(duplicateID).SetDeletedAt(time.Now()).Save(ctx)
	require.NoError(t, err)
	got, err = repo.GetByExactUsername(ctx, "Exact_Name")
	require.NoError(t, err)
	require.Equal(t, id, got.ID)
}
