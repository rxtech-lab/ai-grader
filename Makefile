GO ?= go
NPM ?= npm
PYTHON ?= python3
BIN ?= grader

.PHONY: build ui ui-deps run dev test vet check docs-check

# Build the web UI, then embed it in a single Go binary.
build: ui
	$(GO) build -o "$(BIN)" .

ui: ui-deps
	cd ui && $(NPM) run build
	touch ui/dist/.gitkeep

ui-deps:
	@if [ ! -d ui/node_modules ]; then cd ui && $(NPM) ci; fi

run: build
	./$(BIN) $(ARGS)

# Go API on :7420 plus the Vite dev server with hot reload on :5173.
dev: ui-deps
	@trap 'kill 0' INT TERM EXIT; \
	$(GO) run . --no-open $(ARGS) & \
	cd ui && $(NPM) run dev

test:
	$(GO) test ./...

vet:
	$(GO) vet ./...

check: test vet

docs-check:
	$(PYTHON) scripts/upload_docs.py --dry-run
