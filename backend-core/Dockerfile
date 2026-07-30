FROM golang:1.26-alpine AS builder
WORKDIR /app

COPY go.mod go.sum ./
RUN go mod download

COPY . .

ARG GIT_SHA=unknown
ARG BUILD_TIME=unknown

RUN CGO_ENABLED=0 GOOS=linux go build -ldflags "-X github.com/przem4l/remedylog/internal/build.GitSHA=$GIT_SHA -X github.com/przem4l/remedylog/internal/build.BuildTime=$BUILD_TIME" -o /api ./cmd/api

FROM alpine:latest

RUN apk add --no-cache ca-certificates wget
WORKDIR /app

COPY --from=builder /api /api

EXPOSE 8080

HEALTHCHECK CMD wget --no-verbose --tries=1 --spider http://localhost:8080/api/healthz || exit 1

CMD ["/api"]