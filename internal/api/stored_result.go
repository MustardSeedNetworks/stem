// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"

	"github.com/MustardSeedNetworks/stem/internal/i18n"
	"github.com/MustardSeedNetworks/stem/internal/runstore"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
)

// passFlag names the pass or fail fields that a measurement held before each limit
// had a mark.
var passFlag = regexp.MustCompile(`(?i)pass(ed)?$`)

// wasJudged is whether verdict says how a test did. An error says that there was none.
func wasJudged(verdict string) bool {
	switch modtypes.Verdict(verdict) {
	case modtypes.VerdictPass, modtypes.VerdictFail, modtypes.VerdictInconclusive:
		return true
	case modtypes.VerdictError, modtypes.VerdictNotJudged:
	}
	return false
}

// withoutOldVerdict is run as every reader is to see it. One that was cut short keeps
// saying so.
func withoutOldVerdict(run runstore.Run) runstore.Run {
	if run.LimitMarks || !wasJudged(run.Verdict) || run.Status == statusStopped || run.Status == statusCancelled {
		return run
	}
	why := failed(i18n.RecordedBy(run.StemVersion))
	run.Status, run.Verdict, run.Error, run.Failure = statusCompleted, string(
		modtypes.VerdictNotJudged,
	), why.Message, why.Failure
	return run
}

// storedRun is the run with that ID, as every reader is to see it. What is stored
// stays as it is.
func (s *Server) storedRun(id string) (runstore.Record, error) {
	record, err := s.runs.Get(id)
	if err != nil || record.LimitMarks {
		return record, err
	}
	if len(record.Result) > 0 {
		if record.Result, err = withoutOldVerdicts(record); err != nil {
			return record, fmt.Errorf("read the result of run %s: %w", id, err)
		}
	}
	record.Run = withoutOldVerdict(record.Run)
	return record, nil
}

// withoutOldVerdicts is the record's result with its measurements and without what an
// earlier version made of them.
func withoutOldVerdicts(record runstore.Record) (json.RawMessage, error) {
	decoder := json.NewDecoder(bytes.NewReader(record.Result))
	decoder.UseNumber()
	var result map[string]any
	if err := decoder.Decode(&result); err != nil {
		return nil, err
	}
	why := failed(i18n.RecordedBy(record.Run.StemVersion))
	if shown := withoutOldVerdict(record.Run); shown.Verdict != record.Verdict {
		unjudge(result, "message", why.Message)
		result["status"] = shown.Status
	}
	steps, _ := result["steps"].([]any)
	for _, item := range steps {
		step, _ := item.(map[string]any)
		stepResult, _ := step["result"].(map[string]any)
		if unjudge(stepResult, "message", why.Message) {
			step["status"], step["failure"] = stepNotJudged, why.Failure
			delete(step, "error")
		}
		rows, _ := stepResult["data"].([]any)
		for _, row := range rows {
			size, _ := row.(map[string]any)
			unjudge(size, "reason", why.Message)
		}
	}
	dropPassFlags(result)
	return json.Marshal(result)
}

// unjudge takes the verdict of judged away, if it has one, and puts why under reason.
func unjudge(judged map[string]any, reason, why string) bool {
	if verdict, _ := judged["verdict"].(string); !wasJudged(verdict) {
		return false
	}
	judged["verdict"], judged[reason] = string(modtypes.VerdictNotJudged), why
	delete(judged, "error")
	return true
}

func dropPassFlags(value any) {
	switch value := value.(type) {
	case map[string]any:
		for name, item := range value {
			if _, flag := item.(bool); flag && passFlag.MatchString(name) {
				delete(value, name)
			} else {
				dropPassFlags(item)
			}
		}
	case []any:
		for _, item := range value {
			dropPassFlags(item)
		}
	}
}
