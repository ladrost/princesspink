// SPDX-License-Identifier: BSD-3-Clause

package dataset

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	ppcrypto "github.com/ladrost/princesspink/libs/crypto"
)

// VerifyReport summarizes the verified datasets produced by [VerifyDir].
type VerifyReport struct {
	// Directory is the verified reference dataset directory path.
	Directory string

	// Datasets lists verified metadata records in manifest order.
	Datasets []Record

	// TamperChecksPassed records the number of bit-flip tamper checks verified
	// when --tamper-self-test is enabled.
	TamperChecksPassed int
}

// VerifyDir validates manifest.json and every Phase 2 SQLite dataset inside dir:
//   - Confirms whole-file SHA-384 + ML-DSA-65 signature via libs/crypto.
//   - Opens each SQLite database strictly as ?mode=ro&immutable=1 via pure-Go
//     modernc.org/sqlite (CGO_ENABLED=0).
//   - Validates dataset_metadata fields, DOI/PMID citations, canonical table
//     SHA-384 + ML-DSA-65 signature, and biological domain bounds.
func VerifyDir(ctx context.Context, dir string) (VerifyReport, error) {
	cleanDir := filepath.Clean(strings.TrimSpace(dir))
	if cleanDir == "" || cleanDir == "." {
		return VerifyReport{}, fmt.Errorf("reference dataset directory is required: %w", ErrVerificationFailed)
	}
	absDir, err := filepath.Abs(cleanDir)
	if err != nil {
		return VerifyReport{}, fmt.Errorf("resolve directory %s: %w", cleanDir, err)
	}

	manifestPath := filepath.Join(absDir, ManifestFileName)
	rawManifest, err := os.ReadFile(filepath.Clean(manifestPath))
	if err != nil {
		return VerifyReport{}, fmt.Errorf("read %s: %w", manifestPath, errors.Join(ErrVerificationFailed, err))
	}

	var manifest Manifest
	if unmarshalErr := json.Unmarshal(rawManifest, &manifest); unmarshalErr != nil {
		return VerifyReport{}, fmt.Errorf("parse %s: %w", manifestPath, errors.Join(ErrVerificationFailed, unmarshalErr))
	}
	if manifest.SchemaVersion != ManifestFormatVersion {
		return VerifyReport{}, fmt.Errorf("unsupported manifest schema_version %q: %w", manifest.SchemaVersion, ErrVerificationFailed)
	}
	if len(manifest.Datasets) == 0 {
		return VerifyReport{}, fmt.Errorf("manifest contains zero datasets: %w", ErrVerificationFailed)
	}

	specByKey := make(map[string]datasetSpec, len(phase2DatasetSpecs()))
	for _, spec := range phase2DatasetSpecs() {
		specByKey[spec.datasetKey()] = spec
	}

	seenKeys := make(map[string]bool, len(specByKey))
	for _, rec := range manifest.Datasets {
		if err := verifyRecord(ctx, absDir, manifest, rec, specByKey); err != nil {
			return VerifyReport{}, err
		}
		if seenKeys[rec.DatasetKey] {
			return VerifyReport{}, fmt.Errorf("duplicate dataset_key %q in manifest: %w", rec.DatasetKey, ErrVerificationFailed)
		}
		seenKeys[rec.DatasetKey] = true
	}

	for key := range specByKey {
		if !seenKeys[key] {
			return VerifyReport{}, fmt.Errorf("required Phase 2 dataset %q missing from manifest: %w", key, ErrVerificationFailed)
		}
	}

	return VerifyReport{
		Directory: absDir,
		Datasets:  manifest.Datasets,
	}, nil
}

// VerifyDirWithTamperTest runs [VerifyDir] and additionally verifies in an
// isolated temporary copy that single-bit flips in each SQLite artifact cause
// fast cryptographic verification failure via [ppcrypto.ErrInvalidSignature].
func VerifyDirWithTamperTest(ctx context.Context, dir string) (report VerifyReport, retErr error) {
	report, err := VerifyDir(ctx, dir)
	if err != nil {
		return VerifyReport{}, err
	}

	tmpDir, err := os.MkdirTemp("", "princesspink-refdata-tamper-*")
	if err != nil {
		return VerifyReport{}, fmt.Errorf("create tamper test temp dir: %w", err)
	}
	defer func() {
		_ = os.RemoveAll(tmpDir) //nolint:errcheck // Ephemeral temp dir cleanup after tamper self-test.
	}()

	tmpRoot, err := os.OpenRoot(tmpDir)
	if err != nil {
		return VerifyReport{}, fmt.Errorf("open tamper test root %s: %w", tmpDir, err)
	}
	defer func() {
		if closeErr := tmpRoot.Close(); closeErr != nil {
			retErr = errors.Join(retErr, fmt.Errorf("close tamper test root: %w", closeErr))
		}
	}()

	srcRoot, err := os.OpenRoot(report.Directory)
	if err != nil {
		return VerifyReport{}, fmt.Errorf("open refdata root %s: %w", report.Directory, err)
	}
	defer func() {
		if closeErr := srcRoot.Close(); closeErr != nil {
			retErr = errors.Join(retErr, fmt.Errorf("close refdata root: %w", closeErr))
		}
	}()

	manifestBytes, err := srcRoot.ReadFile(ManifestFileName)
	if err != nil {
		return VerifyReport{}, fmt.Errorf("read manifest for tamper self-test: %w", err)
	}
	if writeErr := tmpRoot.WriteFile(ManifestFileName, manifestBytes, 0o600); writeErr != nil {
		return VerifyReport{}, fmt.Errorf("write temp manifest for tamper self-test: %w", writeErr)
	}

	var manifest Manifest
	if unmarshalErr := json.Unmarshal(manifestBytes, &manifest); unmarshalErr != nil {
		return VerifyReport{}, fmt.Errorf("unmarshal manifest for tamper self-test: %w", unmarshalErr)
	}

	// Copy all intact datasets first so multi-dataset verification isolates strictly
	// the single dataset tampered on each pass.
	originals := make(map[string][]byte, len(report.Datasets))
	for _, rec := range report.Datasets {
		baseName := filepath.Base(rec.FileName)
		raw, readErr := srcRoot.ReadFile(baseName)
		if readErr != nil {
			return VerifyReport{}, fmt.Errorf("read dataset %s for tamper test: %w", baseName, readErr)
		}
		originals[baseName] = raw
		if writeErr := tmpRoot.WriteFile(baseName, raw, 0o600); writeErr != nil {
			return VerifyReport{}, fmt.Errorf("copy dataset %s for tamper test: %w", baseName, writeErr)
		}
	}

	checks := 0
	for _, rec := range report.Datasets {
		baseName := filepath.Base(rec.FileName)
		raw := originals[baseName]
		if len(raw) < 4096 {
			return VerifyReport{}, fmt.Errorf("dataset %s unexpectedly small (%d bytes): %w", baseName, len(raw), ErrVerificationFailed)
		}

		tamperOffsets := []int{
			64,             // SQLite header region
			len(raw) / 2,   // Middle B-tree / data page
			len(raw) - 128, // Tail page
		}
		for _, off := range tamperOffsets {
			corrupted := bytes.Clone(raw)
			corrupted[off] ^= 0x01
			if writeErr := tmpRoot.WriteFile(baseName, corrupted, 0o600); writeErr != nil {
				return VerifyReport{}, fmt.Errorf("write bit-flipped %s: %w", baseName, writeErr)
			}

			_, verifyErr := VerifyDir(ctx, tmpDir)
			if !errors.Is(verifyErr, ppcrypto.ErrInvalidSignature) {
				return VerifyReport{}, fmt.Errorf("bit flip at offset %d of %s did not fail with ErrInvalidSignature (got %w): %w", off, baseName, verifyErr, ErrVerificationFailed)
			}
			checks++
		}

		// Restore clean file before testing the next dataset.
		if restoreErr := tmpRoot.WriteFile(baseName, raw, 0o600); restoreErr != nil {
			return VerifyReport{}, fmt.Errorf("restore clean %s during tamper test: %w", baseName, restoreErr)
		}
	}

	report.TamperChecksPassed = checks
	return report, nil
}

func verifyRecord(
	ctx context.Context,
	absDir string,
	manifest Manifest,
	rec Record,
	specByKey map[string]datasetSpec,
) error {
	cleanName := filepath.Base(strings.TrimSpace(rec.FileName))
	if cleanName == "" || cleanName == "." || cleanName != rec.FileName {
		return fmt.Errorf("invalid dataset file_name %q: %w", rec.FileName, ErrVerificationFailed)
	}

	spec, known := specByKey[rec.DatasetKey]
	if !known {
		return fmt.Errorf("unexpected dataset_key %q in manifest: %w", rec.DatasetKey, ErrVerificationFailed)
	}
	if cleanName != spec.fileName() {
		return fmt.Errorf("dataset %q file_name %q does not match expected %q: %w", rec.DatasetKey, cleanName, spec.fileName(), ErrVerificationFailed)
	}

	verifier, err := manifest.verifierForKey(rec.SigningKeyID)
	if err != nil {
		return err
	}

	fileSig, err := base64.StdEncoding.DecodeString(rec.FileSignatureMLDSA65Base64)
	if err != nil {
		return fmt.Errorf("decode file_signature_mldsa65_base64 for %s: %w", cleanName, errors.Join(ErrVerificationFailed, ppcrypto.ErrInvalidSignature, err))
	}

	sqlitePath := filepath.Join(absDir, cleanName)
	f, err := os.Open(filepath.Clean(sqlitePath))
	if err != nil {
		return fmt.Errorf("open %s: %w", sqlitePath, errors.Join(ErrVerificationFailed, err))
	}
	verifyFileErr := ppcrypto.VerifyManifestAndContent(verifier, rec.fileManifest(), fileSig, f)
	closeFileErr := f.Close()
	if verifyFileErr != nil {
		return errors.Join(fmt.Errorf("whole-file signature verification failed for %s: %w", cleanName, verifyFileErr), closeFileErr)
	}
	if closeFileErr != nil {
		return fmt.Errorf("close %s: %w", sqlitePath, closeFileErr)
	}

	// Open strictly with ?mode=ro&immutable=1 through pure-Go modernc.org/sqlite.
	dsn, err := ReadOnlyImmutableDSN(sqlitePath)
	if err != nil {
		return err
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return fmt.Errorf("open read-only immutable sqlite %s: %w", sqlitePath, errors.Join(ErrVerificationFailed, err))
	}

	verifyDBErr := verifyEmbeddedDatabase(ctx, db, verifier, rec, spec)
	closeDBErr := db.Close()
	if verifyDBErr != nil {
		return errors.Join(verifyDBErr, closeDBErr)
	}
	if closeDBErr != nil {
		return fmt.Errorf("close sqlite %s: %w", sqlitePath, closeDBErr)
	}
	return nil
}

// ReadOnlyImmutableDSN builds a validated SQLite URI DSN opening sqlitePath
// strictly in ?mode=ro&immutable=1 mode for horizontal read scaling (ADR-0024).
func ReadOnlyImmutableDSN(sqlitePath string) (string, error) {
	if strings.ContainsRune(sqlitePath, 0) {
		return "", fmt.Errorf("sqlite path contains NUL byte: %w", ErrVerificationFailed)
	}
	absPath, err := filepath.Abs(filepath.Clean(sqlitePath))
	if err != nil {
		return "", fmt.Errorf("resolve sqlite path %q: %w", sqlitePath, errors.Join(ErrVerificationFailed, err))
	}
	u := url.URL{
		Scheme:   "file",
		Path:     filepath.ToSlash(absPath),
		RawQuery: "mode=ro&immutable=1",
	}
	return u.String(), nil
}

func verifyEmbeddedDatabase(
	ctx context.Context,
	db *sql.DB,
	verifier *ppcrypto.MLDSAVerifier,
	rec Record,
	spec datasetSpec,
) error {
	var (
		meta     ppcrypto.SQLiteDatasetManifest
		metaSig  []byte
		rowCount int
	)
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM dataset_metadata;`).Scan(&rowCount); err != nil {
		return fmt.Errorf("count dataset_metadata in %s: %w", rec.FileName, errors.Join(ErrVerificationFailed, err))
	}
	if rowCount != 1 {
		return fmt.Errorf("dataset_metadata in %s has %d rows, want 1: %w", rec.FileName, rowCount, ErrVerificationFailed)
	}

	if err := db.QueryRowContext(ctx, `
		SELECT dataset_key, semantic_version, schema_version, content_sha384,
		       signature_mldsa65, signing_key_id, scientific_sources, built_at
		FROM dataset_metadata
		LIMIT 1;
	`).Scan(
		&meta.DatasetKey,
		&meta.SemanticVersion,
		&meta.SchemaVersion,
		&meta.ContentSHA384,
		&metaSig,
		&meta.SigningKeyID,
		&meta.ScientificSources,
		&meta.BuiltAt,
	); err != nil {
		return fmt.Errorf("read dataset_metadata from %s: %w", rec.FileName, errors.Join(ErrVerificationFailed, err))
	}

	if meta != rec.contentManifest() {
		return fmt.Errorf("embedded dataset_metadata in %s diverges from manifest.json: %w", rec.FileName, errors.Join(ErrVerificationFailed, ppcrypto.ErrInvalidSignature))
	}
	if !strings.Contains(meta.ScientificSources, "DOI:") {
		return fmt.Errorf("dataset_metadata.scientific_sources in %s must cite peer-reviewed DOIs: %w", rec.FileName, ErrVerificationFailed)
	}

	manifestSigBytes, err := base64.StdEncoding.DecodeString(rec.ContentSignatureMLDSA65Base64)
	if err != nil {
		return fmt.Errorf("decode content_signature_mldsa65_base64 for %s: %w", rec.FileName, errors.Join(ErrVerificationFailed, ppcrypto.ErrInvalidSignature, err))
	}
	if !bytes.Equal(metaSig, manifestSigBytes) {
		return fmt.Errorf("embedded signature_mldsa65 in %s does not match manifest.json: %w", rec.FileName, errors.Join(ErrVerificationFailed, ppcrypto.ErrInvalidSignature))
	}

	canonicalPayload, err := CanonicalContentBytes(ctx, db)
	if err != nil {
		return fmt.Errorf("compute canonical table digest for %s: %w", rec.FileName, err)
	}
	if err := ppcrypto.VerifyManifestAndContent(verifier, meta, metaSig, bytes.NewReader(canonicalPayload)); err != nil {
		return fmt.Errorf("embedded canonical table signature failed for %s: %w", rec.FileName, errors.Join(ErrVerificationFailed, err))
	}

	if err := spec.verifyDomainInvariants(ctx, db); err != nil {
		return fmt.Errorf("domain invariant check failed for %s: %w", rec.FileName, err)
	}
	return nil
}
