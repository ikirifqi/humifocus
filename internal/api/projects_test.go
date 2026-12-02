package api

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/ikirifqi/humifocus/internal/timer"
)

func TestCreateProjectAppearsLast(t *testing.T) {
	s, st, c := newTestServer(t, nil)
	_, cookie := signedIn(t, s, st)
	first := decodeState(t, do(t, s.Handler(), http.MethodPost, "/api/projects", "application/json", `{"name":"One","color":"#112233"}`, cookie), http.StatusCreated)
	c.t = c.t.Add(time.Second)
	got := decodeState(t, do(t, s.Handler(), http.MethodPost, "/api/projects", "application/json", `{"name":"  Two  ","color":"#AbCdEf"}`, cookie), http.StatusCreated)
	if len(got.Projects) != 2 || got.Projects[1].Name != "Two" || got.Projects[1].Color != "#AbCdEf" || got.Projects[1].LoggedMs != 0 || got.Projects[1].ID == "" {
		t.Fatalf("projects = %+v", got.Projects)
	}
	if got.Revision != first.Revision+1 || got.Now != c.t.UnixMilli() {
		t.Fatalf("revision %d after %d, now %d", got.Revision, first.Revision, got.Now)
	}
}

func TestProjectValidation(t *testing.T) {
	s, st, _ := newTestServer(t, nil)
	_, cookie := signedIn(t, s, st)
	for name, body := range map[string]string{
		"empty name":    `{"name":"   ","color":"#112233"}`,
		"201 chars":     `{"name":"` + strings.Repeat("a", 201) + `","color":"#112233"}`,
		"named color":   `{"name":"a","color":"red"}`,
		"short color":   `{"name":"a","color":"#123"}`,
		"missing color": `{"name":"a"}`,
	} {
		t.Run(name, func(t *testing.T) {
			wantJSONError(t, do(t, s.Handler(), http.MethodPost, "/api/projects", "application/json", body, cookie), http.StatusUnprocessableEntity, "invalid_request")
		})
	}
	if got := decodeState(t, do(t, s.Handler(), http.MethodPost, "/api/projects", "application/json", `{"name":"`+strings.Repeat("é", 200)+`","color":"#112233"}`, cookie), http.StatusCreated); len(got.Projects) != 1 {
		t.Fatalf("projects = %+v", got.Projects)
	}
	wantJSONError(t, do(t, s.Handler(), http.MethodPost, "/api/projects", "application/json", `{"name":"a","color":"#112233","userId":"x"}`, cookie), http.StatusBadRequest, "invalid_request")
}

func TestUpdateProject(t *testing.T) {
	s, st, _ := newTestServer(t, nil)
	_, cookie := signedIn(t, s, st)
	created := decodeState(t, do(t, s.Handler(), http.MethodPost, "/api/projects", "application/json", `{"name":"One","color":"#112233"}`, cookie), http.StatusCreated)
	id := created.Projects[0].ID
	got := decodeState(t, do(t, s.Handler(), http.MethodPut, "/api/projects/"+id, "application/json", `{"name":"Uno","color":"#445566"}`, cookie), http.StatusOK)
	if p := got.Projects[0]; p.ID != id || p.Name != "Uno" || p.Color != "#445566" || got.Revision != created.Revision+1 {
		t.Fatalf("state = %+v", got)
	}
	wantJSONError(t, do(t, s.Handler(), http.MethodPut, "/api/projects/"+id, "application/json", `{"name":"","color":"#445566"}`, cookie), http.StatusUnprocessableEntity, "invalid_request")
	wantJSONError(t, do(t, s.Handler(), http.MethodPut, "/api/projects/nope", "application/json", `{"name":"a","color":"#445566"}`, cookie), http.StatusNotFound, "not_found")
}

func TestOtherUsersProjectIsNotFound(t *testing.T) {
	s, st, _ := newTestServer(t, nil)
	_, cookie := signedIn(t, s, st)
	other, err := st.CreateUser(t.Context(), "other@example.com", "x", 0)
	if err != nil {
		t.Fatal(err)
	}
	p, err := st.CreateProject(t.Context(), other.ID, "theirs", "#000000", 0)
	if err != nil {
		t.Fatal(err)
	}
	wantJSONError(t, do(t, s.Handler(), http.MethodPut, "/api/projects/"+p.ID, "application/json", `{"name":"mine","color":"#112233"}`, cookie), http.StatusNotFound, "not_found")
	wantJSONError(t, do(t, s.Handler(), http.MethodDelete, "/api/projects/"+p.ID, "", "", cookie), http.StatusNotFound, "not_found")
	ps, err := st.ListProjects(t.Context(), other.ID)
	if err != nil || len(ps) != 1 || ps[0].Name != "theirs" {
		t.Fatalf("other's projects = %+v, %v", ps, err)
	}
	if got := getState(t, s, cookie); len(got.Projects) != 0 {
		t.Fatalf("my projects = %+v", got.Projects)
	}
}

func TestDeleteProjectKeepsSessions(t *testing.T) {
	s, st, c := newTestServer(t, nil)
	u, cookie := signedIn(t, s, st)
	created := decodeState(t, do(t, s.Handler(), http.MethodPost, "/api/projects", "application/json", `{"name":"One","color":"#112233"}`, cookie), http.StatusCreated)
	id := created.Projects[0].ID
	start := c.t.Add(-time.Hour).UnixMilli()
	if err := st.UpsertSession(t.Context(), u.ID, &timer.Session{Start: start, End: start + 60000, TotalMs: 60000, ProjectID: id}); err != nil {
		t.Fatal(err)
	}
	got := decodeState(t, do(t, s.Handler(), http.MethodDelete, "/api/projects/"+id, "", "", cookie), http.StatusOK)
	if len(got.Projects) != 0 || len(got.Sessions) != 1 || got.Sessions[0].ProjectID != id {
		t.Fatalf("state = %+v", got)
	}
	wantJSONError(t, do(t, s.Handler(), http.MethodDelete, "/api/projects/"+id, "", "", cookie), http.StatusNotFound, "not_found")
}

func TestDeleteRunningProjectClosesTimer(t *testing.T) {
	s, st, c := newTestServer(t, nil)
	u, cookie := signedIn(t, s, st)
	created := decodeState(t, do(t, s.Handler(), http.MethodPost, "/api/projects", "application/json", `{"name":"One","color":"#112233"}`, cookie), http.StatusCreated)
	id := created.Projects[0].ID
	start := c.t.UnixMilli()
	if err := st.PutTimer(t.Context(), u.ID, &timer.Timer{ProjectID: id, StartedAt: start, ResumedAt: start}); err != nil {
		t.Fatal(err)
	}
	c.t = c.t.Add(10 * time.Minute)
	got := decodeState(t, do(t, s.Handler(), http.MethodDelete, "/api/projects/"+id, "", "", cookie), http.StatusOK)
	if got.Timer != nil || len(got.Sessions) != 1 || got.Sessions[0].TotalMs != 600000 || got.Sessions[0].End != c.t.UnixMilli() {
		t.Fatalf("state = %+v sessions %+v", got, got.Sessions)
	}
}
