# ==============================================================================
# Mobius Build System
# ==============================================================================

BINARY_NAME=mobius
BUILD_DIR=bin
CMD_DIR=./cmd/mobius

# Go parameters
GOCMD=go
GOBUILD=$(GOCMD) build
GOTEST=$(GOCMD) test
GOMOD=$(GOCMD) mod
GOFMT=gofmt
GOVET=$(GOCMD) vet

.PHONY: all build build-with-ui run ui-install ui-build ui-run desktop-dev desktop-build desktop-install test test-race test-coverage fmt vet lint clean tidy help

all: fmt vet lint test build

## build: Compile the mobius CLI binary
build:
	@mkdir -p $(BUILD_DIR)
	@echo "==> Building $(BUILD_DIR)/$(BINARY_NAME)..."
	$(GOBUILD) -o $(BUILD_DIR)/$(BINARY_NAME) $(CMD_DIR)
	@echo "==> Build complete: $(BUILD_DIR)/$(BINARY_NAME)"

## build-with-ui: Build standalone mobius binary with embedded React Workbench UI
build-with-ui: ui-build
	@mkdir -p $(BUILD_DIR)
	@rm -rf internal/uiserver/dist
	@cp -R desktop/frontend/dist internal/uiserver/dist
	@echo "==> Building standalone $(BUILD_DIR)/$(BINARY_NAME) with embedded UI..."
	@$(GOBUILD) -tags embed_ui -o $(BUILD_DIR)/$(BINARY_NAME) $(CMD_DIR); status=$$?; rm -rf internal/uiserver/dist; exit $$status
	@echo "==> Standalone build complete: $(BUILD_DIR)/$(BINARY_NAME)"

## run: Run Mobius interactive REPL
run:
	@$(GOCMD) run $(CMD_DIR)

## ui-install: Install React + TypeScript UI dependencies
ui-install:
	@cd desktop/frontend && npm install

## ui-build: Typecheck and bundle React + TypeScript UI
ui-build:
	@cd desktop/frontend && npm run build

## ui-run: Launch Mobius Orchestrator Web UI server on 127.0.0.1:7777
ui-run:
	@$(GOCMD) run $(CMD_DIR) ui

WAILS_TAGS=$(shell pkg-config --exists webkit2gtk-4.1 2>/dev/null && echo "-tags webkit2_41")
WAILS_BIN=$(shell command -v wails 2>/dev/null || echo "$(shell go env GOPATH)/bin/wails")

## desktop-dev: Run native Wails desktop app in live reload mode (requires wails CLI + GTK/WebKit on Linux)
desktop-dev:
	@cd desktop && WEBKIT_DISABLE_DMABUF_RENDERER=1 $(WAILS_BIN) dev $(WAILS_TAGS)

## desktop-build: Build native Wails desktop application binary
desktop-build:
	@mkdir -p desktop/build
	@cp assets/icon.png desktop/build/appicon.png
	@cp assets/icon.png desktop/appicon.png
	@cd desktop && $(WAILS_BIN) build $(WAILS_TAGS)

## desktop-install: Install Mobius desktop app + icon into user Applications menu (Linux)
desktop-install: desktop-build
	@mkdir -p "$(HOME)/.local/bin" "$(HOME)/.local/share/applications" "$(HOME)/.local/share/icons/hicolor/1024x1024/apps"
	@install -m 0755 desktop/build/bin/mobius-desktop "$(HOME)/.local/bin/mobius-desktop"
	@install -m 0644 assets/icon.png "$(HOME)/.local/share/icons/hicolor/1024x1024/apps/mobius-desktop.png"
	@printf '%s\n' \
		'[Desktop Entry]' \
		'Name=Mobius' \
		'Comment=Multi-agent AI coding workbench' \
		'Exec=$(HOME)/.local/bin/mobius-desktop %f' \
		'Icon=$(HOME)/.local/share/icons/hicolor/1024x1024/apps/mobius-desktop.png' \
		'Type=Application' \
		'Categories=Development;IDE;' \
		'StartupWMClass=mobius-desktop' \
		'Terminal=false' \
		> "$(HOME)/.local/share/applications/mobius-desktop.desktop"
	@command -v update-desktop-database >/dev/null 2>&1 && update-desktop-database "$(HOME)/.local/share/applications" || true
	@command -v gtk-update-icon-cache >/dev/null 2>&1 && gtk-update-icon-cache -f -t "$(HOME)/.local/share/icons/hicolor" 2>/dev/null || true
	@echo "==> Installed Mobius app into Applications menu ($(HOME)/.local/share/applications/mobius-desktop.desktop)"

## test: Run unit test suite
test:
	@echo "==> Running tests..."
	$(GOTEST) -v ./...

## test-race: Run tests with race detection enabled
test-race:
	@echo "==> Running tests with race detector..."
	$(GOTEST) -race -v ./...

## test-coverage: Run tests and generate coverage profile
test-coverage:
	@echo "==> Generating coverage profile..."
	$(GOTEST) -coverprofile=coverage.out ./...
	$(GOCMD) tool cover -html=coverage.out -o coverage.html
	@echo "==> Coverage report written to coverage.html"

## fmt: Format all Go files using standard gofmt
fmt:
	@echo "==> Formatting Go files..."
	@$(GOFMT) -w -s .

## vet: Run go vet on packages
vet:
	@echo "==> Running go vet..."
	$(GOVET) ./...

## lint: Run golangci-lint static analysis
lint:
	@echo "==> Running linter..."
	@if command -v golangci-lint >/dev/null 2>&1; then \
		golangci-lint run ./...; \
	else \
		echo "golangci-lint not found, running go vet..."; \
		$(GOVET) ./...; \
	fi

## tidy: Tidy and verify Go modules
tidy:
	@echo "==> Tidying go.mod..."
	$(GOMOD) tidy
	$(GOMOD) verify

## clean: Remove binary artifacts and coverage output
clean:
	@echo "==> Cleaning build artifacts..."
	@rm -rf $(BUILD_DIR) $(BINARY_NAME) coverage.out coverage.html
	@echo "==> Clean complete."

## help: Display this help message
help:
	@echo "Mobius Development Commands:"
	@echo ""
	@sed -n 's/^##//p' $(MAKEFILE_LIST) | column -t -s ':' | sed -e 's/^/ /'
