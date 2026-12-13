package main

import (
	"errors"
	"path"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Upload policy. Only JPEG, PNG and WEBP images are accepted, decided by the
// first 512 bytes (http.DetectContentType), never by the client's file name
// or Content-Type.
const (
	maxAttachmentsPerTicket = 20
	maxUploadFileNameRunes  = 255 // ticket_attachments.file_name VARCHAR(255)
	// uploadMultipartOverhead is the body allowance on top of the file size
	// limit for the multipart boundary and part headers, so a file of exactly
	// MAX_UPLOAD_SIZE_BYTES still fits.
	uploadMultipartOverhead = 64 << 10
	defaultUploadFileStem   = "attachment"
)

// uploadTypeExt maps an accepted sniffed type to the extensions kept as
// typed; the first one is used when the name has none or another image
// extension.
var uploadTypeExt = map[string][]string{
	"image/jpeg": {".jpg", ".jpeg"},
	"image/png":  {".png"},
	"image/webp": {".webp"},
}

// imageExts are extensions that are replaced by the detected type's
// extension (a PNG named photo.jpg is stored as photo.png). Any other
// extension is refused.
var imageExts = map[string]bool{
	".jpg": true, ".jpeg": true, ".jpe": true, ".png": true, ".webp": true, ".gif": true, ".bmp": true,
}

var errUploadExtension = errors.New("file extension is not allowed")

// sanitizeUploadFileName reduces a client file name to a safe display name:
// the last path segment (after / or \), without invalid UTF-8, control
// characters (C0, C1, DEL, NUL) or invisible format characters (bidi
// overrides and isolates, zero-width characters), and without leading or
// trailing spaces and dots. An empty result is "".
func sanitizeUploadFileName(raw string) string {
	name := strings.ToValidUTF8(raw, "")
	if i := strings.LastIndexAny(name, `/\`); i >= 0 {
		name = name[i+1:]
	}
	name = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, name)
	return strings.TrimFunc(name, func(r rune) bool { return r == '.' || unicode.IsSpace(r) })
}

// uploadFileName returns the name to store for a file of the sniffed type
// mimeType: sanitized, with an extension that matches the type, and at most
// maxUploadFileNameRunes runes (the stem is cut, the extension kept). A name
// whose extension is neither the type's nor another image extension gets
// errUploadExtension, with that extension (lowercased) as badExt.
func uploadFileName(raw, mimeType string) (name, badExt string, err error) {
	exts := uploadTypeExt[mimeType]
	if len(exts) == 0 {
		return "", "", errUploadExtension
	}
	name = sanitizeUploadFileName(raw)
	ext := path.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	lower := strings.ToLower(ext)
	switch {
	case ext == "":
	case slices.Contains(exts, lower):
		ext = lower
	case imageExts[lower]:
		ext = ""
	default:
		return "", lower, errUploadExtension
	}
	if ext == "" {
		ext = exts[0]
	}
	stem = strings.TrimRightFunc(stem, func(r rune) bool { return r == '.' || unicode.IsSpace(r) })
	if stem == "" {
		stem = defaultUploadFileStem
	}
	if limit := maxUploadFileNameRunes - utf8.RuneCountInString(ext); utf8.RuneCountInString(stem) > limit {
		stem = truncateRunes(stem, limit)
	}
	return stem + ext, "", nil
}
