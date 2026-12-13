SHELL := /bin/bash
BIN   := bin/hackbot
PKGS  := ./...

.PHONY: build run web test test-unit vet fmt tidy migrate smoke seed clean bridge bridge-stop ui-smoke backup tools

# Build the Next.js static export and embed it into the Go binary.
web:
	cd web && (test -d node_modules || npm ci) && npm run build

build: web
	go build -trimpath -ldflags "-s -w" -o $(BIN) ./cmd/hackbot

run:
	go run ./cmd/hackbot

test:
	@test -f web/out/index.html || $(MAKE) web
	go test $(PKGS)

test-unit:
	@test -f web/out/index.html || $(MAKE) web
	go test -short $(PKGS)

vet:
	go vet $(PKGS)

fmt:
	gofmt -l -w .

tidy:
	go mod tidy

# Apply migrations against HACKBOT_DATABASE_URL (server also does this at boot).
migrate: build
	./$(BIN) -migrate-only

# End-to-end smoke against a running server. Needs HACKBOT_BASE_URL + creds.
smoke:
	./scripts/smoke.sh

bridge:
	./scripts/browser-bridge.sh start

bridge-stop:
	./scripts/browser-bridge.sh stop

ui-smoke:
	cd browser-bridge && node ui_smoke.mjs

backup:
	./scripts/backup.sh

tools:
	./scripts/install-go-tools.sh

# Seed the labelled DEMO - engagement (requires HACKBOT_DATABASE_URL + migrations).
seed:
	./scripts/seed_demo.sh

clean:
	rm -rf bin dist .cache/tmp
