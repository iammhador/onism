# ONISM (the `onism` command; `vault` stays as an alias): build, test, install. No network needed after `go mod download`.
PREFIX  ?= $(HOME)/.local
BIN     := bin/onism
# The version shown in the app. Raise the number in VERSION for every release.
VERSION := $(shell cat VERSION 2>/dev/null || echo dev)
LDFLAGS := -s -w -X vault/internal/cli.Version=$(VERSION) -X vault/internal/cli.Build=$(shell git describe --always --dirty 2>/dev/null || echo dev) -X vault/internal/cli.SrcDir=$(CURDIR)
SCRIPTS := vault-menu vault-capture vault-log vault-unlock vault-app vault-ocr vault-lib.sh

.PHONY: build test test-install install install-systemd uninstall android phone apk demo docs website release clean

build:
	cp docs/GUIDE.md internal/serve/web/guide.md
	@if [ -f THIRD_PARTY.md ]; then cp THIRD_PARTY.md internal/serve/web/third_party.md; fi
	@if [ -f LICENSE ]; then cp LICENSE internal/serve/web/license.txt; fi
	CGO_ENABLED=0 go build -trimpath -ldflags '$(LDFLAGS)' -o $(BIN) ./cmd/vault
	ln -sf onism bin/vault

test:
	go vet ./...
	go test ./...

# install.sh against a pretend release, in a throwaway home folder.
test-install:
	tests/install/run.sh

# Phone (Termux): copy bin/vault-android-arm64 into
# Termux's $PREFIX/bin, or use `make phone` for the full bundle.
android:
	CGO_ENABLED=0 GOOS=android GOARCH=arm64 go build -trimpath -ldflags '$(LDFLAGS)' -o bin/vault-android-arm64 ./cmd/vault

install: build
	install -Dm755 $(BIN) $(PREFIX)/bin/onism
	ln -sf onism $(PREFIX)/bin/vault
	install -Dm644 integrations/omarchy/vault-lib.sh $(PREFIX)/bin/vault-lib.sh
	install -Dm755 integrations/omarchy/vault-menu $(PREFIX)/bin/vault-menu
	install -Dm755 integrations/omarchy/vault-capture $(PREFIX)/bin/vault-capture
	install -Dm755 integrations/omarchy/vault-log $(PREFIX)/bin/vault-log
	install -Dm755 integrations/omarchy/vault-unlock $(PREFIX)/bin/vault-unlock
	install -Dm755 integrations/omarchy/vault-app $(PREFIX)/bin/vault-app
	install -Dm755 integrations/omarchy/vault-ocr $(PREFIX)/bin/vault-ocr
	install -Dm644 docs/GUIDE.md $(PREFIX)/share/doc/vault/GUIDE.md
	-systemctl --user try-restart vault-serve.service 2>/dev/null
	@echo "installed to $(PREFIX)/bin. Keybindings: integrations/omarchy/bindings.lua"

# Laptops: sync every 5 min, reminder notifications every minute, and the
# web app always running on 127.0.0.1:8787 from login.
install-systemd:
	install -Dm644 -t $(HOME)/.config/systemd/user integrations/systemd/vault-sync.service integrations/systemd/vault-sync.timer integrations/systemd/vault-notify.service integrations/systemd/vault-notify.timer integrations/systemd/vault-serve.service integrations/systemd/vault-backup.service integrations/systemd/vault-backup.timer integrations/systemd/vault-monitor.service integrations/systemd/vault-monitor.timer
	systemctl --user daemon-reload
	systemctl --user enable --now vault-sync.timer vault-notify.timer vault-serve.service vault-backup.timer vault-monitor.timer

# Phone bundle: send dist/vault-phone.tar.gz to the phone (LocalSend), then in
# Termux: tar xzf vault-phone.tar.gz && bash vault-phone/install.sh
phone: android
	rm -rf dist/vault-phone && mkdir -p dist/vault-phone
	cp bin/vault-android-arm64 dist/vault-phone/onism
	ln -sf onism dist/vault-phone/vault
	cp -r integrations/termux/. dist/vault-phone/
	tar -C dist -czf dist/vault-phone.tar.gz vault-phone
	@echo "dist/vault-phone.tar.gz ready"

# Native Android app: dist/onism.apk (needs the Android SDK; see android/README.md).
apk:
	android/build.sh

# The online demo: the app in a web page, with made-up data (dist/demo).
# To see it: cd dist/demo && python3 -m http.server 8080
demo:
	demo/build.sh

# The documentation, from docs/manual (dist/site/docs). It stops when a link
# or a picture doesn't exist.
docs:
	cd docs/site && go run . ../.. ../../dist/site/docs

# All of the website as it is on GitHub Pages, in dist/site: the product page,
# the demo and the documentation.
website:
	site/build.sh

# Downloads for everyone, in dist/release: built and signed, not uploaded.
release:
	scripts/release.sh

uninstall:
	rm -f $(PREFIX)/bin/onism $(PREFIX)/bin/vault $(addprefix $(PREFIX)/bin/,$(SCRIPTS))

clean:
	rm -rf bin dist build
