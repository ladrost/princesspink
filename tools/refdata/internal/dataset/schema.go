// SPDX-License-Identifier: BSD-3-Clause

package dataset

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	ppcrypto "github.com/ladrost/princesspink/libs/crypto"
)

const (
	// ManifestFormatVersion identifies the JSON structure version of manifest.json.
	ManifestFormatVersion = "1"

	// DefaultSigningKeyID is the trusted build-time ML-DSA-65 key identifier
	// recorded in dataset_metadata.signing_key_id and manifest.json.
	DefaultSigningKeyID = "princesspink-refdata-mldsa65-2026-v1"

	// DesireDatasetKey is the dataset_metadata.dataset_key for Desire Points curves.
	DesireDatasetKey = "desire_reference_curves"

	// DesireFileName is the canonical filename for the Desire Points SQLite dataset.
	DesireFileName = "desire_reference_curves.sqlite"

	// MammaryDatasetKey is the dataset_metadata.dataset_key for clinical breast & mortality curves.
	MammaryDatasetKey = "mammary_reference_curves"

	// MammaryFileName is the canonical filename for the mammary reference SQLite dataset.
	MammaryFileName = "mammary_reference_curves.sqlite"

	// ManifestFileName is the canonical filename for the signed dataset manifest.
	ManifestFileName = "manifest.json"
)

// ErrVerificationFailed indicates a dataset file, embedded metadata row,
// schema invariant, or tamper check failed validation.
var ErrVerificationFailed = errors.New("refdata verification failed")

// SigningKeyEntry publishes a trusted public FIPS 204 ML-DSA verifying key in
// manifest.json without embedding any private key material.
type SigningKeyEntry struct {
	// SigningKeyID uniquely identifies this trusted verifying key.
	SigningKeyID string `json:"signing_key_id"`

	// Algorithm names the FIPS 204 signature algorithm ("ML-DSA-65").
	Algorithm string `json:"algorithm"`

	// PublicKeySPKIPEM is the PKIX SPKI PEM-encoded public key.
	PublicKeySPKIPEM string `json:"public_key_spki_pem"`
}

// Record captures both the whole-file and embedded canonical-table SHA-384 +
// ML-DSA-65 signatures for one SQLite reference dataset.
type Record struct {
	// FileName is the relative SQLite filename inside the reference directory.
	FileName string `json:"file_name"`

	// DatasetKey matches dataset_metadata.dataset_key inside the SQLite file.
	DatasetKey string `json:"dataset_key"`

	// SemanticVersion is the dataset semantic version (e.g. "1.0.0").
	SemanticVersion string `json:"semantic_version"`

	// SchemaVersion is the SQLite table schema version string (e.g. "1").
	SchemaVersion string `json:"schema_version"`

	// SigningKeyID identifies the ML-DSA-65 key that signed this dataset.
	SigningKeyID string `json:"signing_key_id"`

	// ScientificSources lists peer-reviewed citations aligned with docs/BIOLOGY_SCIENTIST_GUIDE.md.
	ScientificSources string `json:"scientific_sources"`

	// BuiltAt records the RFC 3339 UTC timestamp when the dataset was built.
	BuiltAt string `json:"built_at"`

	// ContentSHA384 is the lowercase hex SHA-384 digest of canonical non-metadata SQLite tables.
	ContentSHA384 string `json:"content_sha384"`

	// ContentSignatureMLDSA65Base64 is the base64 ML-DSA-65 signature stored in dataset_metadata.
	ContentSignatureMLDSA65Base64 string `json:"content_signature_mldsa65_base64"`

	// FileSHA384 is the lowercase hex SHA-384 digest of the complete sealed .sqlite file bytes.
	FileSHA384 string `json:"file_sha384"`

	// FileSignatureMLDSA65Base64 is the base64 ML-DSA-65 signature over the file-level manifest.
	FileSignatureMLDSA65Base64 string `json:"file_signature_mldsa65_base64"`
}

// Manifest describes all signed scientific SQLite reference datasets in a
// directory alongside their trusted public verifying keys.
type Manifest struct {
	// SchemaVersion identifies the manifest JSON schema version ("1").
	SchemaVersion string `json:"schema_version"`

	// SigningKeys lists trusted public verifying keys referenced by Datasets.
	SigningKeys []SigningKeyEntry `json:"signing_keys"`

	// Datasets lists signed SQLite reference datasets covered by this manifest.
	Datasets []Record `json:"datasets"`
}

// contentManifest constructs the [ppcrypto.SQLiteDatasetManifest] verified
// against canonical non-metadata SQLite tables and dataset_metadata.signature_mldsa65.
func (r Record) contentManifest() ppcrypto.SQLiteDatasetManifest {
	return ppcrypto.SQLiteDatasetManifest{
		DatasetKey:        r.DatasetKey,
		SemanticVersion:   r.SemanticVersion,
		SchemaVersion:     r.SchemaVersion,
		ContentSHA384:     r.ContentSHA384,
		SigningKeyID:      r.SigningKeyID,
		ScientificSources: r.ScientificSources,
		BuiltAt:           r.BuiltAt,
	}
}

// fileManifest constructs the [ppcrypto.SQLiteDatasetManifest] verified
// against the sealed .sqlite file bytes on disk.
func (r Record) fileManifest() ppcrypto.SQLiteDatasetManifest {
	return ppcrypto.SQLiteDatasetManifest{
		DatasetKey:        r.DatasetKey,
		SemanticVersion:   r.SemanticVersion,
		SchemaVersion:     r.SchemaVersion,
		ContentSHA384:     r.FileSHA384,
		SigningKeyID:      r.SigningKeyID,
		ScientificSources: r.ScientificSources,
		BuiltAt:           r.BuiltAt,
	}
}

func (m Manifest) verifierForKey(signingKeyID string) (*ppcrypto.MLDSAVerifier, error) {
	if strings.TrimSpace(signingKeyID) == "" {
		return nil, fmt.Errorf("empty signing_key_id: %w", ErrVerificationFailed)
	}
	for _, entry := range m.SigningKeys {
		if entry.SigningKeyID != signingKeyID {
			continue
		}
		if entry.Algorithm != "" && entry.Algorithm != ppcrypto.SigAlgMLDSA65.String() {
			return nil, fmt.Errorf("unsupported algorithm %q for key %q: %w", entry.Algorithm, signingKeyID, ErrVerificationFailed)
		}
		verifier, err := ppcrypto.ParseMLDSAVerifierPEM([]byte(entry.PublicKeySPKIPEM), entry.SigningKeyID)
		if err != nil {
			return nil, fmt.Errorf("parse public verifying key %q: %w", signingKeyID, errors.Join(ErrVerificationFailed, err))
		}
		if verifier.Algorithm() != ppcrypto.SigAlgMLDSA65 {
			return nil, fmt.Errorf("key %q algorithm %s must be ML-DSA-65: %w", signingKeyID, verifier.Algorithm(), ErrVerificationFailed)
		}
		return verifier, nil
	}
	return nil, fmt.Errorf("signing_key_id %q not found in manifest: %w", signingKeyID, ErrVerificationFailed)
}

func marshalManifestJSON(m Manifest) ([]byte, error) {
	encoded, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("marshal manifest JSON: %w", err)
	}
	return append(encoded, '\n'), nil
}

const createDatasetMetadataSQL = `
CREATE TABLE dataset_metadata (
	dataset_key        TEXT PRIMARY KEY,
	semantic_version   TEXT NOT NULL,
	schema_version     TEXT NOT NULL,
	content_sha384     TEXT NOT NULL,
	signature_mldsa65  BLOB NOT NULL,
	signing_key_id     TEXT NOT NULL,
	scientific_sources TEXT NOT NULL,
	built_at           TEXT NOT NULL
) STRICT;`

type datasetSpec interface {
	datasetKey() string
	fileName() string
	semanticVersion() string
	schemaVersion() string
	scientificSources() string
	createAndPopulate(ctx context.Context, tx *sql.Tx) error
	verifyDomainInvariants(ctx context.Context, db *sql.DB) error
}

func phase2DatasetSpecs() []datasetSpec {
	return []datasetSpec{
		desireDatasetSpec{},
		mammaryDatasetSpec{},
	}
}
