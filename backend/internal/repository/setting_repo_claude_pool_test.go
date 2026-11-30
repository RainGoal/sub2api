package repository

import (
	"regexp"
	"testing"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/ent"
	_ "github.com/Wei-Shaw/sub2api/ent/runtime"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestClaudePoolSettingsCompareAndSwap(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	client := ent.NewClient(ent.Driver(entsql.OpenDB(dialect.Postgres, db)))
	t.Cleanup(func() { _ = client.Close() })
	repo := &settingRepository{client: client}
	ctx := t.Context()
	const key = service.SettingKeyClaudePoolSettings
	const create = `INSERT INTO "settings" ("key", "value", "updated_at") VALUES ($1, $2, $3) ON CONFLICT ("key") DO NOTHING RETURNING "id"`
	const update = `UPDATE "settings" SET "value" = $1, "updated_at" = $2 WHERE "settings"."key" = $3 AND "settings"."value" = $4`
	old := "stored"

	mock.ExpectQuery(regexp.QuoteMeta(create)).WithArgs(key, old, sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(1))
	ok, err := repo.CompareAndSwapClaudePoolSettings(ctx, nil, old)
	require.NoError(t, err)
	require.True(t, ok)

	mock.ExpectQuery(regexp.QuoteMeta(create)).WithArgs(key, "other", sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows([]string{"id"}))
	ok, err = repo.CompareAndSwapClaudePoolSettings(ctx, nil, "other")
	require.NoError(t, err)
	require.False(t, ok)

	for _, affected := range []int64{1, 0} {
		mock.ExpectExec(regexp.QuoteMeta(update)).WithArgs("replacement", sqlmock.AnyArg(), key, old).
			WillReturnResult(sqlmock.NewResult(0, affected))
		ok, err = repo.CompareAndSwapClaudePoolSettings(ctx, &old, "replacement")
		require.NoError(t, err)
		require.Equal(t, affected == 1, ok)
	}
	require.NoError(t, mock.ExpectationsWereMet())
}
