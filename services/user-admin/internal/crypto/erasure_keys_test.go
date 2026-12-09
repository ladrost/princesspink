// SPDX-License-Identifier: BSD-3-Clause

package crypto_test

import (
	"bytes"
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	sharedcrypto "github.com/ladrost/princesspink/libs/crypto"
	"github.com/ladrost/princesspink/libs/uuid"
	uacrypto "github.com/ladrost/princesspink/services/user-admin/internal/crypto"
	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
)

type memErasureKeyStore struct {
	mu      sync.RWMutex
	records map[uuid.UserID]uacrypto.UserErasureKeyRecord
}

func newMemErasureKeyStore() *memErasureKeyStore {
	return &memErasureKeyStore{
		records: make(map[uuid.UserID]uacrypto.UserErasureKeyRecord),
	}
}

func (s *memErasureKeyStore) CreateUserErasureKey(_ context.Context, record uacrypto.UserErasureKeyRecord) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.records[record.UserID]; exists {
		return domain.ErrConflict
	}
	cp := record
	if len(record.WrappedUserDEK) > 0 {
		cp.WrappedUserDEK = append([]byte(nil), record.WrappedUserDEK...)
	}
	s.records[record.UserID] = cp
	return nil
}

func (s *memErasureKeyStore) GetUserErasureKey(_ context.Context, userID uuid.UserID) (uacrypto.UserErasureKeyRecord, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	rec, ok := s.records[userID]
	if !ok {
		return uacrypto.UserErasureKeyRecord{}, domain.ErrNotFound
	}
	cp := rec
	if len(rec.WrappedUserDEK) > 0 {
		cp.WrappedUserDEK = append([]byte(nil), rec.WrappedUserDEK...)
	}
	return cp, nil
}

func (s *memErasureKeyStore) ShredUserErasureKey(_ context.Context, userID uuid.UserID, shreddedAt time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, ok := s.records[userID]
	if !ok {
		return domain.ErrNotFound
	}
	if rec.Status == domain.ErasureKeyStatusShredded {
		return uacrypto.ErrUserKeyShredded
	}
	ts := shreddedAt.UTC()
	rec.WrappedUserDEK = nil
	rec.Status = domain.ErasureKeyStatusShredded
	rec.ShreddedAt = &ts
	s.records[userID] = rec
	return nil
}

func TestUserErasureKeyManagerAllSevenPIIColumnsTamperAndShredding(t *testing.T) {
	t.Parallel()

	kekA, err := sharedcrypto.GenerateKEKPair()
	if err != nil {
		t.Fatalf("GenerateKEKPair(A): %v", err)
	}
	kekWrong, err := sharedcrypto.GenerateKEKPair()
	if err != nil {
		t.Fatalf("GenerateKEKPair(wrong): %v", err)
	}

	fixedNow := time.Date(2026, 12, 9, 15, 30, 0, 0, time.UTC)
	store := newMemErasureKeyStore()
	mgr, err := uacrypto.NewUserErasureKeyManager(
		kekA,
		sharedcrypto.AlgAES256GCM,
		store,
		uacrypto.WithErasureKeyClock(func() time.Time { return fixedNow }),
	)
	if err != nil {
		t.Fatalf("NewUserErasureKeyManager(): %v", err)
	}
	wrongKEKMgr, err := uacrypto.NewUserErasureKeyManager(kekWrong, sharedcrypto.AlgAES256GCM, store)
	if err != nil {
		t.Fatalf("NewUserErasureKeyManager(wrongKEK): %v", err)
	}

	userA, err := uuid.NewUserID()
	if err != nil {
		t.Fatalf("NewUserID(A): %v", err)
	}
	userB, err := uuid.NewUserID()
	if err != nil {
		t.Fatalf("NewUserID(B): %v", err)
	}

	recA, err := mgr.ProvisionUserKey(context.Background(), userA)
	if err != nil {
		t.Fatalf("ProvisionUserKey(A): %v", err)
	}
	recB, err := mgr.ProvisionUserKey(context.Background(), userB)
	if err != nil {
		t.Fatalf("ProvisionUserKey(B): %v", err)
	}
	if recA.Status != domain.ErasureKeyStatusActive || recA.WrapAlg != sharedcrypto.WrapAlgHPKEMLKEM1024P384AES256GCM {
		t.Fatalf("unexpected userA erasure key record: %+v", recA)
	}
	if !recA.CreatedAt.Equal(fixedNow) || recA.ShreddedAt != nil {
		t.Fatalf("unexpected CreatedAt/ShreddedAt: %v / %v", recA.CreatedAt, recA.ShreddedAt)
	}
	if bytes.Equal(recA.WrappedUserDEK, recB.WrappedUserDEK) {
		t.Fatal("distinct users must receive unique wrapped per-user DEKs")
	}

	// Seal & open across all 7 ADR-0025 direct user PII columns.
	piiColumns := []struct {
		col       uacrypto.UserPIIColumn
		plaintext string
	}{
		{col: uacrypto.PIIColumnUserEmail, plaintext: "alice.researcher@princesspink.example"},
		{col: uacrypto.PIIColumnUserDisplayName, plaintext: "Dr. Alice Mendel"},
		{col: uacrypto.PIIColumnSessionIPPrefix, plaintext: "2001:db8:abcd::/48"},
		{col: uacrypto.PIIColumnGmPromotionRequestNote, plaintext: "Running generational campaigns since 2024"},
		{col: uacrypto.PIIColumnEmailChangeNewEmail, plaintext: "alice.new@princesspink.example"},
		{col: uacrypto.PIIColumnGdprRequestUserStatement, plaintext: "Please export my account data under Art. 15"},
		{col: uacrypto.PIIColumnGdprExportPayload, plaintext: `{"schema_version":"princesspink.gdpr.export.v1"}`},
	}

	type sealedSample struct {
		col   uacrypto.UserPIIColumn
		rowID uuid.UUID
		ct    []byte
		plain string
	}
	samplesA := make([]sealedSample, 0, len(piiColumns))

	for _, tc := range piiColumns {
		rowID := userA.UUID()
		if tc.col.Table != "users" {
			var idErr error
			rowID, idErr = uuid.NewV7()
			if idErr != nil {
				t.Fatalf("NewV7(): %v", idErr)
			}
		}

		ct1, sealErr := mgr.SealUserPII(context.Background(), userA, tc.col, rowID, []byte(tc.plaintext))
		if sealErr != nil {
			t.Fatalf("SealUserPII(%s): %v", tc.col, sealErr)
		}
		ct2, sealErr := mgr.SealUserPII(context.Background(), userA, tc.col, rowID, []byte(tc.plaintext))
		if sealErr != nil {
			t.Fatalf("SealUserPII second(%s): %v", tc.col, sealErr)
		}
		if bytes.Equal(ct1, ct2) {
			t.Fatalf("SealUserPII(%s) produced deterministic ciphertext; expected fresh CSPRNG nonce", tc.col)
		}
		if bytes.Contains(ct1, []byte(tc.plaintext)) {
			t.Fatalf("plaintext leaked into %s ciphertext", tc.col)
		}
		if _, envErr := sharedcrypto.InspectEnvelope(ct1); envErr != nil {
			t.Fatalf("%s ciphertext is not valid ppenc1: %v", tc.col, envErr)
		}

		opened, openErr := mgr.OpenUserPII(context.Background(), userA, tc.col, rowID, ct1)
		if openErr != nil {
			t.Fatalf("OpenUserPII(%s): %v", tc.col, openErr)
		}
		if string(opened) != tc.plaintext {
			t.Fatalf("OpenUserPII(%s) = %q, want %q", tc.col, string(opened), tc.plaintext)
		}

		samplesA = append(samplesA, sealedSample{col: tc.col, rowID: rowID, ct: ct1, plain: tc.plaintext})
	}

	// User B seals its own email to prove isolation after user A is shredded.
	ctUserB, err := mgr.SealUserPII(context.Background(), userB, uacrypto.PIIColumnUserEmail, userB.UUID(), []byte("bob@princesspink.example"))
	if err != nil {
		t.Fatalf("SealUserPII(userB): %v", err)
	}

	// Disallowed non-PII columns must be rejected with ErrDisallowedPIIColumn.
	for _, disallowed := range []uacrypto.UserPIIColumn{
		{Table: "audit_logs", Column: "metadata_enc"},
		{Table: "groups", Column: "name_enc"},
		{Table: "users", Column: "password_hash_enc"},
	} {
		if _, disErr := mgr.SealUserPII(context.Background(), userA, disallowed, userA.UUID(), []byte("x")); !errors.Is(disErr, uacrypto.ErrDisallowedPIIColumn) {
			t.Fatalf("SealUserPII(%s) error = %v, want ErrDisallowedPIIColumn", disallowed, disErr)
		}
	}

	// Anti-swap AAD tamper matrix (row_id, column, table, user_id, wrapped DEK, wrong Root KEK).
	otherRowID, err := uuid.NewV7()
	if err != nil {
		t.Fatalf("NewV7(otherRow): %v", err)
	}
	emailSample := samplesA[0]
	if _, e := mgr.OpenUserPII(context.Background(), userA, emailSample.col, otherRowID, emailSample.ct); !errors.Is(e, sharedcrypto.ErrCiphertextTampered) {
		t.Fatalf("row-swap OpenUserPII error = %v, want ErrCiphertextTampered", e)
	}
	if _, e := mgr.OpenUserPII(context.Background(), userA, uacrypto.PIIColumnUserDisplayName, emailSample.rowID, emailSample.ct); !errors.Is(e, sharedcrypto.ErrCiphertextTampered) {
		t.Fatalf("column-swap OpenUserPII error = %v, want ErrCiphertextTampered", e)
	}
	if _, e := mgr.OpenUserPII(context.Background(), userA, uacrypto.PIIColumnEmailChangeNewEmail, emailSample.rowID, emailSample.ct); !errors.Is(e, sharedcrypto.ErrCiphertextTampered) {
		t.Fatalf("table-swap OpenUserPII error = %v, want ErrCiphertextTampered", e)
	}
	if _, e := mgr.OpenUserPII(context.Background(), userB, emailSample.col, emailSample.rowID, emailSample.ct); !errors.Is(e, sharedcrypto.ErrCiphertextTampered) {
		t.Fatalf("cross-user OpenUserPII error = %v, want ErrCiphertextTampered", e)
	}
	if _, e := wrongKEKMgr.OpenUserPII(context.Background(), userA, emailSample.col, emailSample.rowID, emailSample.ct); !errors.Is(e, sharedcrypto.ErrCiphertextTampered) {
		t.Fatalf("wrong-KEK OpenUserPII error = %v, want ErrCiphertextTampered", e)
	}

	// Transplanting userB's wrapped_user_dek onto userA's record fails HPKE contextInfo authentication.
	transplantedRec := recA
	transplantedRec.WrappedUserDEK = recB.WrappedUserDEK
	if _, e := mgr.OpenUserPIIWithRecord(context.Background(), transplantedRec, emailSample.col, emailSample.rowID, emailSample.ct); !errors.Is(e, sharedcrypto.ErrCiphertextTampered) {
		t.Fatalf("wrapped-DEK transplant OpenUserPIIWithRecord error = %v, want ErrCiphertextTampered", e)
	}

	// GDPR Art. 17 crypto-shredding: shred userA's key and prove all ciphertexts
	// become permanently undecryptable with ErrUserKeyShredded (matching domain.ErrUserKeyShredded).
	if shredErr := mgr.ShredUserKey(context.Background(), userA); shredErr != nil {
		t.Fatalf("ShredUserKey(userA): %v", shredErr)
	}
	shreddedRec, err := store.GetUserErasureKey(context.Background(), userA)
	if err != nil {
		t.Fatalf("GetUserErasureKey(shredded): %v", err)
	}
	if shreddedRec.Status != domain.ErasureKeyStatusShredded || shreddedRec.WrappedUserDEK != nil || shreddedRec.ShreddedAt == nil {
		t.Fatalf("expected SHREDDED state with nil wrapped_user_dek, got %+v", shreddedRec)
	}

	for _, s := range samplesA {
		_, openErr := mgr.OpenUserPII(context.Background(), userA, s.col, s.rowID, s.ct)
		if !errors.Is(openErr, uacrypto.ErrUserKeyShredded) || !errors.Is(openErr, domain.ErrUserKeyShredded) {
			t.Fatalf("post-shred OpenUserPII(%s) error = %v, want ErrUserKeyShredded", s.col, openErr)
		}
	}
	if _, postSealErr := mgr.SealUserPII(context.Background(), userA, uacrypto.PIIColumnUserEmail, userA.UUID(), []byte("blocked")); !errors.Is(postSealErr, uacrypto.ErrUserKeyShredded) {
		t.Fatalf("post-shred SealUserPII() error = %v, want ErrUserKeyShredded", postSealErr)
	}

	// User B's encrypted PII remains cleanly readable after User A is shredded.
	openedB, err := mgr.OpenUserPII(context.Background(), userB, uacrypto.PIIColumnUserEmail, userB.UUID(), ctUserB)
	if err != nil || string(openedB) != "bob@princesspink.example" {
		t.Fatalf("OpenUserPII(userB) after shredding userA = (%q, %v)", string(openedB), err)
	}
}
