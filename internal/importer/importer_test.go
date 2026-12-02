package importer

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ikirifqi/humifocus/internal/store"
)

const validFile = `{"version":1,"city":" Jakarta ",
 "projects":[{"id":"pB","name":" Beta ","color":"#4f7fd9","createdAt":2000},
             {"id":"pA","name":"Alpha","color":"#ABCDEF","createdAt":1000}],
 "sessions":[{"start":10000,"end":20000,"totalMs":9000,"projectId":"pA","notes":[{"at":11000,"text":" hi "}]},
             {"start":30000,"end":40000,"totalMs":10000,"projectId":"gone","notes":[]}]}`

func openStore(t *testing.T) (*store.Store, *store.User) {
	t.Helper()
	st, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "h.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	u, err := st.CreateUser(t.Context(), "qa@example.com", "x", 1)
	if err != nil {
		t.Fatal(err)
	}
	return st, u
}

func TestReadTrimsAndAccepts(t *testing.T) {
	f, err := Read(strings.NewReader(validFile + " \t\r\n"))
	if err != nil {
		t.Fatal(err)
	}
	if *f.City != "Jakarta" || f.Projects[0].Name != "Beta" || f.Sessions[0].Notes[0].Text != "hi" {
		t.Fatalf("not trimmed: %+v", f)
	}
}

func TestReadRejects(t *testing.T) {
	cases := map[string]string{
		"version 2":        strings.Replace(validFile, `"version":1`, `"version":2`, 1),
		"bad color":        strings.Replace(validFile, `#4f7fd9`, `#4f7fd`, 1),
		"end before start": strings.Replace(validFile, `"end":20000`, `"end":9999`, 1),
		"empty name":       strings.Replace(validFile, `" Beta "`, `"  "`, 1),
		"duplicate id":     strings.Replace(validFile, `"id":"pA"`, `"id":"pB"`, 1),
		"duplicate start":  strings.Replace(validFile, `"start":30000`, `"start":10000`, 1),
		"empty note":       strings.Replace(validFile, `" hi "`, `" "`, 1),
		"unknown field":    strings.Replace(validFile, `"city"`, `"timer":null,"city"`, 1),
		"long city":        strings.Replace(validFile, `" Jakarta "`, `"`+strings.Repeat("x", 101)+`"`, 1),
		"trailing data":    validFile + `{}`,
		"extra brace":      validFile + `}`,
		"extra bracket":    validFile + `]`,
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := Read(strings.NewReader(body)); err == nil {
				t.Fatal("Read accepted an invalid file")
			}
		})
	}
}

func TestImportKeepsIdsAndSessions(t *testing.T) {
	st, u := openStore(t)
	f, err := Read(strings.NewReader(validFile))
	if err != nil {
		t.Fatal(err)
	}
	if err := Import(t.Context(), st, u.ID, f, false); err != nil {
		t.Fatal(err)
	}
	ps, err := st.ListProjects(t.Context(), u.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(ps) != 2 || ps[0].ID != "pA" || ps[0].CreatedAt != 1000 || ps[0].LoggedMs != 9000 || ps[1].ID != "pB" {
		t.Fatalf("projects = %+v", ps)
	}
	ss, err := st.SessionsBetween(t.Context(), u.ID, 0, 1<<62)
	if err != nil {
		t.Fatal(err)
	}
	if len(ss) != 2 || ss[0].End != 20000 || ss[0].TotalMs != 9000 || ss[0].Notes[0].At != 11000 || ss[1].ProjectID != "gone" {
		t.Fatalf("sessions = %+v", ss)
	}
	got, err := st.UserByID(t.Context(), u.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.City == nil || *got.City != "Jakarta" || got.Revision != 1 {
		t.Fatalf("user = %+v", got)
	}
	if tm, err := st.Timer(t.Context(), u.ID); err != nil || tm != nil {
		t.Fatalf("timer = %+v, %v", tm, err)
	}
}

func TestImportRefusesExistingHistoryUnlessReplace(t *testing.T) {
	st, u := openStore(t)
	if _, err := st.CreateProject(t.Context(), u.ID, "Old", "#000000", 5); err != nil {
		t.Fatal(err)
	}
	f, err := Read(strings.NewReader(validFile))
	if err != nil {
		t.Fatal(err)
	}
	if err := Import(t.Context(), st, u.ID, f, false); !errors.Is(err, ErrHasHistory) {
		t.Fatalf("err = %v, want ErrHasHistory", err)
	}
	ps, _ := st.ListProjects(t.Context(), u.ID)
	if len(ps) != 1 || ps[0].Name != "Old" {
		t.Fatalf("refused import changed projects: %+v", ps)
	}
	if err := Import(t.Context(), st, u.ID, f, true); err != nil {
		t.Fatal(err)
	}
	ps, _ = st.ListProjects(t.Context(), u.ID)
	if len(ps) != 2 || ps[0].ID != "pA" {
		t.Fatalf("replace projects = %+v", ps)
	}
}

func TestImportRollsBackOnStoreError(t *testing.T) {
	st, u := openStore(t)
	other, err := st.CreateUser(t.Context(), "other@example.com", "x", 1)
	if err != nil {
		t.Fatal(err)
	}
	// Another user owns pB, so the second insert fails after the first succeeded.
	if err := st.InsertProject(t.Context(), other.ID, &store.Project{ID: "pB", Name: "x", Color: "#000000"}); err != nil {
		t.Fatal(err)
	}
	f, err := Read(strings.NewReader(validFile))
	if err != nil {
		t.Fatal(err)
	}
	if err := Import(t.Context(), st, u.ID, f, false); err == nil {
		t.Fatal("import with a taken id succeeded")
	}
	ps, _ := st.ListProjects(t.Context(), u.ID)
	ss, _ := st.SessionsBetween(t.Context(), u.ID, 0, 1<<62)
	got, _ := st.UserByID(t.Context(), u.ID)
	if len(ps) != 0 || len(ss) != 0 || got.City != nil || got.Revision != 0 {
		t.Fatalf("failed import wrote: %d projects, %d sessions, user %+v", len(ps), len(ss), got)
	}
}
