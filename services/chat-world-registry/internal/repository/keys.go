// SPDX-License-Identifier: BSD-3-Clause

package repository

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/jackc/pgx/v5"

	sharedcfg "github.com/ladrost/princesspink/libs/config"
	"github.com/ladrost/princesspink/libs/crypto"
	"github.com/ladrost/princesspink/libs/uuid"
	"github.com/ladrost/princesspink/services/chat-world-registry/internal/domain"
)

const initialSchemaKeyVersion uint16 = 1

// SchemaKeyRecord summarizes a row persisted in chat.encryption_keys without
// exposing plaintext DEK bytes.
type SchemaKeyRecord struct {
	// WrapAlg records the key-wrapping algorithm (HPKE_MLKEM1024_P384_AES256GCM).
	WrapAlg string

	// Status records ACTIVE, DECRYPT_ONLY, or RETIRED.
	Status crypto.KeyStatus

	// DEKID is the RFC 9562 UUIDv7 identifier of the DEK entry.
	DEKID uuid.UUID

	// AEADAlg records the paired symmetric AEAD algorithm.
	AEADAlg crypto.Algorithm

	// KeyVersion is the 1-based monotonic version in chat.encryption_keys.
	KeyVersion uint16
}

// DeriveKEK derives Bounded Context 3's post-quantum hybrid HPKE
// ML-KEM-1024 + P-384 Root KEK pair from encCfg (populated via CHAT_KEK_FILE).
func DeriveKEK(encCfg sharedcfg.EncryptionConfig) (*crypto.KEKPrivateKey, error) {
	if err := encCfg.Validate(); err != nil {
		return nil, fmt.Errorf("validate encryption config: %w", err)
	}
	raw := strings.TrimSpace(encCfg.KEK.Expose())
	if raw == "" {
		return nil, fmt.Errorf("%w: CHAT_KEK_FILE material is empty", domain.ErrFailedPrecondition)
	}

	seed, hexErr := hex.DecodeString(raw)
	if hexErr != nil {
		crypto.ZeroBytes(seed)
		seed = []byte(raw)
	}
	defer crypto.ZeroBytes(seed)

	kek, err := crypto.DeriveKEKPair(seed)
	if err != nil {
		return nil, fmt.Errorf("derive kek: %w", err)
	}
	return kek, nil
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
		INSERT INTO chat.encryption_keys (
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
		return SchemaKeyRecord{}, fmt.Errorf("initialize chat.encryption_keys: %w", mapPGError(err))
	}
	return verifyExistingSchemaKey(kek, row)
}

// LoadKeyRing loads all versioned DEKs from chat.encryption_keys, unwraps
// ACTIVE and DECRYPT_ONLY entries using kek, and returns a concurrency-safe
// [*crypto.KeyRing] ready for ppenc1 Seal/Open operations.
func LoadKeyRing(ctx context.Context, db DBTX, kek *crypto.KEKPrivateKey) (*crypto.KeyRing, error) {
	if db == nil {
		return nil, fmt.Errorf("%w: database handle is nil", domain.ErrInvalidArgument)
	}
	if kek == nil {
		return nil, fmt.Errorf("%w: root KEK is nil", domain.ErrInvalidArgument)
	}

	const selectAllSQL = `
		SELECT key_version, dek_id, wrap_alg, wrapped_dek, aead_alg, status
		FROM chat.encryption_keys
		ORDER BY key_version ASC
	`

	rows, err := db.Query(ctx, selectAllSQL)
	if err != nil {
		return nil, fmt.Errorf("query chat.encryption_keys: %w", mapPGError(err))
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
			return nil, fmt.Errorf("scan chat.encryption_keys row: %w", scanErr)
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
				return nil, fmt.Errorf("unwrap chat.encryption_keys v%d: %w", rec.keyVersion, unwrapErr)
			}
			entry.DEK = dek
		}
		entries = append(entries, entry)
	}
	if rowsErr := rows.Err(); rowsErr != nil {
		cleanupEntries()
		return nil, fmt.Errorf("iterate chat.encryption_keys: %w", rowsErr)
	}

	ring, err := crypto.NewKeyRing(entries...)
	cleanupEntries()
	if err != nil {
		return nil, fmt.Errorf("construct chat key ring: %w", err)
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
		FROM chat.encryption_keys
		WHERE status = 'ACTIVE'
		ORDER BY key_version DESC
		LIMIT 1
	`
	row, err := scanEncryptionKeyRow(db.QueryRow(ctx, selectActiveSQL))
	if errors.Is(err, pgx.ErrNoRows) {
		return encryptionKeyRow{}, false, nil
	}
	if err != nil {
		return encryptionKeyRow{}, false, fmt.Errorf("query active chat.encryption_keys: %w", mapPGError(err))
	}
	return row, true, nil
}

func scanEncryptionKeyRow(row pgx.Row) (encryptionKeyRow, error) {
	var (
		rawVersion int16
		dekID      uuid.UUID
		wrapAlg    string
		wrappedDEK []byte
		rawAEAD    string
		rawStatus  string
	)
	if err := row.Scan(&rawVersion, &dekID, &wrapAlg, &wrappedDEK, &rawAEAD, &rawStatus); err != nil {
		return encryptionKeyRow{}, err
	}
	if rawVersion < 1 || int64(rawVersion) > math.MaxUint16 {
		return encryptionKeyRow{}, fmt.Errorf("%w: invalid key_version %d", domain.ErrFailedPrecondition, rawVersion)
	}
	alg, err := crypto.ParseAlgorithm(rawAEAD)
	if err != nil {
		return encryptionKeyRow{}, fmt.Errorf("parse key aead_alg: %w", err)
	}
	status, err := crypto.ParseKeyStatus(rawStatus)
	if err != nil {
		return encryptionKeyRow{}, fmt.Errorf("%w: invalid encryption key status %q: %w", domain.ErrFailedPrecondition, rawStatus, err)
	}
	ver := uint16(rawVersion)
	return encryptionKeyRow{
		keyVersion: ver,
		wrappedDEK: wrappedDEK,
		record: SchemaKeyRecord{
			KeyVersion: ver,
			DEKID:      dekID,
			WrapAlg:    wrapAlg,
			AEADAlg:    alg,
			Status:     status,
		},
	}, nil
}

func verifyWrappedSchemaDEK(kek *crypto.KEKPrivateKey, keyVersion uint16, wrappedDEK []byte) error {
	dek, err := crypto.UnwrapDEK(kek, wrappedDEK, schemaDEKWrapContext(keyVersion))
	if err != nil {
		return fmt.Errorf("%w: configured CHAT_KEK_FILE cannot unwrap chat.encryption_keys v%d: %w", domain.ErrFailedPrecondition, keyVersion, err)
	}
	crypto.ZeroBytes(dek)
	return nil
}

func schemaDEKWrapContext(keyVersion uint16) []byte {
	return fmt.Appendf(nil, "princesspink:schema:chat:dek:v%d", keyVersion)
}
