package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/ikirifqi/humifocus/internal/auth"
	"github.com/ikirifqi/humifocus/internal/store"
	"github.com/ikirifqi/humifocus/internal/timer"
	"github.com/ikirifqi/humifocus/internal/version"
)

// The MCP endpoint speaks the Streamable HTTP transport without sessions or
// server-sent streams: every JSON-RPC request is one POST answered with one
// JSON object. It is read-only and authenticated by an access key alone.

const (
	// mcpStateless is the first protocol version without initialize; its
	// results carry resultType and the server's identity in _meta.
	mcpStateless = "2026-07-28"
	// mcpLegacyDefault is the version a request without any is assumed to
	// speak, as the transport specifies.
	mcpLegacyDefault = "2025-03-26"
	// maxMetricsDays caps the range of one daily_metrics call.
	maxMetricsDays = 366
)

// mcpVersions are the protocol versions served, newest first.
var mcpVersions = []string{mcpStateless, "2025-11-25", "2025-06-18", mcpLegacyDefault}

// JSON-RPC and MCP error codes.
const (
	rpcParseError         = -32700
	rpcInvalidRequest     = -32600
	rpcMethodNotFound     = -32601
	rpcInvalidParams      = -32602
	rpcUnsupportedVersion = -32022
)

const metaVersion = "io.modelcontextprotocol/protocolVersion"

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

// mcpParams is what every request's params may carry besides its own fields.
type mcpParams struct {
	Meta            map[string]json.RawMessage `json:"_meta"`
	ProtocolVersion string                     `json:"protocolVersion"`
	Name            string                     `json:"name"`
	Arguments       json.RawMessage            `json:"arguments"`
}

// requireKey resolves the bearer access key to its owner and calls next,
// or answers 401. The key is checked on every request, so a revoked key
// stops working at once.
func (s *Server) requireKey(next userHandler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		hash, err := auth.HashAccessKey(strings.TrimSpace(token))
		if !ok || err != nil {
			s.unauthorizedKey(w)
			return
		}
		u, err := s.deps.Store.UseAccessKey(r.Context(), hash, s.now().UnixMilli())
		if errors.Is(err, store.ErrNotFound) {
			s.unauthorizedKey(w)
			return
		}
		if err != nil {
			s.internalError(w, r, err)
			return
		}
		next(w, r, u)
	})
}

func (s *Server) unauthorizedKey(w http.ResponseWriter) {
	w.Header().Set("WWW-Authenticate", `Bearer realm="humifocus"`)
	writeError(w, http.StatusUnauthorized, "unauthorized")
}

// handleMCPGet answers that this endpoint opens no server-sent stream.
func handleMCPGet(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Allow", http.MethodPost)
	writeError(w, http.StatusMethodNotAllowed, "method_not_allowed")
}

// handleMCP answers one JSON-RPC message for the key's owner.
func (s *Server) handleMCP(w http.ResponseWriter, r *http.Request, u *store.User) {
	var req rpcRequest
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(&req); err != nil {
		writeRPC(w, http.StatusBadRequest, rpcResponse{Error: &rpcError{Code: rpcParseError, Message: "parse error"}})
		return
	}
	if req.JSONRPC != "2.0" || req.Method == "" {
		writeRPC(w, http.StatusBadRequest, rpcResponse{ID: req.ID, Error: &rpcError{Code: rpcInvalidRequest, Message: "invalid request"}})
		return
	}
	if len(req.ID) == 0 || bytes.Equal(req.ID, []byte("null")) {
		w.WriteHeader(http.StatusAccepted) // a notification: nothing to answer
		return
	}
	var params mcpParams
	if len(req.Params) > 0 {
		if err := json.Unmarshal(req.Params, &params); err != nil {
			writeRPC(w, http.StatusOK, rpcResponse{ID: req.ID, Error: &rpcError{Code: rpcInvalidParams, Message: "invalid params"}})
			return
		}
	}

	if req.Method == "initialize" {
		writeRPC(w, http.StatusOK, rpcResponse{ID: req.ID, Result: initializeResult(params.ProtocolVersion)})
		return
	}
	if req.Method == "server/discover" {
		writeRPC(w, http.StatusOK, rpcResponse{ID: req.ID, Result: stamp(mcpStateless, map[string]any{
			"supportedVersions": mcpVersions,
			"capabilities":      map[string]any{"tools": map[string]any{}},
			"instructions":      mcpInstructions,
		})})
		return
	}

	protocol, rpcErr := requestVersion(r, params)
	if rpcErr != nil {
		writeRPC(w, http.StatusBadRequest, rpcResponse{ID: req.ID, Error: rpcErr})
		return
	}
	var result any
	switch req.Method {
	case "ping":
		result = map[string]any{}
	case "tools/list":
		result = map[string]any{"tools": mcpTools}
	case "tools/call":
		result = s.callTool(r, u, params)
	default:
		status := http.StatusOK
		if protocol >= mcpStateless {
			status = http.StatusNotFound
		}
		writeRPC(w, status, rpcResponse{ID: req.ID, Error: &rpcError{Code: rpcMethodNotFound, Message: "method not found: " + req.Method}})
		return
	}
	if res, ok := result.(map[string]any); ok {
		result = stamp(protocol, res)
	}
	writeRPC(w, http.StatusOK, rpcResponse{ID: req.ID, Result: result})
}

// initializeResult negotiates a pre-stateless version: the client's when it
// is served, else the newest one that still has initialize.
func initializeResult(requested string) map[string]any {
	chosen := mcpVersions[1]
	if requested != mcpStateless && slices.Contains(mcpVersions, requested) {
		chosen = requested
	}
	return map[string]any{
		"protocolVersion": chosen,
		"capabilities":    map[string]any{"tools": map[string]any{}},
		"serverInfo":      serverInfo(),
		"instructions":    mcpInstructions,
	}
}

// requestVersion is the version a request speaks: from its _meta or, before
// the stateless versions, the MCP-Protocol-Version header. The two must agree.
func requestVersion(r *http.Request, params mcpParams) (string, *rpcError) {
	header := r.Header.Get("MCP-Protocol-Version")
	var meta string
	if raw, ok := params.Meta[metaVersion]; ok {
		if err := json.Unmarshal(raw, &meta); err != nil {
			return "", &rpcError{Code: rpcInvalidParams, Message: "invalid " + metaVersion}
		}
	}
	if header != "" && meta != "" && header != meta {
		return "", &rpcError{Code: rpcInvalidRequest, Message: "HeaderMismatch: MCP-Protocol-Version does not match " + metaVersion}
	}
	requested := cmpOr(meta, header, mcpLegacyDefault)
	if !slices.Contains(mcpVersions, requested) {
		return "", &rpcError{Code: rpcUnsupportedVersion, Message: "Unsupported protocol version",
			Data: map[string]any{"supported": mcpVersions, "requested": requested}}
	}
	return requested, nil
}

func cmpOr(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

func serverInfo() map[string]string {
	return map[string]string{"name": "humifocus", "version": version.Version}
}

// stamp adds what a stateless-version result must carry.
func stamp(protocol string, result map[string]any) map[string]any {
	if protocol >= mcpStateless {
		result["resultType"] = "complete"
		result["_meta"] = map[string]any{"io.modelcontextprotocol/serverInfo": serverInfo()}
	}
	return result
}

func writeRPC(w http.ResponseWriter, status int, resp rpcResponse) {
	resp.JSONRPC = "2.0"
	if resp.ID == nil {
		resp.ID = json.RawMessage("null")
	}
	writeJSON(w, status, resp)
}

const mcpInstructions = "HumiFocus is a focus timer. Read-only access to one account: list_projects " +
	"lists its projects, daily_metrics gives the focus time per day for a date range, with every " +
	"session and its notes. A note's durationMs is the time it was the active context. Dates are " +
	"YYYY-MM-DD in the account's timezone."

var mcpTools = []map[string]any{
	{
		"name":        "list_projects",
		"title":       "List projects",
		"description": "List the account's projects with their ids, colors and total logged time, and the account's timezone.",
		"inputSchema": map[string]any{"type": "object", "properties": map[string]any{}, "additionalProperties": false},
		"annotations": map[string]any{"readOnlyHint": true, "openWorldHint": false},
	},
	{
		"name":  "daily_metrics",
		"title": "Daily metrics",
		"description": "Focus time per day from `from` to `to` (inclusive, YYYY-MM-DD in the account's timezone, " +
			"at most 366 days) for one project or all of them: each day's total, its time per project, and its " +
			"sessions with their notes. Each note has durationMs, the time it was the active context. " +
			"A running session counts up to now and is marked live.",
		"inputSchema": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"from":      map[string]any{"type": "string", "description": "First day, YYYY-MM-DD.", "pattern": `^\d{4}-\d{2}-\d{2}$`},
				"to":        map[string]any{"type": "string", "description": "Last day, YYYY-MM-DD; defaults to from.", "pattern": `^\d{4}-\d{2}-\d{2}$`},
				"projectId": map[string]any{"type": "string", "description": "Only this project; omit for every project."},
			},
			"required":             []string{"from"},
			"additionalProperties": false,
		},
		"annotations": map[string]any{"readOnlyHint": true, "openWorldHint": false},
	},
}

// callTool runs a tool and answers its CallToolResult. A tool's own failure
// is a result with isError, so the model can read it.
func (s *Server) callTool(r *http.Request, u *store.User, params mcpParams) map[string]any {
	var out any
	var err error
	switch params.Name {
	case "list_projects":
		out, err = s.toolListProjects(r, u)
	case "daily_metrics":
		out, err = s.toolDailyMetrics(r, u, params.Arguments)
	default:
		err = toolError("unknown tool " + params.Name)
	}
	var te toolError
	if errors.As(err, &te) {
		return map[string]any{"content": []map[string]string{{"type": "text", "text": te.Error()}}, "isError": true}
	}
	if err != nil {
		s.log.Error("mcp tool failed", "tool", params.Name, "err", err)
		return map[string]any{"content": []map[string]string{{"type": "text", "text": "internal error"}}, "isError": true}
	}
	text, err := json.Marshal(out)
	if err != nil {
		return map[string]any{"content": []map[string]string{{"type": "text", "text": "internal error"}}, "isError": true}
	}
	return map[string]any{
		"content":           []map[string]string{{"type": "text", "text": string(text)}},
		"structuredContent": out,
	}
}

// toolError is a failure the caller can fix, reported back to the model.
type toolError string

func (e toolError) Error() string { return string(e) }

type mcpProject struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Color    string `json:"color"`
	LoggedMs int64  `json:"loggedMs"`
}

func (s *Server) toolListProjects(r *http.Request, u *store.User) (any, error) {
	projects, err := s.deps.Store.ListProjects(r.Context(), u.ID)
	if err != nil {
		return nil, err
	}
	out := make([]mcpProject, len(projects))
	for i, p := range projects {
		out[i] = mcpProject{ID: p.ID, Name: p.Name, Color: p.Color, LoggedMs: p.LoggedMs}
	}
	return map[string]any{"timezone": store.ZoneName(store.Location(u, s.defaultLoc())), "projects": out}, nil
}

type metricsArgs struct {
	From      string `json:"from"`
	To        string `json:"to"`
	ProjectID string `json:"projectId"`
}

type mcpNote struct {
	At         string `json:"at"`
	Text       string `json:"text"`
	DurationMs int64  `json:"durationMs"`
}

type mcpSession struct {
	ProjectID   string    `json:"projectId"`
	ProjectName string    `json:"projectName"`
	Start       string    `json:"start"`
	End         string    `json:"end"`
	TotalMs     int64     `json:"totalMs"`
	Live        bool      `json:"live,omitempty"`
	Notes       []mcpNote `json:"notes"`
}

type mcpProjectTotal struct {
	ProjectID   string `json:"projectId"`
	ProjectName string `json:"projectName"`
	TotalMs     int64  `json:"totalMs"`
}

type mcpDay struct {
	Date      string            `json:"date"`
	TotalMs   int64             `json:"totalMs"`
	Hours     float64           `json:"hours"`
	Projects  []mcpProjectTotal `json:"projects"`
	Sessions  []mcpSession      `json:"sessions"`
	NoteCount int               `json:"noteCount"`
}

type mcpMetrics struct {
	Timezone string      `json:"timezone"`
	From     string      `json:"from"`
	To       string      `json:"to"`
	Project  *mcpProject `json:"project"`
	TotalMs  int64       `json:"totalMs"`
	Hours    float64     `json:"hours"`
	Days     []mcpDay    `json:"days"`
}

func (s *Server) toolDailyMetrics(r *http.Request, u *store.User, raw json.RawMessage) (any, error) {
	var args metricsArgs
	if len(raw) > 0 {
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&args); err != nil {
			return nil, toolError("invalid arguments: " + err.Error())
		}
	}
	loc := store.Location(u, s.defaultLoc())
	first, err := time.ParseInLocation(time.DateOnly, args.From, loc)
	if err != nil {
		return nil, toolError(fmt.Sprintf("from must be a date such as 2026-11-02, not %q", args.From))
	}
	last := first
	if args.To != "" {
		if last, err = time.ParseInLocation(time.DateOnly, args.To, loc); err != nil {
			return nil, toolError(fmt.Sprintf("to must be a date such as 2026-11-02, not %q", args.To))
		}
	}
	days := 0
	for d := first; !d.After(last); d = nextDay(d, loc) {
		days++
	}
	switch {
	case days == 0:
		return nil, toolError("to is before from")
	case days > maxMetricsDays:
		return nil, toolError(fmt.Sprintf("the range is %d days; at most %d are allowed", days, maxMetricsDays))
	}

	ctx := r.Context()
	projects, err := s.deps.Store.ListProjects(ctx, u.ID)
	if err != nil {
		return nil, err
	}
	names := make(map[string]string, len(projects))
	for _, p := range projects {
		names[p.ID] = p.Name
	}
	nameOf := func(id string) string {
		if name, ok := names[id]; ok {
			return name
		}
		return "Deleted project"
	}

	end := nextDay(last, loc)
	sessions, err := s.deps.Store.SessionsInRange(ctx, u.ID, first.UnixMilli(), end.UnixMilli(), s.now().UnixMilli(), s.defaultLoc())
	if err != nil {
		return nil, err
	}
	out := mcpMetrics{Timezone: store.ZoneName(loc), From: first.Format(time.DateOnly), To: last.Format(time.DateOnly), Days: []mcpDay{}}
	if args.ProjectID != "" {
		sessions = slices.DeleteFunc(sessions, func(sess *store.StateSession) bool { return sess.ProjectID != args.ProjectID })
		for _, p := range projects {
			if p.ID == args.ProjectID {
				out.Project = &mcpProject{ID: p.ID, Name: p.Name, Color: p.Color, LoggedMs: p.LoggedMs}
			}
		}
		// A deleted project keeps its history, so only an unknown id with no sessions is a mistake.
		if out.Project == nil && len(sessions) == 0 {
			return nil, toolError("no project with id " + args.ProjectID + "; list_projects lists the ids")
		}
		if out.Project == nil {
			out.Project = &mcpProject{ID: args.ProjectID, Name: nameOf(args.ProjectID)}
		}
	}

	byDay := make(map[string]*mcpDay, days)
	for d := first; d.Before(end); d = nextDay(d, loc) {
		out.Days = append(out.Days, mcpDay{Date: d.Format(time.DateOnly), Projects: []mcpProjectTotal{}, Sessions: []mcpSession{}})
	}
	for i := range out.Days {
		byDay[out.Days[i].Date] = &out.Days[i]
	}
	for _, sess := range sessions {
		day := byDay[time.UnixMilli(timer.DayStart(sess.Start, loc)).In(loc).Format(time.DateOnly)]
		if day == nil {
			continue
		}
		notes := make([]mcpNote, len(sess.Notes))
		for i, n := range sess.Notes {
			notes[i] = mcpNote{At: isoTime(n.At), Text: n.Text, DurationMs: n.DurationMs}
		}
		day.Sessions = append(day.Sessions, mcpSession{
			ProjectID: sess.ProjectID, ProjectName: nameOf(sess.ProjectID),
			Start: isoTime(sess.Start), End: isoTime(sess.End), TotalMs: sess.TotalMs, Live: sess.Live, Notes: notes,
		})
		day.TotalMs += sess.TotalMs
		day.NoteCount += len(notes)
		addProjectTotal(day, sess.ProjectID, nameOf(sess.ProjectID), sess.TotalMs)
		out.TotalMs += sess.TotalMs
	}
	for i := range out.Days {
		out.Days[i].Hours = hours(out.Days[i].TotalMs)
	}
	out.Hours = hours(out.TotalMs)
	return out, nil
}

func addProjectTotal(day *mcpDay, id, name string, ms int64) {
	for i := range day.Projects {
		if day.Projects[i].ProjectID == id {
			day.Projects[i].TotalMs += ms
			return
		}
	}
	day.Projects = append(day.Projects, mcpProjectTotal{ProjectID: id, ProjectName: name, TotalMs: ms})
}

// nextDay is the midnight after d's day, built on the calendar date so a day
// across a daylight saving change keeps its length.
func nextDay(d time.Time, loc *time.Location) time.Time {
	y, m, day := d.Date()
	return time.Date(y, m, day+1, 0, 0, 0, 0, loc)
}

func isoTime(ms int64) string {
	return time.UnixMilli(ms).UTC().Format(time.RFC3339)
}

// hours rounds a duration to hundredths of an hour.
func hours(ms int64) float64 {
	return float64((ms+18000)/36000) / 100
}
