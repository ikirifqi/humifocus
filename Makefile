VERSION ?= dev

.PHONY: build-go test lint-go clean

build-go:
	CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X github.com/ikirifqi/humifocus/internal/version.Version=$(VERSION)" -o bin/humifocus ./cmd/humifocus

test:
	go test -race ./...

lint-go:
	golangci-lint run ./...

clean:
	rm -rf bin dist
