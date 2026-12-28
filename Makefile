.PHONY: gui desktop build test vet fmt fmtcheck vuln prepush check install-hooks

# Never plain `go build ./cmd/ghwow`: it would write ./ghwow, and that file is the Python tool.
build:
	go build -ldflags "-X main.version=$$(git describe --tags --always 2>/dev/null || echo dev)" -o bin/ghwow ./cmd/ghwow

# The window. It needs a display, so it is behind a build tag and outside test and the quality gate.
gui:
	go vet -tags gui ./cmd/ghwow-gui
	go build -tags gui -o bin/ghwow-gui ./cmd/ghwow-gui

# Puts the icon and a menu entry for bin/ghwow-gui under ~/.local/share, the way
# a packaged app would have them (the files come from `goui generate`, see goui.toml).
ICONS = dist/linux-amd64/resources/usr/share/icons/hicolor
DESKTOP = dist/linux-amd64/resources/usr/share/applications/io.github.nobbe.ghwow.desktop
desktop: gui
	cd $(ICONS) && for f in */apps/*.png */apps/*.svg; do install -Dm644 "$$f" "$(HOME)/.local/share/icons/hicolor/$$f"; done
	install -d $(HOME)/.local/share/applications
	sed 's|^Exec=.*|Exec=$(CURDIR)/bin/ghwow-gui|' $(DESKTOP) > $(HOME)/.local/share/applications/io.github.nobbe.ghwow.desktop
	-update-desktop-database -q $(HOME)/.local/share/applications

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
