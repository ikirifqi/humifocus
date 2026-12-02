VERSION ?= dev

.PHONY: frontend build build-go dist test lint-go lint-web lint-scripts lint check dev dev-web clean

frontend:
	cd web && pnpm install --frozen-lockfile && pnpm build
	find internal/web/dist -mindepth 1 ! -name .gitkeep -delete
	cp -R web/build/. internal/web/dist/

build: frontend build-go

build-go:
	CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X github.com/ikirifqi/humifocus/internal/version.Version=$(VERSION)" -o bin/humifocus ./cmd/humifocus

dist: frontend
	mkdir -p dist
	@set -e; for spec in "linux amd64" "linux arm64" "darwin amd64" "darwin arm64"; do \
		set -- $$spec; \
		GOOS=$$1 GOARCH=$$2 CGO_ENABLED=0 go build -trimpath \
			-ldflags "-s -w -X github.com/ikirifqi/humifocus/internal/version.Version=$(VERSION)" \
			-o "dist/humifocus_$$1_$$2" ./cmd/humifocus; \
	done
	@cd dist && if command -v sha256sum >/dev/null 2>&1; then \
		sha256sum humifocus_* > checksums.txt; \
	else \
		shasum -a 256 humifocus_* > checksums.txt; \
	fi

test:
	go test -race ./...

lint-go:
	golangci-lint run ./...

lint-web:
	cd web && pnpm install --frozen-lockfile && pnpm lint && pnpm check

lint-scripts:
	@if ls scripts/*.sh >/dev/null 2>&1; then shellcheck scripts/*.sh; fi
	@if ls .github/workflows/*.yml >/dev/null 2>&1; then actionlint; fi

lint: lint-go lint-web lint-scripts

check: lint test build

dev:
	go run ./cmd/humifocus all

dev-web:
	cd web && pnpm dev

clean:
	rm -rf bin dist
