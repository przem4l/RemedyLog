FROM golang:1.26-alpine AS builder
WORKDIR /app

COPY go.mod go.sum ./
RUN go mod download

COPY . .

ARG GIT_SHA=unknown
ARG BUILD_TIME=unknown

RUN chmod +x ./scripts/buildprod.sh && ./scripts/buildprod.sh

FROM alpine:latest

RUN apk add --no-cache ca-certificates wget
WORKDIR /app

COPY --from=builder /api /api

EXPOSE 8080

HEALTHCHECK CMD wget --no-verbose --tries=1 --spider http://localhost:8080/api/healthz || exit 1

CMD ["/api"]