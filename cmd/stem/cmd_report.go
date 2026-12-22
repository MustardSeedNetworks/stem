// SPDX-License-Identifier: BUSL-1.1

package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/MustardSeedNetworks/stem/internal/report"
)

const (
	reportCommandName = "report"

	// maxReportBytes is far above any report Stem makes. It keeps a wrong file
	// name from filling memory.
	maxReportBytes = 64 << 20
)

// reportCmd checks the signature on a PDF report.
func reportCmd(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet(reportCommandName, flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {
		_, _ = fmt.Fprintln(stderr, `Usage: stem report verify FILE

Check that a PDF report is exactly the file a Stem signed. One changed byte
fails the check. It needs no network and no running daemon.

The signature shows that the file has not changed. It does not show that the
measurement is right, or who ran the test. Anyone can make a signing key, so
compare the fingerprint it prints with the one the Stem's owner gives you.`)
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}

	const verifyArgs = 2
	var err error
	if fs.NArg() != verifyArgs || fs.Arg(0) != "verify" {
		err = errors.New("expected: stem report verify FILE")
	} else {
		err = verifyReport(fs.Arg(1), stdout)
	}
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "stem report: %v\n", err)
	}
	return err
}

func verifyReport(path string, stdout io.Writer) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer func() { _ = file.Close() }()
	data, err := io.ReadAll(io.LimitReader(file, maxReportBytes+1))
	if err != nil {
		return err
	}
	if len(data) > maxReportBytes {
		return fmt.Errorf("%s is larger than any Stem report", path)
	}
	signature, err := report.Verify(data)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	_, _ = fmt.Fprintf(stdout, `%s has not changed since it was signed.
Signed at:   %s (the signing host's clock)
Fingerprint: %s
Compare the fingerprint with the one the Stem's owner gives you.
`, path, signature.SignedAt.Format(time.RFC3339), signature.Fingerprint)
	return nil
}
