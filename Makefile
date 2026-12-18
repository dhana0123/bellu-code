# Release build: web app (clientgen, typecheck, vite) embedded into the binary.
SHELL := /bin/bash
GO ?= go
PNPM ?= pnpm
WEB_DIST := web/packages/app/dist
EMBED_DIST := internal/webui/dist

.PHONY: build build-dev web web-embed release test clean

# Default build: no embedded app (the server answers app_build_missing).
build:
	$(GO) build -trimpath -o dist/bellu ./cmd/bellu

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
