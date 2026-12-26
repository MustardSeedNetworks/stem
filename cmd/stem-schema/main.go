// stem-schema generates JSON Schemas for stem's HTTP API request DTOs
// directly from the Go types, so the wire contract documented in
// docs/schemas/ stays in sync with internal/api/.
//
// Mirrors the pattern documented in ADR 0001 of MustardSeedNetworks/niac-go
// (docs/adr/0001-schema-generation-from-go-structs.md). Each top-level
// DTO becomes its own schema file under docs/schemas/api/; clients and
// future TypeScript codegen can consume them as a stable contract.
//
// Usage:
//
//	stem-schema -o docs/schemas/api
//
// The output directory is created if it doesn't exist. Existing files
// are overwritten — this command is the source of truth.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"

	"github.com/invopop/jsonschema"

	"github.com/MustardSeedNetworks/stem/internal/api"
	"github.com/MustardSeedNetworks/stem/internal/campaign"
	"github.com/MustardSeedNetworks/stem/internal/hostready"
	"github.com/MustardSeedNetworks/stem/internal/netif"
	reflectorConfig "github.com/MustardSeedNetworks/stem/internal/reflector/config"
	"github.com/MustardSeedNetworks/stem/internal/runstore"
)

// schemaTarget pairs a Go DTO with the on-disk filename it should be
// written to. Adding a DTO to this list is the only step required to
// generate a schema for it; the generator handles the rest.
type schemaTarget struct {
	value    any    // pointer to a zero-value of the DTO
	filename string // filename without directory (e.g., "login.schema.json")
	title    string // human-readable schema title
}

// pairingTargets are both halves of pairing with a reflector (ADR-0017).
func pairingTargets() []schemaTarget {
	return []schemaTarget{
		{
			// The Reflector page's Pairing card (ADR-0017). It has no code in
			// it: only the answer that makes a code does.
			value:    &api.ReflectorPairing{},
			filename: "reflector-pairing.schema.json",
			title:    "ReflectorPairing",
		},
		{
			value:    &api.ReflectorPairingCode{},
			filename: "reflector-pairing-code.schema.json",
			title:    "ReflectorPairingCode",
		},
	}
}

// updateTargets are what Settings > Updates reads.
func updateTargets() []schemaTarget {
	return []schemaTarget{
		{
			// Settings > Updates (ADR-0012): the mode, the newest release,
			// the last attempt and the rollback point.
			value:    &api.UpdateState{},
			filename: "update-state.schema.json",
			title:    "UpdateState",
		},
		{
			// Settings > Updates: the release notes up to the newer release.
			value:    &api.UpdateChangelog{},
			filename: "update-changelog.schema.json",
			title:    "UpdateChangelog",
		},
		{
			// Settings > Updates: what an undone release logged last.
			value:    &api.UpdateUndoneLog{},
			filename: "update-undone-log.schema.json",
			title:    "UpdateUndoneLog",
		},
	}
}

// schemaTargets returns the DTOs we currently publish schemas for.
//
// Requests: the auth + license + mode DTOs — the surface that
// carries `validate:` tags (#268). Responses: the DTOs the UI reads on
// every poll. Those were hand-transcribed into ui/src/types/api.ts and
// compared to nothing, which is how a TypeScript-only Stats.errorMessage
// survived (#1251); generating them is what makes a Go field added
// without its TS counterpart fail the types-drift check.
//
// Function rather than package-level var to keep gochecknoglobals
// happy and to make the list lazily constructed.
func schemaTargets() []schemaTarget {
	return slices.Concat(deviceTargets(), pairingTargets(), updateTargets(), []schemaTarget{
		{
			value:    &api.AuthLoginRequest{},
			filename: "auth-login.schema.json",
			title:    "AuthLoginRequest",
		},
		{
			value:    &api.AuthRefreshRequest{},
			filename: "auth-refresh.schema.json",
			title:    "AuthRefreshRequest",
		},
		{
			value:    &api.ModeRequest{},
			filename: "mode.schema.json",
			title:    "ModeRequest",
		},
		{
			// What the reflector starts with, as the UI's start-at-boot
			// switch reads and saves it.
			value:    &api.ReflectorConfig{},
			filename: "reflector-config.schema.json",
			title:    "ReflectorConfig",
		},
		{
			value:    &api.ReadinessResponse{},
			filename: "readiness.schema.json",
			title:    "ReadinessResponse",
		},
		{
			value:    &api.LicenseActivateRequest{},
			filename: "license-activate.schema.json",
			title:    "LicenseActivateRequest",
		},
		{
			value:    &api.AuthLoginResponse{},
			filename: "auth-login-response.schema.json",
			title:    "AuthLoginResponse",
		},
		{
			value:    &api.Stats{},
			filename: "stats.schema.json",
			title:    "Stats",
		},
		{
			// The licence panel and every module gate read this, and both
			// hand-typed it until UI-STEM-15: the TS copy was missing
			// platform, licenseKey and message, and made expiresAt
			// required where the DTO omits a zero time.
			value:    &api.LicenseStatus{},
			filename: "license-status.schema.json",
			title:    "LicenseStatus",
		},
		{
			value:    &api.TestResultResponse{},
			filename: "test-result.schema.json",
			title:    "TestResultResponse",
		},
		{
			// One run of GET /api/v1/runs; its result, when asked for, is a
			// TestResultResponse.
			value:    &runstore.Run{},
			filename: "stored-run.schema.json",
			title:    "StoredRun",
		},
		{
			// Settings > Daemon > Reports: the key that signs reports.
			value:    &api.ReportKey{},
			filename: "report-key.schema.json",
			title:    "ReportKey",
		},
		{
			// Settings > Account > API tokens: the tokens in force.
			value:    &api.TokenList{},
			filename: "api-token-list.schema.json",
			title:    "APITokenList",
		},
		{
			// A new token, the only answer that carries one.
			value:    &api.TokenCreated{},
			filename: "api-token-created.schema.json",
			title:    "APITokenCreated",
		},
		{
			// The choices of the Results page's Create report dialog.
			value:    &api.RunReportRequest{},
			filename: "run-report-request.schema.json",
			title:    "RunReportRequest",
		},
		{
			// The Reflector page's Host readiness card (ADR-0014): the
			// handler writes hostready's report straight to the wire.
			value:    &hostready.Report{},
			filename: "host-readiness.schema.json",
			title:    "HostReadiness",
		},
		{
			// The /api/v1/interfaces handler writes netif's type straight
			// to the wire, so that is the DTO, package boundary or not.
			value:    &netif.InterfaceInfo{},
			filename: "interface-info.schema.json",
			title:    "InterfaceInfo",
		},
	})
}

// deviceTargets are the saved devices and the campaigns over them.
func deviceTargets() []schemaTarget {
	return []schemaTarget{
		{
			// The Devices page: the saved reflectors.
			value:    &api.DeviceList{},
			filename: "device-list.schema.json",
			title:    "DeviceList",
		},
		{
			// The campaigns, newest first.
			value:    &api.CampaignList{},
			filename: "campaign-list.schema.json",
			title:    "CampaignList",
		},
		{
			// One campaign: its plan and what each device came to.
			value:    &campaign.Campaign{},
			filename: "campaign.schema.json",
			title:    "Campaign",
		},
		{
			// The Devices page: whether a reflector answers.
			value:    &api.DeviceProbe{},
			filename: "device-probe.schema.json",
			title:    "DeviceProbe",
		},
	}
}

// rawPlan describes a campaign's plan, which is JSON as its request had it.
func rawPlan(t reflect.Type) *jsonschema.Schema {
	if t != reflect.TypeFor[campaign.Plan]() {
		return nil
	}
	return &jsonschema.Schema{Type: "array", Items: jsonschema.TrueSchema}
}

func main() {
	outDir := flag.String("o", "docs/schemas/api", "output directory")
	flag.Parse()

	// 0o750 is the strictest mode that still lets the operator's group
	// list the dir; gosec G301 flags anything looser.
	if err := os.MkdirAll(*outDir, 0o750); err != nil {
		fmt.Fprintf(os.Stderr, "mkdir %s: %v\n", *outDir, err)
		os.Exit(1)
	}

	reflector := newReflector()

	for _, target := range schemaTargets() {
		schema := reflector.Reflect(target.value)
		listProfiles(schema)
		schema.Title = target.title
		schema.Description = fmt.Sprintf(
			"%s — generated from the Go struct in internal/api; refresh with `make schema` after struct changes.",
			target.title,
		)
		schema.ID = jsonschema.ID(fmt.Sprintf(
			"https://raw.githubusercontent.com/MustardSeedNetworks/stem/main/docs/schemas/api/%s",
			target.filename,
		))

		data, err := json.MarshalIndent(schema, "", "  ")
		if err != nil {
			fmt.Fprintf(os.Stderr, "marshal %s: %v\n", target.filename, err)
			os.Exit(1)
		}
		data = append(data, '\n')

		path := filepath.Join(*outDir, target.filename)
		if writeErr := os.WriteFile(path, data, 0o600); writeErr != nil {
			fmt.Fprintf(os.Stderr, "write %s: %v\n", path, writeErr)
			os.Exit(1)
		}
		// Routed through stderr so stdout stays reserved for generator
		// output downstream tooling might consume; the trailing summary
		// is operator feedback, not data.
		fmt.Fprintf(os.Stderr, "wrote %s\n", path)
	}
}

// listProfiles names the reflector's profiles in a schema that carries its
// configuration, so the UI's generated type is the daemon's list.
func listProfiles(schema *jsonschema.Schema) {
	config, ok := schema.Definitions["ReflectorConfig"]
	if !ok {
		return
	}
	profile, _ := config.Properties.Get("profile")
	for _, name := range reflectorConfig.Profiles() {
		profile.Enum = append(profile.Enum, name)
	}
}

// newReflector returns a jsonschema.Reflector configured for HTTP API
// DTOs:
//
//   - FieldNameTag: "json" — schemas reflect the wire format clients see,
//     not the Go field casing
//   - AllowAdditionalProperties: false — schemas match the
//     DisallowUnknownFields posture in decodeJSONStrict
//   - Anonymous: true — nested types are inlined rather than producing
//     $ref indirection, which makes schemas easier to consume by tools
//     that don't resolve refs across files
func newReflector() *jsonschema.Reflector {
	r := &jsonschema.Reflector{
		Mapper:                    rawPlan,
		ExpandedStruct:            false,
		Anonymous:                 true,
		AllowAdditionalProperties: false,
	}
	r.KeyNamer = func(s string) string { return s }
	r.FieldNameTag = "json"
	return r
}
