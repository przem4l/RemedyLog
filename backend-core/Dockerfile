FROM golang:1.26-alpine AS builder
WORKDIR /app

RUN go install github.com/pressly/goose/v3/cmd/goose@latest

COPY go.mod go.sum ./
RUN go mod download

COPY . .

ARG GIT_SHA=unknown
ARG BUILD_TIME=unknown

RUN chmod +x ./scripts/buildprod.sh && ./scripts/buildprod.sh

FROM alpine:latest

RUN apk add --no-cache ca-certificates wget tzdata
WORKDIR /app

COPY --from=builder /go/bin/goose /usr/local/bin/goose
COPY --from=builder /api /api
COPY --from=builder /app/sql/schema /app/sql/schema

EXPOSE 8080

HEALTHCHECK CMD wget --no-verbose --tries=1 --spider http://localhost:8080/api/healthz || exit 1

CMD ["/api"]