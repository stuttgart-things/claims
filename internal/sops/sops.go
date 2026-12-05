package sops

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
)

// CheckSOPSInstalled returns true if the sops binary is on PATH.
func CheckSOPSInstalled() bool {
	_, err := exec.LookPath("sops")
	return err == nil
}

// CheckSOPSAvailable verifies that the sops binary is installed and
// the SOPS_AGE_RECIPIENTS environment variable is set.
// It returns the recipients string on success.
func CheckSOPSAvailable() (string, error) {
	if !CheckSOPSInstalled() {
		return "", fmt.Errorf("sops CLI not found: install from https://github.com/getsops/sops")
	}

	recipients := os.Getenv("SOPS_AGE_RECIPIENTS")
	if recipients == "" {
		return "", fmt.Errorf("SOPS_AGE_RECIPIENTS environment variable is not set")
	}

	return recipients, nil
}

// Encrypt encrypts plaintext YAML for the given age recipients (claims
// encrypt, claims render). The plaintext reaches sops on stdin and never
// touches the disk -- it used to go through a temporary file in $TMPDIR,
// which claims secret (claims#122) rules out. `sops encrypt` reads stdin
// without /dev/stdin, so this also works on Windows; it needs sops >= 3.9.
//
// The filename override is a path in os.TempDir(), as the temporary file was
// before: any .sops.yaml creation rule sops finds is matched against the same
// kind of path as until now, and the explicit --age wins over its keys.
func Encrypt(plaintext []byte, recipients string) ([]byte, error) {
	ctx := context.Background()
	v, err := Version(ctx)
	if err != nil {
		return nil, err
	}
	if !VersionAtLeast(v, MinVersion) {
		return nil, fmt.Errorf("sops %s is too old: claims needs %d.%d.%d or newer (encryption from stdin)", v, MinVersion[0], MinVersion[1], MinVersion[2])
	}
	out, err := run(ctx, "", plaintext, nil,
		"encrypt",
		"--age", recipients,
		"--filename-override", filepath.Join(os.TempDir(), "claims-secret.yaml"),
		"--input-type", "yaml", "--output-type", "yaml")
	if err != nil {
		return nil, fmt.Errorf("sops encrypt failed: %w", err)
	}
	return out, nil
}
