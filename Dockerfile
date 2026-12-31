# syntax=docker/dockerfile:1

# --- Stage 1: Build all 3 static Go binaries ---
FROM golang:1.26-alpine AS builder
WORKDIR /src

RUN apk add --no-cache ca-certificates tzdata

COPY go.mod go.sum ./
RUN go mod download

COPY . .

ENV CGO_ENABLED=0 GOOS=linux
RUN go build -trimpath -ldflags="-s -w" -o /out/server ./cmd/server \
 && go build -trimpath -ldflags="-s -w" -o /out/photo-worker ./cmd/photo-worker \
 && go build -trimpath -ldflags="-s -w" -o /out/pdf-worker ./cmd/pdf-worker

# --- Stage 2: Minimal non-root runtime ---
FROM alpine:3.21
WORKDIR /app

RUN apk add --no-cache ca-certificates tzdata wget \
 && addgroup -S bsip && adduser -S -G bsip bsip \
 && mkdir -p /app/public/uploads/user /app/public/uploads/banner /app/public/uploads/bukti \
             /app/writable/pending_photos /app/writable/exports \
 && chown -R bsip:bsip /app

COPY --from=builder /out/server /usr/local/bin/server
COPY --from=builder /out/photo-worker /usr/local/bin/photo-worker
COPY --from=builder /out/pdf-worker /usr/local/bin/pdf-worker
COPY --chown=bsip:bsip public/assets /app/public/assets

ENV TZ=Asia/Jakarta \
    GIN_MODE=release \
    ETOS_ENV=production \
    PORT=8080 \
    PUBLIC_ASSETS_DIR=/app/public/assets \
    PUBLIC_UPLOADS_DIR=/app/public/uploads \
    WRITABLE_DIR=/app/writable

USER bsip
EXPOSE 8080

HEALTHCHECK --interval=15s --timeout=3s --start-period=10s --retries=3 \
  CMD wget -qO- http://127.0.0.1:${PORT}/healthz || exit 1

ENTRYPOINT ["/usr/local/bin/server"]
