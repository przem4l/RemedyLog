package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/przem4l/remedylog/internal/database"
)

func (cfg *apiConfig) handlerAttachmentsCreate(w http.ResponseWriter, r *http.Request, user database.User) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	ticketID, ok := cfg.parseUUIDParam(w, r, "id", "Invalid ticket ID")
	if !ok {
		return
	}

	ticket, err := cfg.DB.GetTicketById(ctx, ticketID)
	if err != nil {
		cfg.respondWithError(w, r, http.StatusNotFound, "Couldn't find ticket", err)
		return
	}

	if !hasTicketAccess(user, ticket) {
		cfg.respondWithError(w, r, http.StatusForbidden, "You don't have access to this ticket", nil)
		return
	}

	limitStr, err := cfg.DB.GetGlobalSetting(ctx, "MAX_UPLOAD_SIZE_BYTES")
	if err != nil {
		limitStr = "5242880"
	}
	maxBytes, err := strconv.ParseInt(limitStr, 10, 64)
	if err != nil {
		maxBytes = 5242880
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxBytes)

	err = r.ParseMultipartForm(10 << 20)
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

	err = os.MkdirAll("./uploads", 0750)
	if err != nil {
		cfg.respondWithError(w, r, http.StatusInternalServerError, "Error creating upload directory", err)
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
	newFileName := uuid.New().String() + ext

	filePath := filepath.Clean(filepath.Join(".", "uploads", newFileName))
	dst, err := os.Create(filePath)
	if err != nil {
		cfg.respondWithError(w, r, http.StatusInternalServerError, "Error creating local file", err)
		return
	}
	defer dst.Close()

	if _, err := io.Copy(dst, file); err != nil {
		cfg.respondWithError(w, r, http.StatusInternalServerError, "Error saving file", err)
		return
	}

	fileURL := "/uploads/" + newFileName
	attachment, err := cfg.DB.CreateAttachment(ctx, database.CreateAttachmentParams{
		TicketID:  ticketID,
		UserID:    user.ID,
		FileName:  header.Filename,
		FileUrl:   fileURL,
		MimeType:  fileType,
		SizeBytes: header.Size,
	})
	if err != nil {
		cfg.respondWithError(w, r, http.StatusInternalServerError, "Couldn't save attachment to database", err)
		return
	}

	_, errAudit := cfg.DB.CreateAuditLog(ctx, database.CreateAuditLogParams{
		TicketID: ticketID,
		UserID:   user.ID,
		Action:   "ATTACHMENT_ADDED",
	})
	if errAudit != nil {
		cfg.Logger.Warn("Failed to create audit log", "error", errAudit, "ticket_id", ticketID, "action", "ATTACHMENT_ADDED")
	}

	attachment.FileUrl = "/api/attachments/" + attachment.ID.String() + "/file"
	cfg.respondWithJSON(w, http.StatusCreated, attachment)
}

func (cfg *apiConfig) handlerAttachmentsGet(w http.ResponseWriter, r *http.Request, user database.User) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	ticketID, ok := cfg.parseUUIDParam(w, r, "id", "Invalid ticket ID")
	if !ok {
		return
	}

	ticket, err := cfg.DB.GetTicketById(ctx, ticketID)
	if err != nil {
		cfg.respondWithError(w, r, http.StatusNotFound, "Couldn't find ticket", err)
		return
	}

	if !hasTicketAccess(user, ticket) {
		cfg.respondWithError(w, r, http.StatusForbidden, "You don't have access to this ticket", nil)
		return
	}

	attachments, err := cfg.DB.GetAttachmentsForTicket(ctx, ticketID)
	if err != nil {
		cfg.respondWithError(w, r, http.StatusInternalServerError, "Couldn't fetch attachments", err)
		return
	}

	for i := range attachments {
		attachments[i].FileUrl = "/api/attachments/" + attachments[i].ID.String() + "/file"
	}
	cfg.respondWithJSON(w, http.StatusOK, attachments)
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
		cfg.respondWithError(w, r, http.StatusNotFound, "Couldn't find attachment", err)
		return
	}

	ticket, err := cfg.DB.GetTicketById(ctx, attachment.TicketID)
	if err != nil {
		cfg.respondWithError(w, r, http.StatusNotFound, "Couldn't find ticket", err)
		return
	}

	if !hasTicketAccess(user, ticket) {
		cfg.respondWithError(w, r, http.StatusForbidden, "You don't have access to this attachment", nil)
		return
	}

	diskPath, err := safeUploadPath(attachment.FileUrl)
	if err != nil {
		cfg.respondWithError(w, r, http.StatusBadRequest, "Invalid attachment path", err)
		return
	}

	if _, err := os.Stat(diskPath); err != nil {
		cfg.respondWithError(w, r, http.StatusNotFound, "Attachment file missing", err)
		return
	}

	if attachment.MimeType != "" {
		w.Header().Set("Content-Type", attachment.MimeType)
	}
	w.Header().Set("Content-Disposition", fmt.Sprintf("inline; filename=%q", attachment.FileName))
	http.ServeFile(w, r, diskPath)
}

func safeUploadPath(fileURL string) (string, error) {
	name := strings.TrimPrefix(fileURL, "/uploads/")
	name = filepath.Base(name)
	if name == "." || name == string(filepath.Separator) || name == "" {
		return "", errors.New("empty filename")
	}
	full := filepath.Clean(filepath.Join(".", "uploads", name))
	root := filepath.Clean("./uploads")
	if full != root && !strings.HasPrefix(full, root+string(os.PathSeparator)) {
		return "", errors.New("path escapes uploads directory")
	}
	return full, nil
}
