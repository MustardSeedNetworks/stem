// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"

	"github.com/MustardSeedNetworks/stem/internal/runstore"
)

// passFlag names the pass or fail fields that a measurement held before each limit
// had a mark. They could say pass beside a test that was inconclusive.
var passFlag = regexp.MustCompile(`(?i)pass(ed)?$`)

// storedRun is the run with that ID, as every reader is to see it.
func (s *Server) storedRun(id string) (runstore.Record, error) {
	record, err := s.runs.Get(id)
	if err != nil {
		return record, err
	}
	if record.Result, err = withoutPassFlags(record.Result); err != nil {
		return record, fmt.Errorf("read the result of run %s: %w", id, err)
	}
	return record, nil
}

// withoutPassFlags is result without the pass or fail fields of an older version.
func withoutPassFlags(result json.RawMessage) (json.RawMessage, error) {
	if len(result) == 0 {
		return result, nil
	}
	decoder := json.NewDecoder(bytes.NewReader(result))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, err
	}
	if !dropPassFlags(value) {
		return result, nil
	}
	return json.Marshal(value)
}

func dropPassFlags(value any) bool {
	dropped := false
	switch value := value.(type) {
	case map[string]any:
		for name, item := range value {
			if _, flag := item.(bool); flag && passFlag.MatchString(name) {
				delete(value, name)
				dropped = true
			} else if dropPassFlags(item) {
				dropped = true
			}
		}
	case []any:
		for _, item := range value {
			if dropPassFlags(item) {
				dropped = true
			}
		}
	}
	return dropped
}
