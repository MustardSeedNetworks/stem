// SPDX-License-Identifier: BUSL-1.1

package config

import (
	"fmt"
	"slices"
	"strings"
)

// ProfileSettings defines packet handling required by a reflector profile.
type ProfileSettings struct {
	SignatureFilter string
	Mode            string
	Port            uint16
}

// Reflector profiles select the signature filter, MAC/IP echo mode, and
// listening port a peer reflector expects; SettingsForProfile maps each name
// to those settings, and Profiles is the list every surface offers.
const (
	ProfileNetAlly = "netally"
	ProfileMSN     = "msn"
	ProfileAll     = filterAll
	ProfileCustom  = "custom"
	// NetAllyPort is the reflector port expected by NetAlly/ITO test sets.
	NetAllyPort = 3842

	// signatureITO is the signature filter NetAlly/ITO test sets need.
	signatureITO = "ito"
)

// Profiles lists the profiles in the order the web page shows them. The daemon,
// the CLI, the help and the API schema (and through it the web page) all take
// their list from here.
func Profiles() []string {
	return []string{ProfileNetAlly, ProfileMSN, ProfileAll, ProfileCustom}
}

// ProfileChoices is Profiles as help and errors write it: "a, b or c".
func ProfileChoices() string {
	names := Profiles()
	last := len(names) - 1
	return strings.Join(names[:last], ", ") + " or " + names[last]
}

// ValidateProfile refuses a name that is not one of [Profiles].
func ValidateProfile(name string) error {
	if !slices.Contains(Profiles(), name) {
		return fmt.Errorf("%q is not a reflector profile", name)
	}
	return nil
}

// SettingsForProfile returns consistent CLI and API behavior for a profile.
func SettingsForProfile(name string) ProfileSettings {
	switch name {
	case ProfileNetAlly:
		return ProfileSettings{SignatureFilter: signatureITO, Mode: "mac-ip", Port: NetAllyPort}
	case ProfileMSN:
		return ProfileSettings{SignatureFilter: ProfileMSN, Mode: filterAll}
	case ProfileCustom:
		return ProfileSettings{SignatureFilter: ProfileCustom, Mode: filterAll}
	default:
		return ProfileSettings{SignatureFilter: filterAll, Mode: filterAll, Port: NetAllyPort}
	}
}

// AnswersNoStemTest is whether a signature filter keeps out every frame that Stem's
// tests send.
func AnswersNoStemTest(filter string) bool {
	switch filter {
	case signatureITO, "probeot", "dataot", "latency":
		return true
	default:
		return false
	}
}

// ValidateSignatureFilter checks whether the dataplane can represent a filter exactly.
func ValidateSignatureFilter(filter string) error {
	switch filter {
	case filterAll, signatureITO, "probeot", "dataot", "latency", "rfc2544", "y1564", ProfileCustom, ProfileMSN:
		return nil
	default:
		return fmt.Errorf("invalid signature filter %q", filter)
	}
}
