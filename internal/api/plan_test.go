package api

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/ikirifqi/humifocus/internal/store"
)

func planCall(t *testing.T, s *Server, cookie func(*http.Request), method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	contentType := ""
	if body != "" {
		contentType = "application/json"
	}
	return do(t, s.Handler(), method, "/api/plan"+path, contentType, body, cookie)
}

// planFixture makes a checklist "Today" with the items texts and answers
// the State and the items' ids.
func planFixture(t *testing.T, s *Server, cookie func(*http.Request), texts ...string) (*store.State, []string) {
	t.Helper()
	st := decodeState(t, planCall(t, s, cookie, http.MethodPost, "/checklists", `{"name":"  Today  "}`), http.StatusCreated)
	list := st.Plan.Checklists[0].ID
	for _, text := range texts {
		st = decodeState(t, planCall(t, s, cookie, http.MethodPost, "/checklists/"+list+"/items", fmt.Sprintf(`{"text":%q}`, text)), http.StatusCreated)
	}
	ids := []string{}
	for _, it := range st.Plan.Checklists[0].Items {
		ids = append(ids, it.ID)
	}
	return st, ids
}

func tick(t *testing.T, s *Server, cookie func(*http.Request), id string, done bool, seen string) *httptest.ResponseRecorder {
	t.Helper()
	return planCall(t, s, cookie, http.MethodPost, "/items/"+id+"/tick", fmt.Sprintf(`{"done":%t,"seen":%s}`, done, seen))
}

func TestTickingAnItemNotesItOnce(t *testing.T) {
	s, c, cookie, a, _ := timerFixture(t)
	_, ids := planFixture(t, s, cookie, "reply to Sam", "review")
	started := decodeState(t, postTimer(t, s, cookie, "start", startBody(a, "null")), http.StatusOK)
	seen := fmt.Sprint(started.Timer.StartedAt)

	c.t = c.t.Add(time.Minute)
	ticked := decodeState(t, tick(t, s, cookie, ids[0], true, seen), http.StatusOK)
	if len(ticked.Timer.Notes) != 1 || ticked.Timer.Notes[0].Text != "reply to Sam" || ticked.Timer.Notes[0].At != c.t.UnixMilli() {
		t.Fatalf("notes after a tick = %+v", ticked.Timer.Notes)
	}
	if it := ticked.Plan.Checklists[0].Items[0]; !it.Done || ticked.Revision != started.Revision+1 {
		t.Fatalf("item = %+v, revision %d", it, ticked.Revision)
	}

	// Ticking again, unticking and ticking once more never adds a second note.
	again := decodeState(t, tick(t, s, cookie, ids[0], true, seen), http.StatusOK)
	if again.Revision != ticked.Revision || len(again.Timer.Notes) != 1 {
		t.Fatalf("a repeated tick changed state: %+v", again.Timer.Notes)
	}
	unticked := decodeState(t, tick(t, s, cookie, ids[0], false, seen), http.StatusOK)
	if unticked.Plan.Checklists[0].Items[0].Done || len(unticked.Timer.Notes) != 1 {
		t.Fatal("unticking removed the note or kept the tick")
	}
	reticked := decodeState(t, tick(t, s, cookie, ids[0], true, seen), http.StatusOK)
	if len(reticked.Timer.Notes) != 1 || !reticked.Plan.Checklists[0].Items[0].Done {
		t.Fatalf("a re-tick = %+v", reticked.Timer.Notes)
	}

	// The note and the item are independent: editing or removing one leaves the other.
	at := reticked.Timer.Notes[0].At
	edited := decodeState(t, postTimer(t, s, cookie, "notes/edit", fmt.Sprintf(`{"at":%d,"text":"replied","seen":%s}`, at, seen)), http.StatusOK)
	if edited.Plan.Checklists[0].Items[0].Text != "reply to Sam" {
		t.Fatal("editing the note changed the item")
	}
	reworded := decodeState(t, planCall(t, s, cookie, http.MethodPut, "/items/"+ids[0], `{"text":"reply to Ann"}`), http.StatusOK)
	if reworded.Timer.Notes[0].Text != "replied" {
		t.Fatal("rewording the item changed the note")
	}
	removed := decodeState(t, planCall(t, s, cookie, http.MethodDelete, "/items/"+ids[0], ""), http.StatusOK)
	if len(removed.Timer.Notes) != 1 || len(removed.Plan.Checklists[0].Items) != 1 {
		t.Fatal("removing the item touched the note")
	}
	gone := decodeState(t, postTimer(t, s, cookie, "notes/remove", fmt.Sprintf(`{"at":%d,"seen":%s}`, at, seen)), http.StatusOK)
	if len(gone.Plan.Checklists[0].Items) != 1 || len(gone.Timer.Notes) != 0 {
		t.Fatal("removing the note touched the plan")
	}
	deleted := decodeState(t, planCall(t, s, cookie, http.MethodDelete, "/checklists/"+gone.Plan.Checklists[0].ID, ""), http.StatusOK)
	if len(deleted.Plan.Checklists) != 0 {
		t.Fatalf("plan after deleting its checklist = %+v", deleted.Plan)
	}
}

// With no timer a tick only ticks: no note, and no timer starts.
func TestTickWithoutATimerOnlyTicks(t *testing.T) {
	s, _, cookie, a, _ := timerFixture(t)
	_, ids := planFixture(t, s, cookie, "stretch")
	ticked := decodeState(t, tick(t, s, cookie, ids[0], true, "null"), http.StatusOK)
	if ticked.Timer != nil || !ticked.Plan.Checklists[0].Items[0].Done {
		t.Fatalf("tick without a timer = timer %+v, plan %+v", ticked.Timer, ticked.Plan)
	}
	unticked := decodeState(t, tick(t, s, cookie, ids[0], false, "null"), http.StatusOK)
	started := decodeState(t, postTimer(t, s, cookie, "start", startBody(a, "null")), http.StatusOK)
	// Never noted, the item makes its note when ticked during a session.
	noted := decodeState(t, tick(t, s, cookie, ids[0], true, fmt.Sprint(started.Timer.StartedAt)), http.StatusOK)
	if unticked.Timer != nil || len(noted.Timer.Notes) != 1 || noted.Timer.Notes[0].Text != "stretch" {
		t.Fatalf("notes = %+v", noted.Timer.Notes)
	}
}

func TestTickChecksSeen(t *testing.T) {
	s, _, cookie, a, _ := timerFixture(t)
	_, ids := planFixture(t, s, cookie, "inbox")
	started := decodeState(t, postTimer(t, s, cookie, "start", startBody(a, "null")), http.StatusOK)
	stale := staleState(t, tick(t, s, cookie, ids[0], true, "null"))
	if len(stale.Timer.Notes) != 0 || stale.Plan.Checklists[0].Items[0].Done || stale.Revision != started.Revision {
		t.Fatal("a stale tick changed state")
	}
	wantJSONError(t, planCall(t, s, cookie, http.MethodPost, "/items/"+ids[0]+"/tick", `{"done":true}`), http.StatusBadRequest, "invalid_request")
	wantJSONError(t, tick(t, s, cookie, "missing", true, fmt.Sprint(started.Timer.StartedAt)), http.StatusNotFound, "not_found")
}

func TestPlanValidationAndOwnership(t *testing.T) {
	s, st, c := newTestServer(t, nil)
	_, cookie := signedIn(t, s, st)
	plan, ids := planFixture(t, s, cookie, "one")
	if plan.Plan.Day != "2026-12-01" || plan.Plan.Checklists[0].Name != "Today" {
		t.Fatalf("plan = %+v", plan.Plan)
	}
	list := plan.Plan.Checklists[0].ID
	for name, tc := range map[string]struct{ method, path, body string }{
		"empty checklist name":    {http.MethodPost, "/checklists", `{"name":"  "}`},
		"two-line checklist":      {http.MethodPut, "/checklists/" + list, `{"name":"a\nb"}`},
		"empty item":              {http.MethodPost, "/checklists/" + list + "/items", `{"text":" "}`},
		"1001 character item":     {http.MethodPost, "/checklists/" + list + "/items", `{"text":"` + strings.Repeat("a", 1001) + `"}`},
		"two-line item":           {http.MethodPut, "/items/" + ids[0], `{"text":"a\nb"}`},
		"201 character checklist": {http.MethodPost, "/checklists", `{"name":"` + strings.Repeat("a", 201) + `"}`},
	} {
		t.Run(name, func(t *testing.T) {
			wantJSONError(t, planCall(t, s, cookie, tc.method, tc.path, tc.body), http.StatusUnprocessableEntity, "invalid_request")
		})
	}
	for _, tc := range []struct{ method, path, body string }{
		{http.MethodPut, "/checklists/missing", `{"name":"x"}`},
		{http.MethodDelete, "/checklists/missing", ""},
		{http.MethodPost, "/checklists/missing/items", `{"text":"x"}`},
		{http.MethodPut, "/items/missing", `{"text":"x"}`},
		{http.MethodDelete, "/items/missing", ""},
	} {
		wantJSONError(t, planCall(t, s, cookie, tc.method, tc.path, tc.body), http.StatusNotFound, "not_found")
	}

	// A new day starts with an empty plan; yesterday's is not carried over.
	c.t = c.t.AddDate(0, 0, 1)
	if next := getState(t, s, cookie); next.Plan.Day != "2026-12-02" || len(next.Plan.Checklists) != 0 {
		t.Fatalf("next day's plan = %+v", next.Plan)
	}
}
