// SPDX-License-Identifier: BSD-3-Clause

package repository

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"

	sharedcfg "github.com/ladrost/princesspink/libs/config"
	"github.com/ladrost/princesspink/libs/crypto"
	"github.com/ladrost/princesspink/libs/uuid"
	"github.com/ladrost/princesspink/services/character-registry/internal/domain"
)

const initialSchemaKeyVersion uint16 = 1

// SchemaKeyRecord summarizes a row persisted in character_registry.encryption_keys
// without exposing plaintext DEK bytes.
type SchemaKeyRecord struct {
	// WrapAlg records the key-wrapping algorithm (HPKE_MLKEM1024_P384_AES256GCM).
	WrapAlg string

	// Status records ACTIVE, DECRYPT_ONLY, or RETIRED.
	Status crypto.KeyStatus

	// DEKID is the RFC 9562 UUIDv7 identifier of the DEK entry.
	DEKID uuid.UUID

	// AEADAlg records the paired symmetric AEAD algorithm.
	AEADAlg crypto.Algorithm

	// KeyVersion is the 1-based monotonic version in character_registry.encryption_keys.
	KeyVersion uint16
}

// DeriveRegistryKEK derives character-registry's post-quantum hybrid HPKE
// ML-KEM-1024 + P-384 PostgreSQL schema Root KEK pair from
// CHARACTER_REGISTRY_KEK_FILE.
func DeriveRegistryKEK(encCfg sharedcfg.EncryptionConfig) (*crypto.KEKPrivateKey, error) {
	return deriveNamedKEK("CHARACTER_REGISTRY_KEK_FILE", encCfg)
}

// DeriveGametesKEK derives the isolated HPKE ML-KEM-1024 + P-384 Root KEK pair
// from SQLITE_GAMETES_KEK_FILE used to wrap per-female egg reserve and per-event
// sperm cohort SQLite DEKs (ADR-0024).
func DeriveGametesKEK(encCfg sharedcfg.EncryptionConfig) (*crypto.KEKPrivateKey, error) {
	return deriveNamedKEK("SQLITE_GAMETES_KEK_FILE", encCfg)
}

func deriveNamedKEK(label string, encCfg sharedcfg.EncryptionConfig) (*crypto.KEKPrivateKey, error) {
	if err := encCfg.Validate(); err != nil {
		return nil, fmt.Errorf("validate %s encryption config: %w", label, err)
	}
	raw := strings.TrimSpace(encCfg.KEK.Expose())
	if raw == "" {
		return nil, fmt.Errorf("%w: %s material is empty", domain.ErrFailedPrecondition, label)
	}

	seed, hexErr := hex.DecodeString(raw)
	if hexErr != nil {
		crypto.ZeroBytes(seed)
		seed = []byte(raw)
	}
	defer crypto.ZeroBytes(seed)

	kek, err := crypto.DeriveKEKPair(seed)
	if err != nil {
		return nil, fmt.Errorf("derive %s kek: %w", label, err)
	}
	return kek, nil
}

// WrapGameteArtifactDEK wraps a unique per-artifact 256-bit SQLite DEK using
// gametesKEK via hpke.MLKEM1024P384() bound to artifactKind ("egg_reserve" or
// "ejaculation") and artifactID (ADR-0024).
func WrapGameteArtifactDEK(gametesKEK *crypto.KEKPrivateKey, artifactKind string, artifactID uuid.UUID, dek []byte) ([]byte, error) {
	if gametesKEK == nil {
		return nil, fmt.Errorf("%w: gametes Root KEK is nil", domain.ErrInvalidArgument)
	}
	if artifactID.IsNil() || strings.TrimSpace(artifactKind) == "" {
		return nil, fmt.Errorf("%w: artifactKind and artifactID are required", domain.ErrInvalidArgument)
	}
	return crypto.WrapDEK(gametesKEK.PublicKey(), dek, gameteArtifactWrapContext(artifactKind, artifactID))
}

// UnwrapGameteArtifactDEK unwraps a per-artifact SQLite DEK wrapped by
// [WrapGameteArtifactDEK].
func UnwrapGameteArtifactDEK(gametesKEK *crypto.KEKPrivateKey, artifactKind string, artifactID uuid.UUID, wrapped []byte) ([]byte, error) {
	if gametesKEK == nil {
		return nil, fmt.Errorf("%w: gametes Root KEK is nil", domain.ErrInvalidArgument)
	}
	if artifactID.IsNil() || strings.TrimSpace(artifactKind) == "" {
		return nil, fmt.Errorf("%w: artifactKind and artifactID are required", domain.ErrInvalidArgument)
	}
	return crypto.UnwrapDEK(gametesKEK, wrapped, gameteArtifactWrapContext(artifactKind, artifactID))
}

func gameteArtifactWrapContext(artifactKind string, artifactID uuid.UUID) []byte {
	return fmt.Appendf(nil, "princesspink:sqlite-artifact:%s:%s", strings.TrimSpace(artifactKind), artifactID.String())
}

func ensureActiveSchemaDEK(
	ctx context.Context,
	db DBTX,
	kek *crypto.KEKPrivateKey,
	aeadAlg sharedcfg.AEADAlgorithm,
) (SchemaKeyRecord, error) {
	alg, err := validateKeyProvisioningArgs(db, kek, aeadAlg)
	if err != nil {
		return SchemaKeyRecord{}, err
	}

	existing, found, err := loadActiveKeyRow(ctx, db)
	if err != nil {
		return SchemaKeyRecord{}, err
	}
	if found {
		return verifyExistingSchemaKey(kek, existing)
	}
	return createInitialSchemaKey(ctx, db, kek, alg)
}

func validateKeyProvisioningArgs(db DBTX, kek *crypto.KEKPrivateKey, aeadAlg sharedcfg.AEADAlgorithm) (crypto.Algorithm, error) {
	if db == nil {
		return 0, fmt.Errorf("%w: database handle is nil", domain.ErrInvalidArgument)
	}
	if kek == nil {
		return 0, fmt.Errorf("%w: root KEK is nil", domain.ErrInvalidArgument)
	}
	alg, err := crypto.ParseAlgorithm(aeadAlg.String())
	if err != nil {
		return 0, fmt.Errorf("parse aead algorithm: %w", err)
	}
	return alg, nil
}

func verifyExistingSchemaKey(kek *crypto.KEKPrivateKey, existing encryptionKeyRow) (SchemaKeyRecord, error) {
	if err := verifyWrappedSchemaDEK(kek, existing.keyVersion, existing.wrappedDEK); err != nil {
		return SchemaKeyRecord{}, err
	}
	return existing.record, nil
}

func createInitialSchemaKey(
	ctx context.Context,
	db DBTX,
	kek *crypto.KEKPrivateKey,
	alg crypto.Algorithm,
) (SchemaKeyRecord, error) {
	freshDEK, err := crypto.GenerateDEK()
	if err != nil {
		return SchemaKeyRecord{}, fmt.Errorf("generate schema dek: %w", err)
	}
	defer crypto.ZeroBytes(freshDEK)

	wrapped, err := crypto.WrapDEK(kek.PublicKey(), freshDEK, schemaDEKWrapContext(initialSchemaKeyVersion))
	if err != nil {
		return SchemaKeyRecord{}, fmt.Errorf("wrap schema dek v1: %w", err)
	}

	const insertOrSelectSQL = `
		INSERT INTO character_registry.encryption_keys (
			key_version, wrap_alg, wrapped_dek, aead_alg, status
		)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (key_version) DO SELECT
		RETURNING key_version, dek_id, wrap_alg, wrapped_dek, aead_alg, status
	`

	row, err := scanEncryptionKeyRow(db.QueryRow(
		ctx,
		insertOrSelectSQL,
		int16(initialSchemaKeyVersion),
		crypto.WrapAlgHPKEMLKEM1024P384AES256GCM,
		wrapped,
		alg.String(),
		string(crypto.KeyStatusActive),
	))
	if err != nil {
		return SchemaKeyRecord{}, fmt.Errorf("initialize character_registry.encryption_keys: %w", mapPGError(err))
	}
	return verifyExistingSchemaKey(kek, row)
}

// LoadKeyRing loads all versioned DEKs from character_registry.encryption_keys,
// unwraps ACTIVE and DECRYPT_ONLY entries using kek, and returns a
// concurrency-safe [*crypto.KeyRing] ready for ppenc1 Seal/Open operations.
func LoadKeyRing(ctx context.Context, db DBTX, kek *crypto.KEKPrivateKey) (*crypto.KeyRing, error) {
	if db == nil {
		return nil, fmt.Errorf("%w: database handle is nil", domain.ErrInvalidArgument)
	}
	if kek == nil {
		return nil, fmt.Errorf("%w: root KEK is nil", domain.ErrInvalidArgument)
	}

	const selectAllSQL = `
		SELECT key_version, dek_id, wrap_alg, wrapped_dek, aead_alg, status
		FROM character_registry.encryption_keys
		ORDER BY key_version ASC
	`

	rows, err := db.Query(ctx, selectAllSQL)
	if err != nil {
		return nil, fmt.Errorf("query character_registry.encryption_keys: %w", mapPGError(err))
	}
	defer rows.Close()

	var entries []crypto.KeyEntry
	cleanupEntries := func() {
		for i := range entries {
			crypto.ZeroBytes(entries[i].DEK)
		}
	}

	for rows.Next() {
		rec, scanErr := scanEncryptionKeyRow(rows)
		if scanErr != nil {
			cleanupEntries()
			return nil, fmt.Errorf("scan character_registry.encryption_keys row: %w", scanErr)
		}

		entry := crypto.KeyEntry{
			Version:   rec.keyVersion,
			Algorithm: rec.record.AEADAlg,
			Status:    rec.record.Status,
		}
		if rec.record.Status != crypto.KeyStatusRetired {
			dek, unwrapErr := crypto.UnwrapDEK(kek, rec.wrappedDEK, schemaDEKWrapContext(rec.keyVersion))
			if unwrapErr != nil {
				cleanupEntries()
				return nil, fmt.Errorf("unwrap character_registry.encryption_keys v%d: %w", rec.keyVersion, unwrapErr)
			}
			entry.DEK = dek
		}
		entries = append(entries, entry)
	}
	if rowsErr := rows.Err(); rowsErr != nil {
		cleanupEntries()
		return nil, fmt.Errorf("iterate character_registry.encryption_keys: %w", rowsErr)
	}

	ring, err := crypto.NewKeyRing(entries...)
	cleanupEntries()
	if err != nil {
		return nil, fmt.Errorf("construct character_registry key ring: %w", err)
	}
	return ring, nil
}

type encryptionKeyRow struct {
	record     SchemaKeyRecord
	wrappedDEK []byte
	keyVersion uint16
}

func loadActiveKeyRow(ctx context.Context, db DBTX) (encryptionKeyRow, bool, error) {
	const selectActiveSQL = `
		SELECT key_version, dek_id, wrap_alg, wrapped_dek, aead_alg, status
		FROM character_registry.encryption_keys
		WHERE status = 'ACTIVE'
		LIMIT 1
	`
	row, err := scanEncryptionKeyRow(db.QueryRow(ctx, selectActiveSQL))
	if errors.Is(err, pgx.ErrNoRows) {
		return encryptionKeyRow{}, false, nil
	}
	if err != nil {
		return encryptionKeyRow{}, false, fmt.Errorf("query active character_registry encryption key: %w", mapPGError(err))
	}
	return row, true, nil
}

func scanEncryptionKeyRow(row pgx.Row) (encryptionKeyRow, error) {
	var (
		rawVersion int16
		dekID      uuid.UUID
		wrapAlg    string
		wrappedDEK []byte
		aeadStr    string
		statusStr  string
	)
	if err := row.Scan(&rawVersion, &dekID, &wrapAlg, &wrappedDEK, &aeadStr, &statusStr); err != nil {
		return encryptionKeyRow{}, err
	}
	if rawVersion < 1 {
		return encryptionKeyRow{}, fmt.Errorf("%w: invalid key_version %d", domain.ErrFailedPrecondition, rawVersion)
	}
	aeadAlg, err := crypto.ParseAlgorithm(aeadStr)
	if err != nil {
		return encryptionKeyRow{}, fmt.Errorf("parse stored aead_alg: %w", err)
	}
	status := crypto.KeyStatus(statusStr)
	switch status {
	case crypto.KeyStatusActive, crypto.KeyStatusDecryptOnly, crypto.KeyStatusRetired:
	default:
		return encryptionKeyRow{}, fmt.Errorf("%w: invalid encryption key status %q", domain.ErrFailedPrecondition, statusStr)
	}
	ver := uint16(rawVersion)

	return encryptionKeyRow{
		keyVersion: ver,
		wrappedDEK: wrappedDEK,
		record: SchemaKeyRecord{
			KeyVersion: ver,
			DEKID:      dekID,
			WrapAlg:    wrapAlg,
			AEADAlg:    aeadAlg,
			Status:     status,
		},
	}, nil
}

func verifyWrappedSchemaDEK(kek *crypto.KEKPrivateKey, keyVersion uint16, wrappedDEK []byte) error {
	dek, err := crypto.UnwrapDEK(kek, wrappedDEK, schemaDEKWrapContext(keyVersion))
	if err != nil {
		return fmt.Errorf("unwrap character_registry.encryption_keys v%d: %w", keyVersion, err)
	}
	crypto.ZeroBytes(dek)
	return nil
}

func schemaDEKWrapContext(keyVersion uint16) []byte {
	return fmt.Appendf(nil, "princesspink:schema:%s:dek:v%d", schemaName, keyVersion)
}
