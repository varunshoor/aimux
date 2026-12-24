PREFIX ?= $(HOME)/.local
BINDIR ?= $(PREFIX)/bin
VERSION ?= dev
export VERSION

.PHONY: build install reload test check smoke clean dist help validate-version

build: validate-version
	go build -trimpath -ldflags "-X main.version=$$VERSION" -o bin/aimux .

# Replace the executable atomically so running agents can finish with the old build.
install: build
	@set -eu; \
	dir="$(DESTDIR)$(BINDIR)"; \
	mkdir -p "$$dir"; \
	if [ -d "$$dir/aimux" ]; then echo "$$dir/aimux is a directory" >&2; exit 1; fi; \
	tmp=$$(mktemp "$$dir/.aimux.XXXXXX"); \
	trap 'rm -f "$$tmp"' EXIT; \
	install -m 0755 bin/aimux "$$tmp"; \
	mv -f "$$tmp" "$$dir/aimux"; \
	echo "Installed $$dir/aimux"

reload: install
	@test -z "$(DESTDIR)" || { echo "Cannot reload a staged install" >&2; exit 1; }
	"$(BINDIR)/aimux" reload

test:
	go test ./...

check:
	@files="$$(gofmt -l *.go internal)" && { test -z "$$files" || { echo "$$files" ; exit 1 ; } ; }
	go vet ./...
	go test -race ./...

smoke: build
	python3 smoke.py

clean:
	rm -f bin/aimux dist/aimux-*-darwin-amd64 dist/aimux-*-darwin-arm64 \
		dist/aimux-*-linux-amd64 dist/aimux-*-linux-arm64 dist/SHA256SUMS-*

validate-version:
	@case "$$VERSION" in ''|*[!a-zA-Z0-9._-]*) echo "Invalid VERSION" >&2; exit 1;; esac

dist: validate-version
	@set -eu; \
	mkdir -p dist; \
	for os in darwin linux; do \
		for arch in amd64 arm64; do \
			CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch go build -trimpath \
				-ldflags "-X main.version=$$VERSION" \
				-o "dist/aimux-$$VERSION-$$os-$$arch" .; \
		done; \
	done; \
	cd dist; \
	sum="shasum -a 256"; command -v shasum >/dev/null || sum=sha256sum; \
	$$sum aimux-$$VERSION-darwin-amd64 aimux-$$VERSION-darwin-arm64 aimux-$$VERSION-linux-amd64 aimux-$$VERSION-linux-arm64 > "SHA256SUMS-$$VERSION"

help:
	@printf '%s\n' \
		'build    Build bin/aimux (default)' \
		'install  Install aimux in $(BINDIR)' \
		'reload   Install and reload the project sidebar' \
		'test     Run Go tests' \
		'check    Check formatting, vet and run race tests' \
		'smoke    Exercise tmux with local test providers' \
		'dist     Build macOS and Linux binaries with checksums (VERSION=$(VERSION))' \
		'clean    Remove local build outputs'
