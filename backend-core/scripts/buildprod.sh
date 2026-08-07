#!/bin/bash

# Kompilacja aplikacji dla architektury docelowej kontenera (Linux AMD64) bez CGO
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -ldflags "-X github.com/przem4l/remedylog/internal/build.GitSHA=$GIT_SHA -X github.com/przem4l/remedylog/internal/build.BuildTime=$BUILD_TIME" -o /api ./cmd/api
