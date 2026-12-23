// SPDX-License-Identifier: BUSL-1.1

// Package daemonclient talks to a running Stem daemon over its own HTTPS
// API (#1166).
//
// `stem test` and `stem reflect` are clients of the daemon, not a second
// orchestration path: the daemon owns every run, and the CLI and the web UI
// see the same run ID, progress, result and terminal state because they are
// reading the same run. There is deliberately no standalone fallback — a CLI
// that quietly opened its own dataplane when the daemon was unreachable
// would be the second path this package exists to remove.
//
// Request and response types are the daemon's own (internal/api), not copies:
// a second declaration of the wire contract is a second thing to drift.
package daemonclient

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/MustardSeedNetworks/roots/pkg/apierr"
	"github.com/MustardSeedNetworks/roots/pkg/httpserver"
	fndlicense "github.com/MustardSeedNetworks/roots/pkg/license"

	"github.com/MustardSeedNetworks/stem/internal/api"
	"github.com/MustardSeedNetworks/stem/internal/daemonconn"
	"github.com/MustardSeedNetworks/stem/internal/linkspeed"
)

const (
	// requestTimeout bounds a single control request. Runs are observed by
	// polling, so no request here waits on a test to finish.
	requestTimeout = 30 * time.Second

	// maxResponseBytes caps what a client will read from one response.
	maxResponseBytes = 4 << 20

	csrfHeader = "X-Csrf-Token"

	pathStart              = "/api/v1/test/start"
	pathStop               = "/api/v1/test/stop"
	pathStats              = "/api/v1/stats"
	pathCSRF               = "/api/v1/auth/csrf-token"
	pathResult             = "/api/v1/test/result"
	pathLicense            = "/api/v1/license"
	pathReportKey          = "/api/v1/report-key"
	pathLicenseActivate    = "/api/v1/license/activate"
	pathLicenseTrial       = "/api/v1/license/trial"
	pathReflectorStats     = "/api/v1/reflector/stats"
	pathInterfaceSpeed     = "/api/v1/interfaces/speed"
	pathReflectorConfig    = "/api/v1/reflector/config"
	pathReflectorAutostart = "/api/v1/reflector/autostart"
	pathBuildVersion       = "/__version"
)

// ErrNotSetUp reports a daemon with no administrator yet. It publishes no CLI
// credential until setup gives it an identity to speak for.
var ErrNotSetUp = errors.New("the daemon has no administrator yet: open its web page and enter the setup " +
	"code, or stop the service and run `stem setup --generate-password`, then retry")

// errUnauthorized marks the daemon refusing the credential, so do can reload
// the descriptor and retry once. The operator sees the daemon's own message.
var errUnauthorized = errors.New("unauthorized")

// Client is an authenticated connection to one daemon.
type Client struct {
	baseURL string
	token   string
	http    *http.Client
	csrf    string

	// pin is the leaf fingerprint the client accepts, empty for a client
	// given an explicit URL, which checks a chain instead.
	pin string

	// reload re-reads the descriptor this client was opened from. The
	// daemon rotates its token every 12 hours and mints a fresh one on
	// restart, so a client holding the old one should pick up the published
	// replacement rather than failing with a valid descriptor on disk
	// (#1179). Nil for a client given an explicit URL and token: there is
	// no descriptor of its own to re-read, and reading some other daemon's
	// file off this host would be worse than the 401.
	reload func() (daemonconn.Descriptor, error)
}

// Terminal reports whether a run state has stopped moving, so a watcher can
// stop polling. Anything not known to be in flight counts as terminal: a
// watcher that guesses wrong in the other direction never returns.
func Terminal(state string) bool {
	switch state {
	case "running", "starting":
		return false
	default:
		return true
	}
}

// Open connects to the daemon that published a descriptor in dataDir.
func Open(dataDir string) (*Client, error) {
	descriptor, err := daemonconn.Read(dataDir)
	if err != nil {
		return nil, err
	}
	return newLocalClient(descriptor, func() (daemonconn.Descriptor, error) {
		return daemonconn.Read(dataDir)
	})
}

// Discover connects to the running daemon on this host, wherever it keeps
// its state. It fails rather than falling back to a local dataplane: the
// daemon is the single owner of a run (#1166).
func Discover() (*Client, error) {
	descriptor, err := daemonconn.Discover()
	if err != nil {
		return nil, err
	}
	return newLocalClient(descriptor, daemonconn.Discover)
}

// OpenRemote connects to a daemon named explicitly rather than discovered,
// for the case where the CLI and the daemon are on different hosts. caFile
// may be empty when the daemon serves a certificate the system already
// trusts.
func OpenRemote(baseURL, token, caFile string) (*Client, error) {
	return newClient(Target{URL: baseURL, CAFile: caFile}, token, nil)
}

func newClient(target Target, token string, reload func() (daemonconn.Descriptor, error)) (*Client, error) {
	tlsConfig, err := clientTLSConfig(target)
	if err != nil {
		return nil, err
	}
	return &Client{
		baseURL: target.URL,
		token:   token,
		pin:     target.Fingerprint,
		reload:  reload,
		http: &http.Client{
			Timeout:   requestTimeout,
			Transport: &http.Transport{TLSClientConfig: tlsConfig},
		},
	}, nil
}

func newLocalClient(d daemonconn.Descriptor, reload func() (daemonconn.Descriptor, error)) (*Client, error) {
	return newClient(LocalTarget(d), d.Token, reload)
}

// LocalTarget is how to reach the daemon that published d on this host.
func LocalTarget(d daemonconn.Descriptor) Target {
	return Target{URL: d.URL, Fingerprint: d.TLSFingerprint}
}

// clientTLSConfig decides what certificate the client accepts. A local
// daemon's descriptor pins the leaf it serves, which holds whatever the
// certificate is: the self-signed default chains to nothing, and an
// operator's certificate names the host's public name, not the loopback
// address the CLI dials. A remote daemon is checked the ordinary way,
// against caFile or the system roots. Skipping verification outright would
// accept anything on the port, which is precisely what either check prevents.
func clientTLSConfig(target Target) (*tls.Config, error) {
	if target.Fingerprint != "" {
		return httpserver.PinnedClientConfig(target.Fingerprint), nil
	}
	cfg := &tls.Config{MinVersion: tls.VersionTLS12}
	if target.CAFile == "" {
		return cfg, nil
	}
	pemBytes, err := os.ReadFile(target.CAFile) // #nosec G304 -- path named by the operator with --cacert
	if err != nil {
		return nil, fmt.Errorf("read daemon certificate %s: %w", target.CAFile, err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(pemBytes) {
		return nil, fmt.Errorf("daemon certificate %s holds no usable certificate", target.CAFile)
	}
	cfg.RootCAs = pool
	return cfg, nil
}

// Start submits a run plan and returns the run ID the daemon issued — the
// same ID the web UI shows for this run.
func (c *Client) Start(ctx context.Context, req api.TestStartRequest) (string, error) {
	var response struct {
		Status  string `json:"status"`
		SuiteID string `json:"suiteId"`
		Message string `json:"message"`
	}
	if err := c.do(ctx, http.MethodPost, pathStart, req, &response); err != nil {
		return "", err
	}
	return response.SuiteID, nil
}

// StartReflector starts the daemon-owned reflector and returns the run ID
// naming it — the same run the web UI shows. The reflector is a run like any
// other here, so one owner arbitrates the interface. The filters are this
// run's alone: the daemon saves nothing.
func (c *Client) StartReflector(
	ctx context.Context, iface, profile string, filters api.ReflectorFilters,
) (string, error) {
	return c.Start(ctx, api.TestStartRequest{
		Interface: iface,
		Profile:   profile,
		Reflector: &filters,
		Tests:     []api.TestStepRequest{{TestType: "reflect"}},
	})
}

// ConfigureReflector saves the reflector settings an operator asked for
// before it starts. The daemon refuses a change while the reflector is
// running, so this is a pre-start step.
// The returned warning is a part of the change that did not take (the
// daemon applied it but could not save it), empty when all of it took.
func (c *Client) ConfigureReflector(ctx context.Context, cfg api.ReflectorConfig) (string, error) {
	var response api.StatusResponse
	if err := c.do(ctx, http.MethodPost, pathReflectorConfig, cfg, &response); err != nil {
		return "", err
	}
	return response.Warning, nil
}

// EnterLinkSpeed records the speed of an interface's link for tests to go by, or with
// 0 goes back to what the driver reports. It returns the speed that then counts,
// whose Mbps is 0 when nobody says.
func (c *Client) EnterLinkSpeed(ctx context.Context, iface string, mbps float64) (linkspeed.Speed, error) {
	var speed linkspeed.Speed
	req := api.InterfaceSpeedRequest{Name: iface, Mbps: mbps}
	return speed, c.do(ctx, http.MethodPost, pathInterfaceSpeed, req, &speed)
}

// ReflectorConfig reads the saved reflector configuration, which is what the
// daemon starts at boot when its Autostart is on.
func (c *Client) ReflectorConfig(ctx context.Context) (api.ReflectorConfig, error) {
	var cfg api.ReflectorConfig
	if err := c.do(ctx, http.MethodGet, pathReflectorConfig, nil, &cfg); err != nil {
		return api.ReflectorConfig{}, err
	}
	return cfg, nil
}

// DisableReflectorAutostart turns the reflector's start at boot off and keeps
// the rest of its configuration, which it returns.
func (c *Client) DisableReflectorAutostart(ctx context.Context) (api.ReflectorConfig, error) {
	var cfg api.ReflectorConfig
	off := api.ReflectorAutostartRequest{Enabled: false}
	if err := c.do(ctx, http.MethodPost, pathReflectorAutostart, off, &cfg); err != nil {
		return api.ReflectorConfig{}, err
	}
	return cfg, nil
}

// ReflectorStats reports the reflector's counters.
func (c *Client) ReflectorStats(ctx context.Context) (api.ReflectorStats, error) {
	var stats api.ReflectorStats
	if err := c.do(ctx, http.MethodGet, pathReflectorStats, nil, &stats); err != nil {
		return api.ReflectorStats{}, err
	}
	return stats, nil
}

// Build returns the daemon's /__version fields: version, commit, buildTime,
// uiBuildHash. The route needs no credential, so it answers a daemon still
// waiting for setup too: the update health check asks it right after a
// restart, before anyone may have set up the install (#2376).
func (c *Client) Build(ctx context.Context) (map[string]string, error) {
	var build map[string]string
	if err := c.attempt(ctx, http.MethodGet, pathBuildVersion, nil, &build); err != nil {
		return nil, err
	}
	return build, nil
}

// Status reports the daemon's current run state.
func (c *Client) Status(ctx context.Context) (api.Stats, error) {
	var status api.Stats
	if err := c.do(ctx, http.MethodGet, pathStats, nil, &status); err != nil {
		return api.Stats{}, err
	}
	return status, nil
}

// Result returns the outcome the daemon recorded for the last run.
func (c *Client) Result(ctx context.Context) (api.TestResultResponse, error) {
	var result api.TestResultResponse
	if err := c.do(ctx, http.MethodGet, pathResult, nil, &result); err != nil {
		return api.TestResultResponse{}, err
	}
	return result, nil
}

// License reports the entitlement state the daemon is acting on. Reading the
// file instead would describe a licence that is not in force: the daemon
// caches its manager, so the file and the running entitlement diverge the
// moment either side writes (#1335).
func (c *Client) License(ctx context.Context) (api.LicenseStatus, error) {
	var status api.LicenseStatus
	if err := c.do(ctx, http.MethodGet, pathLicense, nil, &status); err != nil {
		return api.LicenseStatus{}, err
	}
	return status, nil
}

// ActivateLicense hands a key to the daemon and returns the daemon's verdict.
// The verdict is the daemon's to give: it owns the manager that would have to
// honour the key.
func (c *Client) ActivateLicense(ctx context.Context, key string) (fndlicense.ActivationResult, error) {
	var result fndlicense.ActivationResult
	req := api.LicenseActivateRequest{LicenseKey: key}
	if err := c.do(ctx, http.MethodPost, pathLicenseActivate, req, &result); err != nil {
		return fndlicense.ActivationResult{}, err
	}
	return result, nil
}

// StartTrial starts the trial clock in the daemon.
func (c *Client) StartTrial(ctx context.Context) (fndlicense.ActivationResult, error) {
	var result fndlicense.ActivationResult
	if err := c.do(ctx, http.MethodPost, pathLicenseTrial, struct{}{}, &result); err != nil {
		return fndlicense.ActivationResult{}, err
	}
	return result, nil
}

// DeactivateLicense removes the activation the daemon holds.
func (c *Client) DeactivateLicense(ctx context.Context) error {
	return c.do(ctx, http.MethodDelete, pathLicense, nil, nil)
}

// ReportKey reads the public side of the key that signs the daemon's reports.
func (c *Client) ReportKey(ctx context.Context) (api.ReportKey, error) {
	var key api.ReportKey
	if err := c.do(ctx, http.MethodGet, pathReportKey, nil, &key); err != nil {
		return api.ReportKey{}, err
	}
	return key, nil
}

// Stop cancels the running test or reflector.
func (c *Client) Stop(ctx context.Context) error {
	return c.do(ctx, http.MethodPost, pathStop, struct{}{}, nil)
}

// do performs one authenticated request, reloading the descriptor and
// retrying once if the daemon refuses the credential or serves a certificate
// other than the pinned one. The daemon rotates its token on a timer and on
// restart, and a restart may serve a new certificate, so either usually means
// "the daemon moved on", not "you may not". Exactly one retry: a genuinely
// revoked credential or a foreign certificate has to surface rather than loop.
func (c *Client) do(ctx context.Context, method, path string, body, out any) error {
	if c.token == "" && !c.reloadToken() {
		return ErrNotSetUp
	}
	err := c.attempt(ctx, method, path, body, out)
	if (!errors.Is(err, errUnauthorized) && !errors.Is(err, httpserver.ErrPinMismatch)) || c.reload == nil {
		return err
	}

	descriptor, reloadErr := c.reload()
	if reloadErr != nil {
		return err // report the refusal, not the failure to re-read it
	}
	if descriptor.Token == c.token && descriptor.TLSFingerprint == c.pin {
		return err // same credential and certificate; the daemon means it
	}
	c.adopt(descriptor)
	return c.attempt(ctx, method, path, body, out)
}

// reloadToken picks up a credential published since this client was opened,
// as setup does on a daemon that had none. It reports whether the client now
// holds one.
func (c *Client) reloadToken() bool {
	if c.reload == nil {
		return false
	}
	descriptor, err := c.reload()
	if err != nil || descriptor.Token == "" {
		return false
	}
	c.adopt(descriptor)
	return true
}

// adopt switches the client to a freshly read descriptor: its credential, its
// URL and the certificate it pins.
func (c *Client) adopt(d daemonconn.Descriptor) {
	if d.TLSFingerprint != c.pin {
		c.http.CloseIdleConnections()
		c.http.Transport = &http.Transport{TLSClientConfig: httpserver.PinnedClientConfig(d.TLSFingerprint)}
		c.pin = d.TLSFingerprint
	}
	c.token, c.baseURL = d.Token, d.URL
	c.csrf = "" // the CSRF token is keyed to the old bearer
}

func (c *Client) attempt(ctx context.Context, method, path string, body, out any) error {
	if method != http.MethodGet && c.csrf == "" {
		if err := c.fetchCSRF(ctx); err != nil {
			return err
		}
	}

	var payload io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("encode request: %w", err)
		}
		payload = bytes.NewReader(encoded)
	}

	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, payload)
	if err != nil {
		return fmt.Errorf("build request: %w", err)
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.csrf != "" {
		req.Header.Set(csrfHeader, c.csrf)
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("reach the daemon at %s: %w", c.baseURL, err)
	}
	defer func() { _ = resp.Body.Close() }()

	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return fmt.Errorf("read daemon response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return errorForStatus(resp.StatusCode, data)
	}
	if out == nil {
		return nil
	}
	if decodeErr := json.Unmarshal(data, out); decodeErr != nil {
		return fmt.Errorf("decode daemon response: %w", decodeErr)
	}
	return nil
}

func (c *Client) fetchCSRF(ctx context.Context) error {
	var response struct {
		Token string `json:"token"`
	}
	if err := c.do(ctx, http.MethodGet, pathCSRF, nil, &response); err != nil {
		return fmt.Errorf("fetch CSRF token: %w", err)
	}
	if response.Token == "" {
		return errors.New("daemon returned an empty CSRF token")
	}
	c.csrf = response.Token
	return nil
}

// errorForStatus returns the daemon's refusal as the *apierr.Error it wrote,
// so the CLI prints the daemon's message and next step rather than a status
// code. A body that is not the fleet shape (a proxy, a daemon from another
// build) still names the status and where to look.
func errorForStatus(status int, body []byte) error {
	var wire apierr.Body
	if json.Unmarshal(body, &wire) != nil || !wire.Code.Valid() || wire.Message == "" {
		e := apierr.New(
			apierr.Unavailable,
			fmt.Sprintf("The daemon answered HTTP %d without an explanation.", status),
			"Check the daemon log with `stem logs`, and that this CLI and the daemon are the same version (`stem version`).",
		)
		if text := strings.TrimSpace(string(body)); text != "" {
			e = e.WithCause(errors.New(text))
		}
		return e
	}
	e := apierr.New(wire.Code, wire.Message, wire.Hint).WithField(wire.Field).
		WithRetryAfter(time.Duration(wire.RetryAfter) * time.Second)
	if status == http.StatusUnauthorized {
		e = e.WithCause(errUnauthorized)
	}
	return e
}
