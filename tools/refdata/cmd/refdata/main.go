// SPDX-License-Identifier: BSD-3-Clause

// Command refdata builds, ML-DSA-65 signs, and verifies PrincessPink's
// versioned read-only scientific SQLite reference datasets (ADR-0020,
// ADR-0021, ADR-0024).
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/ladrost/princesspink/tools/refdata/internal/dataset"
)

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	if err := run(ctx, os.Args[1:], os.Stdout); err != nil {
		if _, wErr := fmt.Fprintf(os.Stderr, "refdata: %v\n", err); wErr != nil {
			os.Exit(1)
		}
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, stdout io.Writer) error {
	if len(args) == 0 {
		return errors.New("subcommand required (expected 'init-key', 'build', or 'verify')")
	}
	switch args[0] {
	case "init-key":
		return runInitKey(args[1:], stdout)
	case "build":
		return runBuild(ctx, args[1:], stdout)
	case "verify":
		return runVerify(ctx, args[1:], stdout)
	default:
		return fmt.Errorf("unknown subcommand %q (expected 'init-key', 'build', or 'verify')", args[0])
	}
}

func runInitKey(args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("init-key", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	var outPath string
	var keyID string
	fs.StringVar(&outPath, "out", "", "Destination path for mode 0600 PKCS#8 ML-DSA-65 PEM signing key")
	fs.StringVar(&keyID, "kid", dataset.DefaultSigningKeyID, "Trusted signing key identifier")
	if err := fs.Parse(args); err != nil {
		return fmt.Errorf("parse init-key flags: %w", err)
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected positional arguments: %v", fs.Args())
	}

	created, err := dataset.InitSigningKey(outPath, keyID)
	if err != nil {
		return err
	}
	if created {
		_, err = fmt.Fprintf(stdout, "refdata-signing-key: initialized mode 0600 ML-DSA-65 key (%s)\n", strings.TrimSpace(keyID))
		return err
	}
	_, err = fmt.Fprintln(stdout, "refdata-signing-key: existing non-empty key preserved")
	return err
}

func runBuild(ctx context.Context, args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("build", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	var outDir string
	var keyFile string
	var keyID string
	var builtAt string
	fs.StringVar(&outDir, "out-dir", "data/refdata", "Output directory for signed reference SQLite datasets and manifest.json")
	fs.StringVar(&keyFile, "signing-key-file", "", "Path to mode 0600 PKCS#8 ML-DSA-65 PEM private signing key")
	fs.StringVar(&keyID, "signing-key-id", dataset.DefaultSigningKeyID, "Signing key identifier recorded in dataset_metadata")
	fs.StringVar(&builtAt, "built-at", "", "Optional RFC 3339 UTC timestamp override for reproducible builds")
	if err := fs.Parse(args); err != nil {
		return fmt.Errorf("parse build flags: %w", err)
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected positional arguments: %v", fs.Args())
	}

	signer, err := dataset.LoadSignerFromFile(keyFile, keyID)
	if err != nil {
		return err
	}
	manifest, err := dataset.BuildAll(ctx, dataset.BuildOptions{
		OutputDir: outDir,
		Signer:    signer,
		BuiltAt:   builtAt,
	})
	if err != nil {
		return err
	}

	for _, ds := range manifest.Datasets {
		if _, wErr := fmt.Fprintf(stdout, "==> [refdata-build] %s v%s (schema=%s, sha384=%s, kid=%s)\n",
			ds.FileName, ds.SemanticVersion, ds.SchemaVersion, ds.FileSHA384, ds.SigningKeyID); wErr != nil {
			return wErr
		}
	}
	return nil
}

func runVerify(ctx context.Context, args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("verify", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	var dir string
	var tamperSelfTest bool
	fs.StringVar(&dir, "dir", "data/refdata", "Directory containing reference SQLite datasets and manifest.json")
	fs.BoolVar(&tamperSelfTest, "tamper-self-test", false, "Copy datasets into a temporary directory and verify 1-bit flips fail fast with ErrInvalidSignature")
	if err := fs.Parse(args); err != nil {
		return fmt.Errorf("parse verify flags: %w", err)
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected positional arguments: %v", fs.Args())
	}

	var (
		report dataset.VerifyReport
		err    error
	)
	if tamperSelfTest {
		report, err = dataset.VerifyDirWithTamperTest(ctx, dir)
	} else {
		report, err = dataset.VerifyDir(ctx, dir)
	}
	if err != nil {
		return err
	}

	for _, ds := range report.Datasets {
		if _, wErr := fmt.Fprintf(stdout, "==> [refdata-verify] OK %s v%s (mode=ro&immutable=1, ML-DSA-65+SHA-384 verified, file_sha384=%s)\n",
			ds.FileName, ds.SemanticVersion, ds.FileSHA384); wErr != nil {
			return wErr
		}
	}
	if tamperSelfTest {
		if _, wErr := fmt.Fprintf(stdout, "==> [refdata-verify] OK tamper self-test rejected %d/3-per-file bit-flip probes with ErrInvalidSignature\n",
			report.TamperChecksPassed); wErr != nil {
			return wErr
		}
	}
	return nil
}
