package scripts

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ikirifqi/humifocus/internal/api"
	"github.com/ikirifqi/humifocus/internal/auth"
	"github.com/ikirifqi/humifocus/internal/store"
	"github.com/ikirifqi/humifocus/internal/timer"
)

const (
	testEmail    = "qa@example.com"
	testPassword = "correct horse battery"
	testTZ       = "Asia/Jakarta"
	// Two fixed calendar days, far from DST edges, for deterministic day windows.
	testDayA = "2026-02-10"
	testDayB = "2026-02-11"
)

// One password hash shared by every seeded user: hashing is slow (~0.25 s).
var testPasswordHash = func() string {
	hash, err := auth.HashPassword(testPassword)
	if err != nil {
		panic(err)
	}
	return hash
}()

// seededServer is the real API handler over a store seeded on an open database.
type seededServer struct {
	url string
	st  *store.Store
}

// newSeededServer starts httptest.NewServer around api.New(...).Handler() with
// a fresh store, so the scripts run against the genuine HTTP surface.
func newSeededServer(t *testing.T, seed func(*testing.T, *store.Store)) *seededServer {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "test.db")
	st, err := store.Open(context.Background(), dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if seed != nil {
		seed(t, st)
	}
	srv := httptest.NewServer(api.New(api.Deps{Store: st}).Handler())
	t.Cleanup(srv.Close)
	return &seededServer{url: srv.URL, st: st}
}

// addUser seeds the test account.
func addUser(t *testing.T, st *store.Store) *store.User {
	t.Helper()
	u, err := st.CreateUser(context.Background(), testEmail, testPasswordHash, 0)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

// dayWindow is the [from, to) epoch-ms window the scripts use for a date in testTZ.
func dayWindow(t *testing.T, date string) (from, to int64) {
	t.Helper()
	loc, err := time.LoadLocation(testTZ)
	if err != nil {
		t.Fatal(err)
	}
	d, err := time.ParseInLocation("2006-01-02", date, loc)
	if err != nil {
		t.Fatal(err)
	}
	return d.UnixMilli(), d.AddDate(0, 0, 1).UnixMilli()
}

// runScript runs a script next to this test against the seeded server, in testTZ.
func runFetchScript(t *testing.T, server *seededServer, name string, args ...string) (stdout, stderr string, err error) {
	t.Helper()
	for _, tool := range []string{"curl", "jq"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Fatalf("%s not found on PATH (run through `mise exec`): %v", tool, err)
		}
	}
	cmd := exec.Command("./"+name, args...)
	cmd.Env = scriptEnv(server.url)
	var out, errBuf bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errBuf
	err = cmd.Run()
	return out.String(), errBuf.String(), err
}

// scriptEnv is the child environment: curl and jq first on PATH, the server
// URL and testTZ set.
func scriptEnv(url string) []string {
	path := os.Getenv("PATH")
	for _, tool := range []string{"curl", "jq"} {
		if p, err := exec.LookPath(tool); err == nil {
			path = filepath.Dir(p) + string(os.PathListSeparator) + path
		}
	}
	env := map[string]string{}
	for _, e := range os.Environ() {
		if k, v, ok := strings.Cut(e, "="); ok {
			env[k] = v
		}
	}
	env["HUMIFOCUS_URL"] = url
	env["TZ"] = testTZ
	env["PATH"] = path
	out := make([]string, 0, len(env))
	for k, v := range env {
		out = append(out, k+"="+v)
	}
	return out
}

// loginCount reads the store's login rows through the store, to prove the
// scripts' exit trap signed out.
func loginCount(t *testing.T, server *seededServer) int {
	t.Helper()
	n, err := server.st.LoginCount(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// decodeJSONObject parses a JSON object keeping every value raw for exact checks.
func decodeJSONObject(t *testing.T, s string) map[string]json.RawMessage {
	t.Helper()
	var m map[string]json.RawMessage
	if err := json.Unmarshal([]byte(s), &m); err != nil {
		t.Fatalf("decode %q: %v", s, err)
	}
	return m
}

// wantKeys requires exactly the named keys.
func wantKeys(t *testing.T, m map[string]json.RawMessage, want ...string) {
	t.Helper()
	var got []string
	for k := range m {
		got = append(got, k)
	}
	sort.Strings(got)
	sorted := append([]string(nil), want...)
	sort.Strings(sorted)
	if !slices.Equal(got, sorted) {
		t.Fatalf("keys = %v, want exactly %v", got, sorted)
	}
}

// raw returns the raw JSON of a key that must be present.
func raw(t *testing.T, m map[string]json.RawMessage, key string) string {
	t.Helper()
	v, ok := m[key]
	if !ok {
		t.Fatalf("missing key %q in %v", key, m)
	}
	return string(v)
}

// wantLoginsEmpty fails when any login row survives a script run.
func wantLoginsEmpty(t *testing.T, server *seededServer) {
	t.Helper()
	if n := loginCount(t, server); n != 0 {
		t.Fatalf("logins = %d after the run, want 0 (the exit trap must sign out)", n)
	}
}

func TestFetchProjectsListsProjectsInCreationOrder(t *testing.T) {
	var p1, p2 *store.Project
	server := newSeededServer(t, func(t *testing.T, st *store.Store) {
		u := addUser(t, st)
		var err error
		p1, err = st.CreateProject(context.Background(), u.ID, "Alpha", "#111111", 1)
		if err != nil {
			t.Fatal(err)
		}
		p2, err = st.CreateProject(context.Background(), u.ID, "Beta", "#222222", 2)
		if err != nil {
			t.Fatal(err)
		}
	})
	stdout, stderr, err := runFetchScript(t, server, "fetch_projects.sh", testEmail, testPassword)
	if err != nil {
		t.Fatalf("run: %v (stderr %q)", err, stderr)
	}
	var got []map[string]json.RawMessage
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatalf("output %q: %v", stdout, err)
	}
	if len(got) != 2 {
		t.Fatalf("output %q lists %d projects, want 2", stdout, len(got))
	}
	for i, want := range []*store.Project{p1, p2} {
		wantKeys(t, got[i], "id", "name", "color")
		if raw(t, got[i], "id") != `"`+want.ID+`"` || raw(t, got[i], "name") != `"`+want.Name+`"` ||
			raw(t, got[i], "color") != `"`+want.Color+`"` {
			t.Fatalf("project %d = %v, want id=%q name=%q color=%q", i, got[i], want.ID, want.Name, want.Color)
		}
	}
	wantLoginsEmpty(t, server)
}

func TestFetchMetricsSumsTheDay(t *testing.T) {
	from, _ := dayWindow(t, testDayA)
	noteAt := from + 75*int64(time.Minute/time.Millisecond)
	var p *store.Project
	server := newSeededServer(t, func(t *testing.T, st *store.Store) {
		u := addUser(t, st)
		var err error
		p, err = st.CreateProject(context.Background(), u.ID, "Deep work", "#333333", 1)
		if err != nil {
			t.Fatal(err)
		}
		hour := int64(time.Hour / time.Millisecond)
		starts := []int64{from + hour, from + 3*hour}
		for i, start := range starts {
			sess := &timer.Session{
				Start: start, End: start + hour, TotalMs: hour, ProjectID: p.ID,
			}
			if i == 0 {
				sess.Notes = []timer.Note{{At: noteAt, Text: "first note", ElapsedMs: noteAt - start}}
			}
			if err := st.UpsertSession(context.Background(), u.ID, sess); err != nil {
				t.Fatal(err)
			}
		}
	})
	stdout, stderr, err := runFetchScript(t, server, "fetch_metrics.sh", p.ID, testEmail, testPassword, testDayA)
	if err != nil {
		t.Fatalf("run: %v (stderr %q)", err, stderr)
	}
	m := decodeJSONObject(t, stdout)
	wantKeys(t, m, "date", "project", "hours", "totalMs", "sessions", "notes")
	if raw(t, m, "date") != `"`+testDayA+`"` {
		t.Fatalf("date = %s", raw(t, m, "date"))
	}
	project := decodeJSONObject(t, raw(t, m, "project"))
	wantKeys(t, project, "id", "name")
	if raw(t, project, "id") != `"`+p.ID+`"` || raw(t, project, "name") != `"Deep work"` {
		t.Fatalf("project = %v", project)
	}
	if raw(t, m, "hours") != "2" || raw(t, m, "totalMs") != "7200000" || raw(t, m, "sessions") != "2" {
		t.Fatalf("hours = %s, totalMs = %s, sessions = %s, want 2, 7200000, 2",
			raw(t, m, "hours"), raw(t, m, "totalMs"), raw(t, m, "sessions"))
	}
	var notes []map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw(t, m, "notes")), &notes); err != nil {
		t.Fatalf("notes %q: %v", raw(t, m, "notes"), err)
	}
	if len(notes) != 1 {
		t.Fatalf("notes = %v, want 1 note", notes)
	}
	wantKeys(t, notes[0], "at", "text", "durationMs")
	wantAt := time.Unix(noteAt/1000, 0).UTC().Format("2006-01-02T15:04:05Z")
	// The note is 15 minutes into a one-hour session; as its first note it
	// counts from the session's start, so it covers the whole hour.
	if raw(t, notes[0], "at") != `"`+wantAt+`"` || raw(t, notes[0], "text") != `"first note"` || raw(t, notes[0], "durationMs") != "3600000" {
		t.Fatalf("note = %v, want at=%q text=%q durationMs=3600000", notes[0], wantAt, "first note")
	}
	wantLoginsEmpty(t, server)
}

func TestFetchMetricsEmptyDayPrintsZeros(t *testing.T) {
	var p *store.Project
	server := newSeededServer(t, func(t *testing.T, st *store.Store) {
		u := addUser(t, st)
		var err error
		p, err = st.CreateProject(context.Background(), u.ID, "Idle", "#444444", 1)
		if err != nil {
			t.Fatal(err)
		}
	})
	stdout, stderr, err := runFetchScript(t, server, "fetch_metrics.sh", p.ID, testEmail, testPassword, testDayB)
	if err != nil {
		t.Fatalf("run: %v (stderr %q)", err, stderr)
	}
	m := decodeJSONObject(t, stdout)
	wantKeys(t, m, "date", "project", "hours", "totalMs", "sessions", "notes")
	if raw(t, m, "date") != `"`+testDayB+`"` || raw(t, m, "hours") != "0" ||
		raw(t, m, "totalMs") != "0" || raw(t, m, "sessions") != "0" || raw(t, m, "notes") != "[]" {
		t.Fatalf("day output = %s", stdout)
	}
	wantLoginsEmpty(t, server)
}

func TestFetchMetricsDeletedProjectKeepsHistory(t *testing.T) {
	from, _ := dayWindow(t, testDayA)
	var goneID string
	server := newSeededServer(t, func(t *testing.T, st *store.Store) {
		u := addUser(t, st)
		p, err := st.CreateProject(context.Background(), u.ID, "Gone", "#555555", 1)
		if err != nil {
			t.Fatal(err)
		}
		goneID = p.ID
		start := from + int64(time.Hour/time.Millisecond)
		hour := int64(time.Hour / time.Millisecond)
		if err := st.UpsertSession(context.Background(), u.ID, &timer.Session{
			Start: start, End: start + hour, TotalMs: hour, ProjectID: p.ID,
		}); err != nil {
			t.Fatal(err)
		}
		if err := st.DeleteProject(context.Background(), u.ID, p.ID); err != nil {
			t.Fatal(err)
		}
	})
	stdout, stderr, err := runFetchScript(t, server, "fetch_metrics.sh", goneID, testEmail, testPassword, testDayA)
	if err != nil {
		t.Fatalf("run: %v (stderr %q)", err, stderr)
	}
	m := decodeJSONObject(t, stdout)
	wantKeys(t, m, "date", "project", "hours", "totalMs", "sessions", "notes")
	project := decodeJSONObject(t, raw(t, m, "project"))
	wantKeys(t, project, "id", "name")
	if raw(t, project, "id") != `"`+goneID+`"` || raw(t, project, "name") != `"Deleted project"` {
		t.Fatalf("project = %v, want id=%q name=%q", project, goneID, "Deleted project")
	}
	if raw(t, m, "hours") != "1" || raw(t, m, "totalMs") != "3600000" || raw(t, m, "sessions") != "1" {
		t.Fatalf("hours = %s, totalMs = %s, sessions = %s, want 1, 3600000, 1",
			raw(t, m, "hours"), raw(t, m, "totalMs"), raw(t, m, "sessions"))
	}
	wantLoginsEmpty(t, server)
}

func TestFetchMetricsUnknownProjectFails(t *testing.T) {
	server := newSeededServer(t, func(t *testing.T, st *store.Store) { addUser(t, st) })
	stdout, stderr, err := runFetchScript(t, server, "fetch_metrics.sh", "missing", testEmail, testPassword, testDayA)
	if err == nil {
		t.Fatalf("exit 0, want non-zero (stdout %q)", stdout)
	}
	if stdout != "" {
		t.Fatalf("stdout = %q, want empty", stdout)
	}
	if !strings.Contains(stderr, "no project with id 'missing'") {
		t.Fatalf("stderr = %q, want the unknown-project error", stderr)
	}
	wantLoginsEmpty(t, server)
}

func TestFetchMetricsWrongPasswordFails(t *testing.T) {
	server := newSeededServer(t, func(t *testing.T, st *store.Store) { addUser(t, st) })
	stdout, stderr, err := runFetchScript(t, server, "fetch_projects.sh", testEmail, "wrong password")
	if err == nil {
		t.Fatalf("exit 0, want non-zero (stdout %q)", stdout)
	}
	if stdout != "" {
		t.Fatalf("stdout = %q, want empty", stdout)
	}
	if !strings.Contains(stderr, "sign-in failed") {
		t.Fatalf("stderr = %q, want the sign-in error", stderr)
	}
	wantLoginsEmpty(t, server)
}

func TestFetchMetricsCountsRunningSession(t *testing.T) {
	loc, err := time.LoadLocation(testTZ)
	if err != nil {
		t.Fatal(err)
	}
	// The server clock is time.Now, so the timer's start must be at or before
	// it; clamped to the start of today in testTZ, so it also stays inside
	// today's window near testTZ's midnight. wantTotal mirrors the server's own
	// SessionOf cap (total, capped at now-start) instead of assuming the full
	// accrued hour always fits, so the test is exact at every wall-clock time.
	acc := int64(3600000)
	now := time.Now()
	start := max(now.Add(-90*time.Minute).UnixMilli(), timer.DayStart(now.UnixMilli(), loc)+1)
	wantTotal := min(acc, now.UnixMilli()-start)
	today := now.In(loc)

	var p *store.Project
	server := newSeededServer(t, func(t *testing.T, st *store.Store) {
		u := addUser(t, st)
		var err error
		p, err = st.CreateProject(context.Background(), u.ID, "Live", "#666666", 1)
		if err != nil {
			t.Fatal(err)
		}
		if err := st.PutTimer(context.Background(), u.ID, &timer.Timer{
			ProjectID: p.ID, StartedAt: start, ResumedAt: start, Acc: acc, Paused: true,
		}); err != nil {
			t.Fatal(err)
		}
	})
	wantDate := today.Format("2006-01-02")
	stdout, stderr, err := runFetchScript(t, server, "fetch_metrics.sh", p.ID, testEmail, testPassword, "today")
	if err != nil {
		t.Fatalf("run: %v (stderr %q)", err, stderr)
	}
	m := decodeJSONObject(t, stdout)
	wantKeys(t, m, "date", "project", "hours", "totalMs", "sessions", "notes")
	if raw(t, m, "date") != `"`+wantDate+`"` {
		t.Fatalf("date = %s, want %q", raw(t, m, "date"), wantDate)
	}
	gotTotal, err := strconv.ParseInt(raw(t, m, "totalMs"), 10, 64)
	if err != nil || gotTotal <= 0 || gotTotal > wantTotal+2000 {
		t.Fatalf("totalMs = %s, want close to the accrued time (<=%d)", raw(t, m, "totalMs"), wantTotal)
	}
	if raw(t, m, "sessions") != "1" {
		t.Fatalf("sessions = %s, want 1 (the running session included)", raw(t, m, "sessions"))
	}
	if raw(t, m, "notes") != "[]" {
		t.Fatalf("notes = %s, want []", raw(t, m, "notes"))
	}
	wantLoginsEmpty(t, server)
}

func TestFetchMetricsRejectsInvalidDate(t *testing.T) {
	server := newSeededServer(t, func(t *testing.T, st *store.Store) { addUser(t, st) })
	stdout, stderr, err := runFetchScript(t, server, "fetch_metrics.sh", "whatever", testEmail, testPassword, "2026-02-30")
	if err == nil {
		t.Fatalf("exit 0, want non-zero (stdout %q)", stdout)
	}
	if stdout != "" {
		t.Fatalf("stdout = %q, want empty", stdout)
	}
	if !strings.Contains(stderr, "not a valid date") {
		t.Fatalf("stderr = %q, want the invalid-date error", stderr)
	}
	wantLoginsEmpty(t, server)
}
