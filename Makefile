GO ?= go
NPM ?= npm
PYTHON ?= python3
BIN ?= grader

.PHONY: build desktop ui ui-deps run dev test vet check docs-check

# Build the web UI, then embed it in a single Go binary.
build: ui
	./scripts/build-service.sh native "$(BIN)" "$(BUILD_RECORD)"

desktop: ui
	./scripts/build-desktop.sh

ui: ui-deps
	cd ui && $(NPM) run build
	touch ui/dist/.gitkeep

ui-deps:
	@if [ ! -d ui/node_modules ]; then cd ui && $(NPM) ci; fi

run: build
	./$(BIN) $(ARGS)

# Both the frontend and the JSON API use the Go listener's loopback origin.
dev: ui-deps
	@cd ui && $(NPM) run dev & watcher=$$!; \
	trap 'kill "$$watcher" 2>/dev/null || true' EXIT INT TERM; \
	$(GO) run . --dev-ui --no-open $(ARGS)

test:
	$(GO) test ./...

vet:
	$(GO) vet ./...

check: test vet

docs-check:
	$(PYTHON) scripts/upload_docs.py --dry-run
