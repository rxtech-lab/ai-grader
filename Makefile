GO ?= go
GOLINT ?= $(GO) run golang.org/x/lint/golint@v0.0.0-20210508222113-6edffad5e616
BUN ?= bun
NPM ?= npm
PYTHON ?= python3
SWIFTLINT ?= swiftlint
DOTNET ?= dotnet
BIN ?= grader

.PHONY: build desktop run-desktop ui ui-deps run dev test vet check docs-check
.PHONY: lint lint-go lint-ts lint-win lint-swift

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

lint:
	$(MAKE) -k lint-go lint-ts lint-win lint-swift

lint-go:
	@status=0; \
	$(PYTHON) scripts/check-file-length.py '*.go' || status=1; \
	$(GOLINT) -set_exit_status ./... || status=1; \
	exit $$status

lint-ts:
	$(BUN) run lint

lint-win:
	@status=0; \
	$(PYTHON) scripts/check-file-length.py '*.cs' '*.xaml' || status=1; \
	$(DOTNET) csharpier check windows || status=1; \
	exit $$status

lint-swift:
	$(SWIFTLINT) lint --no-cache

docs-check:
	$(PYTHON) scripts/upload_docs.py --dry-run
