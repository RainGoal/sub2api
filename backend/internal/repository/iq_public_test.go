package repository

import (
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestIQQuarantineFlowPublic(t *testing.T) {
	ctx := t.Context()
	repo, p, s := newIQFlowPlan(t, ctx)
	exec := func(sql string, args ...any) {
		t.Helper()
		_, err := repo.db.ExecContext(ctx, sql, args...)
		require.NoError(t, err)
	}
	exec("UPDATE iq_test_prompts SET allow_public=true, enabled=true, public_show_response=true WHERE id=$1", p.ID)
	exec("UPDATE iq_test_schedules SET publish_to_public=true WHERE id=$1", s.ID)
	exec(`INSERT INTO iq_test_runs(id,schedule_id,trigger_source,prompt_id,prompt_snapshot,target_type,group_id,account_id,requested_model,status,auto_score,auto_verdict,format_valid,response_text,is_public,finished_at,iq_due_at)
 SELECT n,$1,'scheduled',$2,'{"name":"Example","allow_public":true,"public_show_response":true,"validation_rules":{"must_contain_all":["right"]}}','group',3,10,'M','success',0,'degraded',true,'wrong',n<>3,NOW()+n*interval '1 second',
 CASE WHEN n<>4 THEN NOW()+n*interval '1 second' END FROM generate_series(1,4)n`, s.ID, p.ID)
	exec(`INSERT INTO iq_test_quarantines(id,cycle_id,account_id,group_id,schedule_id,source_run_id,snapshot,status,reason,scope)
 VALUES(1,1,10,3,$1,2,'{}','active','degraded','group')`, s.ID)
	read := func(f service.IQPublicFilter, count int) []service.IQPublicRow {
		t.Helper()
		rows, err := repo.ReadIQPublic(ctx, []int64{3}, f)
		require.NoError(t, err)
		require.Len(t, rows, count)
		return rows
	}
	one := service.IQPublicFilter{RunID: 2}
	list := service.IQPublicFilter{}
	require.NotEqual(t, "isolated", read(list, 1)[0].Protection, "the actual group block must also be present")
	exec("UPDATE accounts SET iq_quarantined_group_ids='[3]' WHERE id=10")
	r := read(list, 1)[0]
	require.EqualValues(t, 2, r.ID)
	require.Empty(t, r.Response)
	require.Equal(t, "isolated", r.Protection)
	exec("UPDATE iq_test_quarantines SET active_run_id=10,lease_until=NOW()+interval '1 minute'")
	require.Equal(t, "retesting", read(list, 1)[0].Protection)
	exec("UPDATE iq_test_quarantines SET active_run_id=NULL,lease_until=NULL")
	exec("UPDATE iq_test_runs SET is_public=true,auto_verdict='normal',auto_score=100 WHERE id=3")
	require.Equal(t, "isolated", read(list, 1)[0].Protection)
	exec("UPDATE iq_test_runs SET auto_verdict='degraded',auto_score=0 WHERE id=3")
	require.NotEqual(t, "isolated", read(list, 1)[0].Protection)
	exec("UPDATE iq_test_runs SET is_public=false WHERE id=3")
	require.Equal(t, "wrong", read(one, 1)[0].Response)
	read(service.IQPublicFilter{GroupID: 3, Model: "M", PromptID: p.ID, Limit: 24}, 2)
	read(service.IQPublicFilter{RunID: 3}, 0)
	read(service.IQPublicFilter{RunID: 4}, 0)
	denied, err := repo.ReadIQPublic(ctx, []int64{4}, one)
	require.NoError(t, err)
	require.Empty(t, denied)
	exec("UPDATE iq_test_quarantines SET status='released',reason='auto_released' WHERE id=1")
	exec("UPDATE accounts SET iq_quarantined_group_ids='[]' WHERE id=10")
	require.Equal(t, "recovered", read(list, 1)[0].Protection)
	exec("UPDATE iq_test_quarantines SET reason='manual_released' WHERE id=1")
	require.Equal(t, "released", read(one, 1)[0].Protection)
	exec(`UPDATE iq_test_runs SET iq_context='{"JudgeID":10}',judge_score=88,judge_status='completed' WHERE id=2`)
	require.Nil(t, read(one, 1)[0].JudgeScore, "self-judging is not an independent evaluation")
	exec(`UPDATE iq_test_runs SET iq_context='{"JudgeID":11}' WHERE id=2`)
	require.NotNil(t, read(one, 1)[0].JudgeScore)
	exec("UPDATE iq_test_prompts SET public_show_response=false")
	require.Empty(t, read(one, 1)[0].Response)
	exec("UPDATE iq_test_runs SET is_public=false WHERE id=2")
	read(one, 0)
	require.EqualValues(t, 1, read(list, 1)[0].ID)
	exec("UPDATE iq_test_prompts SET allow_public=false")
	read(list, 0)
}
