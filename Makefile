.PHONY: gui build test vet fmt fmtcheck vuln prepush check install-hooks

# Never plain `go build ./cmd/ghwow`: it would write ./ghwow, and that file is the Python tool.
build:
	go build -ldflags "-X main.version=$$(git describe --tags --always 2>/dev/null || echo dev)" -o bin/ghwow ./cmd/ghwow

# The window. It needs a display, so it is behind a build tag and outside test and the quality gate.
gui:
	go vet -tags gui ./cmd/ghwow-gui
	go build -tags gui -o bin/ghwow-gui ./cmd/ghwow-gui

# Go suite, race and coverage.
test:
	go test -race -cover ./...

vet:
	go vet ./...

fmt:
	gofmt -w $$(git ls-files '*.go')

fmtcheck:
	@test -z "$$(gofmt -l .)" || { echo "gofmt needed on:"; gofmt -l .; exit 1; }

vuln:
	govulncheck ./...

# What the pre-push hook enforces: gofmt, vet, and the tests of what the push changes.
prepush:
	./tools/prepush.sh

# Everything cheap, by hand.
check: fmtcheck vet test

install-hooks:
	git config core.hooksPath .githooks
