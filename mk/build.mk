# =============================================================================
# Build Targets
# =============================================================================
#
# Local build targets for The Stem:
#   - Frontend build (React/Vite)
#   - Backend build for the current host
#   - C dataplane for the current host
#
# GitHub Actions owns cross-platform artifacts, provenance, and checksums.
#
# =============================================================================

.PHONY: ui ui-deps go quick schema openapi \
        build c-build dataplane \
        ui-dev go-dev dev

schema: ## Regenerate docs/schemas/api/*.json from internal/api Go DTOs
	@echo "Generating JSON Schemas for API DTOs..."
	@go run ./cmd/stem-schema -o docs/schemas/api
	@echo "Wrote $$(ls -1 docs/schemas/api/*.json 2>/dev/null | wc -l | tr -d ' ') schema(s) to docs/schemas/api/"

openapi: ## Regenerate docs/openapi.yaml from the capability registry
	@go run ./cmd/stem-openapi -o docs/openapi.yaml
	@echo "Wrote docs/openapi.yaml"

# =============================================================================
# Main Build Targets
# =============================================================================

build: ui go ## Build current host binary with embedded UI
	@echo "Build complete: $(BINARY_NAME)"

# =============================================================================
# Frontend Build
# =============================================================================

ui-deps: ## Install UI dependencies
	@if [ ! -d ui/node_modules ] || [ ui/package-lock.json -nt ui/node_modules/.package-lock.json ]; then \
		echo "Installing UI dependencies..."; \
		cd ui && npm ci; \
	else \
		echo "UI dependencies up to date"; \
	fi

ui: ui-deps ## Build React WebUI (output: internal/api/ui/)
	@echo "Building React WebUI..."
	cd ui && npm run build

# =============================================================================
# Backend Build
# =============================================================================

ifeq ($(UNAME),Linux)
go: dataplane
endif
go: ## Build Go binary
	@echo "Building $(BINARY)..."
	mkdir -p bin
	$(GO) build $(GOFLAGS) -o $(BINARY_NAME) ./cmd/stem/
	@echo "Built: $(BINARY_NAME)"

quick: ## Quick current-host Go rebuild (assumes UI is already built)
	@echo "Quick build (Go only)..."
	mkdir -p bin
	$(GO) build $(GOFLAGS) -o $(BINARY_NAME) ./cmd/stem/

# =============================================================================
# C Dataplane Build
# =============================================================================

# Source groupings for build profiles
C_COMMON_SRCS := $(wildcard src/dataplane/common/*.c)
C_PACKET_SRCS := $(wildcard src/dataplane/linux_packet/*.c)
C_XDP_SRCS    := $(wildcard src/dataplane/linux_xdp/*.c)

# cmd/go keys a cgo package's build and test caches on the files in its own
# directory, never on headers included from include/ or on the archive it
# links, so a warm GOCACHE keeps the old struct layout and test results after
# a C change (#1429). Each package gets a stamp source holding the hash of
# both. It has to be a .c that emits the hash, not a comment-only header:
# that would change only the compile action ID, the package archive would
# come out identical, and the cached test binary would keep the old C.
CGO_DATAPLANE_PKGS := internal/reflector/dataplane internal/services/orchestrator/dataplane

# The in-kernel reflection program (ADR-0014 §3). src/reflector/xdp_reflect.c
# embeds the object, so it is built before the library. clang's BPF target
# does not search the multiarch include directory where Debian and Ubuntu keep
# <asm/types.h>, so it is named when it exists. libbpf's headers use GNU
# asm, hence gnu23. Each name is probed on its own: dash, Debian's /bin/sh,
# answers `command -v` for its first argument only.
BPF_CLANG ?= $(firstword $(foreach c,clang clang-18,$(shell command -v $(c) 2>/dev/null)))
BPF_CFLAGS := -std=gnu23 -O2 -g -Wall -Wextra -Werror -target bpf -Iinclude \
	$(addprefix -I,$(wildcard /usr/include/$(shell uname -m)-linux-gnu))
BPF_SRC := src/bpf/stem_xdp_reflect.bpf.c
BPF_OBJ := build/stem_xdp_reflect.bpf.o
BPF_DEPS := $(BPF_SRC) include/stem_xdp_reflect.h include/stem_reflect_defs.h \
	include/stem_signatures.h

.PHONY: bpf bpf-tidy
bpf: $(BPF_OBJ) ## Build the in-kernel XDP reflection program

# Linted with the flags it is built with. It stays out of the compile
# database (CI builds it before bear runs) because clang-tidy borrows the
# nearest entry's flags for headers and tests, and -target bpf breaks them.
bpf-tidy: ## clang-tidy the in-kernel XDP reflection program
	clang-tidy --config-file=.clang-tidy --warnings-as-errors='*' $(BPF_SRC) -- $(BPF_CFLAGS)

$(BPF_OBJ): $(BPF_DEPS)
	@test -n "$(BPF_CLANG)" || { echo "clang is required to build $@"; exit 1; }
	mkdir -p build
	$(BPF_CLANG) $(BPF_CFLAGS) -c $(BPF_SRC) -o $@

ifeq ($(UNAME),Linux)
dataplane: $(BPF_OBJ)
endif

# Build C dataplane library (default: AF_PACKET on Linux, common libs on macOS)
# CI's C jobs check out no Go code, so the stamp's folders may not exist yet.
dataplane: ## Build C dataplane (Linux: AF_PACKET, macOS: common libs only)
ifeq ($(UNAME),Linux)
	@echo "Building C dataplane + reflector library (AF_PACKET)..."
	@for src in $(C_ALL_SRCS); do \
		$(CC) $(CFLAGS) -c $$src -o $${src%.c}.o; \
	done
	mkdir -p build
	ar rcs build/libreflector.a $(C_ALL_OBJS)
	cp build/libreflector.a librfc2544.a
	@abi=$$(cat include/*.h build/libreflector.a | sha256sum | cut -d' ' -f1); \
	mkdir -p $(CGO_DATAPLANE_PKGS); \
	for pkg in $(CGO_DATAPLANE_PKGS); do \
		printf '//go:build cgo && linux\n\n// Generated by make dataplane.\nstatic const char stem_c_abi[] __attribute__((used)) = "%s";\n' \
			"$$abi" > $$pkg/c_abi_stamp.c; \
	done
	@echo "Built: build/libreflector.a"
else ifeq ($(UNAME),Darwin)
	@echo "Building C common libraries (macOS, no network backends)..."
	mkdir -p build
	$(eval C_MACOS_SRCS := $(filter-out src/dataplane/common/nic_detect.c src/dataplane/common/packet.c src/dataplane/common/core.c src/dataplane/common/main.c,$(C_COMMON_SRCS)))
	@for src in $(C_MACOS_SRCS); do \
		$(CC) $(CFLAGS) -c $$src -o $${src%.c}.o; \
	done
	ar rcs build/libstem-common.a $(C_MACOS_SRCS:.c=.o)
	@rm -f src/dataplane/common/*.o
	@echo "Built: build/libstem-common.a (common code only)"
	@echo "  Note: Network backends require Linux and are built by GitHub Actions for release artifacts."
else
	@echo "Dataplane requires Linux or macOS"
endif

# Alias for dataplane target
c-build: dataplane ## Alias for dataplane

# =============================================================================
# Development Targets
# =============================================================================

ui-dev: ## Run UI dev server
	cd ui && npm run dev

go-dev: ## Run Go backend
	$(GO) run ./cmd/stem/ web -p 8080

dev: ## Development mode (show instructions)
	@echo "Starting development servers..."
	@echo "UI: http://localhost:3000"
	@echo "API: http://localhost:8080"
	@echo ""
	@echo "Run in separate terminals:"
	@echo "  make ui-dev    # React dev server"
	@echo "  make go-dev    # Go backend"
