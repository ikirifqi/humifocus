package store

import (
	"errors"
	"testing"
	"time"
)

func TestPlanBelongsToItsDayAndUser(t *testing.T) {
	s, _ := openTemp(t)
	ctx := t.Context()
	u := mustUser(t, s, "a@example.com")
	other := mustUser(t, s, "b@example.com")
	list, err := s.CreateChecklist(ctx, u.ID, "2026-12-01", "Morning", 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateChecklist(ctx, u.ID, "2026-11-30", "Yesterday", 2); err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"inbox", "standup"} {
		if _, err := s.AddChecklistItem(ctx, u.ID, list, text, 3); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.AddChecklistItem(ctx, other.ID, list, "intruder", 4); !errors.Is(err, ErrNotFound) {
		t.Fatalf("another user's item add = %v, want ErrNotFound", err)
	}
	plan, err := s.PlanOf(ctx, u.ID, "2026-12-01")
	if err != nil {
		t.Fatal(err)
	}
	if plan.Day != "2026-12-01" || len(plan.Checklists) != 1 || plan.Checklists[0].Name != "Morning" ||
		len(plan.Checklists[0].Items) != 2 || plan.Checklists[0].Items[0].Text != "inbox" || plan.Checklists[0].Items[1].Text != "standup" {
		t.Fatalf("plan = %+v", plan)
	}
	if empty, err := s.PlanOf(ctx, u.ID, "2026-12-02"); err != nil || empty.Checklists == nil || len(empty.Checklists) != 0 {
		t.Fatalf("a new day = %+v, %v; want no checklists", empty, err)
	}
	if theirs, err := s.PlanOf(ctx, other.ID, "2026-12-01"); err != nil || len(theirs.Checklists) != 0 {
		t.Fatalf("another user's plan = %+v, %v", theirs, err)
	}
	if err := s.DeleteChecklist(ctx, u.ID, list); err != nil {
		t.Fatal(err)
	}
	var items int
	if err := s.q.QueryRowContext(ctx, "SELECT count(*) FROM checklist_items").Scan(&items); err != nil || items != 0 {
		t.Fatalf("items after deleting their checklist = %d, %v", items, err)
	}
}

// Noted never turns off, so an item cannot make a second note.
func TestChecklistItemNotedSticks(t *testing.T) {
	s, _ := openTemp(t)
	ctx := t.Context()
	u := mustUser(t, s, "a@example.com")
	list, err := s.CreateChecklist(ctx, u.ID, "2026-12-01", "Plan", 1)
	if err != nil {
		t.Fatal(err)
	}
	id, err := s.AddChecklistItem(ctx, u.ID, list, "write", 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.UpdateChecklistItem(ctx, u.ID, &ChecklistItem{ID: id, Text: "write", Done: true, Noted: true}); err != nil {
		t.Fatal(err)
	}
	if err := s.UpdateChecklistItem(ctx, u.ID, &ChecklistItem{ID: id, Text: "write", Done: false, Noted: false}); err != nil {
		t.Fatal(err)
	}
	it, err := s.ChecklistItem(ctx, u.ID, id)
	if err != nil || it.Done || !it.Noted {
		t.Fatalf("item = %+v, %v; want unticked and still noted", it, err)
	}
}

func TestPlanDayIsTheUsersDate(t *testing.T) {
	jkt, err := time.LoadLocation("Asia/Jakarta")
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 12, 1, 20, 0, 0, 0, time.UTC).UnixMilli()
	if got := PlanDay(at, jkt); got != "2026-12-02" {
		t.Fatalf("PlanDay = %q, want 2026-12-02 in Jakarta", got)
	}
	if got := PlanDay(at, time.UTC); got != "2026-12-01" {
		t.Fatalf("PlanDay = %q, want 2026-12-01 in UTC", got)
	}
}
