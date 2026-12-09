package worker_test

import "testing"

func TestFinishAcceptedTaskAfterShift(t *testing.T) {
	for _, state := range []string{"ended", "expired", "reported"} {
		for _, action := range []string{"COMPLETE", "DECLINE"} {
			t.Run(state+"/"+action, func(t *testing.T) {
				f := reliability(t)
				ctx := t.Context()
				id := f.report(t, f.campus.token)
				a, err := f.workers.ClaimTask(ctx, f.campus.a, id)
				if err != nil {
					t.Fatal(err)
				}
				assignment, _, err := f.workers.CurrentAssignment(ctx, f.campus.a.ID)
				if err != nil || assignment == nil {
					t.Fatalf("missing claimed assignment: %v", err)
				}
				switch state {
				case "ended":
					_, err = f.workers.ActOnShift(ctx, f.campus.a, assignment.ShiftID, "END")
				case "expired":
					_, err = f.db.Exec(ctx, "UPDATE shifts SET ends_at=statement_timestamp()-interval '1 second' WHERE id=$1", assignment.ShiftID)
				case "reported":
					reason := "Need help"
					_, err = f.workers.ActOnAssignment(ctx, f.campus.a, a.ID, "REPORT_ISSUE", &reason)
				}
				if err != nil {
					t.Fatal(err)
				}
				if _, err = f.workers.ActOnAssignment(ctx, f.campus.a, a.ID, action, nil); err != nil {
					t.Fatal(err)
				}
				current, _, err := f.workers.CurrentAssignment(ctx, f.campus.a.ID)
				if err != nil || current != nil {
					t.Fatalf("assignment still blocks worker: %v, %v", current, err)
				}
				want := "COMPLETED"
				if action == "DECLINE" {
					want = "CREATED"
				}
				if count(t, f.db, "SELECT count(*) FROM tasks WHERE id=$1 AND status=$2 AND cardinality(attention_reasons)=0", id, want) != 1 {
					t.Fatal("incorrect task state or stale attention flags")
				}
			})
		}
	}
}
