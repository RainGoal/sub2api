package repository

import (
	"context"
	"regexp"
	"testing"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/DATA-DOG/go-sqlmock"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestUserRepositoryPermissionsRoundTripAndFilter(t *testing.T) {
	repo, _ := newUserEntRepo(t)
	ctx := context.Background()
	byPermission := func(code string) []service.User {
		t.Helper()
		users, result, err := repo.ListWithFilters(ctx, pagination.PaginationParams{Page: 1, PageSize: 20}, service.UserListFilters{Permission: code})
		require.NoError(t, err)
		require.Equal(t, int64(len(users)), result.Total)
		return users
	}
	createUser := func(email string, grants []string) *service.User {
		t.Helper()
		user := &service.User{Email: email, PasswordHash: "hash", Role: service.RoleUser, Status: service.StatusActive, Permissions: grants}
		require.NoError(t, repo.Create(ctx, user))
		return user
	}
	grants := []string{domain.PermClaudePoolNodes, domain.PermClaudePoolBalance}
	user := createUser("granted@example.test", grants)
	noGrants := createUser("ungranted@example.test", nil)
	loaded, err := repo.GetByID(ctx, noGrants.ID)
	require.NoError(t, err)
	require.Equal(t, []string{}, loaded.Permissions)
	loaded, err = repo.GetByID(ctx, user.ID)
	require.NoError(t, err)
	require.Equal(t, grants, loaded.Permissions)
	matched := byPermission(domain.PermClaudePoolBalance)
	require.Len(t, matched, 1)
	require.Equal(t, user.ID, matched[0].ID)
	require.Empty(t, byPermission("claude_pool:node"))

	user.Permissions = []string{}
	user.Notes = "changed"
	require.NoError(t, repo.Update(ctx, user, service.UserUpdateFields{Notes: true}))
	require.Len(t, byPermission(domain.PermClaudePoolNodes), 1)

	user.Permissions = []string{}
	require.NoError(t, repo.Update(ctx, user, service.UserUpdateFields{Permissions: true}))
	loaded, err = repo.GetByID(ctx, user.ID)
	require.NoError(t, err)
	require.Equal(t, []string{}, loaded.Permissions)
	require.Empty(t, byPermission(domain.PermClaudePoolNodes))
}

func TestUserRepositoryPostgresPermissionFilterBindsExactCode(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	client := dbent.NewClient(dbent.Driver(entsql.OpenDB(dialect.Postgres, db)))
	t.Cleanup(func() { _ = client.Close() })
	repo := newUserRepositoryWithSQL(client, db)

	const permission = domain.PermClaudePoolNodes
	predicate := regexp.QuoteMeta(`"users"."permissions" ? $1`)
	softDelete := regexp.QuoteMeta(`"users"."deleted_at" IS NULL`)
	mock.ExpectQuery(`SELECT COUNT\(.+` + predicate + `.+` + softDelete).
		WithArgs(permission).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
	mock.ExpectQuery(`SELECT .+` + predicate + `.+` + softDelete).
		WithArgs(permission).
		WillReturnRows(sqlmock.NewRows([]string{"id"}))

	users, result, err := repo.ListWithFilters(t.Context(), pagination.PaginationParams{Page: 1, PageSize: 20}, service.UserListFilters{Permission: permission})
	require.NoError(t, err)
	require.Empty(t, users)
	require.Zero(t, result.Total)
	require.NoError(t, mock.ExpectationsWereMet())
}
