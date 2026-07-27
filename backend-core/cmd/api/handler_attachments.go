package main

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"

	"github.com/google/uuid"
	"github.com/przem4l/remedylog/internal/database"
)

func (cfg *apiConfig) handlerAttachmentsCreate(w http.ResponseWriter, r *http.Request, user database.User) {
	ticketID, ok := cfg.parseUUIDParam(w, r, "id", "Invalid ticket ID")
	if !ok {
		return
	}

	ticket, err := cfg.DB.GetTicketById(r.Context(), ticketID)
	if err != nil {
		cfg.respondWithError(w, r, http.StatusNotFound, "Couldn't find ticket", err)
		return
	}

	if !hasTicketAccess(user, ticket) {
		cfg.respondWithError(w, r, http.StatusForbidden, "You don't have access to this ticket", nil)
		return
	}

	limitStr, err := cfg.DB.GetGlobalSetting(r.Context(), "MAX_UPLOAD_SIZE_BYTES")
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
	attachment, err := cfg.DB.CreateAttachment(r.Context(), database.CreateAttachmentParams{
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

	_, errAudit := cfg.DB.CreateAuditLog(r.Context(), database.CreateAuditLogParams{
		TicketID: ticketID,
		UserID:   user.ID,
		Action:   "ATTACHMENT_ADDED",
	})
	if errAudit != nil {
		cfg.Logger.Warn("Failed to create audit log", "error", errAudit, "ticket_id", ticketID, "action", "ATTACHMENT_ADDED")
	}

	cfg.respondWithJSON(w, http.StatusCreated, attachment)
}

func (cfg *apiConfig) handlerAttachmentsGet(w http.ResponseWriter, r *http.Request, user database.User) {
	ticketID, ok := cfg.parseUUIDParam(w, r, "id", "Invalid ticket ID")
	if !ok {
		return
	}

	ticket, err := cfg.DB.GetTicketById(r.Context(), ticketID)
	if err != nil {
		cfg.respondWithError(w, r, http.StatusNotFound, "Couldn't find ticket", err)
		return
	}

	if !hasTicketAccess(user, ticket) {
		cfg.respondWithError(w, r, http.StatusForbidden, "You don't have access to this ticket", nil)
		return
	}

	attachments, err := cfg.DB.GetAttachmentsForTicket(r.Context(), ticketID)
	if err != nil {
		cfg.respondWithError(w, r, http.StatusInternalServerError, "Couldn't fetch attachments", err)
		return
	}

	cfg.respondWithJSON(w, http.StatusOK, attachments)
}
