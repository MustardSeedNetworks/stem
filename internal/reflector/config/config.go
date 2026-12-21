// SPDX-License-Identifier: BUSL-1.1

// Package config provides YAML configuration support for the Reflector.
//
// Defines configuration structures for interface settings, signature filtering,
// web UI options, platform-specific settings, and statistics collection.
package config

import (
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// Filter and mode constants.
const (
	filterAll = "all"
	modeMAC   = "mac"
	modeMACIP = "mac-ip"
)

// Reflection mode integer values for C interop.
const (
	reflectModeMAC   = 0
	reflectModeMACIP = 1
	reflectModeAll   = 2
)

// Config holds all reflector configuration.
type Config struct {
	Interface       string        `yaml:"interface"`
	Verbose         bool          `yaml:"verbose"`
	SignatureFilter string        `yaml:"signature_filter"` // all, ito, rfc2544, y1564, msn, custom
	WebUI           WebUIConfig   `yaml:"web_ui"`
	TUI             TUIConfig     `yaml:"tui"`
	Filtering       FilterConfig  `yaml:"filtering"`
	Reflection      ReflectConfig `yaml:"reflection"`
	Stats           StatsConfig   `yaml:"stats"`

	// ForceAFPacket skips XDP. The packet path is not configurable
	// (ADR-0014); this lets a test run a reflector and a test master on the
	// two ends of one veth pair.
	ForceAFPacket bool `yaml:"-"`
}

// WebUIConfig holds web UI settings.
type WebUIConfig struct {
	Enabled bool `yaml:"enabled"`
	Port    int  `yaml:"port"`
}

// TUIConfig holds TUI settings.
type TUIConfig struct {
	Enabled bool `yaml:"enabled"`
}

// FilterConfig holds packet filtering settings.
type FilterConfig struct {
	Port      uint16 `yaml:"port"`       // ITO UDP port (0 = any)
	FilterOUI bool   `yaml:"filter_oui"` // Enable OUI filtering
	OUI       string `yaml:"oui"`        // Source OUI (XX:XX:XX)
	FilterMAC bool   `yaml:"filter_mac"` // Enable destination MAC filtering
}

// ReflectConfig holds reflection mode settings.
type ReflectConfig struct {
	Mode string `yaml:"mode"` // mac, mac-ip, or all
}

// StatsConfig holds statistics settings.
type StatsConfig struct {
	Format   string `yaml:"format"`   // text, json, csv
	Interval int    `yaml:"interval"` // seconds
}

// Validate checks the configuration for errors.
func (c *Config) Validate() error {
	if c.Interface == "" {
		return errors.New("interface is required")
	}

	// Validate OUI format (XX:XX:XX).
	ouiPattern := regexp.MustCompile(`^[0-9a-fA-F]{2}:[0-9a-fA-F]{2}:[0-9a-fA-F]{2}$`)
	if c.Filtering.FilterOUI && !ouiPattern.MatchString(c.Filtering.OUI) {
		return fmt.Errorf("invalid OUI format: %s (expected XX:XX:XX)", c.Filtering.OUI)
	}

	// Validate reflection mode.
	switch c.Reflection.Mode {
	case modeMAC, modeMACIP, filterAll:
		// Valid.
	default:
		return fmt.Errorf("invalid reflection mode: %s (expected mac, mac-ip, or all)", c.Reflection.Mode)
	}

	// Validate stats format.
	switch c.Stats.Format {
	case "text", "json", "csv":
		// Valid.
	default:
		return fmt.Errorf("invalid stats format: %s (expected text, json, or csv)", c.Stats.Format)
	}

	if c.WebUI.Port < 1 || c.WebUI.Port > 65535 {
		return fmt.Errorf("invalid web port: %d", c.WebUI.Port)
	}

	return nil
}

// ouiGroups is the number of colon-separated bytes in an OUI, and
// ouiGroupDigits the hex digits in each.
const (
	ouiGroups      = 3
	ouiGroupDigits = 2
)

// errMalformedOUI reports a value meant as an OUI filter that is not one.
var errMalformedOUI = errors.New("malformed OUI filter")

// ParseOUI parses the OUI string into bytes. An unset value means "do not
// filter by OUI" and yields the zero OUI, not an error: that is the default
// the daemon builds its reflector with, and treating it as a parse failure
// stopped a daemon-owned reflector from ever creating a dataplane. A value
// that was meant as a filter but is malformed is still an error — silently
// reflecting everything would be worse than refusing to start.
func (c *Config) ParseOUI() ([3]byte, error) {
	var oui [3]byte
	if strings.TrimSpace(c.Filtering.OUI) == "" {
		return oui, nil
	}
	// Sscanf("%02x:%02x:%02x") accepts a single hex digit per group and
	// ignores trailing rubbish, so "00:c0:1g" parsed as a different filter
	// than the operator wrote. Decode the whole value instead.
	groups := strings.Split(c.Filtering.OUI, ":")
	if len(groups) != ouiGroups {
		return oui, fmt.Errorf("%w: %q", errMalformedOUI, c.Filtering.OUI)
	}
	for i, group := range groups {
		if len(group) != ouiGroupDigits {
			return oui, fmt.Errorf("%w: %q", errMalformedOUI, c.Filtering.OUI)
		}
		decoded, err := hex.DecodeString(group)
		if err != nil {
			return oui, fmt.Errorf("%w: %q", errMalformedOUI, c.Filtering.OUI)
		}
		oui[i] = decoded[0]
	}
	return oui, nil
}

// ReflectModeInt converts the mode string to an int for C.
func (c *Config) ReflectModeInt() int {
	switch c.Reflection.Mode {
	case modeMAC:
		return reflectModeMAC
	case modeMACIP:
		return reflectModeMACIP
	case filterAll:
		return reflectModeAll
	default:
		return reflectModeAll
	}
}
