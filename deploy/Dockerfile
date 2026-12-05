# syntax=docker/dockerfile:1

# ── UI build ──────────────────────────────────────────────────────────────────
FROM node:22-alpine AS ui
WORKDIR /ui
COPY web/package.json web/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY web/ ./
RUN npm run build

# ── Go build (embeds the static UI) ───────────────────────────────────────────
FROM golang:1.26-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=ui /ui/out ./web/out
ARG VERSION=docker
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath \
    -ldflags "-s -w -X github.com/dhinesh2411/hackbot/internal/httpapi.Version=${VERSION}" \
    -o /out/hackbot ./cmd/hackbot \
 && CGO_ENABLED=0 GOOS=linux go build -trimpath -o /out/hackbot-mcp-echo ./cmd/mcp-echo

# ── runtime ───────────────────────────────────────────────────────────────────
# Debian slim gives opencode a glibc + bash runtime; compose bind-mounts the
# host binary and its native auth/data directories (see deploy/docker-compose.yml).
FROM debian:bookworm-slim
RUN apt-get update \
 && apt-get install -y --no-install-recommends ca-certificates bash \
 && rm -rf /var/lib/apt/lists/* \
 && useradd --uid 1000 --create-home --shell /bin/bash hackbot \
 && mkdir -p /home/hackbot/.local/share /home/hackbot/.local/state /home/hackbot/.config /home/hackbot/.cache \
 && chown -R hackbot:hackbot /home/hackbot
COPY --from=build /out/hackbot /usr/local/bin/hackbot
COPY --from=build /out/hackbot-mcp-echo /usr/local/bin/hackbot-mcp-echo
ENV HOME=/home/hackbot
USER hackbot
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/hackbot"]
