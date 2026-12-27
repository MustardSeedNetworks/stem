// SPDX-License-Identifier: BUSL-1.1

// Command e2e prepares a stem for the browser tests that accepts a license
// signed with a throwaway key; scripts/build-license-e2e.sh builds it. The
// accepted key is swapped in the build overlay it writes, so nothing in the
// shipped source can change which key signs a license.
package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/MustardSeedNetworks/stem/internal/license"
	"github.com/MustardSeedNetworks/stem/internal/license/licensetest"
)

const (
	dir        = "bin/license-e2e"
	source     = "internal/license/load.go"
	production = "fnd.NewProductionVerifier(Policy())"
	// lasts puts the license in its last days.
	lasts = 7 * 24 * time.Hour
)

func main() {
	if err := prepare(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// prepare writes dir/overlay.json for `go build -overlay` and dir/key, the
// license that build accepts. It runs in the repository's root.
func prepare() error {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	key, err := licensetest.Key(priv, license.TierProfessional, time.Now().Add(lasts))
	if err != nil {
		return err
	}
	code, err := os.ReadFile(source)
	if err != nil {
		return err
	}
	if bytes.Count(code, []byte(production)) != 1 {
		return errors.New(source + " no longer names the production key once; update " + production + " here")
	}
	code = bytes.Replace(code, []byte(production), fmt.Appendf(nil, "fnd.NewVerifier(%#v, Policy())", []byte(pub)), 1)

	from, err := filepath.Abs(source)
	if err != nil {
		return err
	}
	// Not named .go: `go vet ./...` would read it as a package of its own.
	replacement, err := filepath.Abs(filepath.Join(dir, "load.txt"))
	if err != nil {
		return err
	}
	overlay, err := json.Marshal(map[string]map[string]string{"Replace": {from: replacement}})
	if err != nil {
		return err
	}
	for name, content := range map[string][]byte{"load.txt": code, "overlay.json": overlay, "key": []byte(key)} {
		if err = os.WriteFile(filepath.Join(dir, name), content, 0o600); err != nil {
			return err
		}
	}
	return nil
}
