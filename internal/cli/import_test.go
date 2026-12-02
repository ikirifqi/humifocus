package cli

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ikirifqi/humifocus/internal/api"
	"github.com/ikirifqi/humifocus/internal/auth"
	"github.com/ikirifqi/humifocus/internal/store"
)

const importPassword = "correct horse battery"

const importFile = `{"version":1,"city":null,
 "projects":[{"id":"proj-b","name":"Beta","color":"#4f7fd9","createdAt":2000},
             {"id":"proj-a","name":"Alpha","color":"#d94f4f","createdAt":1000}],
 "sessions":[{"start":1764400000000,"end":1764403600000,"totalMs":3600000,"projectId":"proj-a","notes":[{"at":1764400001000,"text":"first"}]},
             {"start":1764410000000,"end":1764411800000,"totalMs":1800000,"projectId":"proj-b","notes":[]},
             {"start":1764420000000,"end":1764420900000,"totalMs":900000,"projectId":"proj-a","notes":[]}]}`

// importSetup makes a database with the QA user and returns its path.
func importSetup(t *testing.T) string {
	t.Helper()
	path := testStorePath(t)
	s := openForAssert(t, path)
	hash, err := auth.HashPassword(importPassword)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateUser(t.Context(), "qa@example.com", hash, 1); err != nil {
		t.Fatal(err)
	}
	return path
}

func writeFile(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "export.json")
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func runImportCLI(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var out, errOut bytes.Buffer
	code := Run(append([]string{"import"}, args...), strings.NewReader(""), &out, &errOut)
	return code, out.String(), errOut.String()
}

// apiState signs in through the real API and returns GET /api/state.
func apiState(t *testing.T, dbPath string) *store.State {
	t.Helper()
	s := openForAssert(t, dbPath)
	now := time.UnixMilli(1764430000000)
	h := api.New(api.Deps{Store: s, Now: func() time.Time { return now }, Location: time.UTC}).Handler()
	req := httptest.NewRequest(http.MethodPost, "/api/login",
		strings.NewReader(`{"email":"qa@example.com","password":"`+importPassword+`"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("login = %d %s", rec.Code, rec.Body.String())
	}
	req = httptest.NewRequest(http.MethodGet, "/api/state", nil)
	for _, c := range rec.Result().Cookies() {
		req.AddCookie(c)
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("state = %d %s", rec.Code, rec.Body.String())
	}
	var st store.State
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
		t.Fatal(err)
	}
	return &st
}

func counts(t *testing.T, dbPath string) (projects, sessions int) {
	t.Helper()
	s := openForAssert(t, dbPath)
	u, err := s.UserByEmail(t.Context(), "qa@example.com")
	if err != nil {
		t.Fatal(err)
	}
	ps, err := s.ListProjects(t.Context(), u.ID)
	if err != nil {
		t.Fatal(err)
	}
	ss, err := s.SessionsBetween(t.Context(), u.ID, 0, 1<<62)
	if err != nil {
		t.Fatal(err)
	}
	return len(ps), len(ss)
}

func TestImportShowsInState(t *testing.T) {
	db := importSetup(t)
	code, stdout, stderr := runImportCLI(t, "--email", "qa@example.com", "--file", writeFile(t, importFile), "--db", db)
	if code != 0 || stdout != "imported 2 projects and 3 sessions\n" {
		t.Fatalf("import = %d %q %q", code, stdout, stderr)
	}
	st := apiState(t, db)
	if len(st.Projects) != 2 ||
		st.Projects[0].ID != "proj-a" || st.Projects[0].LoggedMs != 4500000 ||
		st.Projects[1].ID != "proj-b" || st.Projects[1].LoggedMs != 1800000 {
		t.Fatalf("projects = %+v", st.Projects)
	}
	if st.Timer != nil {
		t.Fatalf("timer = %+v, want none", st.Timer)
	}
	if len(st.Sessions) != 3 {
		t.Fatalf("sessions = %+v", st.Sessions)
	}
	first := st.Sessions[0]
	if first.ID != "1764400000000" || first.End != 1764403600000 || first.TotalMs != 3600000 ||
		len(first.Notes) != 1 || first.Notes[0].At != 1764400001000 || first.Notes[0].Text != "first" {
		t.Fatalf("first session = %+v", first)
	}
}

func TestImportIntoUserWithDataExitsOneUnlessReplace(t *testing.T) {
	db := importSetup(t)
	file := writeFile(t, importFile)
	if code, _, stderr := runImportCLI(t, "--email", "qa@example.com", "--file", file, "--db", db); code != 0 {
		t.Fatalf("first import: %d %q", code, stderr)
	}
	other := writeFile(t, `{"version":1,"city":null,"projects":[{"id":"x","name":"X","color":"#000000","createdAt":5}],"sessions":[]}`)
	code, stdout, stderr := runImportCLI(t, "--email", "qa@example.com", "--file", other, "--db", db)
	if code != 1 || stdout != "" || !strings.Contains(stderr, "--replace") {
		t.Fatalf("second import = %d %q %q", code, stdout, stderr)
	}
	if p, s := counts(t, db); p != 2 || s != 3 {
		t.Fatalf("refused import changed counts: %d projects, %d sessions", p, s)
	}
	code, stdout, stderr = runImportCLI(t, "--email", "qa@example.com", "--file", other, "--db", db, "--replace")
	if code != 0 || stdout != "imported 1 projects and 0 sessions\n" {
		t.Fatalf("replace = %d %q %q", code, stdout, stderr)
	}
	st := apiState(t, db)
	if len(st.Projects) != 1 || st.Projects[0].ID != "x" || len(st.Sessions) != 0 {
		t.Fatalf("after replace: %+v", st)
	}
}

func TestImportUnknownEmailExitsOne(t *testing.T) {
	db := importSetup(t)
	code, stdout, stderr := runImportCLI(t, "--email", "nobody@example.com", "--file", writeFile(t, importFile), "--db", db)
	if code != 1 || stdout != "" || !strings.Contains(stderr, "no such user") {
		t.Fatalf("import = %d %q %q", code, stdout, stderr)
	}
}

func TestImportInvalidFileWritesNothing(t *testing.T) {
	cases := map[string]string{
		"bad color":        strings.Replace(importFile, "#4f7fd9", "blue", 1),
		"end before start": strings.Replace(importFile, `"end":1764411800000`, `"end":1764409999999`, 1),
		"version 2":        strings.Replace(importFile, `"version":1`, `"version":2`, 1),
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			db := importSetup(t)
			code, stdout, stderr := runImportCLI(t, "--email", "qa@example.com", "--file", writeFile(t, body), "--db", db)
			if code != 1 || stdout != "" || stderr == "" {
				t.Fatalf("import = %d %q %q", code, stdout, stderr)
			}
			if p, s := counts(t, db); p != 0 || s != 0 {
				t.Fatalf("invalid import wrote %d projects, %d sessions", p, s)
			}
			s := openForAssert(t, db)
			u, err := s.UserByEmail(t.Context(), "qa@example.com")
			if err != nil {
				t.Fatal(err)
			}
			if u.Revision != 0 {
				t.Fatalf("revision = %d, want 0", u.Revision)
			}
		})
	}
}

func TestImportUsage(t *testing.T) {
	if code, _, _ := runImportCLI(t, "--email", "qa@example.com"); code != 2 {
		t.Fatalf("missing --file = %d, want 2", code)
	}
}
