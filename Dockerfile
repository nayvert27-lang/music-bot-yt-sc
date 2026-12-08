# ---------- сборка ----------
FROM golang:1.26-alpine AS builder

WORKDIR /src

RUN apk add --no-cache git ca-certificates

COPY go.mod go.sum ./
RUN go mod download

COPY . .

RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/bot ./cmd/bot

# ---------- запуск ----------
FROM alpine:3.20

RUN apk add --no-cache \
        ca-certificates \
        python3 \
        py3-pip \
        ffmpeg \
        curl \
    && curl -L https://github.com/yt-dlp/yt-dlp/releases/latest/download/yt-dlp \
        -o /usr/local/bin/yt-dlp \
    && chmod +x /usr/local/bin/yt-dlp \
    && yt-dlp --version

WORKDIR /app

COPY --from=builder /out/bot /app/bot
COPY migrations /app/migrations

RUN mkdir -p /tmp/music_bot

ENTRYPOINT ["/app/bot"]