package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/przem4l/remedylog/internal/auth"
	"github.com/przem4l/remedylog/internal/blob"
	"github.com/przem4l/remedylog/internal/database"
	"github.com/przem4l/remedylog/internal/mlclient"
)

// Matrix callers. Each key is one fixed user for the whole matrix run;
// callerAnon sends no Authorization header.
const (
	callerAnon    = "anon"
	callerOwner   = "client"  // creator of the "own" fixture tickets
	callerClient2 = "client2" // a client with no relation to the fixtures
	callerJunior  = "junior"  // assignee of the "assigned" fixture tickets
	callerJunior2 = "junior2" // staff with no relation to the fixtures
	callerMid     = "mid"
	callerSenior  = "senior"
	callerAdmin   = "admin"
	callerTech    = "tech"  // assignee of the analytics fixtures only
	callerTech0   = "tech0" // staff that is never assigned a ticket
)

var matrixCallerRole = map[string]string{
	callerAnon:    "",
	callerOwner:   "client",
	callerClient2: "client",
	callerJunior:  "junior",
	callerJunior2: "junior",
	callerMid:     "mid",
	callerSenior:  "senior",
	callerAdmin:   "admin",
	callerTech:    "junior",
	callerTech0:   "junior",
}

// matrixRow is one request in the access matrix: route (the pattern as
// registered in SetupRouter) x caller x object relation, with the expected
// status and an optional check on the response or the stored state.
type matrixRow struct {
	route  string
	name   string
	caller string
	req    func(f *matrixFix) matrixReq
	want   int
	check  func(t *testing.T, f *matrixFix, res matrixRes)
}

type matrixReq struct {
	path        string
	body        any    // JSON-encoded when set
	raw         []byte // sent as is when set, with contentType
	contentType string
}

type matrixRes struct {
	status int
	body   []byte
	header http.Header
}

// matrixFix is the shared state of one matrix run.
type matrixFix struct {
	e     *pgEnv
	users map[string]database.User
	// ids carries values from a row's req to its check.
	ids    map[string]uuid.UUID
	count  int
	caller string // caller of the running row
	method string // method of the running row
}

func (f *matrixFix) u(key string) database.User { return f.users[key] }

func (f *matrixFix) id(key string) uuid.UUID { return f.users[key].ID }

// own is an unassigned Open ticket created by callerOwner.
func (f *matrixFix) own() ticketSpec { return ticketSpec{owner: f.id(callerOwner)} }

// assigned is a ticket created by callerOwner and assigned to callerJunior.
func (f *matrixFix) assigned() ticketSpec {
	return ticketSpec{owner: f.id(callerOwner), assignee: f.id(callerJunior)}
}

func (f *matrixFix) tk(s ticketSpec) uuid.UUID { return f.e.ticket(s).ID }

// attachment stores a PNG blob and its row on ticketID.
func (f *matrixFix) attachment(ticketID uuid.UUID, name, mimeType string) uuid.UUID {
	f.e.t.Helper()
	key := uuid.NewString() + ".png"
	if err := f.e.cfg.Blobs.Put(context.Background(), key, bytes.NewReader(pngBytes)); err != nil {
		f.e.t.Fatalf("put blob: %v", err)
	}
	a, err := f.e.q.CreateAttachment(context.Background(), database.CreateAttachmentParams{
		TicketID: ticketID, UserID: f.id(callerOwner), FileName: name,
		FileUrl: blob.FileURL(key), MimeType: mimeType, SizeBytes: int64(len(pngBytes)),
	})
	if err != nil {
		f.e.t.Fatalf("create attachment: %v", err)
	}
	return a.ID
}

func (f *matrixFix) ticketCount() int {
	f.e.t.Helper()
	var n int
	if err := f.e.db.QueryRow(`SELECT COUNT(*) FROM tickets`).Scan(&n); err != nil {
		f.e.t.Fatalf("count tickets: %v", err)
	}
	return n
}

func (f *matrixFix) do(caller, method string, req matrixReq) matrixRes {
	f.e.t.Helper()
	var rdr io.Reader
	contentType := req.contentType
	switch {
	case req.raw != nil:
		rdr = bytes.NewReader(req.raw)
	case req.body != nil:
		b, err := json.Marshal(req.body)
		if err != nil {
			f.e.t.Fatalf("marshal: %v", err)
		}
		rdr = bytes.NewReader(b)
		contentType = "application/json"
	}
	hr, err := http.NewRequest(method, f.e.srv.URL+req.path, rdr)
	if err != nil {
		f.e.t.Fatalf("new request: %v", err)
	}
	if contentType != "" {
		hr.Header.Set("Content-Type", contentType)
	}
	if caller != callerAnon {
		token, err := auth.MakeJWT(f.id(caller), 0, pgEnvJWTSecret, time.Hour)
		if err != nil {
			f.e.t.Fatalf("jwt: %v", err)
		}
		hr.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := http.DefaultClient.Do(hr)
	if err != nil {
		f.e.t.Fatalf("%s %s: %v", method, req.path, err)
	}
	defer res.Body.Close()
	out, _ := io.ReadAll(res.Body)
	return matrixRes{status: res.StatusCode, body: out, header: res.Header}
}

type fakeML struct{}

func (fakeML) CategorizeTicket(context.Context, string, string) (mlclient.CategorizeResponse, error) {
	return mlclient.CategorizeResponse{Category: "Hardware", CategoryConfidence: 0.9}, nil
}

// pngBytes is a 1x1 PNG.
var pngBytes = []byte{
	0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x00, 0x00, 0x0d, 0x49, 0x48, 0x44, 0x52,
	0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01, 0x08, 0x06, 0x00, 0x00, 0x00, 0x1f, 0x15, 0xc4,
	0x89, 0x00, 0x00, 0x00, 0x0d, 0x49, 0x44, 0x41, 0x54, 0x78, 0x9c, 0x63, 0x00, 0x01, 0x00, 0x00,
	0x05, 0x00, 0x01, 0x0d, 0x0a, 0x2d, 0xb4, 0x00, 0x00, 0x00, 0x00, 0x49, 0x45, 0x4e, 0x44, 0xae,
	0x42, 0x60, 0x82,
}

func multipartPNG(name string) ([]byte, string) {
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	h := textproto.MIMEHeader{}
	h.Set("Content-Disposition", fmt.Sprintf(`form-data; name="attachment"; filename=%q`, name))
	h.Set("Content-Type", "image/png")
	part, _ := mw.CreatePart(h)
	_, _ = part.Write(pngBytes)
	_ = mw.Close()
	return buf.Bytes(), mw.FormDataContentType()
}

// TestRBACMatrixPG runs every matrix row against the real router and real
// Postgres. Rows run in order on one database; each row creates the objects
// it needs.
func TestRBACMatrixPG(t *testing.T) {
	e := newPGEnv(t)
	e.cfg.Blobs = blob.NewDirStore(t.TempDir())
	e.cfg.MLClient = fakeML{}
	e.cfg.sqlDB = e.db
	// Rows assign many tickets to the same callers; caps are not under test.
	for _, role := range []string{"junior", "mid", "senior", "admin"} {
		e.setCap(role, 1000)
	}

	f := &matrixFix{e: e, users: map[string]database.User{}, ids: map[string]uuid.UUID{}}
	for key, role := range matrixCallerRole {
		if key != callerAnon {
			f.users[key] = e.user(role)
		}
	}

	routes := registeredRoutes(t)
	router := http.NewServeMux()
	for _, rt := range routes {
		router.HandleFunc(rt.pattern, func(http.ResponseWriter, *http.Request) {})
	}

	for _, row := range rbacMatrixRows() {
		t.Run(row.route+" "+row.caller+" "+row.name, func(t *testing.T) {
			e.t = t
			req := row.req(f)
			method := strings.Fields(row.route)[0]
			// The concrete request must reach the route the row claims.
			probe, _ := http.NewRequest(method, "http://x"+req.path, nil)
			if _, got := router.Handler(probe); got != row.route {
				t.Fatalf("%s %s routes to %q, row says %q", method, req.path, got, row.route)
			}
			f.caller, f.method = row.caller, method
			res := f.do(row.caller, method, req)
			if res.status != row.want {
				t.Fatalf("status = %d, want %d; body=%s", res.status, row.want, res.body)
			}
			if row.check != nil {
				row.check(t, f, res)
			}
		})
	}
	e.t = t

	// No row may have changed the role of a matrix caller: no route lets a
	// user raise (or otherwise change) their own role.
	for key, role := range matrixCallerRole {
		if key == callerAnon {
			continue
		}
		if got := e.mustUser(f.id(key)).Role; got != role {
			t.Errorf("caller %s role changed to %q, want %q", key, got, role)
		}
	}
}

// --- request builders -------------------------------------------------------

func fixed(path string) func(*matrixFix) matrixReq {
	return func(*matrixFix) matrixReq { return matrixReq{path: path} }
}

func withBody(path string, body any) func(*matrixFix) matrixReq {
	return func(*matrixFix) matrixReq { return matrixReq{path: path, body: body} }
}

// onTicket creates a ticket from spec and targets /api/tickets/{id}+suffix.
// The ticket ID is kept as f.ids["ticket"].
func onTicket(spec func(*matrixFix) ticketSpec, suffix string, body func(*matrixFix) any) func(*matrixFix) matrixReq {
	return func(f *matrixFix) matrixReq {
		id := f.tk(spec(f))
		f.ids["ticket"] = id
		req := matrixReq{path: "/api/tickets/" + id.String() + suffix}
		if body != nil {
			req.body = body(f)
		}
		return req
	}
}

// onMissingTicket targets a ticket ID that does not exist.
func onMissingTicket(suffix string, body func(*matrixFix) any) func(*matrixFix) matrixReq {
	return func(f *matrixFix) matrixReq {
		req := matrixReq{path: "/api/tickets/" + uuid.NewString() + suffix}
		if body != nil {
			req.body = body(f)
		}
		return req
	}
}

func spec(mod ...func(*matrixFix, *ticketSpec)) func(*matrixFix) ticketSpec {
	return func(f *matrixFix) ticketSpec {
		s := f.own()
		for _, m := range mod {
			m(f, &s)
		}
		return s
	}
}

func assignedTo(key string) func(*matrixFix, *ticketSpec) {
	return func(f *matrixFix, s *ticketSpec) { s.assignee = f.id(key) }
}

func ownedBy(key string) func(*matrixFix, *ticketSpec) {
	return func(f *matrixFix, s *ticketSpec) { s.owner = f.id(key) }
}

func inTrash(_ *matrixFix, s *ticketSpec) { s.trashed = true }

func withStatus(st string) func(*matrixFix, *ticketSpec) {
	return func(_ *matrixFix, s *ticketSpec) { s.status = st }
}

func suspendedSpec(_ *matrixFix, s *ticketSpec) { s.suspended = true }

// onAttachment creates a ticket from spec with one PNG attachment and
// targets /api/attachments/{id}/file.
func onAttachment(spec func(*matrixFix) ticketSpec) func(*matrixFix) matrixReq {
	return func(f *matrixFix) matrixReq {
		id := f.attachment(f.tk(spec(f)), "photo.png", "image/png")
		return matrixReq{path: "/api/attachments/" + id.String() + "/file"}
	}
}

// onHandover creates a ticket assigned to callerJunior with a handover from
// callerJunior to `to`, optionally already settled, and targets
// /api/handovers/{id}+suffix.
func onHandover(to string, status string, suffix string, body any) func(*matrixFix) matrixReq {
	return func(f *matrixFix) matrixReq {
		tid := f.tk(f.assigned())
		h := f.e.handover(tid, f.id(callerJunior), f.id(to))
		if status != "" {
			if _, err := f.e.db.Exec(`UPDATE ticket_handovers SET status = $2 WHERE id = $1`, h.ID, status); err != nil {
				f.e.t.Fatalf("set handover status: %v", err)
			}
		}
		f.ids["handover"] = h.ID
		return matrixReq{path: "/api/handovers/" + h.ID.String() + suffix, body: body}
	}
}

// --- checks -----------------------------------------------------------------

// sameAs asserts the response equals, in status and body, the response the
// same caller gets for other. Used to prove an invisible object is
// indistinguishable from a missing one.
func sameAs(other func(*matrixFix) matrixReq) func(*testing.T, *matrixFix, matrixRes) {
	return func(t *testing.T, f *matrixFix, res matrixRes) {
		t.Helper()
		ref := f.do(f.caller, f.method, other(f))
		if ref.status != res.status || !bytes.Equal(ref.body, res.body) {
			t.Fatalf("distinguishable from a missing object: got %d %s, missing gives %d %s", res.status, res.body, ref.status, ref.body)
		}
	}
}

func jsonKeys(t *testing.T, body []byte) []map[string]any {
	t.Helper()
	var list []map[string]any
	if err := json.Unmarshal(body, &list); err == nil {
		return list
	}
	var one map[string]any
	if err := json.Unmarshal(body, &one); err != nil {
		t.Fatalf("decode %s: %v", body, err)
	}
	return []map[string]any{one}
}

var userJSONKeys = []string{"id", "created_at", "updated_at", "email", "role"}

// onlyUserFields asserts each user object has no keys beyond the public ones
// (no password hash, reset token, or password-change flag).
func onlyUserFields(t *testing.T, _ *matrixFix, res matrixRes) {
	t.Helper()
	objs := jsonKeys(t, res.body)
	if len(objs) == 0 {
		t.Fatal("no users in response")
	}
	for _, o := range objs {
		for k := range o {
			if !slices.Contains(userJSONKeys, k) {
				t.Fatalf("user JSON leaks field %q: %s", k, res.body)
			}
		}
	}
	lower := strings.ToLower(string(res.body))
	for _, bad := range []string{"hashed", "password", "reset", "token", "$2a$"} {
		if strings.Contains(lower, bad) {
			t.Fatalf("user JSON contains %q: %s", bad, res.body)
		}
	}
}

func idsOf(t *testing.T, body []byte, field string) []string {
	t.Helper()
	var out []string
	for _, o := range jsonKeys(t, body) {
		if s, ok := o[field].(string); ok {
			out = append(out, s)
		}
	}
	return out
}

// listScope asserts the list contains every ID in f.ids under the include
// keys and none under the exclude keys.
func listScope(include, exclude []string) func(*testing.T, *matrixFix, matrixRes) {
	return func(t *testing.T, f *matrixFix, res matrixRes) {
		t.Helper()
		got := idsOf(t, res.body, "id")
		for _, k := range include {
			if !slices.Contains(got, f.ids[k].String()) {
				t.Errorf("list misses %s (%s): %s", k, f.ids[k], res.body)
			}
		}
		for _, k := range exclude {
			if slices.Contains(got, f.ids[k].String()) {
				t.Errorf("list leaks %s (%s): %s", k, f.ids[k], res.body)
			}
		}
	}
}

func all(checks ...func(*testing.T, *matrixFix, matrixRes)) func(*testing.T, *matrixFix, matrixRes) {
	return func(t *testing.T, f *matrixFix, res matrixRes) {
		t.Helper()
		for _, c := range checks {
			c(t, f, res)
		}
	}
}

// ticketUnchanged asserts f.ids["ticket"] keeps owner, assignee, status, and
// trash state of its spec (for rejected writes).
func ticketUnchanged(want func(*matrixFix) ticketSpec) func(*testing.T, *matrixFix, matrixRes) {
	return func(t *testing.T, f *matrixFix, _ matrixRes) {
		t.Helper()
		s := want(f)
		tk := f.e.load(f.ids["ticket"])
		if s.status == "" {
			s.status = ticketStatusOpen
		}
		if tk.UserID != s.owner || tk.AssignedTo.UUID != s.assignee || tk.Status != s.status || tk.DeletedAt.Valid != s.trashed {
			t.Fatalf("rejected request changed the ticket: %+v", tk)
		}
	}
}

func noNewTicket(t *testing.T, f *matrixFix, _ matrixRes) {
	t.Helper()
	if got := f.ticketCount(); got != f.count {
		t.Fatalf("ticket count %d -> %d: a rejected create stored a row", f.count, got)
	}
}

// Analytics fixtures sit on fixed dates in March 2024 and are read through a
// calendar range over that month, so the result does not depend on the run
// date or time, and no ticket created by another row (created now) falls in
// the range.
const matrixAnalyticsRange = "2024-03-01:2024-03-31"

var (
	matrixAnalyticsDay1 = time.Date(2024, 3, 4, 12, 0, 0, 0, time.UTC)
	matrixAnalyticsDay2 = time.Date(2024, 3, 6, 12, 0, 0, 0, time.UTC)
)

// datedTicket creates a ticket from s with fixed created_at and updated_at.
func (f *matrixFix) datedTicket(s ticketSpec, created, updated time.Time) {
	f.e.t.Helper()
	id := f.tk(s)
	if _, err := f.e.db.Exec(`UPDATE tickets SET created_at = $2, updated_at = $3 WHERE id = $1`, id, created, updated); err != nil {
		f.e.t.Fatalf("date ticket: %v", err)
	}
}

// seedAnalytics creates, once per run, the tickets the analytics rows count:
// callerTech has 2 active and 2 resolved live tickets plus 2 trashed ones,
// callerJunior2 and the inbox have tickets in the same range, and
// callerTech0 has none.
func (f *matrixFix) seedAnalytics() {
	if _, done := f.ids["analyticsSeeded"]; done {
		return
	}
	f.ids["analyticsSeeded"] = uuid.New()
	d1, d2 := matrixAnalyticsDay1, matrixAnalyticsDay2
	tech := func(category, status string, mod func(*ticketSpec)) ticketSpec {
		s := ticketSpec{owner: f.id(callerOwner), assignee: f.id(callerTech), category: category, status: status}
		if mod != nil {
			mod(&s)
		}
		return s
	}
	trashed := func(s *ticketSpec) { s.trashed = true }
	f.datedTicket(tech("Hardware", ticketStatusOpen, nil), d1, d1)
	f.datedTicket(tech("Network", ticketStatusOpen, func(s *ticketSpec) { s.suspended = true }), d2, d2)
	f.datedTicket(tech("Hardware", ticketStatusSolved, nil), d1, d2)
	f.datedTicket(tech("Software", ticketStatusClosed, nil), d1, d2)
	f.datedTicket(tech("Hardware", ticketStatusOpen, trashed), d1, d1)
	f.datedTicket(tech("Software", ticketStatusSolved, trashed), d1, d2)

	other := func(assignee uuid.UUID, category, status string) ticketSpec {
		return ticketSpec{owner: f.id(callerClient2), assignee: assignee, category: category, status: status}
	}
	f.datedTicket(other(f.id(callerJunior2), "Hardware", ticketStatusOpen), d1, d1)
	f.datedTicket(other(f.id(callerJunior2), "Network", ticketStatusSolved), d1, d2)
	f.datedTicket(other(f.id(callerJunior2), "Other", ticketStatusClosed), d2, d2)
	f.datedTicket(other(uuid.Nil, "Printing", ticketStatusOpen), d1, d1)
}

// onTechAnalytics seeds the analytics fixtures and targets the technician
// analytics of key over matrixAnalyticsRange.
func onTechAnalytics(key string) func(*matrixFix) matrixReq {
	return func(f *matrixFix) matrixReq {
		f.seedAnalytics()
		return matrixReq{path: "/api/analytics/technician/" + f.id(key).String() + "?range=" + matrixAnalyticsRange}
	}
}

// techAnalytics asserts the technician analytics body counts only the
// target's own live tickets: active and resolved totals, created and
// resolved trend per day, and category bottlenecks. created and resolved map
// a day (YYYY-MM-DD) to its count; every other day must be 0.
func techAnalytics(active, resolved int64, created, resolvedByDay map[string]int64, bottlenecks []BottleneckRow) func(*testing.T, *matrixFix, matrixRes) {
	return func(t *testing.T, _ *matrixFix, res matrixRes) {
		t.Helper()
		var got technicianAnalyticsResponse
		if err := json.Unmarshal(res.body, &got); err != nil {
			t.Fatalf("decode %s: %v", res.body, err)
		}
		if got.ActiveTickets != active || got.ResolvedTickets != resolved {
			t.Errorf("active/resolved = %d/%d, want %d/%d", got.ActiveTickets, got.ResolvedTickets, active, resolved)
		}
		if got.Range != matrixAnalyticsRange {
			t.Errorf("range = %q, want %q", got.Range, matrixAnalyticsRange)
		}
		trend := func(name string, points []TrendPoint, want map[string]int64) {
			if len(points) != 31 {
				t.Errorf("%s has %d buckets, want 31", name, len(points))
			}
			for _, p := range points {
				if day := p.T[:10]; p.Count != want[day] {
					t.Errorf("%s[%s] = %d, want %d", name, day, p.Count, want[day])
				}
			}
		}
		trend("created", got.Created, created)
		trend("resolved", got.Resolved, resolvedByDay)
		if bottlenecks == nil {
			bottlenecks = []BottleneckRow{}
		}
		if !slices.EqualFunc(got.Bottlenecks, bottlenecks, func(a, b BottleneckRow) bool {
			return a.Category == b.Category && a.Subcategory == nil && b.Subcategory == nil && a.TicketCount == b.TicketCount
		}) {
			t.Errorf("bottlenecks = %+v, want %+v", got.Bottlenecks, bottlenecks)
		}
	}
}

// techAnalyticsOwn is techAnalytics for callerTech's fixtures.
var techAnalyticsOwn = techAnalytics(2, 2,
	map[string]int64{"2024-03-04": 3, "2024-03-06": 1},
	map[string]int64{"2024-03-06": 2},
	[]BottleneckRow{{Category: "Hardware", TicketCount: 2}, {Category: "Network", TicketCount: 1}, {Category: "Software", TicketCount: 1}})

// techAnalyticsEmpty is techAnalytics for callerTech0: all zero.
var techAnalyticsEmpty = techAnalytics(0, 0, nil, nil, nil)

func countTickets(path string, body any) func(*matrixFix) matrixReq {
	return func(f *matrixFix) matrixReq {
		f.count = f.ticketCount()
		return matrixReq{path: path, body: body}
	}
}
