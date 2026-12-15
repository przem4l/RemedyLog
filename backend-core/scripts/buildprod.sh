#!/bin/sh
set -eu

# Build the API without CGO for the image's target platform. TARGETOS and
# TARGETARCH come from BuildKit; when they are empty (legacy builder, host
# run) the binary is linux for the architecture of the go running this
# script. GIT_SHA and BUILD_TIME are stamped into internal/build.
pkg=github.com/przem4l/remedylog/internal/build
CGO_ENABLED=0 GOOS="${TARGETOS:-linux}" GOARCH="${TARGETARCH:-$(go env GOARCH)}" \
	go build -trimpath \
	-ldflags "-s -w -X $pkg.GitSHA=${GIT_SHA:-unknown} -X $pkg.BuildTime=${BUILD_TIME:-unknown}" \
	-o /api ./cmd/api
