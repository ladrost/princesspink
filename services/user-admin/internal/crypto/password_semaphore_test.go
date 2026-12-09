// SPDX-License-Identifier: BSD-3-Clause

package crypto

import (
	"context"
	"errors"
	"testing"
	"time"

	sharedcrypto "github.com/ladrost/princesspink/libs/crypto"
	"github.com/ladrost/princesspink/libs/uuid"
	svccfg "github.com/ladrost/princesspink/services/user-admin/internal/config"
)

func TestPasswordHasherSemaphoreDeterministicallyCapsConcurrency(t *testing.T) {
	t.Parallel()

	dek, err := sharedcrypto.GenerateDEK()
	if err != nil {
		t.Fatalf("GenerateDEK(): %v", err)
	}
	ring, err := sharedcrypto.NewKeyRing(sharedcrypto.KeyEntry{
		Version:   1,
		Algorithm: sharedcrypto.AlgAES256GCM,
		Status:    sharedcrypto.KeyStatusActive,
		DEK:       dek,
	})
	if err != nil {
		t.Fatalf("NewKeyRing(): %v", err)
	}
	defer ring.Zeroize()

	hasher, err := NewPasswordHasher(svccfg.Argon2Config{
		MemoryKiB:     svccfg.MinArgon2MemoryKiB,
		Time:          svccfg.MinArgon2Time,
		Parallelism:   svccfg.MinArgon2Parallelism,
		SaltLength:    svccfg.MinArgon2SaltLength,
		KeyLength:     svccfg.MinArgon2KeyLength,
		MaxConcurrent: 2,
	}, ring)
	if err != nil {
		t.Fatalf("NewPasswordHasher(): %v", err)
	}
	if cap(hasher.sem) != 2 || hasher.MaxConcurrent() != 2 {
		t.Fatalf("semaphore capacity = %d (MaxConcurrent=%d), want 2", cap(hasher.sem), hasher.MaxConcurrent())
	}

	userID, err := uuid.NewUserID()
	if err != nil {
		t.Fatalf("NewUserID(): %v", err)
	}
	sealed, err := hasher.HashPassword(context.Background(), userID, "Correct-Horse-Battery-Staple-99!")
	if err != nil {
		t.Fatalf("HashPassword(): %v", err)
	}

	// Occupy both concurrency slots deterministically to simulate a saturated
	// credential-stuffing burst at MaxConcurrent == 2.
	hasher.sem <- struct{}{}
	hasher.sem <- struct{}{}

	shortCtx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()

	if _, hashErr := hasher.HashPassword(shortCtx, userID, "burst-password"); !errors.Is(hashErr, context.DeadlineExceeded) {
		t.Fatalf("saturated HashPassword() error = %v, want context.DeadlineExceeded", hashErr)
	}
	if _, verErr := hasher.VerifyPassword(shortCtx, userID, "burst-password", sealed); !errors.Is(verErr, context.DeadlineExceeded) {
		t.Fatalf("saturated VerifyPassword() error = %v, want context.DeadlineExceeded", verErr)
	}
	if dummyErr := hasher.VerifyDummy(shortCtx, "burst-password"); !errors.Is(dummyErr, context.DeadlineExceeded) {
		t.Fatalf("saturated VerifyDummy() error = %v, want context.DeadlineExceeded", dummyErr)
	}

	// Release one slot from another goroutine while VerifyPassword is waiting
	// and confirm the waiting call unblocks cleanly and returns its slot.
	done := make(chan error, 1)
	go func() {
		res, verErr := hasher.VerifyPassword(context.Background(), userID, "Correct-Horse-Battery-Staple-99!", sealed)
		if verErr != nil {
			done <- verErr
			return
		}
		if !res.Matched {
			done <- errors.New("expected password match after slot release")
			return
		}
		done <- nil
	}()

	time.Sleep(15 * time.Millisecond)
	<-hasher.sem

	if waitErr := <-done; waitErr != nil {
		t.Fatalf("unblocked VerifyPassword() failed: %v", waitErr)
	}

	// Release remaining test-held slot and confirm zero slot leaks.
	<-hasher.sem
	if len(hasher.sem) != 0 {
		t.Fatalf("semaphore leaked %d slots after completion", len(hasher.sem))
	}
}
