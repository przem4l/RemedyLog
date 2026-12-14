package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/przem4l/remedylog/internal/requestid"
)

type contextKey string

const logContextKey contextKey = "log_context"

type LogContext struct {
	UserID   uuid.UUID
	Username string
	Error    error
}

type responseWriterWrapper struct {
	http.ResponseWriter
	statusCode   int
	bytesWritten int
}

func (w *responseWriterWrapper) Write(p []byte) (int, error) {
	if w.statusCode == 0 {
		w.statusCode = http.StatusOK
	}
	n, err := w.ResponseWriter.Write(p)
	w.bytesWritten += n
	return n, err
}

func (w *responseWriterWrapper) WriteHeader(statusCode int) {
	w.statusCode = statusCode
	w.ResponseWriter.WriteHeader(statusCode)
}

type spyReadCloser struct {
	io.ReadCloser
	bytesRead int
}

func (s *spyReadCloser) Read(p []byte) (int, error) {
	n, err := s.ReadCloser.Read(p)
	s.bytesRead += n
	return n, err
}

func redactIP(address string) string {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		host = address
	}

	ip := net.ParseIP(host)
	if ip == nil {
		return host
	}

	ipv4 := ip.To4()
	if ipv4 == nil {
		return host
	}

	return fmt.Sprintf("%d.%d.%d.x", ipv4[0], ipv4[1], ipv4[2])
}

// middlewareLogger logs one line per request. client_ip is the client as
// resolved through proxies (see trustedProxies.clientAddr), redacted.
func middlewareLogger(logger *slog.Logger, proxies trustedProxies, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()

		logCtx := &LogContext{}
		ctx := r.Context()
		ctx = context.WithValue(ctx, logContextKey, logCtx)
		r = r.WithContext(ctx)

		reqSpy := &spyReadCloser{
			ReadCloser: r.Body,
		}
		r.Body = reqSpy

		var wrapper *responseWriterWrapper
		if existing, ok := w.(*responseWriterWrapper); ok {
			wrapper = existing
			next.ServeHTTP(w, r)
		} else {
			wrapper = &responseWriterWrapper{
				ResponseWriter: w,
				statusCode:     http.StatusOK,
			}
			next.ServeHTTP(wrapper, r)
		}

		args := []any{
			"method", r.Method,
			"path", r.URL.Path,
			"response_status", wrapper.statusCode,
			"duration", time.Since(start),
			"client_ip", redactIP(proxies.clientIP(r)),
			"request_body_bytes", reqSpy.bytesRead,
			"response_body_bytes", wrapper.bytesWritten,
			"request_id", requestid.FromContext(r.Context()),
			"user_agent", r.UserAgent(),
			"content_type", r.Header.Get("Content-Type"),
		}

		if logCtx.Username != "" {
			args = append(args, "username", logCtx.Username)
		}
		if logCtx.UserID != uuid.Nil {
			args = append(args, "user_id", logCtx.UserID.String())
		}
		if logCtx.Error != nil {
			args = append(args, "error", logCtx.Error.Error())
		}

		if wrapper.statusCode >= 500 {
			logger.Error("Server error processing request", args...)
		} else if wrapper.statusCode >= 400 {
			logger.Debug("Client error processing request", args...)
		} else {
			logger.Info("Served request", args...)
		}
	})
}

func middlewareRequestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reqID := r.Header.Get(requestid.Header)
		if reqID == "" {
			reqID = uuid.New().String()
		}
		r.Header.Set(requestid.Header, reqID)
		w.Header().Set(requestid.Header, reqID)
		next.ServeHTTP(w, r.WithContext(requestid.WithContext(r.Context(), reqID)))
	})
}
