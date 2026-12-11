// SPDX-License-Identifier: BSD-3-Clause

package service

import (
	"context"
	"encoding/hex"
	"fmt"
	"sync"
	"time"

	sharedcrypto "github.com/ladrost/princesspink/libs/crypto"
	"github.com/ladrost/princesspink/libs/uuid"
	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
)

const (
	// MaxMFAChallengeAttempts caps failed verification tries against a single
	// interactive pre-session MFA challenge before invalidating it.
	MaxMFAChallengeAttempts = 5

	// DefaultMaxPendingChallenges caps total concurrent in-memory challenge
	// records to defend against unauthenticated memory exhaustion.
	DefaultMaxPendingChallenges = 10000
)

// PendingMFAChallenge captures transient pre-session MFA verification state
// issued between AuthService.Login and AuthService.VerifyMfa (ADR-0010).
// Stored keyed strictly by the 48-byte SHA-384 digest of the opaque challenge
// token (never plaintext).
type PendingMFAChallenge struct {
	// TokenDigest is the 48-byte SHA-384 digest of the opaque challenge token.
	TokenDigest [sharedcrypto.TokenHashSize]byte

	// UserID identifies the user completing MFA.
	UserID uuid.UserID

	// Role records the user's RBAC role for non-PII Eco Modus prewarming reconciliation (ADR-0018).
	Role domain.Role

	// TargetScope records the session scope to issue upon MFA completion
	// (FULL, BOOTSTRAP_ONBOARDING_ONLY, or PRIVACY_ONLY).
	TargetScope domain.SessionScope

	// UserAgentHash carries the 0- or 48-byte session binding digest from Login.
	UserAgentHash []byte

	// IPPrefix carries the normalized client IP prefix from Login (encrypted only
	// when the session is persisted).
	IPPrefix string

	// Attempts counts failed MFA attempts against this challenge token.
	Attempts int

	// ExpiresAt is the UTC expiration deadline for this challenge.
	ExpiresAt time.Time
}

// PendingWebAuthnChallenge captures a single-use server-issued 32-byte
// WebAuthn attestation or assertion challenge bound to a specific user and
// ceremony context (login MFA challenge digest or authenticated session ID).
type PendingWebAuthnChallenge struct {
	// Key uniquely scopes the ceremony (for example "assert:mfa:<hex>" or "reg:sess:<uuid>").
	Key string

	// UserID identifies the expected user for this ceremony.
	UserID uuid.UserID

	// Challenge holds the raw 32-byte crypto/rand server challenge.
	Challenge []byte

	// ExpiresAt is the UTC expiration deadline for this WebAuthn ceremony.
	ExpiresAt time.Time
}

// ChallengeStore is the consumer-side transient state contract for short-lived
// pre-session MFA login challenges and single-use WebAuthn registration /
// assertion challenges. Phase 1 uses [MemoryChallengeStore]; future multi-pod
// deployments can supply a NATS JetStream KV adapter without modifying service
// logic.
type ChallengeStore interface {
	// PutMFAChallenge persists a pre-session MFA challenge keyed by challenge.TokenDigest.
	PutMFAChallenge(ctx context.Context, challenge PendingMFAChallenge) error

	// GetMFAChallenge looks up an unexpired pre-session MFA challenge by its 48-byte SHA-384 digest.
	GetMFAChallenge(ctx context.Context, digest [sharedcrypto.TokenHashSize]byte, now time.Time) (PendingMFAChallenge, error)

	// RecordMFAChallengeFailure increments failed attempts on digest and deletes
	// the challenge once [MaxMFAChallengeAttempts] is reached.
	RecordMFAChallengeFailure(ctx context.Context, digest [sharedcrypto.TokenHashSize]byte) error

	// ConsumeMFAChallenge atomically retrieves and deletes an unexpired pre-session MFA challenge.
	ConsumeMFAChallenge(ctx context.Context, digest [sharedcrypto.TokenHashSize]byte, now time.Time) (PendingMFAChallenge, error)

	// PutWebAuthnChallenge persists a single-use WebAuthn server challenge under challenge.Key.
	PutWebAuthnChallenge(ctx context.Context, challenge PendingWebAuthnChallenge) error

	// ConsumeWebAuthnChallenge atomically retrieves and deletes an unexpired WebAuthn challenge for userID.
	ConsumeWebAuthnChallenge(ctx context.Context, key string, userID uuid.UserID, now time.Time) ([]byte, error)
}

// MemoryChallengeStore is a concurrency-safe, TTL-pruned, bounded in-memory
// implementation of [ChallengeStore] safe for unit tests and single-instance
// deployments.
type MemoryChallengeStore struct {
	mu       sync.Mutex
	maxItems int
	mfa      map[[sharedcrypto.TokenHashSize]byte]PendingMFAChallenge
	webauthn map[string]PendingWebAuthnChallenge
}

var _ ChallengeStore = (*MemoryChallengeStore)(nil)

// NewMemoryChallengeStore constructs a bounded [MemoryChallengeStore].
// Non-positive maxItems defaults to [DefaultMaxPendingChallenges].
func NewMemoryChallengeStore(maxItems int) *MemoryChallengeStore {
	if maxItems <= 0 {
		maxItems = DefaultMaxPendingChallenges
	}
	return &MemoryChallengeStore{
		maxItems: maxItems,
		mfa:      make(map[[sharedcrypto.TokenHashSize]byte]PendingMFAChallenge),
		webauthn: make(map[string]PendingWebAuthnChallenge),
	}
}

// PutMFAChallenge stores a pre-session MFA challenge after pruning expired entries.
func (s *MemoryChallengeStore) PutMFAChallenge(_ context.Context, challenge PendingMFAChallenge) error {
	if challenge.UserID.IsNil() || challenge.ExpiresAt.IsZero() {
		return fmt.Errorf("%w: invalid MFA challenge record", domain.ErrInvalidArgument)
	}
	cp := challenge
	cp.UserAgentHash = append([]byte(nil), challenge.UserAgentHash...)

	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneLocked(time.Now().UTC())
	putBoundedMapEntry(s.mfa, s.maxItems, challenge.TokenDigest, cp, func(v PendingMFAChallenge) time.Time { return v.ExpiresAt })
	return nil
}

// GetMFAChallenge retrieves an unexpired pre-session MFA challenge without consuming it.
func (s *MemoryChallengeStore) GetMFAChallenge(_ context.Context, digest [sharedcrypto.TokenHashSize]byte, now time.Time) (PendingMFAChallenge, error) {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	entry, ok := s.mfa[digest]
	if !ok {
		return PendingMFAChallenge{}, domain.ErrNotFound
	}
	if !entry.ExpiresAt.After(now) {
		delete(s.mfa, digest)
		return PendingMFAChallenge{}, domain.ErrNotFound
	}
	cp := entry
	cp.UserAgentHash = append([]byte(nil), entry.UserAgentHash...)
	return cp, nil
}

// RecordMFAChallengeFailure increments failed attempts on digest and evicts
// the challenge once [MaxMFAChallengeAttempts] is reached.
func (s *MemoryChallengeStore) RecordMFAChallengeFailure(_ context.Context, digest [sharedcrypto.TokenHashSize]byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	entry, ok := s.mfa[digest]
	if !ok {
		return nil
	}
	entry.Attempts++
	if entry.Attempts >= MaxMFAChallengeAttempts {
		delete(s.mfa, digest)
		delete(s.webauthn, webAuthnAssertionKeyForMFA(digest))
		return nil
	}
	s.mfa[digest] = entry
	return nil
}

// ConsumeMFAChallenge atomically retrieves and deletes an unexpired MFA challenge.
func (s *MemoryChallengeStore) ConsumeMFAChallenge(_ context.Context, digest [sharedcrypto.TokenHashSize]byte, now time.Time) (PendingMFAChallenge, error) {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	entry, ok := s.mfa[digest]
	if !ok {
		return PendingMFAChallenge{}, domain.ErrNotFound
	}
	delete(s.mfa, digest)
	delete(s.webauthn, webAuthnAssertionKeyForMFA(digest))
	if !entry.ExpiresAt.After(now) {
		return PendingMFAChallenge{}, domain.ErrNotFound
	}
	cp := entry
	cp.UserAgentHash = append([]byte(nil), entry.UserAgentHash...)
	return cp, nil
}

// PutWebAuthnChallenge stores a single-use WebAuthn server challenge.
func (s *MemoryChallengeStore) PutWebAuthnChallenge(_ context.Context, challenge PendingWebAuthnChallenge) error {
	if challenge.Key == "" || challenge.UserID.IsNil() || len(challenge.Challenge) == 0 || challenge.ExpiresAt.IsZero() {
		return fmt.Errorf("%w: invalid WebAuthn challenge record", domain.ErrInvalidArgument)
	}
	cp := challenge
	cp.Challenge = append([]byte(nil), challenge.Challenge...)

	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneLocked(time.Now().UTC())
	putBoundedMapEntry(s.webauthn, s.maxItems, challenge.Key, cp, func(v PendingWebAuthnChallenge) time.Time { return v.ExpiresAt })
	return nil
}

// ConsumeWebAuthnChallenge atomically retrieves and deletes an unexpired
// WebAuthn server challenge bound to key and userID.
func (s *MemoryChallengeStore) ConsumeWebAuthnChallenge(_ context.Context, key string, userID uuid.UserID, now time.Time) ([]byte, error) {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	entry, ok := s.webauthn[key]
	if !ok {
		return nil, domain.ErrNotFound
	}
	delete(s.webauthn, key)
	if !entry.ExpiresAt.After(now) || entry.UserID != userID {
		return nil, domain.ErrNotFound
	}
	return append([]byte(nil), entry.Challenge...), nil
}

// CountPrewarmingByRole returns strictly non-PII counts of unexpired FULL-scope
// post-password pre-MFA challenges grouped by bounded RBAC role for
// EcoPolicyService.GetActiveRolePresence reconciliation (ADR-0018).
func (s *MemoryChallengeStore) CountPrewarmingByRole(_ context.Context, now time.Time) (map[domain.Role]int64, error) {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	counts := make(map[domain.Role]int64)
	for _, entry := range s.mfa {
		if !entry.ExpiresAt.After(now) {
			continue
		}
		if shouldPrewarmEcoRole(entry.Role, entry.TargetScope) {
			counts[entry.Role]++
		}
	}
	return counts, nil
}

func (s *MemoryChallengeStore) pruneLocked(now time.Time) {
	for k, v := range s.mfa {
		if !v.ExpiresAt.After(now) {
			delete(s.mfa, k)
		}
	}
	for k, v := range s.webauthn {
		if !v.ExpiresAt.After(now) {
			delete(s.webauthn, k)
		}
	}
}

func putBoundedMapEntry[K comparable, V any](m map[K]V, maxItems int, key K, val V, expiry func(V) time.Time) {
	if len(m) >= maxItems {
		var (
			oldestKey K
			oldestTS  time.Time
			found     bool
		)
		for k, v := range m {
			ts := expiry(v)
			if !found || ts.Before(oldestTS) {
				oldestKey = k
				oldestTS = ts
				found = true
			}
		}
		if found {
			delete(m, oldestKey)
		}
	}
	m[key] = val
}

func webAuthnAssertionKeyForMFA(digest [sharedcrypto.TokenHashSize]byte) string {
	return "assert:mfa:" + hex.EncodeToString(digest[:])
}

func webAuthnAssertionKeyForSession(sessionID uuid.UUID, userID uuid.UserID) string {
	return "assert:sess:" + userID.String() + ":" + sessionID.String()
}

func webAuthnRegistrationKey(sessionID uuid.UUID, userID uuid.UserID) string {
	return "reg:" + userID.String() + ":" + sessionID.String()
}
