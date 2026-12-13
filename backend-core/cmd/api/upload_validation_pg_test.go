package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/przem4l/remedylog/internal/blob"
	"github.com/przem4l/remedylog/internal/database"
)

// filePart is one multipart file part. rawName is written into the
// Content-Disposition header without escaping, so it can carry backslashes
// or bidi characters. A rawName starting with "*=" is sent as an RFC 2231
// filename* parameter (percent-encoded), which can carry a NUL byte.
type filePart struct {
	field   string
	rawName string
	data    []byte
}

func multipartFiles(parts ...filePart) ([]byte, string) {
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for _, p := range parts {
		h := textproto.MIMEHeader{}
		param := `filename="` + p.rawName + `"`
		if strings.HasPrefix(p.rawName, "*=") {
			param = "filename" + p.rawName
		}
		h.Set("Content-Disposition", `form-data; name="`+p.field+`"; `+param)
		h.Set("Content-Type", "image/png")
		w, _ := mw.CreatePart(h)
		_, _ = w.Write(p.data)
	}
	_ = mw.Close()
	return buf.Bytes(), mw.FormDataContentType()
}

// sizedPNG is a PNG signature padded to n bytes (sniffed as image/png).
func sizedPNG(n int) []byte {
	b := make([]byte, n)
	copy(b, pngBytes)
	return b
}

var (
	jpegBytes = append([]byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 'J', 'F', 'I', 'F', 0x00}, make([]byte, 32)...)
	mzBytes   = append([]byte("MZ\x90\x00\x03\x00\x00\x00\x04\x00\x00\x00\xff\xff"), make([]byte, 64)...)
	svgBytes  = []byte(`<svg xmlns="http://www.w3.org/2000/svg" onload="alert(1)"></svg>`)
	htmlBytes = []byte(`<html><body><script>alert(1)</script></body></html>`)
)

// TestUploadValidationPG pins the upload policy on the real router and
// Postgres: magic-byte allowlist, extension policy, file name sanitizing,
// size limit (413) with the exact limit accepted, one file per request, and
// the per-ticket attachment cap.
func TestUploadValidationPG(t *testing.T) {
	e := newPGEnv(t)
	blobDir := t.TempDir()
	e.cfg.Blobs = blob.NewDirStore(blobDir)
	owner := e.user("client")

	const limit = 4096
	setLimit := func(v string) {
		t.Helper()
		if _, err := e.db.Exec(`UPDATE global_settings SET value = $1 WHERE key = $2`, v, settingMaxUploadSizeBytes); err != nil {
			t.Fatalf("set limit: %v", err)
		}
	}
	setLimit(fmt.Sprint(limit))

	upload := func(ticketID uuid.UUID, parts ...filePart) (int, []byte) {
		raw, ct := multipartFiles(parts...)
		return e.raw(http.MethodPost, "/api/tickets/"+ticketID.String()+"/attachments", owner, ct, raw)
	}
	rows := func(ticketID uuid.UUID) int {
		return e.count(`SELECT COUNT(*) FROM ticket_attachments WHERE ticket_id = $1`, ticketID)
	}
	blobs := func() int {
		t.Helper()
		entries, err := os.ReadDir(blobDir)
		if err != nil {
			t.Fatalf("read blob dir: %v", err)
		}
		return len(entries)
	}
	storedName := func(ticketID uuid.UUID) string {
		return *e.str(`SELECT file_name FROM ticket_attachments WHERE ticket_id = $1`, ticketID)
	}

	t.Run("rejected", func(t *testing.T) {
		cases := []struct {
			name    string
			parts   []filePart
			want    int
			wantErr string
		}{
			{name: "exe name with PNG bytes", parts: []filePart{{"attachment", "photo.exe", pngBytes}}, want: http.StatusUnsupportedMediaType, wantErr: ".exe"},
			{name: "bat name with PNG bytes", parts: []filePart{{"attachment", "run.bat", pngBytes}}, want: http.StatusUnsupportedMediaType},
			{name: "ps1 name with PNG bytes", parts: []filePart{{"attachment", "run.ps1", pngBytes}}, want: http.StatusUnsupportedMediaType},
			{name: "sh name with PNG bytes", parts: []filePart{{"attachment", "run.sh", pngBytes}}, want: http.StatusUnsupportedMediaType},
			{name: "js name with PNG bytes", parts: []filePart{{"attachment", "app.js", pngBytes}}, want: http.StatusUnsupportedMediaType},
			{name: "html name with PNG bytes", parts: []filePart{{"attachment", "page.HTML", pngBytes}}, want: http.StatusUnsupportedMediaType},
			{name: "svg name with PNG bytes", parts: []filePart{{"attachment", "icon.svg", pngBytes}}, want: http.StatusUnsupportedMediaType},
			{name: "php name with JPEG bytes", parts: []filePart{{"attachment", "shell.php", jpegBytes}}, want: http.StatusUnsupportedMediaType},
			{name: "MZ executable named png", parts: []filePart{{"attachment", "photo.png", mzBytes}}, want: http.StatusUnsupportedMediaType, wantErr: "Only JPEG, PNG and WEBP"},
			{name: "SVG named png", parts: []filePart{{"attachment", "photo.png", svgBytes}}, want: http.StatusUnsupportedMediaType},
			{name: "HTML named png", parts: []filePart{{"attachment", "photo.png", htmlBytes}}, want: http.StatusUnsupportedMediaType},
			{name: "one byte over the limit", parts: []filePart{{"attachment", "big.png", sizedPNG(limit + 1)}}, want: http.StatusRequestEntityTooLarge},
			{name: "far over the limit", parts: []filePart{{"attachment", "huge.png", sizedPNG(limit * 64)}}, want: http.StatusRequestEntityTooLarge},
			{name: "two files in attachment", parts: []filePart{{"attachment", "a.png", pngBytes}, {"attachment", "b.png", pngBytes}}, want: http.StatusBadRequest, wantErr: "one file"},
			{name: "a second file field", parts: []filePart{{"attachment", "a.png", pngBytes}, {"other", "b.png", pngBytes}}, want: http.StatusBadRequest, wantErr: "one file"},
			{name: "no attachment field", parts: []filePart{{"other", "a.png", pngBytes}}, want: http.StatusBadRequest},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				tk := e.ticket(ticketSpec{owner: owner.ID})
				blobsBefore := blobs()
				code, body := upload(tk.ID, tc.parts...)
				if code != tc.want {
					t.Fatalf("status = %d, want %d; body %s", code, tc.want, body)
				}
				if n := blobs() - blobsBefore; n != 0 {
					t.Fatalf("refused upload left %d blobs", n)
				}
				if tc.wantErr != "" && !strings.Contains(errorMessage(body), tc.wantErr) {
					t.Fatalf("error = %q, want %q", errorMessage(body), tc.wantErr)
				}
				if n := rows(tk.ID); n != 0 {
					t.Fatalf("attachments = %d, want 0", n)
				}
			})
		}
	})

	t.Run("stored file name", func(t *testing.T) {
		long := strings.Repeat("ż", 300) + ".png"
		cases := []struct {
			name    string
			rawName string
			data    []byte
			want    string
		}{
			{name: "exactly at the size limit", rawName: "exact.png", data: sizedPNG(limit), want: "exact.png"},
			{name: "unix traversal", rawName: "../../etc/evil.png", data: pngBytes, want: "evil.png"},
			{name: "windows traversal", rawName: `..\..\windows\evil.png`, data: pngBytes, want: "evil.png"},
			{name: "NUL in name", rawName: "*=UTF-8''ev%00il.png", data: pngBytes, want: "evil.png"},
			{name: "invalid UTF-8 in name", rawName: "*=UTF-8''ev%FFil.png", data: pngBytes, want: "evil.png"},
			{name: "RTL override", rawName: "photo\u202Egnp.exe.png", data: pngBytes, want: "photognp.exe.png"},
			{name: "bidi isolates and zero-width", rawName: "\u2066a\u200Bb\u2069.png", data: pngBytes, want: "ab.png"},
			{name: "300-rune name keeps the extension", rawName: long, data: pngBytes, want: strings.Repeat("ż", 251) + ".png"},
			{name: "no extension gets the detected one", rawName: "screenshot", data: pngBytes, want: "screenshot.png"},
			{name: "jpg name on PNG bytes is renamed", rawName: "photo.jpg", data: pngBytes, want: "photo.png"},
			{name: "upper-case extension is lowered", rawName: "PHOTO.PNG", data: pngBytes, want: "PHOTO.png"},
			{name: "jpeg keeps jpeg", rawName: "cam.jpeg", data: jpegBytes, want: "cam.jpeg"},
			{name: "only dots and spaces", rawName: " . .. ", data: pngBytes, want: "attachment.png"},
			{name: "trailing dots and spaces", rawName: "photo.png. . ", data: pngBytes, want: "photo.png"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				tk := e.ticket(ticketSpec{owner: owner.ID})
				code, body := upload(tk.ID, filePart{"attachment", tc.rawName, tc.data})
				if code != http.StatusCreated {
					t.Fatalf("status = %d; body %s", code, body)
				}
				got := storedName(tk.ID)
				if got != tc.want {
					t.Fatalf("stored name = %q, want %q", got, tc.want)
				}
				if n := utf8.RuneCountInString(got); n > 255 {
					t.Fatalf("stored name has %d runes", n)
				}
			})
		}
	})

	t.Run("limit stored with spaces still works", func(t *testing.T) {
		defer setLimit(fmt.Sprint(limit))
		senior := e.user("senior")
		if code, body := e.do(http.MethodPut, "/api/settings/"+settingMaxUploadSizeBytes, senior, map[string]any{"value": " 8192 "}); code != http.StatusOK {
			t.Fatalf("put setting: %d %s", code, body)
		}
		tk := e.ticket(ticketSpec{owner: owner.ID})
		if code, body := upload(tk.ID, filePart{"attachment", "a.png", pngBytes}); code != http.StatusCreated {
			t.Fatalf("upload after setting: %d %s", code, body)
		}
	})

	t.Run("per-ticket cap", func(t *testing.T) {
		tk := e.ticket(ticketSpec{owner: owner.ID})
		seedAttachments(t, e, tk.ID, owner.ID, maxAttachmentsPerTicketForTest-1)
		blobsBefore := blobs()
		if code, body := upload(tk.ID, filePart{"attachment", "last.png", pngBytes}); code != http.StatusCreated {
			t.Fatalf("20th upload: %d %s", code, body)
		}
		code, body := upload(tk.ID, filePart{"attachment", "over.png", pngBytes})
		if code != http.StatusConflict || !strings.Contains(errorMessage(body), "Attachment limit reached") {
			t.Fatalf("21st upload: %d %s", code, body)
		}
		// The refused upload's blob was written before the cap check and
		// must be deleted; only the accepted one stays.
		if n := blobs() - blobsBefore; n != 1 {
			t.Fatalf("new blobs = %d, want 1", n)
		}
		if n := rows(tk.ID); n != maxAttachmentsPerTicketForTest {
			t.Fatalf("attachments = %d, want %d", n, maxAttachmentsPerTicketForTest)
		}
	})

	t.Run("concurrent uploads at the cap", func(t *testing.T) {
		tk := e.ticket(ticketSpec{owner: owner.ID})
		seedAttachments(t, e, tk.ID, owner.ID, maxAttachmentsPerTicketForTest-1)
		blobsBefore := blobs()
		const n = 8
		codes := make([]int, n)
		var wg sync.WaitGroup
		start := make(chan struct{})
		for i := range n {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				codes[i], _ = upload(tk.ID, filePart{"attachment", fmt.Sprintf("race%d.png", i), pngBytes})
			}()
		}
		close(start)
		wg.Wait()
		created := 0
		for _, c := range codes {
			switch c {
			case http.StatusCreated:
				created++
			case http.StatusConflict:
			default:
				t.Fatalf("unexpected status %d in %v", c, codes)
			}
		}
		if created != 1 {
			t.Fatalf("created = %d, want 1 (codes %v)", created, codes)
		}
		if got := rows(tk.ID); got != maxAttachmentsPerTicketForTest {
			t.Fatalf("attachments = %d, want %d", got, maxAttachmentsPerTicketForTest)
		}
		if got := blobs() - blobsBefore; got != created {
			t.Fatalf("new blobs = %d, want %d (one per accepted upload)", got, created)
		}
	})
}

// maxAttachmentsPerTicketForTest is the documented cap; the test does not
// read the production constant so that changing it is a visible decision.
const maxAttachmentsPerTicketForTest = 20

func seedAttachments(t *testing.T, e *pgEnv, ticketID, userID uuid.UUID, n int) {
	t.Helper()
	for i := range n {
		if _, err := e.q.CreateAttachment(context.Background(), database.CreateAttachmentParams{
			TicketID: ticketID, UserID: userID, FileName: fmt.Sprintf("seed%d.png", i),
			FileUrl: blob.FileURL(uuid.NewString() + ".png"), MimeType: "image/png", SizeBytes: int64(len(pngBytes)),
		}); err != nil {
			t.Fatalf("seed attachment: %v", err)
		}
	}
}

// TestAttachmentCapLockPG holds one upload's transaction open after its
// insert (the 20th attachment) and starts a second one. With the ticket row
// lock the second waits, then counts 20 and is refused; without it, it would
// count 19 (the first insert is not committed yet) and insert a 21st.
func TestAttachmentCapLockPG(t *testing.T) {
	e := newPGEnv(t)
	owner := e.user("client")
	tk := e.ticket(ticketSpec{owner: owner.ID})
	seedAttachments(t, e, tk.ID, owner.ID, maxAttachmentsPerTicketForTest-1)
	ctx := context.Background()
	params := func(name string) database.CreateAttachmentParams {
		return database.CreateAttachmentParams{
			TicketID: tk.ID, UserID: owner.ID, FileName: name,
			FileUrl: blob.FileURL(uuid.NewString() + ".png"), MimeType: "image/png", SizeBytes: 1,
		}
	}

	tx1, err := e.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	defer func() { _ = tx1.Rollback() }()
	if _, err := createAttachmentCapped(ctx, database.New(tx1), params("first.png")); err != nil {
		t.Fatalf("first insert: %v", err)
	}

	second := make(chan error, 1)
	go func() {
		tx2, err := e.db.BeginTx(ctx, nil)
		if err != nil {
			second <- err
			return
		}
		defer func() { _ = tx2.Rollback() }()
		if _, err := createAttachmentCapped(ctx, database.New(tx2), params("second.png")); err != nil {
			second <- err
			return
		}
		second <- tx2.Commit()
	}()

	// Give the second transaction time to reach the lock (or, without the
	// lock, to finish) before the first commits.
	select {
	case err := <-second:
		t.Fatalf("second upload finished while the first held the ticket: err=%v", err)
	case <-time.After(300 * time.Millisecond):
	}
	if err := tx1.Commit(); err != nil {
		t.Fatalf("commit first: %v", err)
	}
	if err := <-second; !errors.Is(err, errAttachmentLimit) {
		t.Fatalf("second upload err = %v, want errAttachmentLimit", err)
	}
	if n := e.count(`SELECT COUNT(*) FROM ticket_attachments WHERE ticket_id = $1`, tk.ID); n != maxAttachmentsPerTicketForTest {
		t.Fatalf("attachments = %d, want %d", n, maxAttachmentsPerTicketForTest)
	}
}

// TestUploadTempFilesRemovedPG: a part larger than the 10 MiB in-memory
// limit of ParseMultipartForm is spilled to os.TempDir as multipart-*.
// net/http only removes the form of the request the server created, and the
// middlewares hand the handler a copy, so the handler must remove them
// itself, whatever the answer.
func TestUploadTempFilesRemovedPG(t *testing.T) {
	e := newPGEnv(t)
	e.cfg.Blobs = blob.NewDirStore(t.TempDir())
	owner := e.user("client")
	if _, err := e.db.Exec(`UPDATE global_settings SET value = $1 WHERE key = $2`, fmt.Sprint(maxUploadSizeCap), settingMaxUploadSizeBytes); err != nil {
		t.Fatalf("set limit: %v", err)
	}

	const mib = 1 << 20
	cases := []struct {
		name  string
		parts []filePart
		want  int
	}{
		{name: "file a few bytes over 10 MiB", parts: []filePart{{"attachment", "big.png", sizedPNG(10*mib + 16)}}, want: http.StatusRequestEntityTooLarge},
		{name: "two files that do not fit in memory", parts: []filePart{{"attachment", "a.png", sizedPNG(5 * mib)}, {"attachment", "b.png", sizedPNG(5*mib + 16)}}, want: http.StatusBadRequest},
		{name: "a large file in another field", parts: []filePart{{"other", "a.png", sizedPNG(10*mib + 16)}}, want: http.StatusBadRequest},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tmp := t.TempDir()
			t.Setenv("TMPDIR", tmp)
			tk := e.ticket(ticketSpec{owner: owner.ID})
			raw, ct := multipartFiles(tc.parts...)
			code, body := e.raw(http.MethodPost, "/api/tickets/"+tk.ID.String()+"/attachments", owner, ct, raw)
			if code != tc.want {
				t.Fatalf("status = %d, want %d; body %s", code, tc.want, body)
			}
			left, err := filepath.Glob(filepath.Join(tmp, "multipart-*"))
			if err != nil {
				t.Fatal(err)
			}
			if len(left) != 0 {
				t.Fatalf("temporary multipart files left behind: %v", left)
			}
		})
	}
}

// pauseAfterCount is a Querier whose first CountAttachmentsForTicket call
// reports on counted and then waits for release, so an upload can be held
// between its count and its insert.
type pauseAfterCount struct {
	database.Querier
	paused  *atomic.Bool
	counted chan<- struct{}
	release <-chan struct{}
}

func (p pauseAfterCount) CountAttachmentsForTicket(ctx context.Context, ticketID uuid.UUID) (int64, error) {
	n, err := p.Querier.CountAttachmentsForTicket(ctx, ticketID)
	// Only the first caller pauses; later callers pass straight through
	// (sync.Once would make them wait for the first).
	if p.paused.CompareAndSwap(false, true) {
		p.counted <- struct{}{}
		<-p.release
	}
	return n, err
}

// TestAttachmentCapWiringPG drives two uploads through the router at 19
// attachments. The first is paused after its count, before its insert. The
// handler runs lock, count and insert in one transaction, so the second
// upload waits on the ticket row lock until the first commits, then counts
// 20 and gets 409. If the handler ran them outside a transaction, the lock
// would be released at once and the second would insert a 20th while the
// first goes on to insert a 21st.
func TestAttachmentCapWiringPG(t *testing.T) {
	e := newPGEnv(t)
	blobDir := t.TempDir()
	e.cfg.Blobs = blob.NewDirStore(blobDir)
	owner := e.user("client")
	tk := e.ticket(ticketSpec{owner: owner.ID})
	seedAttachments(t, e, tk.ID, owner.ID, maxAttachmentsPerTicketForTest-1)

	counted := make(chan struct{})
	release := make(chan struct{})
	paused := &atomic.Bool{}
	restore := e.injectFailure(func(q database.Querier) database.Querier {
		return pauseAfterCount{Querier: q, paused: paused, counted: counted, release: release}
	})
	defer restore()
	var released sync.Once
	defer released.Do(func() { close(release) })

	upload := func(name string) <-chan pgResult {
		out := make(chan pgResult, 1)
		raw, ct := multipartFiles(filePart{"attachment", name, pngBytes})
		go func() {
			code, body := e.raw(http.MethodPost, "/api/tickets/"+tk.ID.String()+"/attachments", owner, ct, raw)
			out <- pgResult{code, body}
		}()
		return out
	}

	first := upload("first.png")
	select {
	case <-counted:
	case r := <-first:
		t.Fatalf("first upload finished before counting: %d %s", r.code, r.body)
	case <-time.After(10 * time.Second):
		t.Fatal("first upload never reached its count")
	}

	second := upload("second.png")
	select {
	case r := <-second:
		t.Fatalf("second upload finished while the first held the ticket between count and insert: %d %s", r.code, r.body)
	case <-time.After(300 * time.Millisecond):
	}

	released.Do(func() { close(release) })
	if r := <-first; r.code != http.StatusCreated {
		t.Fatalf("first upload: %d %s", r.code, r.body)
	}
	if r := <-second; r.code != http.StatusConflict || !strings.Contains(errorMessage(r.body), "Attachment limit reached") {
		t.Fatalf("second upload: %d %s, want 409", r.code, r.body)
	}
	if n := e.count(`SELECT COUNT(*) FROM ticket_attachments WHERE ticket_id = $1`, tk.ID); n != maxAttachmentsPerTicketForTest {
		t.Fatalf("attachments = %d, want %d", n, maxAttachmentsPerTicketForTest)
	}
	if entries, err := os.ReadDir(blobDir); err != nil || len(entries) != 1 {
		t.Fatalf("blobs = %d (err %v), want 1", len(entries), err)
	}
}
