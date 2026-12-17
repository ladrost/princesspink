// SPDX-License-Identifier: BSD-3-Clause

package dataset

import (
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	ppcrypto "github.com/ladrost/princesspink/libs/crypto"
	// Register the pure-Go modernc.org/sqlite driver ("sqlite", CGO_ENABLED=0).
	_ "modernc.org/sqlite"
)

// BuildOptions configures reproducible dataset generation and ML-DSA-65 signing.
type BuildOptions struct {
	// OutputDir receives desire_reference_curves.sqlite,
	// mammary_reference_curves.sqlite, and manifest.json.
	OutputDir string

	// Signer is the FIPS 204 ML-DSA-65 private signing key used to sign both
	// embedded dataset_metadata rows and manifest.json file digests.
	Signer *ppcrypto.MLDSASigner

	// BuiltAt overrides the RFC 3339 UTC build timestamp; empty defaults to the
	// current UTC timestamp truncated to seconds.
	BuiltAt string
}

// InitSigningKey creates a mode 0600 PKCS#8 ML-DSA-65 PEM signing key at outPath
// if one does not already exist, preserving any existing non-empty key file.
func InitSigningKey(outPath, keyID string) (created bool, err error) {
	cleanOut := filepath.Clean(strings.TrimSpace(outPath))
	if cleanOut == "" || cleanOut == "." {
		return false, errors.New("output signing key path is required")
	}
	trimmedID := strings.TrimSpace(keyID)
	if trimmedID == "" {
		trimmedID = DefaultSigningKeyID
	}

	if info, statErr := os.Stat(cleanOut); statErr == nil && info.Size() > 0 {
		if chmodErr := os.Chmod(cleanOut, 0o600); chmodErr != nil {
			return false, fmt.Errorf("enforce 0600 permissions on %s: %w", cleanOut, chmodErr)
		}
		return false, nil
	}

	signer, err := ppcrypto.GenerateMLDSASigner(ppcrypto.SigAlgMLDSA65, trimmedID)
	if err != nil {
		return false, fmt.Errorf("generate ML-DSA-65 refdata signer: %w", err)
	}
	pemBytes, err := signer.MarshalPEM()
	if err != nil {
		return false, fmt.Errorf("marshal ML-DSA-65 refdata signer PEM: %w", err)
	}
	defer ppcrypto.ZeroBytes(pemBytes)

	if err := writeAtomicFile(cleanOut, pemBytes, 0o700, 0o600); err != nil {
		return false, err
	}
	return true, nil
}

// LoadSignerFromFile reads a PKCS#8 ML-DSA-65 PEM private key from path.
func LoadSignerFromFile(path, keyID string) (*ppcrypto.MLDSASigner, error) {
	cleanPath := filepath.Clean(strings.TrimSpace(path))
	if cleanPath == "" || cleanPath == "." {
		return nil, errors.New("signing key path is required")
	}
	trimmedID := strings.TrimSpace(keyID)
	if trimmedID == "" {
		trimmedID = DefaultSigningKeyID
	}
	pemBytes, err := os.ReadFile(cleanPath)
	if err != nil {
		return nil, fmt.Errorf("read ML-DSA-65 signing key %s: %w", cleanPath, err)
	}
	defer ppcrypto.ZeroBytes(pemBytes)

	signer, err := ppcrypto.ParseMLDSASignerPEM(pemBytes, trimmedID)
	if err != nil {
		return nil, fmt.Errorf("parse ML-DSA-65 signing key %s: %w", cleanPath, err)
	}
	if signer.Algorithm() != ppcrypto.SigAlgMLDSA65 {
		return nil, fmt.Errorf("signing key algorithm %s must be ML-DSA-65", signer.Algorithm())
	}
	return signer, nil
}

// BuildAll generates all Phase 2 read-only SQLite reference datasets and signs
// them with opts.Signer, returning the resulting [Manifest] written to
// manifest.json.
func BuildAll(ctx context.Context, opts BuildOptions) (Manifest, error) {
	cleanDir := filepath.Clean(strings.TrimSpace(opts.OutputDir))
	if cleanDir == "" || cleanDir == "." {
		return Manifest{}, errors.New("output directory is required")
	}
	if opts.Signer == nil {
		return Manifest{}, errors.New("ML-DSA-65 signer is required")
	}
	if opts.Signer.Algorithm() != ppcrypto.SigAlgMLDSA65 {
		return Manifest{}, fmt.Errorf("signer algorithm %s must be ML-DSA-65", opts.Signer.Algorithm())
	}
	if strings.TrimSpace(opts.Signer.KeyID()) == "" {
		return Manifest{}, errors.New("signer KeyID must not be empty")
	}

	builtAt := strings.TrimSpace(opts.BuiltAt)
	if builtAt == "" {
		builtAt = time.Now().UTC().Format(time.RFC3339)
	} else if _, parseErr := time.Parse(time.RFC3339, builtAt); parseErr != nil {
		return Manifest{}, fmt.Errorf("invalid built_at RFC3339 timestamp %q: %w", builtAt, parseErr)
	}

	if mkdirErr := os.MkdirAll(cleanDir, 0o750); mkdirErr != nil {
		return Manifest{}, fmt.Errorf("ensure output directory %s: %w", cleanDir, mkdirErr)
	}

	pubPEM, err := opts.Signer.Verifier().MarshalPEM()
	if err != nil {
		return Manifest{}, fmt.Errorf("marshal public verifying key PEM: %w", err)
	}

	manifest := Manifest{
		SchemaVersion: ManifestFormatVersion,
		SigningKeys: []SigningKeyEntry{
			{
				SigningKeyID:     opts.Signer.KeyID(),
				Algorithm:        opts.Signer.Algorithm().String(),
				PublicKeySPKIPEM: string(pubPEM),
			},
		},
	}

	for _, spec := range phase2DatasetSpecs() {
		record, buildErr := buildSingleDataset(ctx, cleanDir, spec, opts.Signer, builtAt)
		if buildErr != nil {
			return Manifest{}, buildErr
		}
		manifest.Datasets = append(manifest.Datasets, record)
	}

	manifestBytes, err := marshalManifestJSON(manifest)
	if err != nil {
		return Manifest{}, err
	}
	manifestPath := filepath.Join(cleanDir, ManifestFileName)
	if err := writeAtomicFile(manifestPath, manifestBytes, 0o750, 0o600|0o044); err != nil {
		return Manifest{}, err
	}
	return manifest, nil
}

func buildSingleDataset(
	ctx context.Context,
	outputDir string,
	spec datasetSpec,
	signer *ppcrypto.MLDSASigner,
	builtAt string,
) (Record, error) {
	finalPath := filepath.Join(outputDir, spec.fileName())
	tmpFile, err := os.CreateTemp(outputDir, "."+spec.datasetKey()+".*.sqlite.tmp")
	if err != nil {
		return Record{}, fmt.Errorf("create temp sqlite for %s: %w", spec.fileName(), err)
	}
	tmpPath := tmpFile.Name()
	if closeErr := tmpFile.Close(); closeErr != nil {
		return Record{}, errors.Join(fmt.Errorf("close temp file %s: %w", tmpPath, closeErr), removeIfExists(tmpPath))
	}

	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			_ = os.Remove(tmpPath) //nolint:errcheck // Best-effort cleanup of unsealed temporary file on error.
		}
	}()

	record, err := populateAndSignSQLite(ctx, tmpPath, spec, signer, builtAt)
	if err != nil {
		return Record{}, err
	}
	// Sealed reference datasets contain strictly non-PII scientific curves and
	// must be world-readable inside read-only containers and Git checkouts.
	if chmodErr := os.Chmod(tmpPath, 0o644); chmodErr != nil { //nolint:gosec // G302: Public read-only scientific SQLite dataset contains zero secrets or PII.
		return Record{}, fmt.Errorf("chmod sealed sqlite %s: %w", tmpPath, chmodErr)
	}
	if renErr := os.Rename(tmpPath, finalPath); renErr != nil {
		return Record{}, fmt.Errorf("install sealed sqlite %s: %w", finalPath, renErr)
	}
	cleanupTmp = false
	return record, nil
}

func populateAndSignSQLite(
	ctx context.Context,
	dbPath string,
	spec datasetSpec,
	signer *ppcrypto.MLDSASigner,
	builtAt string,
) (Record, error) {
	dsn := "file:" + filepath.ToSlash(dbPath)
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return Record{}, fmt.Errorf("open temp sqlite %s: %w", dbPath, err)
	}
	db.SetMaxOpenConns(1)

	for _, pragma := range []string{
		"PRAGMA journal_mode = DELETE;",
		"PRAGMA synchronous = FULL;",
		"PRAGMA page_size = 4096;",
		"PRAGMA foreign_keys = ON;",
	} {
		if _, pErr := db.ExecContext(ctx, pragma); pErr != nil {
			return Record{}, errors.Join(fmt.Errorf("exec %q: %w", pragma, pErr), db.Close())
		}
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return Record{}, errors.Join(fmt.Errorf("begin tx for %s: %w", spec.fileName(), err), db.Close())
	}
	if popErr := spec.createAndPopulate(ctx, tx); popErr != nil {
		return Record{}, errors.Join(popErr, tx.Rollback(), db.Close())
	}
	if _, metaDDLErr := tx.ExecContext(ctx, createDatasetMetadataSQL); metaDDLErr != nil {
		return Record{}, errors.Join(fmt.Errorf("create dataset_metadata: %w", metaDDLErr), tx.Rollback(), db.Close())
	}
	if commitErr := tx.Commit(); commitErr != nil {
		return Record{}, errors.Join(fmt.Errorf("commit curve tables for %s: %w", spec.fileName(), commitErr), db.Close())
	}

	if invErr := spec.verifyDomainInvariants(ctx, db); invErr != nil {
		return Record{}, errors.Join(invErr, db.Close())
	}

	canonicalPayload, err := CanonicalContentBytes(ctx, db)
	if err != nil {
		return Record{}, errors.Join(err, db.Close())
	}
	contentSHA := ppcrypto.SHA384Hex(canonicalPayload)

	contentManifest := ppcrypto.SQLiteDatasetManifest{
		DatasetKey:        spec.datasetKey(),
		SemanticVersion:   spec.semanticVersion(),
		SchemaVersion:     spec.schemaVersion(),
		ContentSHA384:     contentSHA,
		SigningKeyID:      signer.KeyID(),
		ScientificSources: spec.scientificSources(),
		BuiltAt:           builtAt,
	}
	contentSig, err := ppcrypto.SignManifest(signer, contentManifest)
	if err != nil {
		return Record{}, errors.Join(fmt.Errorf("sign embedded content manifest for %s: %w", spec.fileName(), err), db.Close())
	}

	if _, insertErr := db.ExecContext(ctx, `
		INSERT INTO dataset_metadata (
			dataset_key, semantic_version, schema_version, content_sha384,
			signature_mldsa65, signing_key_id, scientific_sources, built_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?);
	`,
		contentManifest.DatasetKey,
		contentManifest.SemanticVersion,
		contentManifest.SchemaVersion,
		contentManifest.ContentSHA384,
		contentSig,
		contentManifest.SigningKeyID,
		contentManifest.ScientificSources,
		contentManifest.BuiltAt,
	); insertErr != nil {
		return Record{}, errors.Join(fmt.Errorf("insert dataset_metadata for %s: %w", spec.fileName(), insertErr), db.Close())
	}

	if _, vacErr := db.ExecContext(ctx, "VACUUM;"); vacErr != nil {
		return Record{}, errors.Join(fmt.Errorf("vacuum %s: %w", spec.fileName(), vacErr), db.Close())
	}
	if closeErr := db.Close(); closeErr != nil {
		return Record{}, fmt.Errorf("close sealed sqlite %s: %w", dbPath, closeErr)
	}

	fileBytes, err := os.ReadFile(filepath.Clean(dbPath))
	if err != nil {
		return Record{}, fmt.Errorf("read sealed sqlite bytes %s: %w", dbPath, err)
	}
	fileSHA := ppcrypto.SHA384Hex(fileBytes)
	fileManifest := ppcrypto.SQLiteDatasetManifest{
		DatasetKey:        spec.datasetKey(),
		SemanticVersion:   spec.semanticVersion(),
		SchemaVersion:     spec.schemaVersion(),
		ContentSHA384:     fileSHA,
		SigningKeyID:      signer.KeyID(),
		ScientificSources: spec.scientificSources(),
		BuiltAt:           builtAt,
	}
	fileSig, err := ppcrypto.SignManifest(signer, fileManifest)
	if err != nil {
		return Record{}, fmt.Errorf("sign file manifest for %s: %w", spec.fileName(), err)
	}

	return Record{
		FileName:                      spec.fileName(),
		DatasetKey:                    spec.datasetKey(),
		SemanticVersion:               spec.semanticVersion(),
		SchemaVersion:                 spec.schemaVersion(),
		SigningKeyID:                  signer.KeyID(),
		ScientificSources:             spec.scientificSources(),
		BuiltAt:                       builtAt,
		ContentSHA384:                 contentSHA,
		ContentSignatureMLDSA65Base64: base64.StdEncoding.EncodeToString(contentSig),
		FileSHA384:                    fileSHA,
		FileSignatureMLDSA65Base64:    base64.StdEncoding.EncodeToString(fileSig),
	}, nil
}

func writeAtomicFile(destPath string, data []byte, dirPerm, filePerm os.FileMode) (err error) {
	dir := filepath.Dir(destPath)
	if mkErr := os.MkdirAll(dir, dirPerm); mkErr != nil {
		return fmt.Errorf("ensure directory %s: %w", dir, mkErr)
	}
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(destPath)+".*.tmp")
	if err != nil {
		return fmt.Errorf("create temp file for %s: %w", destPath, err)
	}
	tmpName := tmp.Name()
	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			if rmErr := os.Remove(tmpName); rmErr != nil && !errors.Is(rmErr, os.ErrNotExist) {
				err = errors.Join(err, fmt.Errorf("remove temp file %s: %w", tmpName, rmErr))
			}
		}
	}()

	if chmodErr := tmp.Chmod(filePerm); chmodErr != nil {
		return errors.Join(fmt.Errorf("chmod temp file %s: %w", tmpName, chmodErr), tmp.Close())
	}
	if _, wErr := tmp.Write(data); wErr != nil {
		return errors.Join(fmt.Errorf("write temp file %s: %w", tmpName, wErr), tmp.Close())
	}
	if syncErr := tmp.Sync(); syncErr != nil {
		return errors.Join(fmt.Errorf("fsync temp file %s: %w", tmpName, syncErr), tmp.Close())
	}
	if closeErr := tmp.Close(); closeErr != nil {
		return fmt.Errorf("close temp file %s: %w", tmpName, closeErr)
	}
	if renErr := os.Rename(tmpName, destPath); renErr != nil {
		return fmt.Errorf("install file %s: %w", destPath, renErr)
	}
	cleanupTmp = false
	if chmodErr := os.Chmod(destPath, filePerm); chmodErr != nil {
		return fmt.Errorf("set permissions on %s: %w", destPath, chmodErr)
	}
	return nil
}

func removeIfExists(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove %s: %w", path, err)
	}
	return nil
}
