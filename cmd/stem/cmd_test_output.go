// SPDX-License-Identifier: BUSL-1.1

package main

// Rendering a daemon-owned result (#1166). The result arrives as JSON from
// whichever module ran it, so the CLI reads what is actually there rather
// than type-switching on in-process dataplane structs it no longer builds —
// that switch could never match a decoded result and would have degraded
// every run to a %+v dump.

import (
	"fmt"
	"maps"
	"os"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/MustardSeedNetworks/stem/internal/api"
	"github.com/MustardSeedNetworks/stem/internal/linkspeed"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
)

// criteriaPrefix marks a limit the test was judged against, apart from what it
// measured.
const criteriaPrefix = "criteria."

// renderSteps prints each step of a run plan with its own measurements. The
// CLI always submits a run plan, whose result has no top-level data: each
// step's measurements are under steps[].result.data (stem#1682).
func renderSteps(steps []api.RunPlanStep) {
	for i, step := range steps {
		_, _ = fmt.Fprintf(os.Stdout, "\nStep %d/%d %s: %s\n", i+1, len(steps), step.TestType, step.Status)
		if step.Result != nil && step.Result.Message != "" {
			_, _ = fmt.Fprintf(os.Stdout, "  %-28s %s\n", "note", step.Result.Message)
		}
		if step.Error != "" {
			_, _ = fmt.Fprintf(os.Stdout, "  %-28s %s\n", "error", step.Error)
		}
		if step.Result != nil {
			for _, name := range slices.Sorted(maps.Keys(step.Result.Criteria)) {
				_, _ = fmt.Fprintf(os.Stdout, "  %-28s %s\n", criteriaPrefix+name, scalar(step.Result.Criteria[name]))
			}
			if step.Result.FarEndUnchecked {
				_, _ = fmt.Fprintf(os.Stdout, "  %-28s %s\n", "note", "The far end's link speed was not checked.")
			}
			for _, leaf := range markFields(step.Result) {
				_, _ = fmt.Fprintf(os.Stdout, "  %-28s %s\n", leaf.key, leaf.value)
			}
			renderResult(step.Result.Data)
		}
	}
}

// stepRows turns a run plan's results into CSV rows, one per measurement
// (per frame size, where the step measured several), each named by its step.
// Every row carries its step's status and its own verdict, and a step with no
// measurement still has a row, so a failed or skipped test is not absent from
// the file. A measurement's nested values are flattened into columns by path,
// so the rates and delays under each row's data are not dropped as non-scalars.
func stepRows(steps []api.RunPlanStep) []any {
	var rows []any
	for _, step := range steps {
		var measurements []map[string]any
		if step.Result != nil {
			measurements = asRows(step.Result.Data)
		}
		if len(measurements) == 0 {
			measurements = []map[string]any{{}}
		}
		for _, measurement := range measurements {
			rows = append(rows, stepRow(step, measurement))
		}
	}
	return rows
}

func stepRow(step api.RunPlanStep, measurement map[string]any) map[string]any {
	row := map[string]any{"testType": step.TestType, "status": step.Status}
	// A frame size's row says its own verdict and reason, and what became of the marks
	// on its own frames.
	_, ownVerdict := measurement["verdict"]
	if !ownVerdict {
		row["verdict"], row["reason"] = "", stepReason(step)
	}
	if step.Result != nil {
		if !ownVerdict {
			row["verdict"] = string(step.Result.Verdict)
		}
		for name, limit := range step.Result.Criteria {
			row[criteriaPrefix+name] = limit
		}
		_, ownTag := measurement["vlan"]
		_, ownDSCP := measurement["dscp"]
		if !ownTag && !ownDSCP {
			for _, leaf := range markFields(step.Result) {
				row[leaf.key] = leaf.value
			}
		}
	}
	for _, leaf := range flatten("", measurement) {
		row[leaf.key] = leaf.value
	}
	return row
}

// withLinkSpeed adds to every row the speed the run paced against and who said so.
func withLinkSpeed(rows []any, link *linkspeed.Speed) []any {
	if link == nil {
		return rows
	}
	for _, row := range asRows(rows) {
		row["linkSpeedMbps"], row["linkSpeedSource"] = link.Mbps, string(link.Source)
		if link.PortMbps > 0 {
			row["linkSpeedPortMbps"] = link.PortMbps
		}
	}
	return rows
}

func linkSpeedSource(speed linkspeed.Speed) string {
	switch speed.Source {
	case linkspeed.Entered:
		if speed.PortMbps > 0 {
			return fmt.Sprintf("entered by the operator; the port reports %g Mbps", speed.PortMbps)
		}
		return "entered by the operator"
	case linkspeed.Virtual:
		return "reported by a virtual card"
	case linkspeed.Reported:
	}
	return "reported by the driver"
}

// stepReason is why a step is not a pass, empty when it is one.
func stepReason(step api.RunPlanStep) string {
	if step.Error == "" && step.Result != nil {
		return step.Result.Message
	}
	return step.Error
}

// renderResult prints the daemon's result as sorted key/value lines.
func renderResult(data any) {
	for _, field := range flatten("", data) {
		_, _ = fmt.Fprintf(os.Stdout, "  %-28s %s\n", field.key, field.value)
	}
}

// renderCSV prints the result as CSV, taking its columns from the result
// itself. The columns a run produces are the module's to decide, so a fixed
// header here would silently drop whatever did not match it.
func renderCSV(data any) {
	rows := asRows(data)
	if len(rows) == 0 {
		return
	}

	columns := columnsOf(rows)
	_, _ = fmt.Fprintln(os.Stdout, strings.Join(columns, ","))
	for _, row := range rows {
		values := make([]string, 0, len(columns))
		for _, column := range columns {
			values = append(values, csvField(row[column]))
		}
		_, _ = fmt.Fprintln(os.Stdout, strings.Join(values, ","))
	}
}

// markFields is what became of the VLAN tag and the DSCP value of a step's frames.
func markFields(result *api.TestResultResponse) []field {
	return append(tagFields(result.VLAN), dscpFields(result.DSCP)...)
}

// dscpFields is what became of the DSCP value, named as in a frame size's row.
func dscpFields(dscp *modtypes.DSCPResult) []field {
	if dscp == nil {
		return nil
	}
	fields := []field{
		{"dscp.sent", strconv.Itoa(int(dscp.Sent))},
		{"dscp.compared", strconv.FormatUint(dscp.Compared, 10)},
		{"dscp.changed", strconv.FormatUint(dscp.Changed, 10)},
		{"dscp.limit.state", string(dscp.Limit.State)},
	}
	for i, back := range dscp.CameBack {
		name := fmt.Sprintf("dscp.cameBack[%d]", i)
		fields = append(fields, field{name + ".value", strconv.Itoa(int(back.Value))},
			field{name + ".frames", strconv.FormatUint(back.Frames, 10)})
	}
	if dscp.Limit.Reason != "" {
		fields = append(fields, field{"dscp.limit.reason", string(dscp.Limit.Reason)})
	}
	return fields
}

// tagFields is what became of the VLAN tag, named as in a frame size's row.
func tagFields(tag *modtypes.TagResult) []field {
	if tag == nil {
		return nil
	}
	fields := []field{
		{"vlan.sent.id", strconv.Itoa(int(tag.Sent.ID))},
		{"vlan.sent.priority", strconv.Itoa(int(tag.Sent.Priority))},
		{"vlan.compared", strconv.FormatUint(tag.Compared, 10)},
		{"vlan.changed", strconv.FormatUint(tag.Changed, 10)},
		{"vlan.limit.state", string(tag.Limit.State)},
	}
	for _, back := range []struct {
		name string
		tag  *modtypes.Tag
	}{{"vlan.cameBack", tag.CameBack}, {"vlan.cameBackInner", tag.CameBackInner}} {
		if back.tag != nil {
			fields = append(fields, field{back.name + ".id", strconv.Itoa(int(back.tag.ID))},
				field{back.name + ".priority", strconv.Itoa(int(back.tag.Priority))})
		}
	}
	if tag.Limit.Reason != "" {
		fields = append(fields, field{"vlan.limit.reason", string(tag.Limit.Reason)})
	}
	return fields
}

// field is one leaf of a decoded result, named by its full path.
type field struct {
	key   string
	value string
}

// flatten walks a decoded result depth-first, naming nested leaves by path
// (latency.avgNs) so nothing is hidden inside an object the operator cannot
// see.
func flatten(prefix string, data any) []field {
	switch value := data.(type) {
	case nil:
		return nil
	case map[string]any:
		var fields []field
		for _, key := range sortedKeys(value) {
			fields = append(fields, flatten(join(prefix, key), value[key])...)
		}
		return fields
	case []any:
		var fields []field
		for i, item := range value {
			fields = append(fields, flatten(fmt.Sprintf("%s[%d]", prefix, i), item)...)
		}
		return fields
	default:
		return []field{{key: prefix, value: scalar(value)}}
	}
}

func join(prefix, key string) string {
	if prefix == "" {
		return key
	}
	return prefix + "." + key
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

// asRows normalises a result into the rows CSV wants: one object, or a list
// of them. Anything else has no tabular reading and yields none.
func asRows(data any) []map[string]any {
	switch value := data.(type) {
	case map[string]any:
		return []map[string]any{value}
	case []any:
		rows := make([]map[string]any, 0, len(value))
		for _, item := range value {
			if row, ok := item.(map[string]any); ok {
				rows = append(rows, row)
			}
		}
		return rows
	default:
		return nil
	}
}

// columnsOf returns every scalar column present in any row, sorted, so rows
// with differing keys still line up under one header.
func columnsOf(rows []map[string]any) []string {
	seen := make(map[string]struct{})
	for _, row := range rows {
		for key, value := range row {
			if isScalar(value) {
				seen[key] = struct{}{}
			}
		}
	}
	columns := make([]string, 0, len(seen))
	for key := range seen {
		columns = append(columns, key)
	}
	sort.Strings(columns)
	return columns
}

func isScalar(value any) bool {
	switch value.(type) {
	case map[string]any, []any, nil:
		return false
	default:
		return true
	}
}

// scalar formats one JSON value. Numbers keep the shortest representation
// that round-trips, so 98.5 does not print as 98.500000.
func scalar(value any) string {
	if number, ok := value.(float64); ok {
		return strconv.FormatFloat(number, 'f', -1, 64)
	}
	return fmt.Sprintf("%v", value)
}

// csvField quotes only what would otherwise break the row.
func csvField(value any) string {
	if value == nil {
		return ""
	}
	text := scalar(value)
	if strings.ContainsAny(text, ",\"\n") {
		return `"` + strings.ReplaceAll(text, `"`, `""`) + `"`
	}
	return text
}
