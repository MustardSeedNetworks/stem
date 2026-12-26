// SPDX-License-Identifier: BUSL-1.1

package main

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"

	"github.com/MustardSeedNetworks/roots/pkg/securedir"
	"github.com/MustardSeedNetworks/roots/pkg/winservice"

	"github.com/MustardSeedNetworks/stem/internal/daemonconn"
)

const (
	dataDirEnv  = "STEM_DATA_DIR"
	certsDirEnv = "STEM_TLS_CERTS_DIR"
	certFileEnv = "STEM_TLS_CERT"
	keyFileEnv  = "STEM_TLS_KEY"
)

// followService makes a command work in the directories that the installed Windows
// service was given for itself, which Windows tells no other process. A caller who
// names a data directory gets that one, and one who names any certificate gets no
// other. installed is winservice.InstalledEnvironment.
func followService(args []string, installed func(string) ([]string, error), stderr io.Writer) error {
	if !worksOnTheService(args) || os.Getenv(dataDirEnv) != "" {
		return nil
	}
	env, err := installed(daemonconn.WindowsServiceName)
	if err != nil {
		return cannotFollow(args[0], err, stderr)
	}
	data, certs := winservice.Setting(env, dataDirEnv), winservice.Setting(env, certsDirEnv)
	if data != "" {
		if err = os.Setenv(dataDirEnv, data); err != nil {
			return err
		}
		certs = cmp.Or(certs, filepath.Join(data, "certs"))
	}
	if cmp.Or(os.Getenv(certsDirEnv), os.Getenv(certFileEnv), os.Getenv(keyFileEnv)) != "" {
		return nil
	}
	cert, key := winservice.Setting(env, certFileEnv), winservice.Setting(env, keyFileEnv)
	if cert != "" && key != "" { // the daemon, too, takes both or neither
		return errors.Join(os.Setenv(certFileEnv, cert), os.Setenv(keyFileEnv, key))
	}
	if certs != "" {
		return os.Setenv(certsDirEnv, certs)
	}
	return nil
}

// operatorPair is the certificate and key of the operator's own that the daemon serves
// in place of the ones it generates. Both are empty unless both are named.
func operatorPair() (string, string) {
	cert, key := os.Getenv(certFileEnv), os.Getenv(keyFileEnv)
	if cert == "" || key == "" {
		return "", ""
	}
	return cert, key
}

// worksOnTheService reports whether the command uses the daemon or its data. The
// daemon itself has its settings already, and an update asks for them on its own: it
// writes down why it could not read them.
func worksOnTheService(args []string) bool {
	if len(args) == 0 || slices.ContainsFunc(args, isHelpFlag) {
		return false
	}
	switch args[0] {
	case subTest, "license", "install-ca", openCommandName, statusCommandName, logsCommandName,
		supportBundleCommandName, backupCommandName, restoreCommandName, setupCommandName:
		return true
	case serviceCommandName:
		return len(args) > 1 && args[1] != "run"
	case interfaceCommandName: // the approvals are in one fixed file
		return len(args) > 1 && args[1] == speedAction
	default:
		return false
	}
}

// cannotFollow stops a command that would otherwise work in the wrong directory. The
// ones that help to put the service right go on.
func cannotFollow(command string, err error, stderr io.Writer) error {
	if securedir.OutOfSight(err) {
		return nil
	}
	err = fmt.Errorf("find the data directory of the installed service: %w", err)
	switch command {
	case serviceCommandName, supportBundleCommandName:
		_, printErr := fmt.Fprintf(stderr, "Warning: %v\n", err)
		return printErr
	case statusCommandName:
		return withExitCode(statusError, err)
	default:
		return err
	}
}
