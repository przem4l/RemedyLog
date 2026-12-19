# Base images are pinned by multi-arch index digest. Bump the Go tag together
# with the go.mod toolchain line: the golang image sets GOTOOLCHAIN=local, so
# it builds only with the Go release it ships.
FROM golang:1.27.5-alpine3.25@sha256:116c17d8c68fa18fe4d06e6701246279c4640780f2b45d91282fa33b3bc8e3b1 AS builder
WORKDIR /app

# Set by BuildKit for the platform being built (empty with the legacy
# builder; buildprod.sh then builds for linux and the builder's own GOARCH).
ARG TARGETOS
ARG TARGETARCH

# goose runs the migrations (Compose migrate service, k8s migrate Job). The
# no_* tags drop every driver except postgres. DL3062 is a false positive:
# the package is pinned (@v3.30.2) on a continuation line hadolint skips.
# hadolint ignore=DL3062
RUN CGO_ENABLED=0 go install -trimpath \
	-tags 'no_clickhouse no_libsql no_mssql no_mysql no_sqlite3 no_vertica no_ydb' \
	-ldflags '-s -w' \
	github.com/pressly/goose/v3/cmd/goose@v3.30.2

COPY go.mod go.sum ./
RUN go mod download

COPY . .

ARG GIT_SHA=unknown
ARG BUILD_TIME=unknown

RUN sh ./scripts/buildprod.sh

FROM alpine:3.25@sha256:69447917796609cfd4bc55d0e4989e311549510ca3c5ee4eb768e25dce5f78bc

# busybox wget (part of alpine) serves the healthcheck.
# Temporary: CVE-2026-124747. The pinned alpine:3.25 digest (and the newest
# 3.25.1 one) still ships busybox, busybox-binsh and ssl_client 1.38.0-r9;
# the fix is r12 or later in the Alpine 3.25 index. Only these three
# packages are upgraded. Remove the upgrade once a re-pinned base digest
# ships the fix (check with apk list -I in the base image).
RUN apk upgrade --no-cache busybox busybox-binsh ssl_client \
	&& apk add --no-cache ca-certificates tzdata \
	&& addgroup -g 1000 app \
	&& adduser -D -u 1000 -G app app

WORKDIR /app

# Binaries and migrations stay root-owned and read-only for the app user.
# Only ./uploads (the default local attachment store, relative to WORKDIR)
# belongs to app.
COPY --from=builder /go/bin/goose /usr/local/bin/goose
COPY --from=builder /api /api
COPY --from=builder /app/sql/schema /app/sql/schema

RUN install -d -o app -g app -m 0750 /app/uploads

USER app

EXPOSE 8080

# Shell form on purpose (DL3025): "|| exit 1" maps any wget failure to the
# unhealthy status 1, since Docker reserves exit code 2.
# hadolint ignore=DL3025
HEALTHCHECK CMD wget -q -T 3 --spider http://127.0.0.1:8080/api/healthz || exit 1

CMD ["/api"]
