GO ?= go
NPM ?= npm
PYTHON ?= python3
BIN ?= grader

.PHONY: build desktop run-desktop ui ui-deps run dev test vet check docs-check

# Build the web UI, then embed it in a single Go binary.
build: ui
	GRADER_WEB_BUILT=1 ./scripts/build-service.sh native "$(BIN)" "$(BUILD_RECORD)"

desktop: ui
	GRADER_WEB_BUILT=1 ./scripts/build-desktop.sh

run-desktop: desktop
	open "$${APP_OUT:-$(CURDIR)/dist/AI Grader.app}"

ui: ui-deps
	cd web && $(NPM) run build

ui-deps:
	@if [ ! -d web/node_modules ]; then cd web && $(NPM) ci; fi

run: build
	./$(BIN) $(ARGS)

# Both the frontend and the JSON API use the Go listener's loopback origin.
dev: ui-deps
	@cd web && $(NPM) run dev & watcher=$$!; \
	trap 'kill "$$watcher" 2>/dev/null || true' EXIT INT TERM; \
	$(GO) run . --dev-ui --no-open $(ARGS)

test:
	$(GO) test ./...

vet:
	$(GO) vet ./...

check: test vet

docs-check:
	$(PYTHON) scripts/upload_docs.py --dry-run
