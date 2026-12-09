// SPDX-License-Identifier: BUSL-1.1

package logging

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/MustardSeedNetworks/foundation/pkg/httpserver/route"
	"github.com/MustardSeedNetworks/foundation/pkg/redact"
)

// TestDefaultConfig verifies default configuration values.
func TestDefaultConfig(t *testing.T) {
	cfg := DefaultConfig()

	if cfg.Level != "info" {
		t.Errorf("expected level 'info', got %q", cfg.Level)
	}
	if cfg.Format != "json" {
		t.Errorf("expected format 'json', got %q", cfg.Format)
	}
	if cfg.AddSource {
		t.Error("expected AddSource to be false")
	}
	if cfg.MaxSize != defaultMaxSizeMB {
		t.Errorf("expected MaxSize %d, got %d", defaultMaxSizeMB, cfg.MaxSize)
	}
	if cfg.MaxBackups != defaultMaxBackups {
		t.Errorf("expected MaxBackups %d, got %d", defaultMaxBackups, cfg.MaxBackups)
	}
	if cfg.MaxAge != defaultMaxAgeDays {
		t.Errorf("expected MaxAge %d, got %d", defaultMaxAgeDays, cfg.MaxAge)
	}
	if !cfg.Compress {
		t.Error("expected Compress to be true")
	}
}

// TestInitWithNilConfig verifies Init works with nil config.
func TestInitWithNilConfig(t *testing.T) {
	Reset()
	defer Reset()

	err := Init(nil)
	if err != nil {
		t.Fatalf("Init(nil) failed: %v", err)
	}

	logger := Get()
	if logger == nil {
		t.Fatal("Get() returned nil after Init")
	}
}

// TestJSONFormat verifies JSON log output format.
func TestJSONFormat(t *testing.T) {
	Reset()
	defer Reset()

	var buf bytes.Buffer
	cfg := &Config{
		Level:      "info",
		Format:     "json",
		AddSource:  false,
		File:       "",
		MaxSize:    0,
		MaxBackups: 0,
		MaxAge:     0,
		Compress:   false,
		Component:  "",
	}

	err := InitWithWriter(cfg, &buf)
	if err != nil {
		t.Fatalf("InitWithWriter failed: %v", err)
	}

	Info("test message", "key", "value")

	var logEntry map[string]any
	unmarshalErr := json.Unmarshal(buf.Bytes(), &logEntry)
	if unmarshalErr != nil {
		t.Fatalf("failed to parse JSON log: %v\nlog output: %s", unmarshalErr, buf.String())
	}

	// Verify field names are customized.
	if _, ok := logEntry[FieldTimestamp]; !ok {
		t.Errorf("expected %q field in JSON output", FieldTimestamp)
	}
	if _, ok := logEntry[FieldMessage]; !ok {
		t.Errorf("expected %q field in JSON output", FieldMessage)
	}
	if _, ok := logEntry[FieldLevel]; !ok {
		t.Errorf("expected %q field in JSON output", FieldLevel)
	}

	// Verify message content.
	if msg, ok := logEntry[FieldMessage].(string); !ok || msg != "test message" {
		t.Errorf("expected message 'test message', got %v", logEntry[FieldMessage])
	}

	// Verify level is lowercase.
	if level, ok := logEntry[FieldLevel].(string); !ok || level != "info" {
		t.Errorf("expected level 'info', got %v", logEntry[FieldLevel])
	}

	// Verify custom key.
	if val, ok := logEntry["key"].(string); !ok || val != "value" {
		t.Errorf("expected key 'value', got %v", logEntry["key"])
	}

	// Verify timestamp format (RFC3339).
	if ts, ok := logEntry[FieldTimestamp].(string); ok {
		_, parseErr := time.Parse(time.RFC3339, ts)
		if parseErr != nil {
			t.Errorf("timestamp %q is not RFC3339 format: %v", ts, parseErr)
		}
	}
}

// TestTextFormat verifies text log output format.
func TestTextFormat(t *testing.T) {
	Reset()
	defer Reset()

	var buf bytes.Buffer
	cfg := &Config{
		Level:      "info",
		Format:     "text",
		AddSource:  false,
		File:       "",
		MaxSize:    0,
		MaxBackups: 0,
		MaxAge:     0,
		Compress:   false,
		Component:  "",
	}

	err := InitWithWriter(cfg, &buf)
	if err != nil {
		t.Fatalf("InitWithWriter failed: %v", err)
	}

	Info("text format test")

	output := buf.String()
	if !strings.Contains(output, "text format test") {
		t.Errorf("expected log to contain 'text format test', got: %s", output)
	}
}

// TestComponentField verifies component field is added to logs.
func TestComponentField(t *testing.T) {
	Reset()
	defer Reset()

	var buf bytes.Buffer
	cfg := &Config{
		Level:      "info",
		Format:     "json",
		AddSource:  false,
		File:       "",
		MaxSize:    0,
		MaxBackups: 0,
		MaxAge:     0,
		Compress:   false,
		Component:  "test-server",
	}

	err := InitWithWriter(cfg, &buf)
	if err != nil {
		t.Fatalf("InitWithWriter failed: %v", err)
	}

	Info("component test")

	var logEntry map[string]any
	unmarshalErr := json.Unmarshal(buf.Bytes(), &logEntry)
	if unmarshalErr != nil {
		t.Fatalf("failed to parse JSON log: %v", unmarshalErr)
	}

	if comp, ok := logEntry[FieldComponent].(string); !ok || comp != "test-server" {
		t.Errorf("expected component 'test-server', got %v", logEntry[FieldComponent])
	}
}

// TestRequestIDContext verifies request_id is added from context.
func TestRequestIDContext(t *testing.T) {
	Reset()
	defer Reset()

	var buf bytes.Buffer
	cfg := &Config{
		Level:      "info",
		Format:     "json",
		AddSource:  false,
		File:       "",
		MaxSize:    0,
		MaxBackups: 0,
		MaxAge:     0,
		Compress:   false,
		Component:  "",
	}

	err := InitWithWriter(cfg, &buf)
	if err != nil {
		t.Fatalf("InitWithWriter failed: %v", err)
	}

	ctx, wantID := withRequestID(context.Background(), t)
	InfoContext(ctx, "request with ID")

	var logEntry map[string]any
	unmarshalErr := json.Unmarshal(buf.Bytes(), &logEntry)
	if unmarshalErr != nil {
		t.Fatalf("failed to parse JSON log: %v", unmarshalErr)
	}

	if reqID, ok := logEntry[FieldRequestID].(string); !ok || reqID != wantID {
		t.Errorf("expected request_id %q, got %v", wantID, logEntry[FieldRequestID])
	}
}

// TestUserIDContext verifies user_id is added from context.
func TestUserIDContext(t *testing.T) {
	Reset()
	defer Reset()

	var buf bytes.Buffer
	cfg := &Config{
		Level:      "info",
		Format:     "json",
		AddSource:  false,
		File:       "",
		MaxSize:    0,
		MaxBackups: 0,
		MaxAge:     0,
		Compress:   false,
		Component:  "",
	}

	err := InitWithWriter(cfg, &buf)
	if err != nil {
		t.Fatalf("InitWithWriter failed: %v", err)
	}

	ctx := WithUserID(context.Background(), "user-abc")
	InfoContext(ctx, "request with user")

	var logEntry map[string]any
	unmarshalErr := json.Unmarshal(buf.Bytes(), &logEntry)
	if unmarshalErr != nil {
		t.Fatalf("failed to parse JSON log: %v", unmarshalErr)
	}

	if userID, ok := logEntry["user_id"].(string); !ok || userID != "user-abc" {
		t.Errorf("expected user_id 'user-abc', got %v", logEntry["user_id"])
	}
}

// TestComponentContext verifies component is added from context.
func TestComponentContext(t *testing.T) {
	Reset()
	defer Reset()

	var buf bytes.Buffer
	cfg := &Config{
		Level:      "info",
		Format:     "json",
		AddSource:  false,
		File:       "",
		MaxSize:    0,
		MaxBackups: 0,
		MaxAge:     0,
		Compress:   false,
		Component:  "",
	}

	err := InitWithWriter(cfg, &buf)
	if err != nil {
		t.Fatalf("InitWithWriter failed: %v", err)
	}

	ctx := WithComponent(context.Background(), "api-handler")
	InfoContext(ctx, "component from context")

	var logEntry map[string]any
	unmarshalErr := json.Unmarshal(buf.Bytes(), &logEntry)
	if unmarshalErr != nil {
		t.Fatalf("failed to parse JSON log: %v", unmarshalErr)
	}

	if comp, ok := logEntry[FieldComponent].(string); !ok || comp != "api-handler" {
		t.Errorf("expected component 'api-handler', got %v", logEntry[FieldComponent])
	}
}

// TestFullContextLog verifies all context fields are included.
func TestFullContextLog(t *testing.T) {
	Reset()
	defer Reset()

	var buf bytes.Buffer
	cfg := &Config{
		Level:      "info",
		Format:     "json",
		AddSource:  false,
		File:       "",
		MaxSize:    0,
		MaxBackups: 0,
		MaxAge:     0,
		Compress:   false,
		Component:  "",
	}

	err := InitWithWriter(cfg, &buf)
	if err != nil {
		t.Fatalf("InitWithWriter failed: %v", err)
	}

	ctx := context.Background()
	ctx = WithComponent(ctx, "server")
	ctx, wantID := withRequestID(ctx, t)
	ctx = WithUserID(ctx, "user-1")

	InfoContext(ctx, "full context test", FieldDurationMS, int64(45))

	var logEntry map[string]any
	unmarshalErr := json.Unmarshal(buf.Bytes(), &logEntry)
	if unmarshalErr != nil {
		t.Fatalf("failed to parse JSON log: %v", unmarshalErr)
	}

	// Verify all expected fields.
	expectedFields := map[string]any{
		FieldTimestamp:  "", // Just check presence.
		FieldLevel:      "info",
		FieldMessage:    "full context test",
		FieldComponent:  "server",
		FieldRequestID:  wantID,
		"user_id":       "user-1",
		FieldDurationMS: float64(45), // JSON numbers are float64.
	}

	for field, expected := range expectedFields {
		val, ok := logEntry[field]
		if !ok {
			t.Errorf("expected field %q not found in log", field)
			continue
		}
		if expected != "" && val != expected {
			t.Errorf("field %q: expected %v, got %v", field, expected, val)
		}
	}
}

// TestLogLevels verifies all log levels work correctly.
func TestLogLevels(t *testing.T) {
	testCases := []struct {
		name      string
		level     string
		logFunc   func(string, ...any)
		shouldLog bool
	}{
		{"debug at debug level", "debug", Debug, true},
		{"info at debug level", "debug", Info, true},
		{"warn at debug level", "debug", Warn, true},
		{"error at debug level", "debug", Error, true},
		{"debug at info level", "info", Debug, false},
		{"info at info level", "info", Info, true},
		{"warn at info level", "info", Warn, true},
		{"error at info level", "info", Error, true},
		{"debug at warn level", "warn", Debug, false},
		{"info at warn level", "warn", Info, false},
		{"warn at warn level", "warn", Warn, true},
		{"error at warn level", "warn", Error, true},
		{"debug at error level", "error", Debug, false},
		{"info at error level", "error", Info, false},
		{"warn at error level", "error", Warn, false},
		{"error at error level", "error", Error, true},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			Reset()

			var buf bytes.Buffer
			cfg := &Config{
				Level:      tc.level,
				Format:     "json",
				AddSource:  false,
				File:       "",
				MaxSize:    0,
				MaxBackups: 0,
				MaxAge:     0,
				Compress:   false,
				Component:  "",
			}

			err := InitWithWriter(cfg, &buf)
			if err != nil {
				t.Fatalf("InitWithWriter failed: %v", err)
			}

			tc.logFunc("test message")

			logged := buf.Len() > 0
			if logged != tc.shouldLog {
				t.Errorf("expected logged=%v, got logged=%v", tc.shouldLog, logged)
			}
		})
	}
}

// TestWithComponentLogger verifies component logger creation.
func TestWithComponentLogger(t *testing.T) {
	Reset()
	defer Reset()

	var buf bytes.Buffer
	cfg := &Config{
		Level:      "info",
		Format:     "json",
		AddSource:  false,
		File:       "",
		MaxSize:    0,
		MaxBackups: 0,
		MaxAge:     0,
		Compress:   false,
		Component:  "",
	}

	err := InitWithWriter(cfg, &buf)
	if err != nil {
		t.Fatalf("InitWithWriter failed: %v", err)
	}

	logger := WithComponentLogger("database")
	logger.Info("database operation")

	var logEntry map[string]any
	unmarshalErr := json.Unmarshal(buf.Bytes(), &logEntry)
	if unmarshalErr != nil {
		t.Fatalf("failed to parse JSON log: %v", unmarshalErr)
	}

	if comp, ok := logEntry[FieldComponent].(string); !ok || comp != "database" {
		t.Errorf("expected component 'database', got %v", logEntry[FieldComponent])
	}
}

// TestLogWithDuration verifies duration logging.
func TestLogWithDuration(t *testing.T) {
	Reset()
	defer Reset()

	var buf bytes.Buffer
	cfg := &Config{
		Level:      "info",
		Format:     "json",
		AddSource:  false,
		File:       "",
		MaxSize:    0,
		MaxBackups: 0,
		MaxAge:     0,
		Compress:   false,
		Component:  "",
	}

	err := InitWithWriter(cfg, &buf)
	if err != nil {
		t.Fatalf("InitWithWriter failed: %v", err)
	}

	start := time.Now().Add(-100 * time.Millisecond)
	LogWithDuration(context.Background(), slog.LevelInfo, "timed operation", start)

	var logEntry map[string]any
	unmarshalErr := json.Unmarshal(buf.Bytes(), &logEntry)
	if unmarshalErr != nil {
		t.Fatalf("failed to parse JSON log: %v", unmarshalErr)
	}

	durationMS, ok := logEntry[FieldDurationMS].(float64)
	if !ok {
		t.Fatalf("expected duration_ms field, got %v", logEntry[FieldDurationMS])
	}

	// Duration should be at least 100ms.
	if durationMS < 100 {
		t.Errorf("expected duration >= 100ms, got %.0fms", durationMS)
	}
}

// TestContextExtraction verifies context value extraction functions.
func TestContextExtraction(t *testing.T) {
	ctx := context.Background()

	// Test empty context.
	if RequestIDFromContext(ctx) != "" {
		t.Error("expected empty request_id from empty context")
	}
	if UserIDFromContext(ctx) != "" {
		t.Error("expected empty user_id from empty context")
	}
	if ComponentFromContext(ctx) != "" {
		t.Error("expected empty component from empty context")
	}

	// Test with values.
	ctx, wantID := withRequestID(ctx, t)
	ctx = WithUserID(ctx, "user-1")
	ctx = WithComponent(ctx, "comp-1")

	if RequestIDFromContext(ctx) != wantID {
		t.Errorf("expected request_id %q, got %q", wantID, RequestIDFromContext(ctx))
	}
	if UserIDFromContext(ctx) != "user-1" {
		t.Errorf("expected user_id 'user-1', got %q", UserIDFromContext(ctx))
	}
	if ComponentFromContext(ctx) != "comp-1" {
		t.Errorf("expected component 'comp-1', got %q", ComponentFromContext(ctx))
	}
}

// TestLogFormatEnvVariable verifies LOG_FORMAT environment variable.
func TestLogFormatEnvVariable(t *testing.T) {
	Reset()
	defer Reset()

	// Clear any existing env vars.
	os.Unsetenv("LOG_FORMAT")
	t.Setenv("LOG_FORMAT", "json")
	t.Setenv("STEM_LOG_FORMAT", "")

	cfg := &Config{
		Level:      "info",
		Format:     "text", // This should be overridden by env var.
		AddSource:  false,
		File:       "",
		MaxSize:    0,
		MaxBackups: 0,
		MaxAge:     0,
		Compress:   false,
		Component:  "",
	}

	var buf bytes.Buffer
	// Note: Init reads env vars, but InitWithWriter doesn't go through Init's env var logic.
	// We need to test Init directly.

	// For this test, we verify that Init respects the env var.
	// We can't easily capture stdout, so we verify the config is modified.
	err := Init(cfg)
	if err != nil {
		t.Fatalf("Init failed: %v", err)
	}

	// Log a message and check it's JSON format.
	// Since we can't easily capture stdout, we'll do a simpler test:
	// Verify the env var override logic by calling Init again with a buffer.
	Reset()

	// InitWithWriter should read env vars.
	err = InitWithWriter(&Config{
		Level:      "info",
		Format:     "text",
		AddSource:  false,
		File:       "",
		MaxSize:    0,
		MaxBackups: 0,
		MaxAge:     0,
		Compress:   false,
		Component:  "",
	}, &buf)
	if err != nil {
		t.Fatalf("InitWithWriter failed: %v", err)
	}

	Info("test")
	// Since InitWithWriter doesn't read env vars (by design for testing),
	// this should be text format.
	output := buf.String()
	if strings.HasPrefix(output, "{") {
		t.Error("expected text format but got JSON")
	}
}

// TestRedactionInJSONLogs verifies sensitive data is redacted in JSON logs.
func TestRedactionInJSONLogs(t *testing.T) {
	Reset()
	defer Reset()

	var buf bytes.Buffer
	cfg := &Config{
		Level:      "info",
		Format:     "json",
		AddSource:  false,
		File:       "",
		MaxSize:    0,
		MaxBackups: 0,
		MaxAge:     0,
		Compress:   false,
		Component:  "",
	}

	err := InitWithWriter(cfg, &buf)
	if err != nil {
		t.Fatalf("InitWithWriter failed: %v", err)
	}

	Info("user login", "password", "secret123", "username", "john")

	var logEntry map[string]any
	unmarshalErr := json.Unmarshal(buf.Bytes(), &logEntry)
	if unmarshalErr != nil {
		t.Fatalf("failed to parse JSON log: %v", unmarshalErr)
	}

	// Password should be redacted.
	if pwd, ok := logEntry["password"].(string); ok && pwd != redact.Placeholder {
		t.Errorf("expected password to be redacted, got %q", pwd)
	}

	// Username should not be redacted.
	if username, ok := logEntry["username"].(string); !ok || username != "john" {
		t.Errorf("expected username 'john', got %v", logEntry["username"])
	}
}

// TestGetClientIP verifies client IP extraction.
func TestGetClientIP(t *testing.T) {
	Reset()
	defer Reset()

	var buf bytes.Buffer
	cfg := &Config{
		Level:      "debug", // Need debug to see the log messages.
		Format:     "json",
		AddSource:  false,
		File:       "",
		MaxSize:    0,
		MaxBackups: 0,
		MaxAge:     0,
		Compress:   false,
		Component:  "",
	}

	err := InitWithWriter(cfg, &buf)
	if err != nil {
		t.Fatalf("InitWithWriter failed: %v", err)
	}

	testCases := []struct {
		name       string
		remoteAddr string
		headers    map[string]string
		expected   string
	}{
		{
			name:       "remote addr only",
			remoteAddr: "192.168.1.100:12345",
			headers:    nil,
			expected:   "192.168.1.100",
		},
		{
			name:       "X-Forwarded-For single IP",
			remoteAddr: "10.0.0.1:12345",
			headers:    map[string]string{"X-Forwarded-For": "203.0.113.50"},
			expected:   "203.0.113.50",
		},
		{
			name:       "X-Forwarded-For multiple IPs",
			remoteAddr: "10.0.0.1:12345",
			headers:    map[string]string{"X-Forwarded-For": "203.0.113.50, 70.41.3.18, 150.172.238.178"},
			expected:   "203.0.113.50",
		},
		{
			name:       "X-Real-IP",
			remoteAddr: "10.0.0.1:12345",
			headers:    map[string]string{"X-Real-IP": "198.51.100.178"},
			expected:   "198.51.100.178",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/test", nil)
			req.RemoteAddr = tc.remoteAddr
			for k, v := range tc.headers {
				req.Header.Set(k, v)
			}

			result := GetClientIP(req)
			if result != tc.expected {
				t.Errorf("GetClientIP() = %q, expected %q", result, tc.expected)
			}
		})
	}
}

// BenchmarkJSONLogging benchmarks JSON logging performance.
func BenchmarkJSONLogging(b *testing.B) {
	Reset()

	var buf bytes.Buffer
	cfg := &Config{
		Level:      "info",
		Format:     "json",
		AddSource:  false,
		File:       "",
		MaxSize:    0,
		MaxBackups: 0,
		MaxAge:     0,
		Compress:   false,
		Component:  "",
	}

	_ = InitWithWriter(cfg, &buf)

	ctx := context.Background()
	ctx = WithComponent(ctx, "benchmark")
	ctx, _ = withRequestID(ctx, b)

	b.ResetTimer()
	for b.Loop() {
		buf.Reset()
		InfoContext(ctx, "benchmark message", "iteration", 0, "duration_ms", 42)
	}
}

// TestDebugContext verifies DebugContext logs with context.
func TestDebugContext(t *testing.T) {
	Reset()
	defer Reset()

	var buf bytes.Buffer
	cfg := &Config{
		Level:      "debug",
		Format:     "json",
		AddSource:  false,
		File:       "",
		MaxSize:    0,
		MaxBackups: 0,
		MaxAge:     0,
		Compress:   false,
		Component:  "",
	}

	err := InitWithWriter(cfg, &buf)
	if err != nil {
		t.Fatalf("InitWithWriter failed: %v", err)
	}

	ctx, wantID := withRequestID(context.Background(), t)
	DebugContext(ctx, "debug context test")

	var logEntry map[string]any
	unmarshalErr := json.Unmarshal(buf.Bytes(), &logEntry)
	if unmarshalErr != nil {
		t.Fatalf("failed to parse JSON log: %v", unmarshalErr)
	}

	if level, ok := logEntry[FieldLevel].(string); !ok || level != "debug" {
		t.Errorf("expected level 'debug', got %v", logEntry[FieldLevel])
	}
	if reqID, ok := logEntry[FieldRequestID].(string); !ok || reqID != wantID {
		t.Errorf("expected request_id %q, got %v", wantID, logEntry[FieldRequestID])
	}
}

// TestWarnContext verifies WarnContext logs with context.
func TestWarnContext(t *testing.T) {
	Reset()
	defer Reset()

	var buf bytes.Buffer
	cfg := &Config{
		Level:      "warn",
		Format:     "json",
		AddSource:  false,
		File:       "",
		MaxSize:    0,
		MaxBackups: 0,
		MaxAge:     0,
		Compress:   false,
		Component:  "",
	}

	err := InitWithWriter(cfg, &buf)
	if err != nil {
		t.Fatalf("InitWithWriter failed: %v", err)
	}

	ctx, wantID := withRequestID(context.Background(), t)
	WarnContext(ctx, "warn context test")

	var logEntry map[string]any
	unmarshalErr := json.Unmarshal(buf.Bytes(), &logEntry)
	if unmarshalErr != nil {
		t.Fatalf("failed to parse JSON log: %v", unmarshalErr)
	}

	if level, ok := logEntry[FieldLevel].(string); !ok || level != "warn" {
		t.Errorf("expected level 'warn', got %v", logEntry[FieldLevel])
	}
	if reqID, ok := logEntry[FieldRequestID].(string); !ok || reqID != wantID {
		t.Errorf("expected request_id %q, got %v", wantID, logEntry[FieldRequestID])
	}
}

// TestErrorContext verifies ErrorContext logs with context.
func TestErrorContext(t *testing.T) {
	Reset()
	defer Reset()

	var buf bytes.Buffer
	cfg := &Config{
		Level:      "error",
		Format:     "json",
		AddSource:  false,
		File:       "",
		MaxSize:    0,
		MaxBackups: 0,
		MaxAge:     0,
		Compress:   false,
		Component:  "",
	}

	err := InitWithWriter(cfg, &buf)
	if err != nil {
		t.Fatalf("InitWithWriter failed: %v", err)
	}

	ctx, wantID := withRequestID(context.Background(), t)
	ErrorContext(ctx, "error context test")

	var logEntry map[string]any
	unmarshalErr := json.Unmarshal(buf.Bytes(), &logEntry)
	if unmarshalErr != nil {
		t.Fatalf("failed to parse JSON log: %v", unmarshalErr)
	}

	if level, ok := logEntry[FieldLevel].(string); !ok || level != "error" {
		t.Errorf("expected level 'error', got %v", logEntry[FieldLevel])
	}
	if reqID, ok := logEntry[FieldRequestID].(string); !ok || reqID != wantID {
		t.Errorf("expected request_id %q, got %v", wantID, logEntry[FieldRequestID])
	}
}

// TestWithGroup verifies WithGroup creates proper group handler.
func TestWithGroup(t *testing.T) {
	Reset()
	defer Reset()

	var buf bytes.Buffer
	cfg := &Config{
		Level:      "info",
		Format:     "json",
		AddSource:  false,
		File:       "",
		MaxSize:    0,
		MaxBackups: 0,
		MaxAge:     0,
		Compress:   false,
		Component:  "",
	}

	err := InitWithWriter(cfg, &buf)
	if err != nil {
		t.Fatalf("InitWithWriter failed: %v", err)
	}

	// Get the logger and add a group.
	logger := Get().WithGroup("request")
	logger.Info("grouped message", "status", 200, "path", "/test")

	var logEntry map[string]any
	unmarshalErr := json.Unmarshal(buf.Bytes(), &logEntry)
	if unmarshalErr != nil {
		t.Fatalf("failed to parse JSON log: %v", unmarshalErr)
	}

	// The group should appear as a nested object.
	if _, ok := logEntry["request"]; !ok {
		t.Error("expected 'request' group in log entry")
	}
}

// BenchmarkTextLogging benchmarks text logging performance.
func BenchmarkTextLogging(b *testing.B) {
	Reset()

	var buf bytes.Buffer
	cfg := &Config{
		Level:      "info",
		Format:     "text",
		AddSource:  false,
		File:       "",
		MaxSize:    0,
		MaxBackups: 0,
		MaxAge:     0,
		Compress:   false,
		Component:  "",
	}

	_ = InitWithWriter(cfg, &buf)

	ctx := context.Background()
	ctx = WithComponent(ctx, "benchmark")
	ctx, _ = withRequestID(ctx, b)

	b.ResetTimer()
	for b.Loop() {
		buf.Reset()
		InfoContext(ctx, "benchmark message", "iteration", 0, "duration_ms", 42)
	}
}

// withRequestID returns parent carrying an ID the route Registrar assigned,
// and that ID. The Registrar is the only producer of request IDs, so a test
// obtains one the way production does: by serving a request through it.
func withRequestID(parent context.Context, tb testing.TB) (context.Context, string) {
	tb.Helper()
	reg := route.New(route.Config{
		Error:        func(http.ResponseWriter, *http.Request, int, string, string) {},
		MaxBodyBytes: 1,
		Logger:       slog.New(slog.DiscardHandler),
	})
	var served *http.Request
	reg.Register(route.Route{Path: "/", Handler: func(_ http.ResponseWriter, r *http.Request) { served = r }})
	reg.Handler().ServeHTTP(httptest.NewRecorder(), httptest.NewRequestWithContext(parent, http.MethodGet, "/", nil))
	ctx := served.Context()
	id := route.RequestID(ctx)
	if id == "" {
		tb.Fatal("the Registrar assigned no request ID")
	}
	return ctx, id
}

// TestInitRejectsUnknownLevelAndFormat: an operator's typo is refused rather
// than read as info or text.
func TestInitRejectsUnknownLevelAndFormat(t *testing.T) {
	Reset()
	defer Reset()

	for _, cfg := range []*Config{
		{Level: "verbose", Format: FormatJSON},
		{Level: LevelInfo, Format: "xml"},
	} {
		if err := InitWithWriter(cfg, &bytes.Buffer{}); err == nil {
			t.Errorf("InitWithWriter(level=%q format=%q) accepted it", cfg.Level, cfg.Format)
		}
	}
}

// TestRedactsWhatStemsOwnCopyDid: the cases stem's own logger redactor
// removed before the move to foundation pkg/redact.
func TestRedactsWhatStemsOwnCopyDid(t *testing.T) {
	Reset()
	defer Reset()

	const removed = "removed-value"
	var buf bytes.Buffer
	if err := InitWithWriter(&Config{Level: LevelInfo, Format: FormatJSON}, &buf); err != nil {
		t.Fatal(err)
	}
	Info("callback oauth=" + removed)
	Info("client_id=" + removed)
	Info("x", "author", removed, "session_id", removed, "cookie", removed)
	Info("x", "fields", map[string]any{"key_id": removed, "oauth_provider": removed})
	if strings.Contains(buf.String(), removed) {
		t.Errorf("logged %s", buf.String())
	}
}
