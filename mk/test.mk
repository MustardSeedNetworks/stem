# =============================================================================
# Test Targets
# =============================================================================
#
# All testing targets:
#   - Go unit tests
#   - Frontend tests (Vitest)
#   - C unit tests (Linux only)
#   - E2E tests (Playwright)
#   - Coverage reports
#   - Smoke tests
#
# =============================================================================

.PHONY: test test-all test-backend test-backend-quiet test-frontend test-frontend-quiet \
        test-coverage test-coverage-html c-test c-test-asan c-fuzz c-fuzz-reflector c-bench \
        c-test-xdp c-fuzz-xdp \
        c-bench-compare smoke-test \
        test-e2e test-e2e-ui test-e2e-install check-stale-tests validate-touched

# =============================================================================
# Main Test Targets
# =============================================================================

# check-stale-tests refuses to start while orphaned test binaries from an
# earlier run are still holding the machine. Go's -test.timeout cannot kill a
# binary stuck in a cgo call, so they accumulate silently and make every
# subsequent timing meaningless — see the script for what that cost once.
check-stale-tests:
	@./scripts/shared-check.sh stale-tests

test: check-stale-tests ## Run unit tests (backend + frontend)
	@printf "$(BOLD)$(CYAN)┌─ Unit Tests ─────────────────────────────────────────────────────────────────┐$(RESET)\n"
	@printf "$(CYAN)│$(RESET) $(BOLD)[1/2]$(RESET) Backend (Go)                                                          $(CYAN)│$(RESET)\n"
	$(call timer-start,test-backend)
	@$(MAKE) --no-print-directory test-backend-quiet
	$(call timer-end,test-backend,Backend tests)
	@printf "$(CYAN)│$(RESET) $(BOLD)[2/2]$(RESET) Frontend (Vitest)                                                      $(CYAN)│$(RESET)\n"
	$(call timer-start,test-frontend)
	@$(MAKE) --no-print-directory test-frontend-quiet
	$(call timer-end,test-frontend,Frontend tests)
	@printf "$(CYAN)└──────────────────────────────────────────────────────────────────────────────┘$(RESET)\n"

test-all: check-stale-tests test c-test test-e2e ## Run ALL tests (Go + C + E2E)
	@echo "All tests complete"

# The inner loop: only what differs from origin/main. `make test` still runs
# once before the PR; see the script for the selection rules.
validate-touched: check-stale-tests ## Lint and test only what this branch changed
	@./scripts/validate-touched.py

# =============================================================================
# Backend Tests
# =============================================================================

test-backend: check-stale-tests ## Run Go tests with progress
	@printf "\n$(BOLD)🧪 Running backend tests...$(RESET)\n"
	@PKGS=$$(go list ./... | grep -v '/ui$$'); \
	PKG_COUNT=$$(echo "$$PKGS" | wc -l | tr -d ' '); \
	printf "   📦 Testing $$PKG_COUNT packages...\n\n"; \
	if command -v gotestsum > /dev/null 2>&1; then \
		gotestsum --format pkgname-and-test-fails -- -race -parallel 8 -coverprofile=coverage.out $$PKGS; \
	else \
		$(GO) test -v -race -parallel 8 -coverprofile=coverage.out $$PKGS; \
	fi
	@if [ -f coverage.out ]; then \
		COV=$$(go tool cover -func=coverage.out | grep total | awk '{print $$3}'); \
		printf "\n   📊 Coverage: %s\n" "$$COV"; \
	fi
	@printf "\n$(GREEN)✓ Backend tests complete$(RESET)\n"

test-backend-quiet:
	@PKGS=$$(go list ./... | grep -v '/ui$$'); \
	PKG_COUNT=$$(echo "$$PKGS" | wc -l | tr -d ' '); \
	printf "   Testing $$PKG_COUNT packages...\n"; \
	OUTPUT=$$($(GO) test -race -parallel 8 -coverprofile=coverage.out $$PKGS 2>&1); \
	STATUS=$$?; \
	echo "$$OUTPUT" | grep -E "^(ok|FAIL|---)"; \
	if [ $$STATUS -ne 0 ]; then \
		echo "$$OUTPUT"; \
		exit $$STATUS; \
	fi
	@if [ -f coverage.out ]; then \
		COV=$$(go tool cover -func=coverage.out | grep total | awk '{print $$3}'); \
		printf "   📊 Coverage: %s\n" "$$COV"; \
	fi

# =============================================================================
# Frontend Tests
# =============================================================================

test-frontend: ## Run frontend tests with progress
	@printf "\n$(BOLD)🧪 Running frontend tests...$(RESET)\n"
	@STORY_COUNT=$$(find ui/src -name "*.test.ts" -o -name "*.test.tsx" 2>/dev/null | wc -l | tr -d ' '); \
	printf "   📦 Running $$STORY_COUNT test files...\n\n"
	@cd ui && npm test
	@printf "\n$(GREEN)✓ Frontend tests complete$(RESET)\n"

test-frontend-quiet:
	@STORY_COUNT=$$(find ui/src -name "*.test.ts" -o -name "*.test.tsx" 2>/dev/null | wc -l | tr -d ' '); \
	printf "   Running $$STORY_COUNT test files...\n"
	@cd ui && OUTPUT=$$(npm test 2>&1); STATUS=$$?; \
	echo "$$OUTPUT" | grep -E "(PASS|FAIL|Tests:)"; \
	if [ $$STATUS -ne 0 ]; then \
		echo "$$OUTPUT"; \
		exit $$STATUS; \
	fi

# =============================================================================
# Coverage Reports
# =============================================================================

test-coverage: ## Run tests with coverage
	@echo "Running Go tests with coverage..."
	$(GO) test -v -race -parallel 8 -coverprofile=coverage.out -covermode=atomic ./internal/...
	$(GO) tool cover -func=coverage.out

test-coverage-html: test-coverage ## Generate HTML coverage report
	$(GO) tool cover -html=coverage.out -o coverage.html
	@echo "Coverage report: coverage.html"

# =============================================================================
# C Tests (Linux only)
# =============================================================================

# Every test in tests/c, so that a new file without a build line fails here.
# test_stubs.c is no test, and c-test-xdp runs the XDP program's with more rights.
# Some open a raw socket: C_TEST_RUN=sudo runs them with that right.
C_TEST_NAMES := $(filter-out test_stubs test_xdp_reflect,$(basename $(notdir $(wildcard tests/c/test_*.c))))

# The dataplane, compiled once for the tests that link it, and every time: an
# object does not know which headers it was built from.
C_TEST_DATAPLANE_OBJS = $(patsubst %.c,bin/c-test/%.o,$(C_TEST_DATAPLANE_SRCS))

.PHONY: c-test-rebuild
bin/c-test/%.o: %.c c-test-rebuild
	@mkdir -p $(@D)
	$(CC) $(CFLAGS) -c -o $@ $<

# The kernel as a test plays it for the AF_PACKET sender.
C_PACKET_TX_WRAPS := -Wl,--wrap=socket,--wrap=bind,--wrap=setsockopt,--wrap=ioctl,--wrap=sendto

c-test: c-test-harness-contract $(if $(filter Linux,$(UNAME)),$(C_TEST_DATAPLANE_OBJS)) ## Build and run C unit tests
ifeq ($(UNAME),Linux)
	@echo "Building C tests..."
	mkdir -p bin
	$(CC) $(CFLAGS) -o bin/test_pacing tests/c/test_pacing.c $(C_PACING_SRCS) $(C_LDFLAGS)
	$(CC) $(CFLAGS) -o bin/test_generator_catch_up tests/c/test_generator_catch_up.c \
		$(C_PACING_SRCS) $(C_FAKE_CLOCK_WRAPS) $(C_LDFLAGS)
	$(CC) $(CFLAGS) -o bin/test_pacing_queue tests/c/test_pacing_queue.c \
		$(C_PACING_SRCS) $(C_FAKE_CLOCK_WRAPS) $(C_LDFLAGS)
	$(CC) $(CFLAGS) -o bin/test_protocols tests/c/test_protocols.c $(C_PROTO_SRCS) $(C_LDFLAGS)
	$(CC) $(CFLAGS) -o bin/test_packet_parse tests/c/test_packet_parse.c src/dataplane/common/packet.c $(C_LDFLAGS)
	$(CC) $(CFLAGS) -o bin/test_latency_percentiles tests/c/test_latency_percentiles.c \
		src/dataplane/common/latency.c $(C_LDFLAGS)
	$(CC) $(CFLAGS) -o bin/test_imix_schedule tests/c/test_imix_schedule.c $(C_IMIX_SRCS) $(C_LDFLAGS)
	$(CC) $(CFLAGS) -o bin/test_pattern tests/c/test_pattern.c $(C_PATTERN_SRCS) $(C_LDFLAGS)
	$(CC) $(CFLAGS) -o bin/test_netally_reflector tests/c/test_netally_reflector.c \
		src/reflector/netally.c src/reflector/packet.c src/reflector/util.c $(C_LDFLAGS)
	$(CC) $(CFLAGS) -o bin/test_broadcast_session tests/c/test_broadcast_session.c \
		src/reflector/netally.c src/reflector/packet.c src/reflector/util.c $(C_LDFLAGS)
	$(CC) $(CFLAGS) -o bin/test_latency_lifecycle tests/c/test_latency_lifecycle.c \
		$(C_TEST_DATAPLANE_OBJS) $(C_LDFLAGS) -lbpf
	$(CC) $(CFLAGS) -o bin/test_link_speed tests/c/test_link_speed.c \
		$(C_TEST_DATAPLANE_OBJS) $(C_LDFLAGS) -lbpf
	$(CC) $(CFLAGS) -o bin/test_platform_fallback tests/c/test_platform_fallback.c \
		$(C_TEST_DATAPLANE_OBJS) $(C_LDFLAGS) -lbpf
	$(CC) $(CFLAGS) -o bin/test_throughput_measured tests/c/test_throughput_measured.c \
		$(C_TEST_DATAPLANE_OBJS) $(C_LDFLAGS) -lbpf
	$(CC) $(CFLAGS) -o bin/test_frame_loss_steps tests/c/test_frame_loss_steps.c \
		$(C_TEST_DATAPLANE_OBJS) $(C_LDFLAGS) -lbpf
	$(CC) $(CFLAGS) -o bin/test_rfc2889_forwarding_measured tests/c/test_rfc2889_forwarding_measured.c \
		$(C_TEST_DATAPLANE_OBJS) $(C_LDFLAGS) -lbpf
	$(CC) $(CFLAGS) -o bin/test_generator_limited_loss tests/c/test_generator_limited_loss.c \
		$(C_TEST_DATAPLANE_OBJS) $(C_FAKE_CLOCK_WRAPS) $(C_LDFLAGS) -lbpf
	$(CC) $(CFLAGS) -o bin/test_y1564_daemon_path tests/c/test_y1564_daemon_path.c \
		$(C_TEST_DATAPLANE_OBJS) $(C_FAKE_CLOCK_WRAPS) $(C_LDFLAGS) -lbpf
	$(CC) $(CFLAGS) -o bin/test_y1564_nothing_sent tests/c/test_y1564_nothing_sent.c \
		$(C_TEST_DATAPLANE_OBJS) $(C_FAKE_CLOCK_WRAPS) $(C_LDFLAGS) -lbpf
	$(CC) $(CFLAGS) -o bin/test_y1564_nothing_back tests/c/test_y1564_nothing_back.c \
		$(C_TEST_DATAPLANE_OBJS) $(C_FAKE_CLOCK_WRAPS) $(C_LDFLAGS) -lbpf
	$(CC) $(CFLAGS) -o bin/test_y1564_warmup_stragglers tests/c/test_y1564_warmup_stragglers.c \
		$(C_TEST_DATAPLANE_OBJS) $(C_LDFLAGS) -lbpf
	$(CC) $(CFLAGS) -o bin/test_y1564_fdv_outlier tests/c/test_y1564_fdv_outlier.c \
		$(C_TEST_DATAPLANE_OBJS) $(C_FAKE_CLOCK_WRAPS) $(C_LDFLAGS) -lbpf
	$(CC) $(CFLAGS) -o bin/test_y1564_host_stall tests/c/test_y1564_host_stall.c \
		$(C_TEST_DATAPLANE_OBJS) $(C_FAKE_CLOCK_WRAPS) $(C_LDFLAGS) -lbpf
	$(CC) $(CFLAGS) -o bin/test_rfc2544_warmup_stragglers tests/c/test_rfc2544_warmup_stragglers.c \
		$(C_TEST_DATAPLANE_OBJS) $(C_FAKE_CLOCK_WRAPS) $(C_LDFLAGS) -lbpf
	$(CC) $(CFLAGS) -o bin/test_rfc2544_streams tests/c/test_rfc2544_streams.c \
		$(C_TEST_DATAPLANE_OBJS) $(C_FAKE_CLOCK_WRAPS) $(C_LDFLAGS) -lbpf
	$(CC) $(CFLAGS) -o bin/test_unmeasured_not_passed tests/c/test_unmeasured_not_passed.c \
		$(C_TEST_DATAPLANE_OBJS) $(C_FAKE_CLOCK_WRAPS) $(C_LDFLAGS) -lbpf
	$(CC) $(CFLAGS) -o bin/test_y1564_above_cir tests/c/test_y1564_above_cir.c \
		$(C_TEST_DATAPLANE_OBJS) $(C_FAKE_CLOCK_WRAPS) $(C_LDFLAGS) -lbpf
	$(CC) $(CFLAGS) -o bin/test_y1564_services tests/c/test_y1564_services.c \
		$(C_TEST_DATAPLANE_OBJS) $(C_FAKE_CLOCK_WRAPS) $(C_LDFLAGS) -lbpf
	$(CC) $(CFLAGS) -o bin/test_y1564_service_ways tests/c/test_y1564_service_ways.c \
		$(C_TEST_DATAPLANE_OBJS) $(C_FAKE_CLOCK_WRAPS) $(C_LDFLAGS) -lbpf
	$(CC) $(CFLAGS) -o bin/test_duplicates tests/c/test_duplicates.c \
		$(C_TEST_DATAPLANE_OBJS) $(C_FAKE_CLOCK_WRAPS) $(C_LDFLAGS) -lbpf
	$(CC) $(CFLAGS) -o bin/test_integrity tests/c/test_integrity.c \
		$(C_TEST_DATAPLANE_OBJS) $(C_FAKE_CLOCK_WRAPS) -Wl,--wrap=ioctl $(C_LDFLAGS) -lbpf
	$(CC) $(CFLAGS) -o bin/test_vlan_marks tests/c/test_vlan_marks.c \
		$(C_TEST_DATAPLANE_OBJS) $(C_FAKE_CLOCK_WRAPS) $(C_LDFLAGS) -lbpf
	$(CC) $(CFLAGS) -o bin/test_dscp tests/c/test_dscp.c \
		$(C_TEST_DATAPLANE_OBJS) $(C_FAKE_CLOCK_WRAPS) $(C_LDFLAGS) -lbpf
	$(CC) $(CFLAGS) -o bin/test_twoway tests/c/test_twoway.c \
		$(C_TEST_DATAPLANE_OBJS) $(C_FAKE_CLOCK_WRAPS) $(C_LDFLAGS) -lbpf
	$(CC) $(CFLAGS) -o bin/test_outage tests/c/test_outage.c \
		$(C_TEST_DATAPLANE_OBJS) $(C_LDFLAGS) -lbpf
	$(CC) $(CFLAGS) -o bin/test_rfc2889_broadcast tests/c/test_rfc2889_broadcast.c \
		$(C_TEST_DATAPLANE_OBJS) $(C_FAKE_CLOCK_WRAPS) $(C_LDFLAGS) -lbpf
	$(CC) $(CFLAGS) -o bin/test_rfc2889_forwarding_rates tests/c/test_rfc2889_forwarding_rates.c \
		$(C_TEST_DATAPLANE_OBJS) $(C_FAKE_CLOCK_WRAPS) $(C_LDFLAGS) -lbpf
	$(CC) $(CFLAGS) -o bin/test_pathcheck_criteria tests/c/test_pathcheck_criteria.c \
		$(C_TEST_DATAPLANE_OBJS) $(C_FAKE_CLOCK_WRAPS) $(C_LDFLAGS) -lbpf
	$(CC) $(CFLAGS) -o bin/test_stop tests/c/test_stop.c \
		$(C_TEST_DATAPLANE_OBJS) $(C_FAKE_CLOCK_WRAPS) $(C_LDFLAGS) -lbpf
	$(CC) $(CFLAGS) -o bin/test_mef_delay_range tests/c/test_mef_delay_range.c \
		$(C_TEST_DATAPLANE_OBJS) $(C_FAKE_CLOCK_WRAPS) $(C_LDFLAGS) -lbpf
	$(CC) $(CFLAGS) -o bin/test_tsn_loss_limit tests/c/test_tsn_loss_limit.c \
		$(C_TEST_DATAPLANE_OBJS) $(C_LDFLAGS) -lbpf
	$(CC) $(CFLAGS) -o bin/test_latency_every_frame tests/c/test_latency_every_frame.c \
		$(C_TEST_DATAPLANE_OBJS) $(C_FAKE_CLOCK_WRAPS) $(C_LDFLAGS) -lbpf
	$(CC) $(CFLAGS) -o bin/test_latency_one_clock tests/c/test_latency_one_clock.c \
		$(C_TEST_DATAPLANE_OBJS) $(C_LATENCY_CLOCK_WRAPS) $(C_LDFLAGS) -lbpf
	$(CC) $(CFLAGS) -o bin/test_wire_frame_size tests/c/test_wire_frame_size.c \
		$(C_TEST_DATAPLANE_OBJS) $(C_FAKE_CLOCK_WRAPS) $(C_LDFLAGS) -lbpf
	$(CC) $(CFLAGS) -o bin/test_search_host_loss tests/c/test_search_host_loss.c \
		$(C_TEST_DATAPLANE_OBJS) $(C_FAKE_CLOCK_WRAPS) $(C_LDFLAGS) -lbpf
	$(CC) $(CFLAGS) -o bin/test_slots_not_sent tests/c/test_slots_not_sent.c \
		$(C_TEST_DATAPLANE_OBJS) $(C_FAKE_CLOCK_WRAPS) $(C_LDFLAGS) -lbpf
	$(CC) $(CFLAGS) -o bin/test_host_explains tests/c/test_host_explains.c \
		$(C_TEST_DATAPLANE_OBJS) $(C_FAKE_CLOCK_WRAPS) $(C_LDFLAGS) -lbpf
	$(CC) $(CFLAGS) -o bin/test_packet_tx_waiting tests/c/test_packet_tx_waiting.c \
		$(C_TEST_DATAPLANE_OBJS) $(C_PACKET_TX_WRAPS) $(C_LDFLAGS) -lbpf
	$(CC) $(CFLAGS) -o bin/test_repeat_short_step tests/c/test_repeat_short_step.c \
		$(C_TEST_DATAPLANE_OBJS) $(C_FAKE_CLOCK_WRAPS) $(C_LDFLAGS) -lbpf
	$(CC) $(CFLAGS) -o bin/test_pause_marks tests/c/test_pause_marks.c \
		$(C_TEST_DATAPLANE_OBJS) $(C_FAKE_CLOCK_WRAPS) $(C_LDFLAGS) -lbpf
	$(CC) $(CFLAGS) -o bin/test_cir_information_rate tests/c/test_cir_information_rate.c \
		$(C_TEST_DATAPLANE_OBJS) $(C_FAKE_CLOCK_WRAPS) $(C_LDFLAGS) -lbpf
	$(CC) $(CFLAGS) -o bin/test_rate_over_sending_time tests/c/test_rate_over_sending_time.c \
		$(C_TEST_DATAPLANE_OBJS) $(C_LDFLAGS) -lbpf
	$(CC) $(CFLAGS) -o bin/test_xdp_platform_init tests/c/test_xdp_platform_init.c \
		$(C_TEST_DATAPLANE_OBJS) $(C_LDFLAGS) -lbpf
	$(CC) $(CFLAGS) -o bin/test_xdp_receive_buffers tests/c/test_xdp_receive_buffers.c \
		$(filter-out %/xsk_lib.o,$(C_TEST_DATAPLANE_OBJS)) $(C_XDP_FAKE_WRAPS) \
		$(C_LDFLAGS) -lbpf
	$(CC) $(CFLAGS) -o bin/test_generator_burst tests/c/test_generator_burst.c \
		$(C_TEST_DATAPLANE_OBJS) $(C_LDFLAGS) -lbpf
	$(CC) $(CFLAGS) -o bin/test_imix_trial tests/c/test_imix_trial.c \
		$(C_TEST_DATAPLANE_OBJS) $(C_FAKE_CLOCK_WRAPS) $(C_LDFLAGS) -lbpf
	$(CC) $(CFLAGS) -Itests/c -o bin/test_packet_platform_init \
		tests/c/test_packet_platform_init.c src/reflector/packet_platform.c \
		src/reflector/util.c $(C_PLATFORM_INIT_WRAPS) $(C_LDFLAGS)
	$(CC) $(CFLAGS) -o bin/test_packet_platform_wait tests/c/test_packet_platform_wait.c \
		src/reflector/packet_platform.c src/reflector/util.c $(C_LDFLAGS)
	$(CC) $(CFLAGS) -o bin/test_xdp_caps tests/c/test_xdp_caps.c $(C_LDFLAGS)
	$(CC) $(CFLAGS) -o bin/test_xsk_lib tests/c/test_xsk_lib.c \
		src/dataplane/linux_xdp/xsk_lib.c -Wl,--wrap=dlopen $(C_LDFLAGS)
	$(CC) $(CFLAGS) -o bin/test_reflector_worker tests/c/test_reflector_worker.c \
		src/reflector/netally.c src/reflector/packet.c src/reflector/util.c $(C_LDFLAGS)
	$(C_TEST_RUN) ./scripts/run-c-tests.sh $(C_TEST_NAMES)
else ifeq ($(UNAME),Darwin)
	@echo "Building C tests (common code only, macOS)..."
	mkdir -p bin
	$(CC) $(CFLAGS) -o bin/test_pacing tests/c/test_pacing.c $(C_PACING_SRCS) $(C_LDFLAGS)
	$(CC) $(CFLAGS) -o bin/test_packet_parse tests/c/test_packet_parse.c src/dataplane/common/packet.c $(C_LDFLAGS)
	$(CC) $(CFLAGS) -o bin/test_latency_percentiles tests/c/test_latency_percentiles.c \
		src/dataplane/common/latency.c $(C_LDFLAGS)
	$(CC) $(CFLAGS) -o bin/test_imix_schedule tests/c/test_imix_schedule.c $(C_IMIX_SRCS) $(C_LDFLAGS)
	$(CC) $(CFLAGS) -o bin/test_pattern tests/c/test_pattern.c $(C_PATTERN_SRCS) $(C_LDFLAGS)
	$(CC) $(CFLAGS) -o bin/test_netally_reflector tests/c/test_netally_reflector.c \
		src/reflector/netally.c src/reflector/packet.c src/reflector/util.c $(C_LDFLAGS)
	$(CC) $(CFLAGS) -o bin/test_broadcast_session tests/c/test_broadcast_session.c \
		src/reflector/netally.c src/reflector/packet.c src/reflector/util.c $(C_LDFLAGS)
	@echo "Running C tests..."
	./bin/test_pacing
	./bin/test_packet_parse
	./bin/test_latency_percentiles
	./bin/test_imix_schedule
	./bin/test_pattern
	./bin/test_netally_reflector
	./bin/test_broadcast_session
	@echo "Note: Protocol tests require Linux networking APIs"
else
	@echo "C tests require Linux or macOS"
endif

c-test-harness-contract: ## Prove a failed C assertion exits nonzero
	./scripts/check-c-test-harness.sh

# Sanitizer flags for the safety targets: drop -O3/-march=native, add ASAN +
# UBSan and debug frames. The dataplane parser is the one place attacker bytes
# meet C, so it gets an explicit memory-safety gate.
C_SAN_CFLAGS := -D_GNU_SOURCE -D_DEFAULT_SOURCE -std=c23 -Wall -Wextra -Wpedantic \
                -g -O1 -fno-omit-frame-pointer -fsanitize=address,undefined -Iinclude
FUZZ_CC ?= clang
FUZZ_SECONDS ?= 60

# packet_platform_init needs CAP_NET_RAW, which a CI runner does not have and a
# local container does — so the test wraps the syscalls it makes rather than
# issuing them, and every failure exit is reachable in both places. mmap is
# deliberately not wrapped: the ASAN runtime uses it.
C_PLATFORM_INIT_WRAPS := -Wl,--wrap=socket,--wrap=bind,--wrap=setsockopt,--wrap=recvmsg
C_LATENCY_CLOCK_WRAPS := $(C_PLATFORM_INIT_WRAPS),--wrap=ioctl,--wrap=sendto
C_FAKE_CLOCK_WRAPS := -Wl,--wrap=clock_gettime,--wrap=nanosleep,--wrap=usleep
C_XDP_FAKE_WRAPS := -Wl,--wrap=poll,--wrap=ioctl,--wrap=syscall,--wrap=bpf_map_create,--wrap=bpf_prog_load,--wrap=bpf_link_create,--wrap=bpf_map_update_elem,--wrap=bpf_obj_get_info_by_fd

c-test-asan: ## Build + run the dataplane parser tests under AddressSanitizer/UBSan
	@echo "Building packet-parser tests under ASAN/UBSan..."
	mkdir -p bin
	$(CC) $(C_SAN_CFLAGS) -o bin/test_packet_parse_asan \
		tests/c/test_packet_parse.c src/dataplane/common/packet.c -pthread -lm
	$(CC) $(C_SAN_CFLAGS) -o bin/test_latency_percentiles_asan \
		tests/c/test_latency_percentiles.c src/dataplane/common/latency.c -pthread -lm
	$(CC) $(C_SAN_CFLAGS) -o bin/test_imix_schedule_asan \
		tests/c/test_imix_schedule.c $(C_IMIX_SRCS) -pthread -lm
	$(CC) $(C_SAN_CFLAGS) -o bin/test_pattern_asan \
		tests/c/test_pattern.c $(C_PATTERN_SRCS) -pthread -lm
	$(CC) $(C_SAN_CFLAGS) -o bin/test_netally_reflector_asan \
		tests/c/test_netally_reflector.c src/reflector/netally.c src/reflector/packet.c \
		src/reflector/util.c -pthread -lm
	$(CC) $(C_SAN_CFLAGS) -o bin/test_broadcast_session_asan \
		tests/c/test_broadcast_session.c src/reflector/netally.c src/reflector/packet.c \
		src/reflector/util.c -pthread -lm
ifeq ($(UNAME),Linux)
	$(CC) $(C_SAN_CFLAGS) -o bin/test_latency_lifecycle_asan \
		tests/c/test_latency_lifecycle.c $(C_TEST_DATAPLANE_SRCS) -pthread -lm -lbpf
	$(CC) $(C_SAN_CFLAGS) -o bin/test_link_speed_asan \
		tests/c/test_link_speed.c $(C_TEST_DATAPLANE_SRCS) -pthread -lm -lbpf
	$(CC) $(C_SAN_CFLAGS) -o bin/test_frame_loss_steps_asan \
		tests/c/test_frame_loss_steps.c $(C_TEST_DATAPLANE_SRCS) -pthread -lm -lbpf
	$(CC) $(C_SAN_CFLAGS) -o bin/test_y1564_fdv_outlier_asan \
		tests/c/test_y1564_fdv_outlier.c $(C_TEST_DATAPLANE_SRCS) $(C_FAKE_CLOCK_WRAPS) -pthread -lm -lbpf
	$(CC) $(C_SAN_CFLAGS) -o bin/test_rfc2544_warmup_stragglers_asan \
		tests/c/test_rfc2544_warmup_stragglers.c $(C_TEST_DATAPLANE_SRCS) $(C_FAKE_CLOCK_WRAPS) -pthread -lm -lbpf
	$(CC) $(C_SAN_CFLAGS) -o bin/test_unmeasured_not_passed_asan \
		tests/c/test_unmeasured_not_passed.c $(C_TEST_DATAPLANE_SRCS) $(C_FAKE_CLOCK_WRAPS) \
		-pthread -lm -lbpf
	$(CC) $(C_SAN_CFLAGS) -o bin/test_y1564_above_cir_asan \
		tests/c/test_y1564_above_cir.c $(C_TEST_DATAPLANE_SRCS) $(C_FAKE_CLOCK_WRAPS) \
		-pthread -lm -lbpf
	$(CC) $(C_SAN_CFLAGS) -o bin/test_y1564_services_asan \
		tests/c/test_y1564_services.c $(C_TEST_DATAPLANE_SRCS) $(C_FAKE_CLOCK_WRAPS) \
		-pthread -lm -lbpf
	$(CC) $(C_SAN_CFLAGS) -o bin/test_y1564_service_ways_asan \
		tests/c/test_y1564_service_ways.c $(C_TEST_DATAPLANE_SRCS) $(C_FAKE_CLOCK_WRAPS) \
		-pthread -lm -lbpf
	$(CC) $(C_SAN_CFLAGS) -o bin/test_duplicates_asan \
		tests/c/test_duplicates.c $(C_TEST_DATAPLANE_SRCS) $(C_FAKE_CLOCK_WRAPS) -pthread -lm -lbpf
	$(CC) $(C_SAN_CFLAGS) -o bin/test_integrity_asan \
		tests/c/test_integrity.c $(C_TEST_DATAPLANE_SRCS) $(C_FAKE_CLOCK_WRAPS) -Wl,--wrap=ioctl -pthread -lm -lbpf
	$(CC) $(C_SAN_CFLAGS) -o bin/test_vlan_marks_asan \
		tests/c/test_vlan_marks.c $(C_TEST_DATAPLANE_SRCS) $(C_FAKE_CLOCK_WRAPS) -pthread -lm -lbpf
	$(CC) $(C_SAN_CFLAGS) -o bin/test_dscp_asan \
		tests/c/test_dscp.c $(C_TEST_DATAPLANE_SRCS) $(C_FAKE_CLOCK_WRAPS) -pthread -lm -lbpf
	$(CC) $(C_SAN_CFLAGS) -o bin/test_twoway_asan \
		tests/c/test_twoway.c $(C_TEST_DATAPLANE_SRCS) $(C_FAKE_CLOCK_WRAPS) -pthread -lm -lbpf
	$(CC) $(C_SAN_CFLAGS) -o bin/test_outage_asan \
		tests/c/test_outage.c $(C_TEST_DATAPLANE_SRCS) -pthread -lm -lbpf
	$(CC) $(C_SAN_CFLAGS) -o bin/test_rfc2889_broadcast_asan \
		tests/c/test_rfc2889_broadcast.c $(C_TEST_DATAPLANE_SRCS) $(C_FAKE_CLOCK_WRAPS) -pthread -lm -lbpf
	$(CC) $(C_SAN_CFLAGS) -o bin/test_rfc2889_forwarding_rates_asan \
		tests/c/test_rfc2889_forwarding_rates.c $(C_TEST_DATAPLANE_SRCS) $(C_FAKE_CLOCK_WRAPS) -pthread -lm -lbpf
	$(CC) $(C_SAN_CFLAGS) -o bin/test_pathcheck_criteria_asan \
		tests/c/test_pathcheck_criteria.c $(C_TEST_DATAPLANE_SRCS) $(C_FAKE_CLOCK_WRAPS) \
		-pthread -lm -lbpf
	$(CC) $(C_SAN_CFLAGS) -o bin/test_stop_asan \
		tests/c/test_stop.c $(C_TEST_DATAPLANE_SRCS) $(C_FAKE_CLOCK_WRAPS) \
		-pthread -lm -lbpf
	$(CC) $(C_SAN_CFLAGS) -o bin/test_mef_delay_range_asan \
		tests/c/test_mef_delay_range.c $(C_TEST_DATAPLANE_SRCS) $(C_FAKE_CLOCK_WRAPS) -pthread -lm -lbpf
	$(CC) $(C_SAN_CFLAGS) -o bin/test_tsn_loss_limit_asan \
		tests/c/test_tsn_loss_limit.c $(C_TEST_DATAPLANE_SRCS) -pthread -lm -lbpf
	$(CC) $(C_SAN_CFLAGS) -o bin/test_latency_every_frame_asan \
		tests/c/test_latency_every_frame.c $(C_TEST_DATAPLANE_SRCS) $(C_FAKE_CLOCK_WRAPS) -pthread -lm -lbpf
	$(CC) $(C_SAN_CFLAGS) -o bin/test_latency_one_clock_asan \
		tests/c/test_latency_one_clock.c $(C_TEST_DATAPLANE_SRCS) $(C_LATENCY_CLOCK_WRAPS) \
		-pthread -lm -lbpf
	$(CC) $(C_SAN_CFLAGS) -o bin/test_wire_frame_size_asan \
		tests/c/test_wire_frame_size.c $(C_TEST_DATAPLANE_SRCS) $(C_FAKE_CLOCK_WRAPS) -pthread -lm -lbpf
	$(CC) $(C_SAN_CFLAGS) -o bin/test_search_host_loss_asan \
		tests/c/test_search_host_loss.c $(C_TEST_DATAPLANE_SRCS) $(C_FAKE_CLOCK_WRAPS) \
		-pthread -lm -lbpf
	$(CC) $(C_SAN_CFLAGS) -o bin/test_host_explains_asan \
		tests/c/test_host_explains.c $(C_TEST_DATAPLANE_SRCS) $(C_FAKE_CLOCK_WRAPS) \
		-pthread -lm -lbpf
	$(CC) $(C_SAN_CFLAGS) -o bin/test_packet_tx_waiting_asan \
		tests/c/test_packet_tx_waiting.c $(C_TEST_DATAPLANE_SRCS) $(C_PACKET_TX_WRAPS) \
		-pthread -lm -lbpf
	$(CC) $(C_SAN_CFLAGS) -o bin/test_repeat_short_step_asan \
		tests/c/test_repeat_short_step.c $(C_TEST_DATAPLANE_SRCS) $(C_FAKE_CLOCK_WRAPS) \
		-pthread -lm -lbpf
	$(CC) $(C_SAN_CFLAGS) -o bin/test_pause_marks_asan \
		tests/c/test_pause_marks.c $(C_TEST_DATAPLANE_SRCS) $(C_FAKE_CLOCK_WRAPS) \
		-pthread -lm -lbpf
	$(CC) $(C_SAN_CFLAGS) -o bin/test_cir_information_rate_asan \
		tests/c/test_cir_information_rate.c $(C_TEST_DATAPLANE_SRCS) $(C_FAKE_CLOCK_WRAPS) \
		-pthread -lm -lbpf
	$(CC) $(C_SAN_CFLAGS) -o bin/test_rate_over_sending_time_asan \
		tests/c/test_rate_over_sending_time.c $(C_TEST_DATAPLANE_SRCS) -pthread -lm -lbpf
	$(CC) $(C_SAN_CFLAGS) -o bin/test_xdp_platform_init_asan \
		tests/c/test_xdp_platform_init.c $(C_TEST_DATAPLANE_SRCS) -pthread -lm -lbpf
	$(CC) $(C_SAN_CFLAGS) -o bin/test_xdp_receive_buffers_asan \
		tests/c/test_xdp_receive_buffers.c \
		$(filter-out %/xsk_lib.c,$(C_TEST_DATAPLANE_SRCS)) $(C_XDP_FAKE_WRAPS) \
		-pthread -lm -lbpf
	$(CC) $(C_SAN_CFLAGS) -o bin/test_imix_trial_asan \
		tests/c/test_imix_trial.c $(C_TEST_DATAPLANE_SRCS) $(C_FAKE_CLOCK_WRAPS) \
		-pthread -lm -lbpf
	$(CC) $(C_SAN_CFLAGS) -o bin/test_generator_burst_asan \
		tests/c/test_generator_burst.c $(C_TEST_DATAPLANE_SRCS) -pthread -lm -lbpf
	$(CC) $(C_SAN_CFLAGS) -Itests/c -o bin/test_packet_platform_init_asan \
		tests/c/test_packet_platform_init.c src/reflector/packet_platform.c \
		src/reflector/util.c $(C_PLATFORM_INIT_WRAPS) -pthread -lm
	$(CC) $(C_SAN_CFLAGS) -o bin/test_packet_platform_wait_asan \
		tests/c/test_packet_platform_wait.c src/reflector/packet_platform.c \
		src/reflector/util.c -pthread -lm
	$(CC) $(C_SAN_CFLAGS) -o bin/test_reflector_worker_asan \
		tests/c/test_reflector_worker.c src/reflector/netally.c src/reflector/packet.c \
		src/reflector/util.c -pthread -lm
endif
	@echo "Running packet-parser tests (ASAN)..."
	ASAN_OPTIONS=detect_leaks=0 UBSAN_OPTIONS=halt_on_error=1 ./bin/test_packet_parse_asan
	ASAN_OPTIONS=detect_leaks=0 UBSAN_OPTIONS=halt_on_error=1 ./bin/test_latency_percentiles_asan
	ASAN_OPTIONS=detect_leaks=1 UBSAN_OPTIONS=halt_on_error=1 ./bin/test_imix_schedule_asan
	ASAN_OPTIONS=detect_leaks=1 UBSAN_OPTIONS=halt_on_error=1 ./bin/test_pattern_asan
	ASAN_OPTIONS=detect_leaks=0 UBSAN_OPTIONS=halt_on_error=1 ./bin/test_netally_reflector_asan
	ASAN_OPTIONS=detect_leaks=0 UBSAN_OPTIONS=halt_on_error=1 ./bin/test_broadcast_session_asan
ifeq ($(UNAME),Linux)
	ASAN_OPTIONS=detect_leaks=0 UBSAN_OPTIONS=halt_on_error=1 ./bin/test_latency_lifecycle_asan
	ASAN_OPTIONS=detect_leaks=0 UBSAN_OPTIONS=halt_on_error=1 ./bin/test_link_speed_asan
	ASAN_OPTIONS=detect_leaks=0 UBSAN_OPTIONS=halt_on_error=1 ./bin/test_frame_loss_steps_asan
	ASAN_OPTIONS=detect_leaks=0 UBSAN_OPTIONS=halt_on_error=1 ./bin/test_y1564_fdv_outlier_asan
	ASAN_OPTIONS=detect_leaks=0 UBSAN_OPTIONS=halt_on_error=1 ./bin/test_rfc2544_warmup_stragglers_asan
	ASAN_OPTIONS=detect_leaks=0 UBSAN_OPTIONS=halt_on_error=1 ./bin/test_unmeasured_not_passed_asan
	ASAN_OPTIONS=detect_leaks=0 UBSAN_OPTIONS=halt_on_error=1 ./bin/test_y1564_above_cir_asan
	ASAN_OPTIONS=detect_leaks=0 UBSAN_OPTIONS=halt_on_error=1 ./bin/test_y1564_services_asan
	ASAN_OPTIONS=detect_leaks=0 UBSAN_OPTIONS=halt_on_error=1 ./bin/test_y1564_service_ways_asan
	ASAN_OPTIONS=detect_leaks=0 UBSAN_OPTIONS=halt_on_error=1 ./bin/test_duplicates_asan
	ASAN_OPTIONS=detect_leaks=0 UBSAN_OPTIONS=halt_on_error=1 ./bin/test_integrity_asan
	ASAN_OPTIONS=detect_leaks=0 UBSAN_OPTIONS=halt_on_error=1 ./bin/test_vlan_marks_asan
	ASAN_OPTIONS=detect_leaks=0 UBSAN_OPTIONS=halt_on_error=1 ./bin/test_dscp_asan
	ASAN_OPTIONS=detect_leaks=0 UBSAN_OPTIONS=halt_on_error=1 ./bin/test_twoway_asan
	ASAN_OPTIONS=detect_leaks=0 UBSAN_OPTIONS=halt_on_error=1 ./bin/test_outage_asan
	ASAN_OPTIONS=detect_leaks=0 UBSAN_OPTIONS=halt_on_error=1 ./bin/test_rfc2889_broadcast_asan
	ASAN_OPTIONS=detect_leaks=0 UBSAN_OPTIONS=halt_on_error=1 ./bin/test_rfc2889_forwarding_rates_asan
	ASAN_OPTIONS=detect_leaks=0 UBSAN_OPTIONS=halt_on_error=1 ./bin/test_pathcheck_criteria_asan
	ASAN_OPTIONS=detect_leaks=0 UBSAN_OPTIONS=halt_on_error=1 ./bin/test_stop_asan
	ASAN_OPTIONS=detect_leaks=0 UBSAN_OPTIONS=halt_on_error=1 ./bin/test_mef_delay_range_asan
	ASAN_OPTIONS=detect_leaks=0 UBSAN_OPTIONS=halt_on_error=1 ./bin/test_tsn_loss_limit_asan
	ASAN_OPTIONS=detect_leaks=0 UBSAN_OPTIONS=halt_on_error=1 ./bin/test_latency_every_frame_asan
	ASAN_OPTIONS=detect_leaks=0 UBSAN_OPTIONS=halt_on_error=1 ./bin/test_latency_one_clock_asan
	ASAN_OPTIONS=detect_leaks=0 UBSAN_OPTIONS=halt_on_error=1 ./bin/test_wire_frame_size_asan
	ASAN_OPTIONS=detect_leaks=0 UBSAN_OPTIONS=halt_on_error=1 ./bin/test_search_host_loss_asan
	ASAN_OPTIONS=detect_leaks=0 UBSAN_OPTIONS=halt_on_error=1 ./bin/test_host_explains_asan
	ASAN_OPTIONS=detect_leaks=0 UBSAN_OPTIONS=halt_on_error=1 ./bin/test_packet_tx_waiting_asan
	ASAN_OPTIONS=detect_leaks=0 UBSAN_OPTIONS=halt_on_error=1 ./bin/test_repeat_short_step_asan
	ASAN_OPTIONS=detect_leaks=0 UBSAN_OPTIONS=halt_on_error=1 ./bin/test_pause_marks_asan
	ASAN_OPTIONS=detect_leaks=0 UBSAN_OPTIONS=halt_on_error=1 ./bin/test_cir_information_rate_asan
	ASAN_OPTIONS=detect_leaks=0 UBSAN_OPTIONS=halt_on_error=1 ./bin/test_rate_over_sending_time_asan
	ASAN_OPTIONS=detect_leaks=0 UBSAN_OPTIONS=halt_on_error=1 ./bin/test_xdp_platform_init_asan
	ASAN_OPTIONS=detect_leaks=0 UBSAN_OPTIONS=halt_on_error=1 ./bin/test_xdp_receive_buffers_asan
	ASAN_OPTIONS=detect_leaks=0 UBSAN_OPTIONS=halt_on_error=1 ./bin/test_imix_trial_asan
	ASAN_OPTIONS=detect_leaks=0 UBSAN_OPTIONS=halt_on_error=1 ./bin/test_generator_burst_asan
	# Leak detection on: this test exists because a failure exit mishandled the
	# context it allocated, and a leak is the other way to get that wrong.
	ASAN_OPTIONS=detect_leaks=1 UBSAN_OPTIONS=halt_on_error=1 ./bin/test_packet_platform_init_asan
	ASAN_OPTIONS=detect_leaks=1 UBSAN_OPTIONS=halt_on_error=1 ./bin/test_packet_platform_wait_asan
	ASAN_OPTIONS=detect_leaks=0 UBSAN_OPTIONS=halt_on_error=1 ./bin/test_reflector_worker_asan
endif

c-fuzz: ## Fuzz the dataplane packet parser under libFuzzer+ASAN (FUZZ_SECONDS=60)
	@command -v $(FUZZ_CC) >/dev/null 2>&1 || { echo "$(FUZZ_CC) (clang) required for libFuzzer"; exit 1; }
	@echo "Building libFuzzer harness..."
	mkdir -p bin
	$(FUZZ_CC) -D_GNU_SOURCE -std=c23 -g -O1 -fno-omit-frame-pointer \
		-fsanitize=fuzzer,address,undefined -Iinclude \
		-o bin/fuzz_packet tests/c/fuzz_packet.c src/dataplane/common/packet.c
	@echo "Fuzzing packet parser for $(FUZZ_SECONDS)s..."
	ASAN_OPTIONS=detect_leaks=0 ./bin/fuzz_packet -max_total_time=$(FUZZ_SECONDS) -print_final_stats=1

c-fuzz-reflector: ## Fuzz the reflector frame path under libFuzzer+ASAN (FUZZ_SECONDS=60)
	@command -v $(FUZZ_CC) >/dev/null 2>&1 || { echo "$(FUZZ_CC) (clang) required for libFuzzer"; exit 1; }
	@echo "Building reflector libFuzzer harness..."
	mkdir -p bin
	$(FUZZ_CC) -D_GNU_SOURCE -std=c23 -g -O1 -fno-omit-frame-pointer \
		-fsanitize=fuzzer,address,undefined -Iinclude \
		-o bin/fuzz_reflector tests/c/fuzz_reflector.c \
		src/reflector/packet.c src/reflector/netally.c src/reflector/util.c
	@echo "Fuzzing reflector frame path for $(FUZZ_SECONDS)s..."
	ASAN_OPTIONS=detect_leaks=0 ./bin/fuzz_reflector -max_total_time=$(FUZZ_SECONDS) -print_final_stats=1

# The in-kernel reflection program against the userspace worker (ADR-0014
# Tests). Both need CAP_BPF and CAP_NET_ADMIN to load the program: c-test-xdp
# skips without them unless STEM_REQUIRE_BPF=1, and c-fuzz-xdp fails.
# XDP_RUN prefixes the run, for example with setpriv granting only those
# capabilities, which is how CI proves the program loads without root.
C_XDP_REFLECT_SRCS := src/reflector/xdp_reflect.c src/reflector/packet.c src/reflector/netally.c \
	src/reflector/util.c
XDP_RUN ?=

c-test-xdp: $(BPF_OBJ) ## Run the XDP program's BPF_PROG_TEST_RUN tables and differential sweep
	mkdir -p bin
	$(CC) $(C_SAN_CFLAGS) -Itests/c -o bin/test_xdp_reflect tests/c/test_xdp_reflect.c \
		$(C_XDP_REFLECT_SRCS) -pthread -lm -lbpf
	ASAN_OPTIONS=detect_leaks=1 UBSAN_OPTIONS=halt_on_error=1 $(XDP_RUN) ./bin/test_xdp_reflect \
		$(if $(STEM_REQUIRE_BPF),--require-bpf)

c-fuzz-xdp: $(BPF_OBJ) ## Differential fuzz: XDP program vs userspace reflector (FUZZ_SECONDS=60)
	@command -v $(FUZZ_CC) >/dev/null 2>&1 || { echo "$(FUZZ_CC) (clang) required for libFuzzer"; exit 1; }
	mkdir -p bin
	$(FUZZ_CC) -D_GNU_SOURCE -std=c23 -g -O1 -fno-omit-frame-pointer \
		-fsanitize=fuzzer,address,undefined -Iinclude -Itests/c \
		-o bin/fuzz_xdp_reflect tests/c/fuzz_xdp_reflect.c $(C_XDP_REFLECT_SRCS) -pthread -lm -lbpf
	ASAN_OPTIONS=detect_leaks=0 $(XDP_RUN) ./bin/fuzz_xdp_reflect \
		-max_total_time=$(FUZZ_SECONDS) -print_final_stats=1

# =============================================================================
# C Performance Gate
# =============================================================================
#
# stem measures network performance, so a throughput regression in the reflect
# path is a correctness regression -- and nothing else in the suite would catch
# one (#860). c-bench reports current rates; c-bench-compare is the gate.

C_BENCH_SRCS := bench/bench_reflect.c \
	src/reflector/packet.c \
	src/reflector/netally.c \
	src/reflector/util.c

c-bench: ## Build + run the reflect-path microbenchmark (reports packets/sec)
	@echo "Building reflect benchmark..."
	mkdir -p bin
	$(CC) $(CFLAGS) -o bin/bench_reflect $(C_BENCH_SRCS) $(C_LDFLAGS)
	@echo "Running reflect benchmark..."
	./bin/bench_reflect

c-bench-compare: ## Compare reflect-path throughput against a baseline revision (BASELINE_REF=...)
	scripts/bench-compare.sh $(BASELINE_REF)

smoke-test: ## Run smoke tests (requires root, Linux only)
ifeq ($(UNAME),Linux)
	@echo "Running smoke tests..."
	sudo tests/smoke/run_smoke_tests.sh
else
	@echo "Smoke tests require Linux"
endif

# =============================================================================
# E2E Tests
# =============================================================================

test-e2e: ## Run frontend E2E tests (builds and starts stem itself)
	@echo ""
	@echo "🎭 Running E2E tests (Playwright)..."
	@E2E_COUNT=$$(find ui/e2e -name "*.spec.ts" 2>/dev/null | wc -l | tr -d ' '); \
	echo "   📦 Running $$E2E_COUNT spec files..."
	@echo ""
	@./scripts/run-e2e.sh
	@echo ""
	@echo "✅ E2E tests complete"

test-e2e-ui: ## Run E2E tests with Playwright UI
	@echo "🎭 Starting Playwright UI mode..."
	@./scripts/run-e2e.sh --ui

test-e2e-install: ## Install Playwright browsers
	cd ui && npx playwright install --with-deps chromium webkit
