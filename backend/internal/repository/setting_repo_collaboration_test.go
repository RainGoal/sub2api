package repository

import (
	"context"
	"database/sql"
	"regexp"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/enttest"
	_ "github.com/Wei-Shaw/sub2api/ent/runtime"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
	_ "modernc.org/sqlite"
)

func TestCollaborationSettingsCompareAndSwap(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	client := ent.NewClient(ent.Driver(entsql.OpenDB(dialect.Postgres, db)))
	t.Cleanup(func() { _ = client.Close() })
	repo := &settingRepository{client: client}
	ctx := t.Context()
	const key = service.SettingKeyOpenAICollaborationSettings
	const create = `INSERT INTO "settings" ("key", "value", "updated_at") VALUES ($1, $2, $3) ON CONFLICT ("key") DO NOTHING RETURNING "id"`
	const update = `UPDATE "settings" SET "value" = $1, "updated_at" = $2 WHERE "settings"."key" = $3 AND "settings"."value" = $4`
	old := "stored"

	updates := map[string]string{key: old}
	for _, first := range []bool{true, false} {
		mock.ExpectBegin()
		rows := sqlmock.NewRows([]string{"id"})
		if first {
			rows.AddRow(1)
		}
		mock.ExpectQuery(regexp.QuoteMeta(create)).WithArgs(key, old, sqlmock.AnyArg()).WillReturnRows(rows)
		if first {
			mock.ExpectCommit()
		} else {
			mock.ExpectRollback()
		}
		ok, err := repo.CompareAndSwapCollaborationSettings(ctx, nil, updates)
		require.NoError(t, err)
		require.Equal(t, first, ok)
	}
	updates[key] = "replacement"
	updates["another"] = "value"
	for _, affected := range []int64{1, 0} {
		mock.ExpectBegin()
		mock.ExpectExec(regexp.QuoteMeta(update)).WithArgs("replacement", sqlmock.AnyArg(), key, old).WillReturnResult(sqlmock.NewResult(0, affected))
		if affected == 1 {
			mock.ExpectQuery(`INSERT INTO "settings"`).WithArgs("another", sqlmock.AnyArg(), "value").WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(2))
			mock.ExpectCommit()
		} else {
			mock.ExpectRollback()
		}
		ok, err := repo.CompareAndSwapCollaborationSettings(ctx, &old, updates)
		require.NoError(t, err)
		require.Equal(t, affected == 1, ok)
	}
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestCollaborationSettingsAtomicSave(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	require.NoError(t, err)
	db.SetMaxOpenConns(1)
	_, err = db.Exec("PRAGMA foreign_keys = ON")
	require.NoError(t, err)
	client := enttest.NewClient(t, enttest.WithOptions(ent.Driver(entsql.OpenDB(dialect.SQLite, db))))
	t.Cleanup(func() { _ = client.Close() })
	repo := &settingRepository{client: client}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	const key = service.SettingKeyOpenAICollaborationSettings
	old := "mixed"
	require.NoError(t, repo.Set(ctx, key, old))

	// A failure in a companion setting must roll back the earlier policy update.
	ok, err := repo.CompareAndSwapCollaborationSettings(ctx, &old, map[string]string{key: "off", "": "invalid key"})
	require.Error(t, err)
	require.False(t, ok)
	got, err := repo.GetValue(ctx, key)
	require.NoError(t, err)
	require.Equal(t, old, got)

	// Two consoles loaded the same revision. Only one whole update may win.
	type result struct {
		mode string
		ok   bool
		err  error
	}
	results := make(chan result, 2)
	for _, mode := range []string{"protect", "observe"} {
		go func() {
			applied, saveErr := repo.CompareAndSwapCollaborationSettings(ctx, &old, map[string]string{key: mode, "companion": mode})
			results <- result{mode, applied, saveErr}
		}()
	}
	first, second := <-results, <-results
	require.NoError(t, first.err)
	require.NoError(t, second.err)
	require.NotEqual(t, first.ok, second.ok)
	winner := first.mode
	if second.ok {
		winner = second.mode
	}
	saved, err := repo.GetMultiple(ctx, []string{key, "companion"})
	require.NoError(t, err)
	require.Equal(t, map[string]string{key: winner, "companion": winner}, saved)
}
