package main

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/przem4l/remedylog/internal/database/dbmock"
	"go.uber.org/mock/gomock"
)

func TestTextFieldValidate(t *testing.T) {
	f := textField{label: "Title", maxRunes: 5, trim: true}
	multi := textField{label: "Body", maxRunes: 5, multiline: true}
	cases := []struct {
		name     string
		field    textField
		in       string
		required bool
		want     string
		wantErr  string
	}{
		{name: "trimmed", field: f, in: "  ab  ", required: true, want: "ab"},
		{name: "five two-byte runes fit", field: f, in: "żżżżż", required: true, want: "żżżżż"},
		{name: "six runes", field: f, in: "żżżżżż", required: true, wantErr: "Title is too long (max 5 characters)"},
		{name: "blank required", field: f, in: " \t ", required: true, wantErr: "Title is required"},
		{name: "blank optional", field: f, in: " \n ", required: false, want: ""},
		{name: "NUL", field: f, in: "a\x00", required: true, wantErr: "Title contains invalid characters"},
		{name: "newline in single-line field", field: f, in: "a\nb", required: true, wantErr: "invalid characters"},
		{name: "newline in multiline field", field: multi, in: "a\nb", required: true, want: "a\nb"},
		{name: "multiline keeps surrounding space", field: multi, in: " a ", required: true, want: " a "},
		{name: "escape in multiline field", field: multi, in: "a\x1bb", required: true, wantErr: "invalid characters"},
		{name: "C1 control", field: multi, in: "a\u0085b", required: true, wantErr: "invalid characters"},
		{name: "invalid UTF-8", field: multi, in: "a\xffb", required: true, wantErr: "invalid characters"},
		{name: "length counted after trim", field: f, in: "   abcde   ", required: true, want: "abcde"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := tc.field.validate(tc.in, tc.required)
			if tc.wantErr != "" {
				var fe *fieldError
				if !errors.As(err, &fe) || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err = %v, want %q", err, tc.wantErr)
				}
				return
			}
			if err != nil || got != tc.want {
				t.Fatalf("got %q, %v; want %q", got, err, tc.want)
			}
		})
	}
}

func TestNormalizeEmail(t *testing.T) {
	cases := []struct {
		in, want string
		ok       bool
	}{
		{in: "ada@example.com", want: "ada@example.com", ok: true},
		{in: "  Ada.Lovelace@Example.COM ", want: "ada.lovelace@example.com", ok: true},
		{in: "a+tag@sub.example.org", want: "a+tag@sub.example.org", ok: true},
		{in: "", ok: false},
		{in: "ada", ok: false},
		{in: "ada@localhost", ok: false},
		{in: "@example.com", ok: false},
		{in: "a@b@example.com", ok: false},
		{in: "Ada <ada@example.com>", ok: false},
		{in: "<ada@example.com>", ok: false},
		{in: "ada@example.com (Ada)", ok: false},
		{in: "a da@example.com", ok: false},
		{in: "ada\x00@example.com", ok: false},
		{in: "ada@exa\nmple.com", ok: false},
		{in: strings.Repeat("a", 243) + "@example.com", ok: false}, // 255 bytes
		{in: strings.Repeat("a", 242) + "@example.com", want: strings.Repeat("a", 242) + "@example.com", ok: true},
	}
	for _, tc := range cases {
		got, err := normalizeEmail(tc.in)
		if tc.ok != (err == nil) || got != tc.want {
			t.Errorf("normalizeEmail(%q) = %q, %v; want %q ok=%v", tc.in, got, err, tc.want, tc.ok)
		}
	}
}

func TestLookupEmail(t *testing.T) {
	cases := []struct {
		in, want string
		ok       bool
	}{
		{in: "  Known@Example.com ", want: "Known@Example.com", ok: true},
		{in: "legacy-without-dot@host", want: "legacy-without-dot@host", ok: true},
		{in: "", ok: false},
		{in: "a\x00@example.com", ok: false},
		{in: strings.Repeat("a", 300), ok: false},
	}
	for _, tc := range cases {
		got, ok := lookupEmail(tc.in)
		if ok != tc.ok || got != tc.want {
			t.Errorf("lookupEmail(%q) = %q, %v; want %q, %v", tc.in, got, ok, tc.want, tc.ok)
		}
	}
}

func TestUploadFileName(t *testing.T) {
	long := strings.Repeat("ż", 300)
	cases := []struct {
		name, raw, mime string
		want            string
		wantErr         bool
	}{
		{name: "plain png", raw: "photo.png", mime: "image/png", want: "photo.png"},
		{name: "jpeg keeps jpeg", raw: "a.JPEG", mime: "image/jpeg", want: "a.jpeg"},
		{name: "jpg on png bytes", raw: "a.jpg", mime: "image/png", want: "a.png"},
		{name: "png on webp bytes", raw: "a.png", mime: "image/webp", want: "a.webp"},
		{name: "gif name on jpeg bytes", raw: "a.gif", mime: "image/jpeg", want: "a.jpg"},
		{name: "no extension", raw: "image", mime: "image/webp", want: "image.webp"},
		{name: "clipboard paste", raw: "image.png", mime: "image/png", want: "image.png"},
		{name: "unix path", raw: "../../x/y.png", mime: "image/png", want: "y.png"},
		{name: "windows path", raw: `C:\Users\me\y.png`, mime: "image/png", want: "y.png"},
		{name: "RTL override", raw: "a\u202Egnp.exe", mime: "image/png", wantErr: true},
		{name: "RTL override hiding exe", raw: "invoice\u202Egpj.exe", mime: "image/jpeg", wantErr: true},
		{name: "zero-width and BOM", raw: "\uFEFFa\u200Db.png", mime: "image/png", want: "ab.png"},
		{name: "NUL and DEL", raw: "a\x00b\x7fc.png", mime: "image/png", want: "abc.png"},
		{name: "C1 control", raw: "a\u0085b.png", mime: "image/png", want: "ab.png"},
		{name: "invalid UTF-8", raw: "a\xffb.png", mime: "image/png", want: "ab.png"},
		{name: "empty", raw: "", mime: "image/png", want: "attachment.png"},
		{name: "dots only", raw: "...", mime: "image/png", want: "attachment.png"},
		{name: "dot-dot path", raw: "a/..", mime: "image/png", want: "attachment.png"},
		{name: "stem of spaces", raw: "  .png", mime: "image/png", want: "png.png"},
		{name: "long name keeps extension", raw: long + ".png", mime: "image/png", want: strings.Repeat("ż", 251) + ".png"},
		{name: "long name without extension", raw: long, mime: "image/jpeg", want: strings.Repeat("ż", 251) + ".jpg"},
		{name: "exe", raw: "a.exe", mime: "image/png", wantErr: true},
		{name: "bat", raw: "a.bat", mime: "image/png", wantErr: true},
		{name: "ps1", raw: "a.ps1", mime: "image/png", wantErr: true},
		{name: "sh", raw: "a.sh", mime: "image/png", wantErr: true},
		{name: "js", raw: "a.js", mime: "image/png", wantErr: true},
		{name: "html upper case", raw: "a.HTML", mime: "image/png", wantErr: true},
		{name: "svg", raw: "a.svg", mime: "image/png", wantErr: true},
		{name: "php", raw: "a.php", mime: "image/png", wantErr: true},
		{name: "date-like suffix", raw: "scan 2024.05", mime: "image/png", wantErr: true},
		{name: "type not allowed", raw: "a.png", mime: "image/gif", wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, _, err := uploadFileName(tc.raw, tc.mime)
			if tc.wantErr {
				if !errors.Is(err, errUploadExtension) {
					t.Fatalf("got %q, %v; want errUploadExtension", got, err)
				}
				return
			}
			if err != nil || got != tc.want {
				t.Fatalf("got %q, %v; want %q", got, err, tc.want)
			}
			if n := utf8.RuneCountInString(got); n > maxUploadFileNameRunes {
				t.Fatalf("%d runes", n)
			}
		})
	}
}

func TestDecodeJSONBodySingleValue(t *testing.T) {
	cases := []struct {
		name string
		body string
		want int // 0 = decoded
	}{
		{name: "one object", body: `{"content":"x"}`},
		{name: "trailing whitespace", body: "{\"content\":\"x\"}\n\t "},
		{name: "second object", body: `{"content":"x"} {"role":"admin"}`, want: http.StatusBadRequest},
		{name: "trailing garbage", body: `{"content":"x"} garbage`, want: http.StatusBadRequest},
		{name: "trailing brace", body: `{"content":"x"}}`, want: http.StatusBadRequest},
		{name: "unknown field", body: `{"content":"x","role":"admin"}`, want: http.StatusBadRequest},
		{name: "over 1 MiB", body: `{"content":"` + strings.Repeat("a", 1<<20) + `"}`, want: http.StatusRequestEntityTooLarge},
		{name: "over 1 MiB in trailing data", body: `{"content":"x"}` + strings.Repeat(" ", 1<<20), want: http.StatusRequestEntityTooLarge},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := &apiConfig{}
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(tc.body))
			var dst struct {
				Content string `json:"content"`
			}
			err := cfg.decodeJSONBody(rec, req, &dst)
			if tc.want == 0 {
				if err != nil || dst.Content != "x" {
					t.Fatalf("err = %v, content %q", err, dst.Content)
				}
				return
			}
			if err == nil || rec.Code != tc.want {
				t.Fatalf("err = %v, status %d, want %d", err, rec.Code, tc.want)
			}
		})
	}
}

func TestUploadSizeLimitReader(t *testing.T) {
	cases := []struct {
		stored string
		want   int64
		ok     bool
	}{
		{stored: "5242880", want: 5242880, ok: true},
		{stored: " 5242880 ", want: 5242880, ok: true},
		{stored: "99999999999", want: maxUploadSizeCap, ok: true},
		{stored: "0", ok: false},
		{stored: "-1", ok: false},
		{stored: "5 MB", ok: false},
	}
	for _, tc := range cases {
		t.Run(tc.stored, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			db := dbmock.NewMockQuerier(ctrl)
			db.EXPECT().GetGlobalSetting(gomock.Any(), settingMaxUploadSizeBytes).Return(tc.stored, nil)
			cfg := &apiConfig{DB: db}
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPost, "/", nil)
			got, ok := cfg.uploadSizeLimit(rec, req, req.Context())
			if ok != tc.ok || (ok && got != tc.want) {
				t.Fatalf("got %d, %v; want %d, %v", got, ok, tc.want, tc.ok)
			}
			if !ok && rec.Code != http.StatusInternalServerError {
				t.Fatalf("status %d", rec.Code)
			}
		})
	}
}
