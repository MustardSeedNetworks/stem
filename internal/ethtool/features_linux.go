// SPDX-License-Identifier: BUSL-1.1

package ethtool

import (
	"errors"
	"fmt"
	"slices"

	"golang.org/x/sys/unix"
)

const (
	featureNames  = 4 // ETH_SS_FEATURES
	nameBytes     = 32
	maxFeatures   = 512 // the kernel has under 100
	featuresAWord = 32
)

// ErrNoFeature is a name that this kernel does not have.
var ErrNoFeature = errors.New("the kernel has no such network feature")

type stringSetInfo struct {
	cmd   uint32
	_     uint32
	mask  uint64
	count uint32
}

type stringSet struct {
	cmd, set, count uint32
	names           [maxFeatures][nameBytes]byte
}

type featureWord struct {
	_, _   uint32 // available, requested
	active uint32
	_      uint32 // never changed
}

type featureWords struct {
	cmd, count uint32
	words      [maxFeatures / featuresAWord]featureWord
}

// Feature reports whether the feature that `ethtool -k` calls name is on.
func Feature(iface, name string) (bool, error) {
	info := stringSetInfo{cmd: unix.ETHTOOL_GSSET_INFO, mask: 1 << featureNames}
	if err := Do(iface, &info); err != nil {
		return false, fmt.Errorf("count the features: %w", err)
	}
	// The kernel fills in as many as it has, whatever the room.
	if info.count > maxFeatures {
		return false, fmt.Errorf("the kernel has %d features, more than Stem reads", info.count)
	}
	names := stringSet{cmd: unix.ETHTOOL_GSTRINGS, set: featureNames, count: info.count}
	if err := Do(iface, &names); err != nil {
		return false, fmt.Errorf("read the features' names: %w", err)
	}
	index := slices.IndexFunc(names.names[:info.count], func(b [nameBytes]byte) bool {
		return unix.ByteSliceToString(b[:]) == name
	})
	if index < 0 {
		return false, ErrNoFeature
	}
	state := featureWords{cmd: unix.ETHTOOL_GFEATURES, count: maxFeatures / featuresAWord}
	if err := Do(iface, &state); err != nil {
		return false, fmt.Errorf("read the features: %w", err)
	}
	return state.words[index/featuresAWord].active&(1<<(index%featuresAWord)) != 0, nil
}
