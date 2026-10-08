package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"time"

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

	r.Body = http.MaxBytesReader(w, r.Body, maxBytes)

	err := r.ParseMultipartForm(10 << 20)
	if err != nil {
		cfg.respondWithError(w, r, http.StatusBadRequest, fmt.Sprintf("File too large or malformed. Max size is %d bytes", maxBytes), err)
		return
	}

	file, header, err := r.FormFile("attachment")
	if err != nil {
		cfg.respondWithError(w, r, http.StatusBadRequest, "Couldn't read attachment field", err)
		return
	}
	defer file.Close()

	if header.Size > maxBytes {
		cfg.respondWithError(w, r, http.StatusBadRequest, fmt.Sprintf("File too large. Max size is %d bytes", maxBytes), nil)
		return
	}

	buff := make([]byte, 512)
	_, err = file.Read(buff)
	if err != nil && !errors.Is(err, io.EOF) {
		cfg.respondWithError(w, r, http.StatusInternalServerError, "Error reading file", err)
		return
	}

	fileType := http.DetectContentType(buff)
	if fileType != "image/jpeg" && fileType != "image/png" && fileType != "image/webp" {
		cfg.respondWithError(w, r, http.StatusUnsupportedMediaType, "Only JPEG, PNG and WEBP images are allowed", nil)
		return
	}

	_, err = file.Seek(0, io.SeekStart)
	if err != nil {
		cfg.respondWithError(w, r, http.StatusInternalServerError, "Error seeking file", err)
		return
	}

	var ext string
	switch fileType {
	case "image/jpeg":
		ext = ".jpg"
	case "image/png":
		ext = ".png"
	case "image/webp":
		ext = ".webp"
	default:
		cfg.respondWithError(w, r, http.StatusUnsupportedMediaType, "Unsupported file type", nil)
		return
	}
	key := uuid.New().String() + ext

	if err := cfg.blobStore().Put(ctx, key, file); err != nil {
		cfg.respondWithError(w, r, http.StatusInternalServerError, "Error saving file", err)
		return
	}
	persisted := false
	defer func() {
		if !persisted {
			_ = cfg.blobStore().Delete(ctx, key)
		}
	}()

	attachment, err := cfg.DB.CreateAttachment(ctx, database.CreateAttachmentParams{
		TicketID:  ticketID,
		UserID:    user.ID,
		FileName:  header.Filename,
		FileUrl:   blob.FileURL(key),
		MimeType:  fileType,
		SizeBytes: header.Size,
	})
	if err != nil {
		cfg.respondWithError(w, r, http.StatusInternalServerError, "Couldn't save attachment to database", err)
		return
	}
	persisted = true

	cfg.audit(ctx, ticketID, user.ID, "ATTACHMENT_ADDED")

	cfg.respondWithJSON(w, http.StatusCreated, databaseAttachmentToAttachment(attachment))
}

func (cfg *apiConfig) uploadSizeLimit(w http.ResponseWriter, r *http.Request, ctx context.Context) (int64, bool) {
	limitStr, err := cfg.DB.GetGlobalSetting(ctx, "MAX_UPLOAD_SIZE_BYTES")
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			cfg.respondWithError(w, r, http.StatusInternalServerError, "Upload size limit is not configured", err)
			return 0, false
		}
		cfg.respondWithError(w, r, http.StatusInternalServerError, "Couldn't load upload size limit", err)
		return 0, false
	}
	maxBytes, err := strconv.ParseInt(limitStr, 10, 64)
	if err != nil || maxBytes <= 0 {
		cfg.respondWithError(w, r, http.StatusInternalServerError, "Upload size limit is invalid", err)
		return 0, false
	}
	return maxBytes, true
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

	attachment, err := cfg.DB.GetAttachmentById(ctx, attachmentID)
	if err != nil {
		cfg.respondNotFoundOrInternal(w, r, "Couldn't find attachment", err)
		return
	}

	if _, ok := cfg.loadTicketWithAccess(w, r, ctx, user, attachment.TicketID); !ok {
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

	if attachment.MimeType != "" {
		w.Header().Set("Content-Type", attachment.MimeType)
	}
	w.Header().Set("Content-Disposition", fmt.Sprintf("inline; filename=%q", attachment.FileName))
	if attachment.SizeBytes > 0 {
		w.Header().Set("Content-Length", strconv.FormatInt(attachment.SizeBytes, 10))
	}
	_, _ = io.Copy(w, rc)
}

func safeUploadPath(fileURL string) (string, error) {
	return blob.NewDirStore(blob.DefaultDir).Abs(fileURL)
}
