// SPDX-License-Identifier: BSD-3-Clause

package repository

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/jackc/pgx/v5"

	sharedcfg "github.com/ladrost/princesspink/libs/config"
	"github.com/ladrost/princesspink/libs/crypto"
	"github.com/ladrost/princesspink/libs/uuid"
	"github.com/ladrost/princesspink/services/chat-service/internal/domain"
)

// SchemaKeyRecord summarizes a row persisted in chat.encryption_keys without
// exposing plaintext DEK bytes.
type SchemaKeyRecord struct {
	WrapAlg    string
	Status     crypto.KeyStatus
	DEKID      uuid.UUID
	AEADAlg    crypto.Algorithm
	KeyVersion uint16
}

// DeriveKEK derives Bounded Context 3's post-quantum hybrid HPKE
// ML-KEM-1024 + P-384 Root KEK pair from encCfg (populated via CHAT_KEK_FILE).
func DeriveKEK(encCfg sharedcfg.EncryptionConfig) (*crypto.KEKPrivateKey, error) {
	if err := encCfg.Validate(); err != nil {
		return nil, fmt.Errorf("validate encryption config: %w", err)
	}
	material := strings.TrimSpace(encCfg.KEK.Expose())
	if material == "" {
		return nil, fmt.Errorf("%w: CHAT_KEK_FILE material is empty", domain.ErrFailedPrecondition)
	}
	if kek, hexErr := crypto.DeriveKEKFromHex(material); hexErr == nil {
		return kek, nil
	}

	rawSeed := []byte(material)
	defer crypto.ZeroBytes(rawSeed)
	kek, err := crypto.DeriveKEKPair(rawSeed)
	if err != nil {
		return nil, fmt.Errorf("derive kek: %w", err)
	}
	return kek, nil
}

// LoadKeyRing loads all versioned DEKs from chat.encryption_keys, unwraps
// ACTIVE and DECRYPT_ONLY entries using kek, and returns a concurrency-safe
// [*crypto.KeyRing] ready for ppenc1 Seal/Open operations.
func LoadKeyRing(ctx context.Context, db DBTX, kek *crypto.KEKPrivateKey) (*crypto.KeyRing, error) {
	if err := validateKeyQueryArgs(db, kek); err != nil {
		return nil, err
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
	records, collectErr := pgx.CollectRows(rows, func(r pgx.CollectableRow) (encryptionKeyRow, error) {
		return readKeyRow(r)
	})
	if collectErr != nil {
		return nil, fmt.Errorf("collect chat.encryption_keys rows: %w", mapPGError(collectErr))
	}

	entries, unwrapErr := unwrapSchemaEntries(kek, records)
	defer zeroKeyEntries(entries)
	if unwrapErr != nil {
		return nil, unwrapErr
	}

	ring, err := crypto.NewKeyRing(entries...)
	if err != nil {
		return nil, fmt.Errorf("construct chat key ring: %w", err)
	}
	return ring, nil
}

func validateKeyQueryArgs(db DBTX, kek *crypto.KEKPrivateKey) error {
	switch {
	case db == nil:
		return fmt.Errorf("%w: database handle is nil", domain.ErrInvalidArgument)
	case kek == nil:
		return fmt.Errorf("%w: root KEK is nil", domain.ErrInvalidArgument)
	default:
		return nil
	}
}

func unwrapSchemaEntries(kek *crypto.KEKPrivateKey, records []encryptionKeyRow) ([]crypto.KeyEntry, error) {
	entries := make([]crypto.KeyEntry, 0, len(records))
	for _, rec := range records {
		entry := crypto.KeyEntry{
			Version:   rec.keyVersion,
			Algorithm: rec.record.AEADAlg,
			Status:    rec.record.Status,
		}
		if rec.record.Status != crypto.KeyStatusRetired {
			dek, err := crypto.UnwrapDEK(kek, rec.wrappedDEK, schemaDEKWrapContext(rec.keyVersion))
			if err != nil {
				zeroKeyEntries(entries)
				return nil, fmt.Errorf("unwrap chat.encryption_keys v%d: %w", rec.keyVersion, err)
			}
			entry.DEK = dek
		}
		entries = append(entries, entry)
	}
	return entries, nil
}

func zeroKeyEntries(entries []crypto.KeyEntry) {
	for i := range entries {
		crypto.ZeroBytes(entries[i].DEK)
	}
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
	row, err := readKeyRow(db.QueryRow(ctx, selectActiveSQL))
	if errors.Is(err, pgx.ErrNoRows) {
		return encryptionKeyRow{}, false, nil
	}
	if err != nil {
		return encryptionKeyRow{}, false, fmt.Errorf("query active chat.encryption_keys: %w", mapPGError(err))
	}
	return row, true, nil
}

func readKeyRow(row pgx.Row) (encryptionKeyRow, error) {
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
	ver, alg, status, err := parseKeyRowMetadata(rawVersion, rawAEAD, rawStatus)
	if err != nil {
		return encryptionKeyRow{}, err
	}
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

func parseKeyRowMetadata(rawVersion int16, rawAEAD, rawStatus string) (uint16, crypto.Algorithm, crypto.KeyStatus, error) {
	if rawVersion < 1 || int64(rawVersion) > math.MaxUint16 {
		return 0, 0, "", fmt.Errorf("%w: invalid key_version %d", domain.ErrFailedPrecondition, rawVersion)
	}
	alg, err := crypto.ParseAlgorithm(rawAEAD)
	if err != nil {
		return 0, 0, "", fmt.Errorf("parse key aead_alg: %w", err)
	}
	status, err := crypto.ParseKeyStatus(rawStatus)
	if err != nil {
		return 0, 0, "", fmt.Errorf("%w: invalid encryption key status %q: %w", domain.ErrFailedPrecondition, rawStatus, err)
	}
	return uint16(rawVersion), alg, status, nil
}

func schemaDEKWrapContext(keyVersion uint16) []byte {
	return fmt.Appendf(nil, "princesspink:schema:chat:dek:v%d", keyVersion)
}
