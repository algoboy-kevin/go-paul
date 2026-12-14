# Thin wrapper. Build settings live in .goreleaser.yaml; the release path is scripts/release.sh.
.PHONY: build test check release snapshot

build:
	GOFLAGS=-mod=readonly go build -o paul ./cmd/paul

test:
	GOFLAGS=-mod=readonly go test -p 1 -count=1 ./...

check:
	gofmt -l .
	go vet ./...
	go build ./...
	go test -race -count=1 ./...
	david validate
	david check

release:
	scripts/release.sh

snapshot:
	scripts/release.sh --snapshot
