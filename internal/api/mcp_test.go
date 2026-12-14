package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/ikirifqi/humifocus/internal/auth"
	"github.com/ikirifqi/humifocus/internal/store"
	"github.com/ikirifqi/humifocus/internal/timer"
)

// createKey makes an access key through the API and returns its id and secret.
func createKey(t *testing.T, s *Server, cookie func(*http.Request), name string) (string, string) {
	t.Helper()
	rec := do(t, s.Handler(), http.MethodPost, "/api/keys", "application/json", `{"name":"`+name+`"}`, cookie)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create key = %d %q", rec.Code, rec.Body.String())
	}
	var out struct {
		Key    accessKey `json:"key"`
		Secret string    `json:"secret"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out.Key.ID, out.Secret
}

func bearer(secret string) func(*http.Request) {
	return func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+secret) }
}

type rpcReply struct {
	Result json.RawMessage `json:"result"`
	Error  *rpcError       `json:"error"`
}

// rpc posts one JSON-RPC request to /mcp and decodes the reply.
func rpc(t *testing.T, s *Server, secret, method string, params any, wantStatus int, mod ...func(*http.Request)) rpcReply {
	t.Helper()
	body, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
	if err != nil {
		t.Fatal(err)
	}
	mods := append([]func(*http.Request){bearer(secret), func(r *http.Request) {
		r.Header.Set("Accept", "application/json, text/event-stream")
	}}, mod...)
	rec := do(t, s.Handler(), http.MethodPost, "/mcp", "application/json", string(body), mods...)
	if rec.Code != wantStatus {
		t.Fatalf("%s = %d %q, want %d", method, rec.Code, rec.Body.String(), wantStatus)
	}
	var reply rpcReply
	if err := json.Unmarshal(rec.Body.Bytes(), &reply); err != nil {
		t.Fatalf("%s: %v (%q)", method, err, rec.Body.String())
	}
	return reply
}

// callTool runs a tool and decodes its structured content into out.
func callToolInto(t *testing.T, s *Server, secret, name string, args map[string]any, out any) (isError bool, text string) {
	t.Helper()
	reply := rpc(t, s, secret, "tools/call", map[string]any{"name": name, "arguments": args}, http.StatusOK)
	if reply.Error != nil {
		t.Fatalf("tools/call %s: %+v", name, reply.Error)
	}
	var res struct {
		Content           []struct{ Text string } `json:"content"`
		StructuredContent json.RawMessage         `json:"structuredContent"`
		IsError           bool                    `json:"isError"`
	}
	if err := json.Unmarshal(reply.Result, &res); err != nil {
		t.Fatal(err)
	}
	if !res.IsError && out != nil {
		if err := json.Unmarshal(res.StructuredContent, out); err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(bytes.TrimSpace([]byte(res.Content[0].Text)), bytes.TrimSpace(res.StructuredContent)) {
			t.Errorf("text content differs from structured content")
		}
	}
	return res.IsError, res.Content[0].Text
}

func TestAccessKeysAPI(t *testing.T) {
	s, st, _ := newTestServer(t, nil)
	_, cookie := signedIn(t, s, st)

	for _, name := range []string{"  ", strings.Repeat("a", 101)} {
		wantJSONError(t, do(t, s.Handler(), http.MethodPost, "/api/keys", "application/json", `{"name":"`+name+`"}`, cookie), http.StatusUnprocessableEntity, "invalid_request")
	}
	id, secret := createKey(t, s, cookie, " Claude ")
	if !strings.HasPrefix(secret, "hfk_") {
		t.Fatalf("secret = %q", secret)
	}
	rec := do(t, s.Handler(), http.MethodGet, "/api/keys", "", "", cookie)
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), secret) || strings.Contains(rec.Body.String(), "secret") {
		t.Fatalf("list = %d %q, must not carry the secret", rec.Code, rec.Body.String())
	}
	var list struct{ Keys []accessKey }
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil || len(list.Keys) != 1 || list.Keys[0].Name != "Claude" || list.Keys[0].ID != id {
		t.Fatalf("keys = %+v, %v", list.Keys, err)
	}
	// The key cannot manage keys: only the browser login can.
	wantJSONError(t, do(t, s.Handler(), http.MethodGet, "/api/keys", "", "", bearer(secret)), http.StatusUnauthorized, "unauthorized")

	if rec := do(t, s.Handler(), http.MethodDelete, "/api/keys/"+id, "", "", cookie); rec.Code != http.StatusNoContent {
		t.Fatalf("revoke = %d", rec.Code)
	}
	wantJSONError(t, do(t, s.Handler(), http.MethodDelete, "/api/keys/"+id, "", "", cookie), http.StatusNotFound, "not_found")
}

func TestMCPNeedsAValidKey(t *testing.T) {
	s, st, _ := newTestServer(t, nil)
	_, cookie := signedIn(t, s, st)
	body := `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`
	for name, mod := range map[string]func(*http.Request){
		"no credential":    func(*http.Request) {},
		"login cookie":     cookie,
		"unknown key":      bearer("hfk_" + strings.Repeat("A", 43)),
		"not a key":        bearer("password"),
		"basic credential": func(r *http.Request) { r.SetBasicAuth(testEmail, testPassword) },
	} {
		rec := do(t, s.Handler(), http.MethodPost, "/mcp", "application/json", body, mod)
		if rec.Code != http.StatusUnauthorized || rec.Header().Get("WWW-Authenticate") == "" {
			t.Errorf("%s: status %d, WWW-Authenticate %q; want 401 with a challenge", name, rec.Code, rec.Header().Get("WWW-Authenticate"))
		}
	}

	id, secret := createKey(t, s, cookie, "agent")
	rpc(t, s, secret, "tools/list", nil, http.StatusOK)
	do(t, s.Handler(), http.MethodDelete, "/api/keys/"+id, "", "", cookie)
	rec := do(t, s.Handler(), http.MethodPost, "/mcp", "application/json", body, bearer(secret))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("revoked key: status %d, want 401", rec.Code)
	}
}

func TestMCPHandshakes(t *testing.T) {
	s, st, _ := newTestServer(t, nil)
	_, cookie := signedIn(t, s, st)
	_, secret := createKey(t, s, cookie, "agent")

	var init struct {
		ProtocolVersion string            `json:"protocolVersion"`
		ServerInfo      map[string]string `json:"serverInfo"`
	}
	reply := rpc(t, s, secret, "initialize", map[string]any{"protocolVersion": "2025-06-18", "capabilities": map[string]any{}}, http.StatusOK)
	if err := json.Unmarshal(reply.Result, &init); err != nil || init.ProtocolVersion != "2025-06-18" || init.ServerInfo["name"] != "humifocus" {
		t.Fatalf("initialize = %s, %v", reply.Result, err)
	}
	reply = rpc(t, s, secret, "initialize", map[string]any{"protocolVersion": "2099-01-01"}, http.StatusOK)
	if err := json.Unmarshal(reply.Result, &init); err != nil || init.ProtocolVersion != "2025-11-25" {
		t.Fatalf("initialize with an unknown version = %s, want the newest with initialize", reply.Result)
	}

	rec := do(t, s.Handler(), http.MethodPost, "/mcp", "application/json", `{"jsonrpc":"2.0","method":"notifications/initialized"}`, bearer(secret))
	if rec.Code != http.StatusAccepted || rec.Body.Len() != 0 {
		t.Fatalf("notification = %d %q, want 202 and no body", rec.Code, rec.Body.String())
	}
	if rec := do(t, s.Handler(), http.MethodGet, "/mcp", "", "", bearer(secret)); rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET /mcp = %d, want 405", rec.Code)
	}

	stateless := map[string]any{"_meta": map[string]any{metaVersion: mcpStateless}}
	reply = rpc(t, s, secret, "tools/list", stateless, http.StatusOK, func(r *http.Request) { r.Header.Set("MCP-Protocol-Version", mcpStateless) })
	var tools struct {
		Tools      []struct{ Name string } `json:"tools"`
		ResultType string                  `json:"resultType"`
	}
	if err := json.Unmarshal(reply.Result, &tools); err != nil || len(tools.Tools) != 2 || tools.ResultType != "complete" {
		t.Fatalf("stateless tools/list = %s, %v", reply.Result, err)
	}
	reply = rpc(t, s, secret, "tools/list", stateless, http.StatusBadRequest, func(r *http.Request) { r.Header.Set("MCP-Protocol-Version", "2025-11-25") })
	if reply.Error == nil || reply.Error.Code != rpcInvalidRequest {
		t.Fatalf("header mismatch = %+v", reply.Error)
	}
	reply = rpc(t, s, secret, "tools/list", nil, http.StatusBadRequest, func(r *http.Request) { r.Header.Set("MCP-Protocol-Version", "1900-01-01") })
	if reply.Error == nil || reply.Error.Code != rpcUnsupportedVersion {
		t.Fatalf("unsupported version = %+v", reply.Error)
	}
	if reply := rpc(t, s, secret, "tools/write", nil, http.StatusOK); reply.Error == nil || reply.Error.Code != rpcMethodNotFound {
		t.Fatalf("unknown method = %+v", reply.Error)
	}
}

// metricsFixture seeds the ticket's example: a session from 00:00:00 with
// notes at 00:00:05 and 00:30:00, one hour long, plus a running timer the
// next day. It returns the project id.
func metricsFixture(t *testing.T, st *store.Store, u *store.User, c *clock) string {
	t.Helper()
	ctx := t.Context()
	loc, err := time.LoadLocation("Asia/Jakarta")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetTimezone(ctx, u.ID, "Asia/Jakarta"); err != nil {
		t.Fatal(err)
	}
	p, err := st.CreateProject(ctx, u.ID, "Deep work", "#333333", 1)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Date(2026, 11, 30, 0, 0, 0, 0, loc).UnixMilli()
	running := &timer.Timer{ProjectID: p.ID, StartedAt: start, ResumedAt: start}
	running, _ = timer.AddNote(running, "write the outline", start+5000)
	running, _ = timer.AddNote(running, "review", start+30*60*1000)
	sess, _ := timer.SessionOf(running, start+3600*1000, loc)
	if err := st.UpsertSession(ctx, u.ID, sess); err != nil {
		t.Fatal(err)
	}
	live := time.Date(2026, 12, 1, 9, 0, 0, 0, loc).UnixMilli()
	if err := st.PutTimer(ctx, u.ID, &timer.Timer{ProjectID: p.ID, StartedAt: live, ResumedAt: live}); err != nil {
		t.Fatal(err)
	}
	c.t = time.Date(2026, 12, 1, 9, 10, 0, 0, loc)
	return p.ID
}

func TestMCPDailyMetrics(t *testing.T) {
	s, st, c := newTestServer(t, nil)
	u, cookie := signedIn(t, s, st)
	projectID := metricsFixture(t, st, u, c)
	_, secret := createKey(t, s, cookie, "agent")

	var projects struct {
		Timezone string       `json:"timezone"`
		Projects []mcpProject `json:"projects"`
	}
	if isErr, text := callToolInto(t, s, secret, "list_projects", nil, &projects); isErr || projects.Timezone != "Asia/Jakarta" || len(projects.Projects) != 1 || projects.Projects[0].ID != projectID {
		t.Fatalf("list_projects = %+v (%s)", projects, text)
	}

	var m mcpMetrics
	if isErr, text := callToolInto(t, s, secret, "daily_metrics", map[string]any{"from": "2026-11-25", "to": "2026-12-01", "projectId": projectID}, &m); isErr {
		t.Fatalf("daily_metrics: %s", text)
	}
	if len(m.Days) != 7 || m.Days[0].Date != "2026-11-25" || m.Days[6].Date != "2026-12-01" || m.Project == nil || m.Project.Name != "Deep work" {
		t.Fatalf("metrics = %+v", m)
	}
	day := m.Days[5]
	if day.Date != "2026-11-30" || day.TotalMs != 3600*1000 || day.Hours != 1 || len(day.Sessions) != 1 || day.NoteCount != 2 {
		t.Fatalf("2026-11-30 = %+v", day)
	}
	notes := day.Sessions[0].Notes
	if notes[0].DurationMs != 30*60*1000 || notes[1].DurationMs != 30*60*1000 || notes[0].Text != "write the outline" {
		t.Fatalf("notes = %+v, want 30m (from the session start) and 30m", notes)
	}
	if today := m.Days[6]; len(today.Sessions) != 1 || !today.Sessions[0].Live || today.TotalMs != 10*60*1000 {
		t.Fatalf("today = %+v, want the running session live at 10 minutes", today)
	}
	if m.TotalMs != 70*60*1000 {
		t.Fatalf("totalMs = %d", m.TotalMs)
	}

	for args, want := range map[string]map[string]any{
		"bad date":        {"from": "yesterday"},
		"reversed range":  {"from": "2026-12-01", "to": "2026-11-01"},
		"too long":        {"from": "2025-01-01", "to": "2026-12-01"},
		"unknown project": {"from": "2026-12-01", "projectId": "nope"},
		"unknown field":   {"from": "2026-12-01", "write": true},
	} {
		if isErr, _ := callToolInto(t, s, secret, "daily_metrics", want, nil); !isErr {
			t.Errorf("%s was accepted", args)
		}
	}
}

// A key reads only its owner's data, and nothing it can call writes.
func TestMCPKeySeesOnlyItsOwner(t *testing.T) {
	s, st, c := newTestServer(t, nil)
	owner, cookie := signedIn(t, s, st)
	projectID := metricsFixture(t, st, owner, c)

	hash, err := auth.HashPassword(testPassword)
	if err != nil {
		t.Fatal(err)
	}
	other, err := st.CreateUser(t.Context(), "other@example.com", hash, 0)
	if err != nil {
		t.Fatal(err)
	}
	secret, keyHash := auth.NewAccessKey()
	if _, err := st.CreateAccessKey(t.Context(), other.ID, "theirs", keyHash, 0); err != nil {
		t.Fatal(err)
	}

	var projects struct{ Projects []mcpProject }
	callToolInto(t, s, secret, "list_projects", nil, &projects)
	if len(projects.Projects) != 0 {
		t.Fatalf("another user's key sees %+v", projects.Projects)
	}
	if isErr, _ := callToolInto(t, s, secret, "daily_metrics", map[string]any{"from": "2026-11-30", "projectId": projectID}, nil); !isErr {
		t.Fatal("another user's key read the owner's project")
	}
	var m mcpMetrics
	callToolInto(t, s, secret, "daily_metrics", map[string]any{"from": "2026-11-25", "to": "2026-12-01"}, &m)
	if m.TotalMs != 0 {
		t.Fatalf("another user's key sees %d ms", m.TotalMs)
	}

	before := getState(t, s, cookie)
	var tools struct{ Tools []map[string]any }
	if err := json.Unmarshal(rpc(t, s, secret, "tools/list", nil, http.StatusOK).Result, &tools); err != nil {
		t.Fatal(err)
	}
	for _, tool := range tools.Tools {
		if hint, _ := tool["annotations"].(map[string]any)["readOnlyHint"].(bool); !hint {
			t.Errorf("tool %v is not marked read-only", tool["name"])
		}
	}
	if after := getState(t, s, cookie); after.Revision != before.Revision {
		t.Fatalf("revision moved from %d to %d through MCP", before.Revision, after.Revision)
	}
}
