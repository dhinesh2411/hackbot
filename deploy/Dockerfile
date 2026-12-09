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
# nikto/seclists are not packaged in Debian bookworm (Kali-only), so both are
# fetched at build time from pinned upstream snapshots (sha256-verified below).
RUN apt-get update \
 && apt-get install -y --no-install-recommends ca-certificates bash curl jq git \
      python3 python3-pip sqlmap whatweb ffuf gobuster \
      perl libio-socket-ssl-perl libnet-ssleay-perl \
 && rm -rf /var/lib/apt/lists/* \
 && mkdir -p /usr/share/seclists/Discovery/Web-Content \
 && curl -fsSL -o /usr/share/seclists/Discovery/Web-Content/common.txt \
      https://raw.githubusercontent.com/danielmiessler/SecLists/master/Discovery/Web-Content/common.txt \
 && curl -fsSL -o /usr/share/seclists/Discovery/Web-Content/raft-small-words.txt \
      https://raw.githubusercontent.com/danielmiessler/SecLists/master/Discovery/Web-Content/raft-small-words.txt \
 && echo '47fb86ca6fb3f97e5491161581900d6d99851fb16764eacddf16aa85617c956a  /usr/share/seclists/Discovery/Web-Content/common.txt' | sha256sum -c - \
 && echo '1aadf7dafde5ca68f5e5160c9206f7be6f6fc701775cdea30ba01bbb6d8db8ad  /usr/share/seclists/Discovery/Web-Content/raft-small-words.txt' | sha256sum -c - \
 && curl -fsSL -o /tmp/nikto.tar.gz https://github.com/sullo/nikto/archive/refs/tags/2.5.0.tar.gz \
 && echo 'fb0dc4b2bc92cb31f8069f64ea4d47295bcd11067a7184da955743de7d97709d  /tmp/nikto.tar.gz' | sha256sum -c - \
 && mkdir -p /opt/nikto \
 && tar -xzf /tmp/nikto.tar.gz -C /opt/nikto --strip-components=1 \
 && ln -s /opt/nikto/program/nikto.pl /usr/local/bin/nikto \
 && rm -f /tmp/nikto.tar.gz \
 && useradd --uid 1000 --create-home --shell /bin/bash hackbot \
 && mkdir -p /home/hackbot/.local/share /home/hackbot/.local/state /home/hackbot/.config /home/hackbot/.cache \
 && chown -R hackbot:hackbot /home/hackbot
COPY --from=build /out/hackbot /usr/local/bin/hackbot
COPY --from=build /out/hackbot-mcp-echo /usr/local/bin/hackbot-mcp-echo
ENV HOME=/home/hackbot
USER hackbot
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/hackbot"]
