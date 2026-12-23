// SPDX-License-Identifier: BUSL-1.1

package apitoken

import "time"

// SetClock replaces the store's clock.
func (s *Store) SetClock(now func() time.Time) { s.now = now }
