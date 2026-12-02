package scripts

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/ikirifqi/humifocus/internal/importer"
	"github.com/ikirifqi/humifocus/internal/store"
)

const (
	fakeKey     = "test-key"
	fakeProject = "humifocus-test"
	fakeUser    = "uid123"
	fakeToken   = "id-token"
	docPrefix   = "projects/" + fakeProject + "/databases/(default)/documents/users/" + fakeUser
)

// The user document: a city and a running timer whose session was also saved.
const userDoc = `{"name":"` + docPrefix + `","fields":{
 "city":{"stringValue":"Jakarta"},
 "timer":{"mapValue":{"fields":{"projectId":{"stringValue":"pA"},"startedAt":{"integerValue":"1764500000000"},
  "resumedAt":{"integerValue":"1764500000000"},"acc":{"integerValue":"0"},"paused":{"booleanValue":false},
  "notes":{"arrayValue":{}}}}}}}`

const projectsAnswer = `[
 {"document":{"name":"` + docPrefix + `/projects/pA","fields":{"name":{"stringValue":"Alpha"},"color":{"stringValue":"#4f7fd9"},"createdAt":{"integerValue":"1000"}}},"readTime":"x"},
 {"document":{"name":"` + docPrefix + `/projects/pB","fields":{"name":{"stringValue":"Beta"},"color":{"stringValue":"#d94f4f"},"createdAt":{"integerValue":"2000"}}},"readTime":"x"}]`

const sessionsAnswer = `[
 {"document":{"name":"` + docPrefix + `/sessions/1764400000000","fields":{"start":{"integerValue":"1764400000000"},"end":{"integerValue":"1764403600000"},"totalMs":{"integerValue":"3600000"},"projectId":{"stringValue":"pA"},
  "notes":{"arrayValue":{"values":[{"mapValue":{"fields":{"at":{"integerValue":"1764400001000"},"text":{"stringValue":"first"}}}}]}}}}},
 {"document":{"name":"` + docPrefix + `/sessions/1764410000000","fields":{"start":{"integerValue":"1764410000000"},"end":{"integerValue":"1764411800000"},"totalMs":{"integerValue":"1800000"},"projectId":{"stringValue":"pB"},"notes":{"arrayValue":{}}}}},
 {"document":{"name":"` + docPrefix + `/sessions/1764500000000","fields":{"start":{"integerValue":"1764500000000"},"end":{"integerValue":"1764500060000"},"totalMs":{"integerValue":"60000"},"projectId":{"stringValue":"pA"},"notes":{"arrayValue":{}}}}}]`

const wantExport = `{"version":1,"city":"Jakarta",
 "projects":[{"id":"pA","name":"Alpha","color":"#4f7fd9","createdAt":1000},
             {"id":"pB","name":"Beta","color":"#d94f4f","createdAt":2000}],
 "sessions":[{"start":1764400000000,"end":1764403600000,"totalMs":3600000,"projectId":"pA","notes":[{"at":1764400001000,"text":"first"}]},
             {"start":1764410000000,"end":1764411800000,"totalMs":1800000,"projectId":"pB","notes":[]}]}`

// fakeFirebase answers the three requests the script makes, checking the
// key, the token and the query body.
func fakeFirebase(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/accounts:signInWithPassword":
			var req struct{ Email, Password string }
			_ = json.Unmarshal(body, &req)
			if r.URL.Query().Get("key") != fakeKey || req.Email != "qa@example.com" || req.Password != "secret" {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = io.WriteString(w, `{"error":{"code":400,"message":"INVALID_LOGIN_CREDENTIALS"}}`)
				return
			}
			_, _ = io.WriteString(w, `{"idToken":"`+fakeToken+`","localId":"`+fakeUser+`"}`)
		case r.Header.Get("Authorization") != "Bearer "+fakeToken:
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `{"error":{"code":401,"message":"bad token","status":"UNAUTHENTICATED"}}`)
		case r.Method == http.MethodGet && r.URL.Path == "/v1/"+docPrefix:
			_, _ = io.WriteString(w, userDoc)
		case r.Method == http.MethodPost && r.URL.Path == "/v1/"+docPrefix+":runQuery":
			var q struct {
				StructuredQuery struct {
					From    []struct{ CollectionID string }
					OrderBy []struct{ Field struct{ FieldPath string } }
				}
			}
			_ = json.Unmarshal(body, &q)
			sq := q.StructuredQuery
			switch {
			case len(sq.From) == 1 && sq.From[0].CollectionID == "projects" && len(sq.OrderBy) == 1 && sq.OrderBy[0].Field.FieldPath == "createdAt":
				_, _ = io.WriteString(w, projectsAnswer)
			case len(sq.From) == 1 && sq.From[0].CollectionID == "sessions" && len(sq.OrderBy) == 1 && sq.OrderBy[0].Field.FieldPath == "start":
				_, _ = io.WriteString(w, sessionsAnswer)
			default:
				t.Errorf("unexpected query %s", body)
				w.WriteHeader(http.StatusBadRequest)
			}
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func runScript(t *testing.T, env []string, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	for _, tool := range []string{"sh", "curl", "jq"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Fatalf("%s not on PATH (run through mise exec): %v", tool, err)
		}
	}
	cmd := exec.Command("sh", append([]string{"export_firestore.sh"}, args...)...)
	cmd.Env = append([]string{"PATH=" + os.Getenv("PATH"), "HOME=" + t.TempDir()}, env...)
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	err := cmd.Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return exit.ExitCode(), out.String(), errOut.String()
	} else if err != nil {
		t.Fatal(err)
	}
	return 0, out.String(), errOut.String()
}

func fakeEnv(srv *httptest.Server) []string {
	return []string{
		"FIREBASE_API_KEY=" + fakeKey, "FIREBASE_PROJECT_ID=" + fakeProject,
		"FIREBASE_AUTH_URL=" + srv.URL, "FIREBASE_FIRESTORE_URL=" + srv.URL,
	}
}

func TestExportPrintsAnImportableFile(t *testing.T) {
	srv := fakeFirebase(t)
	code, stdout, stderr := runScript(t, fakeEnv(srv), "qa@example.com", "secret")
	if code != 0 || stderr != "" {
		t.Fatalf("script = %d, stderr %q", code, stderr)
	}
	var got, want any
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatalf("stdout is not json: %v\n%s", err, stdout)
	}
	if err := json.Unmarshal([]byte(wantExport), &want); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("export = %s\nwant %s", stdout, wantExport)
	}

	f, err := importer.Read(strings.NewReader(stdout))
	if err != nil {
		t.Fatalf("importer rejected the export: %v", err)
	}
	st, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "h.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	u, err := st.CreateUser(t.Context(), "qa@example.com", "x", 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := importer.Import(t.Context(), st, u.ID, f, false); err != nil {
		t.Fatal(err)
	}
	ps, err := st.ListProjects(t.Context(), u.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(ps) != 2 || ps[0].ID != "pA" || ps[0].LoggedMs != 3600000 || ps[1].ID != "pB" {
		t.Fatalf("imported projects = %+v", ps)
	}
}

func TestExportFailures(t *testing.T) {
	srv := fakeFirebase(t)
	env := fakeEnv(srv)
	cases := map[string]struct {
		env  []string
		args []string
		want string
	}{
		"no api key":     {env[1:], []string{"qa@example.com", "secret"}, "FIREBASE_API_KEY must be set"},
		"no project id":  {append([]string{env[0]}, env[2:]...), []string{"qa@example.com", "secret"}, "FIREBASE_PROJECT_ID must be set"},
		"wrong password": {env, []string{"qa@example.com", "nope"}, "INVALID_LOGIN_CREDENTIALS"},
		"usage":          {env, []string{"qa@example.com"}, "usage:"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			code, stdout, stderr := runScript(t, tc.env, tc.args...)
			if code == 0 || stdout != "" || !strings.Contains(stderr, tc.want) {
				t.Fatalf("script = %d, stdout %q, stderr %q", code, stdout, stderr)
			}
		})
	}
}
