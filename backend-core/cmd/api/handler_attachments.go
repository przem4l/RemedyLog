package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"
	"github.com/przem4l/remedylog/internal/blob"
	"github.com/przem4l/remedylog/internal/database"
)

func (cfg *apiConfig) blobStore() blob.Store {
	if cfg.Blobs != nil {
		return cfg.Blobs
	}
	return blob.NewDirStore(blob.DefaultDir)
}

func (cfg *apiConfig) handlerAttachmentsCreate(w http.ResponseWriter, r *http.Request, user database.User) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	ticketID, ok := cfg.parseUUIDParam(w, r, "id", "Invalid ticket ID")
	if !ok {
		return
	}

	if _, ok := cfg.loadActiveTicketWithAccess(w, r, ctx, user, ticketID); !ok {
		return
	}

	maxBytes, ok := cfg.uploadSizeLimit(w, r, ctx)
	if !ok {
		return
	}

	file, header, release, ok := cfg.readSingleUpload(w, r, maxBytes)
	if !ok {
		return
	}
	defer release()

	buff := make([]byte, 512)
	n, err := io.ReadFull(file, buff)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		cfg.respondWithError(w, r, http.StatusInternalServerError, "Error reading file", err)
		return
	}

	fileType := http.DetectContentType(buff[:n])
	if _, ok := uploadTypeExt[fileType]; !ok {
		cfg.respondWithError(w, r, http.StatusUnsupportedMediaType, "Only JPEG, PNG and WEBP images are allowed", nil)
		return
	}

	fileName, badExt, err := uploadFileName(header.Filename, fileType)
	if err != nil {
		cfg.respondWithError(w, r, http.StatusUnsupportedMediaType, fmt.Sprintf("File extension %s is not allowed. Only JPEG, PNG and WEBP images are allowed", badExt), err)
		return
	}

	_, err = file.Seek(0, io.SeekStart)
	if err != nil {
		cfg.respondWithError(w, r, http.StatusInternalServerError, "Error seeking file", err)
		return
	}

	key := uuid.New().String() + uploadTypeExt[fileType][0]

	if err := cfg.blobStore().Put(ctx, key, file); err != nil {
		cfg.respondWithError(w, r, http.StatusInternalServerError, "Error saving file", err)
		return
	}
	persisted := false
	defer func() {
		if !persisted {
			cfg.deleteOrphanBlob(r, ctx, key)
		}
	}()

	var attachment database.TicketAttachment
	err = cfg.withTx(ctx, func(q database.Querier) error {
		var txErr error
		attachment, txErr = createAttachmentCapped(ctx, q, database.CreateAttachmentParams{
			TicketID:  ticketID,
			UserID:    user.ID,
			FileName:  fileName,
			FileUrl:   blob.FileURL(key),
			MimeType:  fileType,
			SizeBytes: header.Size,
		})
		return txErr
	})
	switch {
	case err == nil:
	case errors.Is(err, errAttachmentLimit):
		cfg.respondWithError(w, r, http.StatusConflict, fmt.Sprintf("Attachment limit reached (max %d per ticket)", maxAttachmentsPerTicket), err)
		return
	case errors.Is(err, errAttachTicketTrashed):
		cfg.respondWithError(w, r, http.StatusConflict, msgTicketInTrash, err)
		return
	case errors.Is(err, sql.ErrNoRows):
		cfg.respondWithError(w, r, http.StatusNotFound, msgTicketReadNotFound, err)
		return
	default:
		cfg.respondWithError(w, r, http.StatusInternalServerError, "Couldn't save attachment to database", err)
		return
	}
	persisted = true

	cfg.audit(ctx, ticketID, user.ID, "ATTACHMENT_ADDED")

	cfg.respondWithJSON(w, http.StatusCreated, databaseAttachmentToAttachment(attachment))
}

// createAttachmentCapped inserts the attachment row unless the ticket already
// has maxAttachmentsPerTicket. It must run in a transaction: the ticket row
// lock serializes uploads to one ticket, so the count and the insert cannot
// interleave with another upload's.
func createAttachmentCapped(ctx context.Context, q database.Querier, params database.CreateAttachmentParams) (database.TicketAttachment, error) {
	locked, err := q.LockTicketForAttachment(ctx, params.TicketID)
	if err != nil {
		return database.TicketAttachment{}, err
	}
	if locked.DeletedAt.Valid {
		return database.TicketAttachment{}, errAttachTicketTrashed
	}
	count, err := q.CountAttachmentsForTicket(ctx, params.TicketID)
	if err != nil {
		return database.TicketAttachment{}, err
	}
	if count >= maxAttachmentsPerTicket {
		return database.TicketAttachment{}, errAttachmentLimit
	}
	return q.CreateAttachment(ctx, params)
}

// blobCleanupTimeout bounds the delete of a refused upload's blob.
const blobCleanupTimeout = 5 * time.Second

// deleteOrphanBlob removes the blob of an upload whose row was not written.
// It runs on a context detached from ctx's cancellation, so a request that
// timed out or whose client went away still removes its blob.
func (cfg *apiConfig) deleteOrphanBlob(r *http.Request, ctx context.Context, key string) {
	cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), blobCleanupTimeout)
	defer cancel()
	if err := cfg.blobStore().Delete(cleanupCtx, key); err != nil && !errors.Is(err, os.ErrNotExist) && cfg.Logger != nil {
		cfg.Logger.ErrorContext(cleanupCtx, "couldn't delete orphaned upload blob", "key", key, "path", r.URL.Path, "error", err)
	}
}

var (
	errAttachmentLimit     = errors.New("attachment limit reached")
	errAttachTicketTrashed = errors.New("ticket moved to trash during upload")
)

// readSingleUpload parses the multipart body and returns its only file, which
// must be in the "attachment" field. The body may exceed maxBytes only by
// uploadMultipartOverhead; a larger body or a larger file is 413. More than
// one file part, in any field, is 400.
//
// ParseMultipartForm spills parts that do not fit in memory to os.TempDir.
// net/http removes those only for the *Request the server created, and the
// middlewares pass the handler a copy (r.WithContext), so the copy's form is
// removed here: on every refusal, and by release (which closes the file
// first) once the caller is done.
func (cfg *apiConfig) readSingleUpload(w http.ResponseWriter, r *http.Request, maxBytes int64) (multipart.File, *multipart.FileHeader, func(), bool) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes+uploadMultipartOverhead)
	tooLarge := fmt.Sprintf("File too large. Max size is %d bytes", maxBytes)

	if err := r.ParseMultipartForm(maxUploadSizeCap); err != nil {
		// On a parse error multipart.Reader.ReadForm has already removed
		// what it wrote.
		var maxBytesErr *http.MaxBytesError
		if errors.As(err, &maxBytesErr) {
			cfg.respondWithError(w, r, http.StatusRequestEntityTooLarge, tooLarge, err)
			return nil, nil, nil, false
		}
		cfg.respondWithError(w, r, http.StatusBadRequest, "Malformed multipart body", err)
		return nil, nil, nil, false
	}
	form := r.MultipartForm
	removeForm := func() {
		if err := form.RemoveAll(); err != nil && cfg.Logger != nil {
			cfg.Logger.Error("couldn't remove multipart temporary files", "path", r.URL.Path, "error", err)
		}
	}

	files := 0
	for _, fhs := range form.File {
		files += len(fhs)
	}
	headers := form.File["attachment"]
	if files != 1 || len(headers) != 1 {
		removeForm()
		msg := "Send exactly one file in the attachment field"
		if files > 1 {
			msg = "Only one file per request is allowed"
		}
		cfg.respondWithError(w, r, http.StatusBadRequest, msg, nil)
		return nil, nil, nil, false
	}
	header := headers[0]
	if header.Size > maxBytes {
		removeForm()
		cfg.respondWithError(w, r, http.StatusRequestEntityTooLarge, tooLarge, nil)
		return nil, nil, nil, false
	}
	file, err := header.Open()
	if err != nil {
		removeForm()
		cfg.respondWithError(w, r, http.StatusInternalServerError, "Error reading file", err)
		return nil, nil, nil, false
	}
	release := func() {
		_ = file.Close()
		removeForm()
	}
	return file, header, release, true
}

// uploadSizeLimit reads MAX_UPLOAD_SIZE_BYTES. Surrounding spaces (rows
// written before values were stored trimmed) are ignored, and a value above
// maxUploadSizeCap is capped. A missing or non-positive value fails closed.
func (cfg *apiConfig) uploadSizeLimit(w http.ResponseWriter, r *http.Request, ctx context.Context) (int64, bool) {
	limitStr, err := cfg.DB.GetGlobalSetting(ctx, settingMaxUploadSizeBytes)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			cfg.respondWithError(w, r, http.StatusInternalServerError, "Upload size limit is not configured", err)
			return 0, false
		}
		cfg.respondWithError(w, r, http.StatusInternalServerError, "Couldn't load upload size limit", err)
		return 0, false
	}
	maxBytes, err := strconv.ParseInt(strings.TrimSpace(limitStr), 10, 64)
	if err != nil || maxBytes <= 0 {
		cfg.respondWithError(w, r, http.StatusInternalServerError, "Upload size limit is invalid", err)
		return 0, false
	}
	return min(maxBytes, maxUploadSizeCap), true
}

func (cfg *apiConfig) handlerAttachmentsGet(w http.ResponseWriter, r *http.Request, user database.User) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	ticketID, ok := cfg.parseUUIDParam(w, r, "id", "Invalid ticket ID")
	if !ok {
		return
	}

	if _, ok := cfg.loadTicketWithAccess(w, r, ctx, user, ticketID); !ok {
		return
	}

	attachments, err := cfg.DB.GetAttachmentsForTicket(ctx, ticketID)
	if err != nil {
		cfg.respondWithError(w, r, http.StatusInternalServerError, "Couldn't fetch attachments", err)
		return
	}

	cfg.respondWithJSON(w, http.StatusOK, databaseAttachmentsToAttachments(attachments))
}

func (cfg *apiConfig) handlerAttachmentFile(w http.ResponseWriter, r *http.Request, user database.User) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	attachmentID, ok := cfg.parseUUIDParam(w, r, "id", "Invalid attachment ID")
	if !ok {
		return
	}

	// A missing attachment and an attachment on a ticket the caller cannot
	// see get the same 404 and body.
	attachment, err := cfg.DB.GetAttachmentById(ctx, attachmentID)
	if err != nil {
		cfg.respondNotFoundOrInternal(w, r, msgAttachmentNotFound, err)
		return
	}
	ticket, err := cfg.DB.GetTicketById(ctx, attachment.TicketID)
	if err != nil {
		cfg.respondNotFoundOrInternal(w, r, msgAttachmentNotFound, err)
		return
	}
	if !ticketVisible(user, ticket) {
		cfg.respondWithError(w, r, http.StatusNotFound, msgAttachmentNotFound, sql.ErrNoRows)
		return
	}

	key, err := blob.ObjectKey(attachment.FileUrl)
	if err != nil {
		cfg.respondWithError(w, r, http.StatusBadRequest, "Invalid attachment path", err)
		return
	}

	rc, err := cfg.blobStore().Open(ctx, key)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			cfg.respondWithError(w, r, http.StatusNotFound, "Attachment file missing", err)
			return
		}
		cfg.respondWithError(w, r, http.StatusInternalServerError, "Couldn't open attachment", err)
		return
	}
	defer rc.Close()

	contentType, disposition := attachmentServeType(attachment.MimeType)
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Disposition", contentDisposition(disposition, attachment.FileName))
	if attachment.SizeBytes > 0 {
		w.Header().Set("Content-Length", strconv.FormatInt(attachment.SizeBytes, 10))
	}
	_, _ = io.Copy(w, rc)
}

const msgAttachmentNotFound = "Couldn't find attachment"

// inlineImageTypes are the types an upload may have (see
// handlerAttachmentsCreate); only these are served inline.
var inlineImageTypes = map[string]bool{"image/jpeg": true, "image/png": true, "image/webp": true}

// attachmentServeType returns the Content-Type and disposition type for a
// stored MIME type. Anything but an allowed image (legacy rows) is served as
// an opaque download.
func attachmentServeType(stored string) (contentType, disposition string) {
	if inlineImageTypes[stored] {
		return stored, "inline"
	}
	return "application/octet-stream", "attachment"
}

// contentDisposition builds the header with mime.FormatMediaType, which
// quotes or RFC 2231-encodes the file name (quotes, non-ASCII, CR/LF). The
// name is reduced to its last path segment without control characters.
func contentDisposition(disposition, fileName string) string {
	name := fileName
	if i := strings.LastIndexAny(name, `/\`); i >= 0 {
		name = name[i+1:]
	}
	name = strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, name))
	if name == "" || name == "." || name == ".." {
		return disposition
	}
	if v := mime.FormatMediaType(disposition, map[string]string{"filename": name}); v != "" {
		return v
	}
	return disposition
}

func safeUploadPath(fileURL string) (string, error) {
	return blob.NewDirStore(blob.DefaultDir).Abs(fileURL)
}
