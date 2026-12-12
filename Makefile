COMPOSE := docker compose -f compose.yaml -f compose.local.yaml
PROD_COMPOSE := docker compose -f compose.yaml -f compose.prod.yaml
OSU_APP ?= $(HOME)/Applications/Sikarugir/osu-stable.app
OSU_PLIST := $(OSU_APP)/Contents/Info.plist
OSU_DIR := $(OSU_APP)/Contents/SharedSupport/prefix/drive_c/users/Sikarugir/AppData/Local/osu!
DEV_DOMAIN ?= bonsai.test
PROD_DOMAIN ?= cactus.foundation

.PHONY: help up down logs ps prod-up prod-down prod-logs prod-ps dev official client-local client-prod client-official client-status generate lint test recalc

help: ## Show available targets
	@awk 'BEGIN {FS = ":.*## "} /^[a-zA-Z0-9_-]+:.*## / {printf "  %-18s %s\n", $$1, $$2}' $(MAKEFILE_LIST)

up: ## Build and start local bonsai server (Colima HTTPS)
	@test -s deploy/.tls/server-key.pem && openssl x509 -in deploy/.tls/server.pem -checkend 0 -noout >/dev/null || { echo 'Run sh deploy/local-cert.sh first' >&2; exit 1; }
	$(COMPOSE) up -d --build --wait

down: ## Stop local bonsai server containers
	$(COMPOSE) down

logs: ## Tail bancho and osu service logs
	$(COMPOSE) logs -f bancho osu

ps: ## Show container status
	$(COMPOSE) ps

prod-up: ## Build and start production (Cloudflare Tunnel, needs .env)
	$(PROD_COMPOSE) up -d --build --wait

prod-down: ## Stop production containers
	$(PROD_COMPOSE) down

prod-logs: ## Tail production bancho, osu and cloudflared logs
	$(PROD_COMPOSE) logs -f bancho osu cloudflared

prod-ps: ## Show production container status
	$(PROD_COMPOSE) ps

dev: up client-local ## Start local server and point osu-stable.app to bonsai

official: client-official ## Point osu-stable.app back to official Bancho

client-local: ## Set osu-stable.app Program Flags to -devserver $(DEV_DOMAIN)
	@test -f "$(OSU_PLIST)" || { echo "Info.plist not found: $(OSU_PLIST)" >&2; exit 1; }
	/usr/libexec/PlistBuddy -c "Set ':Program Flags' '-devserver $(DEV_DOMAIN)'" "$(OSU_PLIST)"
	plutil -lint "$(OSU_PLIST)" >/dev/null
	rm -f "$(OSU_DIR)/.require_update"
	@$(MAKE) --no-print-directory client-status

client-prod: ## Set osu-stable.app Program Flags to -devserver $(PROD_DOMAIN)
	@test -f "$(OSU_PLIST)" || { echo "Info.plist not found: $(OSU_PLIST)" >&2; exit 1; }
	/usr/libexec/PlistBuddy -c "Set ':Program Flags' '-devserver $(PROD_DOMAIN)'" "$(OSU_PLIST)"
	plutil -lint "$(OSU_PLIST)" >/dev/null
	rm -f "$(OSU_DIR)/.require_update"
	@$(MAKE) --no-print-directory client-status

client-official: ## Clear osu-stable.app Program Flags to connect to official Bancho
	@test -f "$(OSU_PLIST)" || { echo "Info.plist not found: $(OSU_PLIST)" >&2; exit 1; }
	/usr/libexec/PlistBuddy -c "Set ':Program Flags' ''" "$(OSU_PLIST)"
	plutil -lint "$(OSU_PLIST)" >/dev/null
	@$(MAKE) --no-print-directory client-status

client-status: ## Show current osu-stable.app server target
	@test -f "$(OSU_PLIST)" || { echo "Info.plist not found: $(OSU_PLIST)" >&2; exit 1; }
	@flags=$$(/usr/libexec/PlistBuddy -c "Print ':Program Flags'" "$(OSU_PLIST)"); \
	if [ -z "$$flags" ]; then \
		echo "osu-stable.app -> official (Program Flags: empty)"; \
	else \
		echo "osu-stable.app -> devserver (Program Flags: $$flags)"; \
	fi

generate: ## Regenerate OpenAPI (Go and web) and sqlc code
	go generate ./...
	pnpm --dir web generate

lint: ## Run golangci-lint
	CGO_ENABLED=0 go tool golangci-lint run ./...

test: ## Run Go unit tests with race detector
	go test -race ./...

recalc: ## Recalculate stored pp and user stats (ARGS="-dry-run -only-zero -user-id N -mode N -workers N")
	$(COMPOSE) run --rm --build recalc $(ARGS)
