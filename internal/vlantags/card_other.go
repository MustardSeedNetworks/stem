//go:build !linux

// SPDX-License-Identifier: BUSL-1.1

package vlantags

import "errors"

// systemCard changes nothing: only Linux has XDP.
type systemCard struct{}

func (systemCard) Virtual(string) (bool, error) { return false, errors.ErrUnsupported }
func (systemCard) Strips(string) (bool, error)  { return false, errors.ErrUnsupported }
func (systemCard) SetStrips(string, bool) error { return errors.ErrUnsupported }
func (systemCard) Link(string) (Link, error)    { return Link{}, errors.ErrUnsupported }
func (systemCard) StripsServiceTags(string) (bool, error) {
	return false, errors.ErrUnsupported
}
func (systemCard) Address(string) (string, error) { return "", errors.ErrUnsupported }
