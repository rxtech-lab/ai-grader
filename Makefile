GO ?= go
PYTHON ?= python3
BIN ?= grader

.PHONY: build run test vet check docs-check

build:
	$(GO) build -o "$(BIN)" .

run:
	$(GO) run . $(ARGS)

test:
	$(GO) test ./...

vet:
	$(GO) vet ./...

check: test vet

docs-check:
	$(PYTHON) scripts/upload_docs.py --dry-run
