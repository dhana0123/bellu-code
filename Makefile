# Release build: web app (clientgen, typecheck, vite) embedded into the binary.
SHELL := /bin/bash
GO ?= go
PNPM ?= pnpm
WEB_DIST := web/packages/app/dist
EMBED_DIST := internal/webui/dist

.PHONY: build build-dev web web-embed release test clean tui-check

# Default build: no embedded app (the server answers app_build_missing).
build:
	$(GO) build -trimpath -o dist/bellu ./cmd/bellu

# Dev build: no embedded app and no embedded bellu-scan. Links a locally built
# bellu-scan next to dist/bellu when one exists.
build-dev:
	$(GO) build -trimpath -o dist/bellu ./cmd/bellu
	@scan="$(CURDIR)/bellu-scan/target/release/bellu-scan"; \
	if [ -e "$$scan" ]; then \
		ln -sf "$$scan" dist/bellu-scan && echo "linked dist/bellu-scan -> $$scan"; \
	else \
		echo "bellu-scan not found at $$scan; build it with: cargo build --release -p bellu-scan-cli --bin bellu-scan"; \
	fi
web:
	cd web && $(PNPM) install --frozen-lockfile
	cd web && $(PNPM) run clientgen
	cd web && $(PNPM) run typecheck
	cd web && $(PNPM) --filter @bellucode/app run build
	cd web/packages/app && $(PNPM) exec vitest run test/bundle-size.test.ts

# Copy the vite output to where the embedweb build tag expects it.
web-embed: web
	rm -rf $(EMBED_DIST)
	mkdir -p $(EMBED_DIST)
	cp -R $(WEB_DIST)/. $(EMBED_DIST)/

release: web-embed
	$(GO) build -trimpath -tags embedweb -o dist/bellu ./cmd/bellu

test:
	$(GO) vet ./...
	$(GO) test ./...

clean:
	rm -rf dist $(EMBED_DIST) $(WEB_DIST)
# Terminal UI quick gate: fast forbidden-term scan and feature parity check.
# CI (.github/workflows/tui.yml) runs the full-mode scan and the other TUI checks.
tui-check:
	$(GO) run ./tools/tuicheck forbidden --mode=fast
	$(GO) run ./tools/tuicheck parity
