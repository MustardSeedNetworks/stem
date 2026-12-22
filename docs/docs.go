// SPDX-License-Identifier: BUSL-1.1

// Package docs carries the documents that Stem itself quotes.
package docs

import _ "embed"

// TestMethods is TEST_METHODS.md: what each test sends, measures and does not
// show. Reports quote it, so they claim nothing it does not.
//
//go:embed TEST_METHODS.md
var TestMethods string

// TestMethodsSpanish is the Spanish translation of [TestMethods].
//
//go:embed TEST_METHODS.es.md
var TestMethodsSpanish string
