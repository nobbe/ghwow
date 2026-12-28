.PHONY: build test vet fmt fmtcheck vuln prepush check install-hooks

# The program: command line and window in one binary. The window needs a display to run, so its code
# is behind the `gui` build tag and outside test and the quality gate; this is the build that has it.
# Never plain `go build ./cmd/ghwow`: it would write ./ghwow, and that file is the Python tool.
build:
	go vet -tags gui ./...
	go build -tags gui -ldflags "-X main.version=$$(git describe --tags --always 2>/dev/null || echo dev)" -o bin/ghwow ./cmd/ghwow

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
