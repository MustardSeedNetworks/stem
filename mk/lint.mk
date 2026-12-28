# =============================================================================
# Linting & Formatting Targets
# =============================================================================
#
# Code quality and formatting:
#   - Go linting (golangci-lint v2)
#   - C linting (clang-tidy, Linux only)
#   - Frontend linting (Biome)
#   - Markdown linting
#   - Formatting (gofmt, clang-format, Biome)
#   - Auto-fix capabilities
#
# =============================================================================

# Must match the markdownlint-cli2 bundled by DavidAnson/markdownlint-cli2-action
# in .github/workflows/ci.yml; a newer or older local copy is a false clear
# (MD060 table style landed in 0.23 and the local Homebrew copy was on 0.20).
MARKDOWNLINT_CLI2_VERSION := 0.24.2

# The one golangci-lint pin is ci.yml's `golangci-lint-version:`, which
# Renovate bumps; `make lint` reads it so a local run and CI cannot differ.
# A second pin here drifted (v2.16.0 locally against v2.15.0 in CI).
GOLANGCI_LINT_VERSION := $(shell sed -n 's/^ *golangci-lint-version: *//p' .github/workflows/ci.yml)
ifneq ($(words $(GOLANGCI_LINT_VERSION)),1)
$(error .github/workflows/ci.yml must set golangci-lint-version exactly once, got "$(GOLANGCI_LINT_VERSION)")
endif

.PHONY: lint lint-go lint-c lint-frontend lint-frontend-quiet lint-md \
        fmt fmt-go fmt-c fmt-frontend fmt-check fix fix-all

# =============================================================================
# Linting
# =============================================================================

lint: lint-go lint-frontend ## Run all linters
	@printf "$(GREEN)✓ All linters passed$(RESET)\n"

# Lint the cgo/linux-tagged files macOS cannot compile.
#
# 17 files here sit behind `//go:build cgo` or `linux`. On macOS golangci-lint
# skips them silently — a PR once passed `make lint` locally and failed CI's
# Linux leg on findings in dataplane_types.go, which does not compile on darwin
# at all. `GOOS=linux` on the host does NOT substitute: it forces CGO_ENABLED=0
# and yields typecheck noise rather than findings.
#
# Uses Apple's `container` runtime (native macOS, no Docker Desktop). The image
# carries a real Linux toolchain plus libpcap/libbpf/libelf headers.
lint-linux: ## Lint cgo/linux-tagged files in a Linux container (macOS gap)
	@command -v container >/dev/null 2>&1 || { \
		printf "$(YELLOW)⚠ 'container' not installed — brew install container$(RESET)\n"; exit 1; }
	@container system start >/dev/null 2>&1 || true
	@$(MAKE) --no-print-directory lint-linux-image-check
	@printf "$(BOLD)🐧 Linting linux/cgo-tagged files in a container...$(RESET)\n"
	@container run --rm --memory 4G --cpus 4 -v "$(CURDIR)":/src -w /src \
		msn-lint-linux:$(LINT_LINUX_TAG) \
		run --max-issues-per-linter=0 --max-same-issues=0 ./...
	@printf "$(GREEN)✓ Linux/cgo lint complete$(RESET)\n"

# Build the Linux lint image. Dockerfile lives in MustardSeedNetworks/.github
# so all four products share one definition.
lint-linux-image: ## Build the Linux lint container image
	@container build --build-arg GOLANGCI_VERSION=$(GOLANGCI_LINT_VERSION) -t msn-lint-linux:$(LINT_LINUX_TAG) $(LINT_LINUX_CONTEXT)
	@$(MAKE) --no-print-directory lint-linux-image-check

# A tag is a proxy for the toolchain inside the image, and the two drift: the
# shared Dockerfile moved to $(GOLANGCI_LINT_VERSION) while an image already
# built under the old tag kept the old binary, and a stale $(LINT_LINUX_CONTEXT)
# checkout rebuilds the old binary under the new tag. Either way the container
# lane passes what CI rejects (#1338), so assert the version the way lint-go
# already does for the host binary.
lint-linux-image-check:
	@have="$$(container run --rm msn-lint-linux:$(LINT_LINUX_TAG) version 2>&1 | tail -1)"; \
	case "$$have" in \
	*"version $(GOLANGCI_LINT_VERSION:v%=%) "*) ;; \
	*) printf "$(RED)✗ msn-lint-linux:$(LINT_LINUX_TAG) is not golangci-lint $(GOLANGCI_LINT_VERSION)$(RESET)\n" >&2; \
	   printf "  got: %s\n" "$$have" >&2; \
	   printf "  rebuild it: make lint-linux-image (with $(LINT_LINUX_CONTEXT) up to date)\n" >&2; \
	   exit 1;; \
	esac

LINT_LINUX_TAG ?= 1.2.1
LINT_LINUX_CONTEXT ?= ../.github/tools/lint-linux

# A host running the default `./...` lint never type-checks a windows-tagged
# file at all, so internal/api — the daemon's transport layer — gets a second
# pass under GOOS=windows (#782). The port-fallback file that pass was added
# for now lives in roots' pkg/httpserver; CI's `Lint (GOOS=windows)` lints
# the whole Windows tree.
lint-go: ## Run Go linter (golangci-lint)
	@printf "$(BOLD)🔍 Running Go linter (golangci-lint)...$(RESET)\n"
	@GOLANGCI_LINT="$$(go env GOPATH)/bin/golangci-lint"; \
	if ! "$$GOLANGCI_LINT" version 2>/dev/null | grep -q "$(GOLANGCI_LINT_VERSION:v%=%)"; then \
		printf "📦 Installing golangci-lint $(GOLANGCI_LINT_VERSION)...\n"; \
		go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION); \
	fi; \
	$$GOLANGCI_LINT run --allow-parallel-runners ./... && \
	GOOS=windows $$GOLANGCI_LINT run --allow-parallel-runners ./internal/api/...
	@printf "$(GREEN)✓ Go lint passed$(RESET)\n"

lint-frontend: ## Run frontend linter (Biome)
	@printf "$(BOLD)🔍 Running frontend linter (Biome)...$(RESET)\n"
	@cd ui && npx @biomejs/biome check src/
	@printf "$(GREEN)✓ Frontend lint complete$(RESET)\n"

lint-frontend-quiet:
	@FILE_COUNT=$$(find ui/src -name "*.ts" -o -name "*.tsx" 2>/dev/null | wc -l | tr -d ' '); \
	printf "   Checking $$FILE_COUNT files...\n"
	@cd ui && OUTPUT=$$(npx @biomejs/biome check src/ 2>&1); STATUS=$$?; \
	echo "$$OUTPUT" | tail -5; \
	if [ $$STATUS -ne 0 ]; then \
		echo "$$OUTPUT"; \
		exit $$STATUS; \
	fi

lint-c: ## Run C linter (clang-format + clang-tidy, Linux only)
ifeq ($(UNAME),Linux)
	@printf "$(BOLD)🔍 Running C linter (clang-tidy)...$(RESET)\n"
	@if ! command -v clang-format >/dev/null 2>&1; then \
		echo "clang-format not found; install it to enforce formatting."; \
		exit 1; \
	fi
	@if ! command -v clang-tidy >/dev/null 2>&1; then \
		echo "clang-tidy not found; install it to enforce linting."; \
		exit 1; \
	fi
	find src include tests/c bench -type f \( -name '*.c' -o -name '*.h' \) -print0 | \
		xargs -0 clang-format --dry-run --Werror --style=file
# The compile database is generated here rather than demanded from the caller.
# It used to just print "Generate with: bear -- make dataplane c-test" and
# exit 1, which meant the repo's own check script could not pass on a clean
# tree without an undocumented manual step (#655).
# The BPF object is built before it: bear would record its -target bpf, and
# clang-tidy lends the nearest entry's flags to headers and tests.
#
# Generation and clang-tidy share one recipe line deliberately: each line is
# its own shell, so an `exit 0` in a separate line would skip nothing — the
# clang-tidy line would still run, against a database that is not there.
	@set -e; \
	if [ ! -f build/compile_commands.json ] && [ ! -f compile_commands.json ]; then \
		if command -v bear >/dev/null 2>&1; then \
			printf "  generating compile_commands.json (bear -- make dataplane)\n"; \
			$(MAKE) bpf; \
			CC=$${CC:-gcc-14} bear -- $(MAKE) dataplane; \
		else \
			echo "bear not found — skipping clang-tidy. clang-format above still ran."; \
			echo "Install bear, or run: bear -- make dataplane"; \
			exit 0; \
		fi; \
	fi; \
	if [ -f build/compile_commands.json ]; then clang_tidy_db=build; else clang_tidy_db=.; fi; \
	find src include tests/c bench -type f -name '*.c' -print0 | \
		xargs -0 clang-tidy -p "$$clang_tidy_db" -warnings-as-errors=*
	@printf "$(GREEN)✓ C lint complete$(RESET)\n"
else
	@echo "C linting requires Linux (the dataplane backends are Linux-only); CI is the authority here."
endif

lint-md: ## Lint markdown files with the same markdownlint-cli2 CI runs
	@printf "$(BOLD)🔍 Linting markdown files...$(RESET)\n"
	@npx --yes markdownlint-cli2@$(MARKDOWNLINT_CLI2_VERSION) "**/*.md"
	@printf "$(GREEN)✓ Markdown lint complete$(RESET)\n"

# =============================================================================
# Formatting
# =============================================================================

fmt: fmt-go fmt-frontend ## Format all code
	@printf "$(GREEN)✓ All code formatted$(RESET)\n"

fmt-go: ## Format Go code
	@printf "$(BOLD)🔧 Formatting Go code...$(RESET)\n"
	@gofmt -w -s .
	@printf "$(GREEN)✓ Go code formatted$(RESET)\n"

fmt-frontend: ## Format frontend code with Biome
	@printf "$(BOLD)🔧 Formatting frontend code (Biome)...$(RESET)\n"
	@cd ui && npx @biomejs/biome format --write src/
	@printf "$(GREEN)✓ Frontend code formatted$(RESET)\n"

fmt-check: ## Check all formatting (Go + frontend) without fixing
	@printf "$(BOLD)🔍 Checking formatting...$(RESET)\n"
	@FAILED=0; \
	printf "Checking Go formatting...\n"; \
	GOFMT_FILES="$$(gofmt -l -s .)"; \
	if [ -n "$$GOFMT_FILES" ]; then \
		printf "$(RED)✗ Go files need formatting:$(RESET)\n"; \
		printf '%s\n' "$$GOFMT_FILES"; \
		FAILED=1; \
	else \
		printf "$(GREEN)✓ Go formatting OK$(RESET)\n"; \
	fi; \
	printf "Checking frontend formatting (Biome)...\n"; \
	if (cd ui && npx @biomejs/biome format src/); then \
		printf "$(GREEN)✓ Frontend formatting OK$(RESET)\n"; \
	else \
		FAILED=1; \
	fi; \
	if [ $$FAILED -ne 0 ]; then \
		printf "\n$(YELLOW)Run 'make fmt' to fix formatting issues$(RESET)\n"; \
		exit 1; \
	fi
	@printf "$(GREEN)✓ All formatting checks passed$(RESET)\n"

fmt-c: ## Format C code (Linux only)
ifeq ($(UNAME),Linux)
	@printf "$(BOLD)🔧 Formatting C code...$(RESET)\n"
	@if ! command -v clang-format >/dev/null 2>&1; then \
		echo "clang-format not found; install it to format C code."; \
		exit 1; \
	fi
	find src include tests bench -type f \( -name '*.c' -o -name '*.h' \) | xargs clang-format -i
	@printf "$(GREEN)✓ C code formatted$(RESET)\n"
else
	@echo "C formatting requires Linux"
endif

# =============================================================================
# Auto-Fix
# =============================================================================

fix: ## Auto-fix Go and frontend linting issues
	@printf "$(BOLD)🔧 Auto-fixing code...$(RESET)\n"
	@GOLANGCI_LINT="$$(go env GOPATH)/bin/golangci-lint"; \
	if [ ! -f "$$GOLANGCI_LINT" ]; then \
		go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION); \
	fi; \
	$$GOLANGCI_LINT run --fix ./...
	@gofmt -w -s .
	@cd ui && npx @biomejs/biome check --write .
	@printf "$(GREEN)✓ Auto-fix complete$(RESET)\n"

fix-all: fix fmt-c ## Auto-fix all code (Go + frontend + C)
