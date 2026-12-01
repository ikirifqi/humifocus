VERSION ?= dev
export PUBLIC_FIREBASE_CONFIG =

.PHONY: frontend build build-go test lint-go lint-web lint-scripts lint check dev dev-web clean

frontend:
	cd web && pnpm install --frozen-lockfile && pnpm build
	find internal/web/dist -mindepth 1 ! -name .gitkeep -delete
	cp -R web/build/. internal/web/dist/

build: frontend build-go

build-go:
	CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X github.com/ikirifqi/humifocus/internal/version.Version=$(VERSION)" -o bin/humifocus ./cmd/humifocus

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
