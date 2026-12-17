// SPDX-License-Identifier: BSD-3-Clause

package testkit

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha512"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	sharedcfg "github.com/ladrost/princesspink/libs/config"
	sharedcrypto "github.com/ladrost/princesspink/libs/crypto"
	"github.com/ladrost/princesspink/libs/uuid"
	svccfg "github.com/ladrost/princesspink/services/user-admin/internal/config"
	uacrypto "github.com/ladrost/princesspink/services/user-admin/internal/crypto"
	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
	"github.com/ladrost/princesspink/services/user-admin/internal/repository"
	"github.com/ladrost/princesspink/services/user-admin/internal/service"
)

// MemoryStore is a concurrency-safe in-memory implementation of all
// consumer-side AuthService and UserService persistence, audit, outbox,
// presence, and notification interfaces. Every audit record passes through
// [repository.SanitizeAuditMap] so tests fail immediately on any PII leak.
type MemoryStore struct {
	txMu sync.Mutex
	mu   sync.Mutex

	users             map[uuid.UserID]repository.StoredUser
	erasureKeys       map[uuid.UserID]uacrypto.UserErasureKeyRecord
	consents          map[uuid.UserID][]domain.UserConsent
	verifyTokens      map[string]repository.AuthTokenRecord
	resetTokens       map[uuid.UUID]repository.AuthTokenRecord
	emailChangeTokens map[uuid.UUID]repository.EmailChangeTokenRecord
	sessions          map[uuid.UUID]repository.StoredSession
	mfaCreds          map[uuid.UUID]repository.StoredMFACredential
	recovery          map[uuid.UserID][]uacrypto.RecoveryCodeRecord
	audits            []domain.AuditEntry
	outbox            []domain.OutboxEvent
	gauges            map[domain.Role]int64
	groups            map[uuid.GroupID]domain.Group
	memberships       map[uuid.UUID]domain.GroupMembership
	invitations       map[uuid.UUID]storedGroupInvitation
	systemState       *domain.SystemState
	promotions        map[uuid.UUID]repository.StoredGmPromotionRequest
	bans              map[uuid.UUID]domain.UserBan
	ecoPolicy         *domain.EcoModePolicy
	gdprRequests      map[uuid.UUID]repository.StoredGdprRequest
	gdprExports       map[uuid.UUID]repository.StoredGdprExportArtifact
	gdprAcks          map[uuid.UUID][]domain.GdprRecipientAcknowledgment

	lastVerifyToken        string
	lastResetToken         string
	lastEmailChangeToken   string
	verifySentCount        int
	resetSentCount         int
	emailChangeSentCount   int
	emailChangeNoticeCount int
}

// newMemoryStore allocates an empty [MemoryStore].
func newMemoryStore() *MemoryStore {
	return &MemoryStore{
		users:             make(map[uuid.UserID]repository.StoredUser),
		erasureKeys:       make(map[uuid.UserID]uacrypto.UserErasureKeyRecord),
		consents:          make(map[uuid.UserID][]domain.UserConsent),
		verifyTokens:      make(map[string]repository.AuthTokenRecord),
		resetTokens:       make(map[uuid.UUID]repository.AuthTokenRecord),
		emailChangeTokens: make(map[uuid.UUID]repository.EmailChangeTokenRecord),
		sessions:          make(map[uuid.UUID]repository.StoredSession),
		mfaCreds:          make(map[uuid.UUID]repository.StoredMFACredential),
		recovery:          make(map[uuid.UserID][]uacrypto.RecoveryCodeRecord),
		gauges:            make(map[domain.Role]int64),
		groups:            make(map[uuid.GroupID]domain.Group),
		memberships:       make(map[uuid.UUID]domain.GroupMembership),
		invitations:       make(map[uuid.UUID]storedGroupInvitation),
		promotions:        make(map[uuid.UUID]repository.StoredGmPromotionRequest),
		bans:              make(map[uuid.UUID]domain.UserBan),
		gdprRequests:      make(map[uuid.UUID]repository.StoredGdprRequest),
		gdprExports:       make(map[uuid.UUID]repository.StoredGdprExportArtifact),
		gdprAcks:          make(map[uuid.UUID][]domain.GdprRecipientAcknowledgment),
	}
}

// WithTx executes fn serialized under a transaction mutex so concurrent
// SERIALIZABLE bootstrap and FOR UPDATE nomination race tests execute atomically.
func (m *MemoryStore) WithTx(ctx context.Context, _ pgx.TxIsoLevel, fn func(ctx context.Context, tx pgx.Tx) error) error {
	m.txMu.Lock()
	defer m.txMu.Unlock()
	return fn(ctx, nil)
}

// CreateUser inserts user unless email_bidx already exists.
func (m *MemoryStore) CreateUser(_ context.Context, _ repository.DBTX, user repository.StoredUser) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, existing := range m.users {
		if bytes.Equal(existing.EmailBidx, user.EmailBidx) {
			return domain.ErrConflict
		}
	}
	m.users[user.ID] = user
	return nil
}

// GetUserByID retrieves a user by UUIDv7.
func (m *MemoryStore) GetUserByID(_ context.Context, _ repository.DBTX, userID uuid.UserID) (repository.StoredUser, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	u, ok := m.users[userID]
	if !ok {
		return repository.StoredUser{}, domain.ErrNotFound
	}
	return u, nil
}

// GetUserByIDForUpdate retrieves a user by UUIDv7.
func (m *MemoryStore) GetUserByIDForUpdate(ctx context.Context, db repository.DBTX, userID uuid.UserID) (repository.StoredUser, error) {
	return m.GetUserByID(ctx, db, userID)
}

// GetUserByEmailBlindIndexes looks up a user matching any candidate blind index.
func (m *MemoryStore) GetUserByEmailBlindIndexes(_ context.Context, _ repository.DBTX, digests [][]byte) (repository.StoredUser, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, u := range m.users {
		for _, d := range digests {
			if bytes.Equal(u.EmailBidx, d) {
				return u, nil
			}
		}
	}
	return repository.StoredUser{}, domain.ErrNotFound
}

func userToAuthState(u repository.StoredUser) repository.UserAuthState {
	return repository.UserAuthState{
		Role:                u.Role,
		Status:              u.Status,
		MustChangePassword:  u.MustChangePassword,
		MFAEnabled:          u.MFAEnabled,
		EmailVerifiedAt:     u.EmailVerifiedAt,
		FailedLoginAttempts: u.FailedLoginAttempts,
		LockedUntil:         u.LockedUntil,
	}
}

// RecordFailedLogin updates failure counters, lockout deadline, and status.
func (m *MemoryStore) RecordFailedLogin(_ context.Context, _ repository.DBTX, userID uuid.UserID, nextAttempts int16, lockedUntil *time.Time, nextStatus domain.AccountStatus, now time.Time) (repository.UserAuthTransition, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	u, ok := m.users[userID]
	if !ok || u.Status == domain.AccountStatusDeleted {
		return repository.UserAuthTransition{}, domain.ErrNotFound
	}
	oldState := userToAuthState(u)
	u.FailedLoginAttempts = nextAttempts
	u.LockedUntil = lockedUntil
	u.Status = nextStatus
	u.UpdatedAt = now.UTC()
	m.users[userID] = u
	return repository.UserAuthTransition{Old: oldState, New: userToAuthState(u)}, nil
}

// ResetLoginFailuresAndRehash clears failed-login lockout and optionally upgrades password_hash_enc.
func (m *MemoryStore) ResetLoginFailuresAndRehash(_ context.Context, _ repository.DBTX, userID uuid.UserID, newPasswordHashEnc []byte, restoreActive bool, now time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	u, ok := m.users[userID]
	if !ok || u.Status == domain.AccountStatusDeleted {
		return domain.ErrNotFound
	}
	u.FailedLoginAttempts = 0
	u.LockedUntil = nil
	if restoreActive && u.Status == domain.AccountStatusLocked {
		u.Status = domain.AccountStatusActive
	}
	if len(newPasswordHashEnc) > 0 {
		u.PasswordHashEnc = append([]byte(nil), newPasswordHashEnc...)
	}
	u.UpdatedAt = now.UTC()
	m.users[userID] = u
	return nil
}

// ActivateVerifiedUser transitions PENDING_VERIFICATION -> ACTIVE and stamps email_verified_at.
func (m *MemoryStore) ActivateVerifiedUser(_ context.Context, _ repository.DBTX, userID uuid.UserID, verifiedAt time.Time) (repository.UserAuthTransition, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	u, ok := m.users[userID]
	if !ok || (u.Status != domain.AccountStatusPendingVerification && u.Status != domain.AccountStatusActive) {
		return repository.UserAuthTransition{}, domain.ErrNotFound
	}
	oldState := userToAuthState(u)
	if u.Status == domain.AccountStatusPendingVerification {
		u.Status = domain.AccountStatusActive
	}
	if u.EmailVerifiedAt == nil {
		ts := verifiedAt.UTC()
		u.EmailVerifiedAt = &ts
	}
	u.UpdatedAt = verifiedAt.UTC()
	m.users[userID] = u
	return repository.UserAuthTransition{Old: oldState, New: userToAuthState(u)}, nil
}

// UpdatePassword replaces password_hash_enc and clears must_change_password.
func (m *MemoryStore) UpdatePassword(_ context.Context, _ repository.DBTX, userID uuid.UserID, newPasswordHashEnc []byte, clearLockout bool, now time.Time) (repository.UserAuthTransition, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	u, ok := m.users[userID]
	if !ok || u.Status == domain.AccountStatusBanned || u.Status == domain.AccountStatusDeleted ||
		u.Status == domain.AccountStatusSuspended || u.Status == domain.AccountStatusPendingVerification {
		return repository.UserAuthTransition{}, domain.ErrNotFound
	}
	oldState := userToAuthState(u)
	u.PasswordHashEnc = append([]byte(nil), newPasswordHashEnc...)
	u.MustChangePassword = false
	if clearLockout {
		u.FailedLoginAttempts = 0
		u.LockedUntil = nil
		if u.Status == domain.AccountStatusLocked {
			u.Status = domain.AccountStatusActive
		}
	}
	u.UpdatedAt = now.UTC()
	m.users[userID] = u
	return repository.UserAuthTransition{Old: oldState, New: userToAuthState(u)}, nil
}

// UpdateDisplayName replaces display_name_enc on a non-deleted user.
func (m *MemoryStore) UpdateDisplayName(_ context.Context, _ repository.DBTX, userID uuid.UserID, displayNameEnc []byte, now time.Time) (time.Time, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	u, ok := m.users[userID]
	if !ok || u.Status == domain.AccountStatusBanned || u.Status == domain.AccountStatusDeleted ||
		u.Status == domain.AccountStatusSuspended || u.Status == domain.AccountStatusPendingVerification {
		return time.Time{}, domain.ErrNotFound
	}
	u.DisplayNameEnc = append([]byte(nil), displayNameEnc...)
	u.UpdatedAt = now.UTC()
	m.users[userID] = u
	return u.UpdatedAt, nil
}

// SetMFAEnabled updates mfa_enabled on userID.
func (m *MemoryStore) SetMFAEnabled(_ context.Context, _ repository.DBTX, userID uuid.UserID, enabled bool, now time.Time) (repository.UserAuthTransition, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	u, ok := m.users[userID]
	if !ok || u.Status == domain.AccountStatusBanned || u.Status == domain.AccountStatusDeleted {
		return repository.UserAuthTransition{}, domain.ErrNotFound
	}
	oldState := userToAuthState(u)
	u.MFAEnabled = enabled
	u.UpdatedAt = now.UTC()
	m.users[userID] = u
	return repository.UserAuthTransition{Old: oldState, New: userToAuthState(u)}, nil
}

// CreateUserErasureKey satisfies [uacrypto.UserErasureKeyStore].
func (m *MemoryStore) CreateUserErasureKey(ctx context.Context, rec uacrypto.UserErasureKeyRecord) error {
	return m.Create(ctx, nil, rec)
}

// GetUserErasureKey satisfies [uacrypto.UserErasureKeyStore].
func (m *MemoryStore) GetUserErasureKey(ctx context.Context, userID uuid.UserID) (uacrypto.UserErasureKeyRecord, error) {
	return m.Get(ctx, nil, userID)
}

// LockActiveUsersByRole returns all ACTIVE user IDs holding role.
func (m *MemoryStore) LockActiveUsersByRole(_ context.Context, _ repository.DBTX, role domain.Role) ([]uuid.UserID, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var ids []uuid.UserID
	for id, u := range m.users {
		if u.Role == role && u.Status == domain.AccountStatusActive {
			ids = append(ids, id)
		}
	}
	return ids, nil
}

// SetAccountGDPRStatus transitions userID.status from allowedFrom to targetStatus.
func (m *MemoryStore) SetAccountGDPRStatus(
	_ context.Context,
	_ repository.DBTX,
	userID uuid.UserID,
	allowedFrom []domain.AccountStatus,
	targetStatus domain.AccountStatus,
	now time.Time,
) (repository.UserAuthTransition, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	u, ok := m.users[userID]
	if !ok || u.Status == domain.AccountStatusDeleted {
		return repository.UserAuthTransition{}, domain.ErrNotFound
	}
	if !slices.Contains(allowedFrom, u.Status) {
		return repository.UserAuthTransition{}, domain.ErrNotFound
	}
	oldState := userToAuthState(u)
	u.Status = targetStatus
	if targetStatus == domain.AccountStatusActive {
		u.FailedLoginAttempts = 0
		u.LockedUntil = nil
	}
	u.UpdatedAt = now.UTC()
	m.users[userID] = u
	return repository.UserAuthTransition{Old: oldState, New: userToAuthState(u)}, nil
}

// SealDeletedUserTombstone irreversibly tombstones userID in MemoryStore.
func (m *MemoryStore) SealDeletedUserTombstone(
	_ context.Context,
	_ repository.DBTX,
	userID uuid.UserID,
	tombstoneEmailEnc []byte,
	randomEmailBidx []byte,
	tombstoneDisplayNameEnc []byte,
	tombstonePasswordHashEnc []byte,
	erasedAt time.Time,
) (repository.UserAuthTransition, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	u, ok := m.users[userID]
	if !ok || u.Status == domain.AccountStatusDeleted {
		return repository.UserAuthTransition{}, domain.ErrNotFound
	}
	for id, existing := range m.users {
		if id != userID && bytes.Equal(existing.EmailBidx, randomEmailBidx) {
			return repository.UserAuthTransition{}, domain.ErrConflict
		}
	}
	oldState := userToAuthState(u)
	ts := erasedAt.UTC()
	u.EmailEnc = append([]byte(nil), tombstoneEmailEnc...)
	u.EmailBidx = append([]byte(nil), randomEmailBidx...)
	u.DisplayNameEnc = append([]byte(nil), tombstoneDisplayNameEnc...)
	u.PasswordHashEnc = append([]byte(nil), tombstonePasswordHashEnc...)
	u.MustChangePassword = false
	u.MFAEnabled = false
	u.EmailVerifiedAt = nil
	u.FailedLoginAttempts = 0
	u.LockedUntil = nil
	u.Status = domain.AccountStatusDeleted
	u.ErasedAt = &ts
	u.UpdatedAt = ts
	m.users[userID] = u
	return repository.UserAuthTransition{Old: oldState, New: userToAuthState(u)}, nil
}

// ShredUserErasureKey irreversibly clears wrapped_user_dek and sets SHREDDED.
func (m *MemoryStore) ShredUserErasureKey(_ context.Context, userID uuid.UserID, shreddedAt time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	rec, ok := m.erasureKeys[userID]
	if !ok {
		return domain.ErrNotFound
	}
	if rec.Status == domain.ErasureKeyStatusShredded {
		return uacrypto.ErrUserKeyShredded
	}
	rec.WrappedUserDEK = nil
	rec.Status = domain.ErasureKeyStatusShredded
	ts := shreddedAt.UTC()
	rec.ShreddedAt = &ts
	m.erasureKeys[userID] = rec
	return nil
}

// Shred irreversibly destroys userID's wrapped per-user PII DEK in MemoryStore.
func (m *MemoryStore) Shred(ctx context.Context, _ repository.DBTX, userID uuid.UserID, shreddedAt time.Time) error {
	return m.ShredUserErasureKey(ctx, userID, shreddedAt)
}

// Create inserts a per-user erasure key record.
func (m *MemoryStore) Create(_ context.Context, _ repository.DBTX, rec uacrypto.UserErasureKeyRecord) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, exists := m.erasureKeys[rec.UserID]; exists {
		return domain.ErrConflict
	}
	m.erasureKeys[rec.UserID] = rec
	return nil
}

// Get fetches a per-user erasure key record.
func (m *MemoryStore) Get(_ context.Context, _ repository.DBTX, userID uuid.UserID) (uacrypto.UserErasureKeyRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	rec, ok := m.erasureKeys[userID]
	if !ok {
		return uacrypto.UserErasureKeyRecord{}, domain.ErrNotFound
	}
	return rec, nil
}

// AppendConsents appends immutable consent records.
func (m *MemoryStore) AppendConsents(_ context.Context, _ repository.DBTX, entries []domain.UserConsent) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, e := range entries {
		m.consents[e.UserID] = append(m.consents[e.UserID], e)
	}
	return nil
}

// ListConsentsByUser returns consent records for userID.
func (m *MemoryStore) ListConsentsByUser(_ context.Context, _ repository.DBTX, userID uuid.UserID) ([]domain.UserConsent, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]domain.UserConsent(nil), m.consents[userID]...), nil
}

// CreateEmailVerificationToken stores a verification token hash.
func (m *MemoryStore) CreateEmailVerificationToken(_ context.Context, _ repository.DBTX, rec repository.AuthTokenRecord) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if rec.ID.IsNil() {
		id, err := uuid.NewV7()
		if err != nil {
			return err
		}
		rec.ID = id
	}
	m.verifyTokens[string(rec.TokenHash)] = rec
	return nil
}

// ConsumeEmailVerificationToken marks an unused, unexpired verification token used.
func (m *MemoryStore) ConsumeEmailVerificationToken(_ context.Context, _ repository.DBTX, tokenHash []byte, now time.Time) (repository.AuthTokenRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	rec, ok := m.verifyTokens[string(tokenHash)]
	if !ok || rec.UsedAt != nil || !rec.ExpiresAt.After(now) {
		return repository.AuthTokenRecord{}, domain.ErrNotFound
	}
	ts := now.UTC()
	rec.UsedAt = &ts
	m.verifyTokens[string(tokenHash)] = rec
	return rec, nil
}

// CreatePasswordResetToken stores a password reset token hash.
func (m *MemoryStore) CreatePasswordResetToken(_ context.Context, _ repository.DBTX, rec repository.AuthTokenRecord) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if rec.ID.IsNil() {
		id, err := uuid.NewV7()
		if err != nil {
			return err
		}
		rec.ID = id
	}
	m.resetTokens[rec.ID] = rec
	return nil
}

// InvalidateUnusedPasswordResetTokens marks unused reset tokens for userID consumed.
func (m *MemoryStore) InvalidateUnusedPasswordResetTokens(_ context.Context, _ repository.DBTX, userID uuid.UserID, now time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	ts := now.UTC()
	for id, rec := range m.resetTokens {
		if rec.UserID == userID && rec.UsedAt == nil {
			rec.UsedAt = &ts
			m.resetTokens[id] = rec
		}
	}
	return nil
}

// GetValidPasswordResetToken returns an unused, unexpired password reset token.
func (m *MemoryStore) GetValidPasswordResetToken(_ context.Context, _ repository.DBTX, tokenHash []byte, now time.Time) (repository.AuthTokenRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, rec := range m.resetTokens {
		if bytes.Equal(rec.TokenHash, tokenHash) && rec.UsedAt == nil && rec.ExpiresAt.After(now) {
			return rec, nil
		}
	}
	return repository.AuthTokenRecord{}, domain.ErrNotFound
}

// ConsumePasswordResetToken atomically consumes a password reset token.
func (m *MemoryStore) ConsumePasswordResetToken(_ context.Context, _ repository.DBTX, tokenID uuid.UUID, now time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	rec, ok := m.resetTokens[tokenID]
	if !ok || rec.UsedAt != nil || !rec.ExpiresAt.After(now) {
		return domain.ErrNotFound
	}
	ts := now.UTC()
	rec.UsedAt = &ts
	m.resetTokens[tokenID] = rec
	return nil
}

// DeleteAllAuthTokensForUser deletes all auth tokens belonging to userID.
func (m *MemoryStore) DeleteAllAuthTokensForUser(_ context.Context, _ repository.DBTX, userID uuid.UserID) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var deleted int64
	for k, rec := range m.verifyTokens {
		if rec.UserID == userID {
			delete(m.verifyTokens, k)
			deleted++
		}
	}
	for id, rec := range m.resetTokens {
		if rec.UserID == userID {
			delete(m.resetTokens, id)
			deleted++
		}
	}
	for id, rec := range m.emailChangeTokens {
		if rec.UserID == userID {
			delete(m.emailChangeTokens, id)
			deleted++
		}
	}
	return deleted, nil
}

// PurgeExpiredTokens hard-deletes expired auth tokens past cutoff up to limit per table.
func (m *MemoryStore) PurgeExpiredTokens(_ context.Context, _ repository.DBTX, cutoff time.Time, limit int) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	ts := cutoff.UTC()
	var total int64

	var verifyDel int
	for k, rec := range m.verifyTokens {
		if verifyDel >= limit {
			break
		}
		if !rec.ExpiresAt.After(ts) {
			delete(m.verifyTokens, k)
			verifyDel++
			total++
		}
	}
	var resetDel int
	for id, rec := range m.resetTokens {
		if resetDel >= limit {
			break
		}
		if !rec.ExpiresAt.After(ts) {
			delete(m.resetTokens, id)
			resetDel++
			total++
		}
	}
	var emailDel int
	for id, rec := range m.emailChangeTokens {
		if emailDel >= limit {
			break
		}
		if !rec.ExpiresAt.After(ts) {
			delete(m.emailChangeTokens, id)
			emailDel++
			total++
		}
	}
	return total, nil
}

// CreateSession persists sess.
func (m *MemoryStore) CreateSession(_ context.Context, _ repository.DBTX, sess repository.StoredSession) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sessions[sess.ID] = sess
	return nil
}

// GetSessionByID fetches a session by UUIDv7.
func (m *MemoryStore) GetSessionByID(_ context.Context, _ repository.DBTX, sessionID uuid.UUID) (repository.StoredSession, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[sessionID]
	if !ok {
		return repository.StoredSession{}, domain.ErrNotFound
	}
	return s, nil
}

// GetSessionByRefreshHash fetches a session by its SHA-384 refresh token hash.
func (m *MemoryStore) GetSessionByRefreshHash(_ context.Context, _ repository.DBTX, refreshHash []byte) (repository.StoredSession, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, s := range m.sessions {
		if bytes.Equal(s.RefreshTokenHash, refreshHash) {
			return s, nil
		}
	}
	return repository.StoredSession{}, domain.ErrNotFound
}

// MarkSessionRotated atomically marks an active session rotated.
func (m *MemoryStore) MarkSessionRotated(_ context.Context, _ repository.DBTX, sessionID uuid.UUID, rotatedAt time.Time) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[sessionID]
	if !ok || s.RevokedAt != nil {
		return false, nil
	}
	ts := rotatedAt.UTC()
	reason := "ROTATED"
	s.RevokedAt = &ts
	s.RevokedReason = &reason
	m.sessions[sessionID] = s
	return true, nil
}

func (m *MemoryStore) revokeSessionsMatchingLocked(match func(repository.StoredSession) bool, reason string, revokedAt time.Time) []repository.RevokedSessionSummary {
	ts := revokedAt.UTC()
	var out []repository.RevokedSessionSummary
	for id, s := range m.sessions {
		if s.RevokedAt == nil && match(s) {
			r := reason
			s.RevokedAt = &ts
			s.RevokedReason = &r
			m.sessions[id] = s
			out = append(out, repository.RevokedSessionSummary{ID: s.ID, UserID: s.UserID, Scope: s.Scope})
		}
	}
	return out
}

// RevokeSessionFamily revokes all unrevoked sessions in tokenFamilyID.
func (m *MemoryStore) RevokeSessionFamily(_ context.Context, _ repository.DBTX, tokenFamilyID uuid.UUID, reason string, revokedAt time.Time) ([]repository.RevokedSessionSummary, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.revokeSessionsMatchingLocked(func(s repository.StoredSession) bool {
		return s.TokenFamilyID == tokenFamilyID
	}, reason, revokedAt), nil
}

// RevokeSessionByID revokes a single active session owned by userID.
func (m *MemoryStore) RevokeSessionByID(_ context.Context, _ repository.DBTX, sessionID uuid.UUID, userID uuid.UserID, reason string, revokedAt time.Time) (repository.RevokedSessionSummary, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	list := m.revokeSessionsMatchingLocked(func(s repository.StoredSession) bool {
		return s.ID == sessionID && s.UserID == userID
	}, reason, revokedAt)
	if len(list) == 0 {
		return repository.RevokedSessionSummary{}, false, nil
	}
	return list[0], true, nil
}

// RevokeAllUserSessions revokes every active session owned by userID.
func (m *MemoryStore) RevokeAllUserSessions(_ context.Context, _ repository.DBTX, userID uuid.UserID, reason string, revokedAt time.Time) ([]repository.RevokedSessionSummary, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.revokeSessionsMatchingLocked(func(s repository.StoredSession) bool {
		return s.UserID == userID
	}, reason, revokedAt), nil
}

// RevokeUserSessionsByScope revokes every active session for userID matching scope.
func (m *MemoryStore) RevokeUserSessionsByScope(_ context.Context, _ repository.DBTX, userID uuid.UserID, scope domain.SessionScope, reason string, revokedAt time.Time) ([]repository.RevokedSessionSummary, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.revokeSessionsMatchingLocked(func(s repository.StoredSession) bool {
		return s.UserID == userID && s.Scope == scope
	}, reason, revokedAt), nil
}

// ScrubSessionsForErasure zeroes ip_prefix_enc and user_agent_hash on all sessions of userID.
func (m *MemoryStore) ScrubSessionsForErasure(_ context.Context, _ repository.DBTX, userID uuid.UserID) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var count int64
	for id, s := range m.sessions {
		if s.UserID == userID && (len(s.IPPrefixEnc) > 0 || len(s.UserAgentHash) > 0) {
			s.IPPrefixEnc = nil
			s.UserAgentHash = nil
			m.sessions[id] = s
			count++
		}
	}
	return count, nil
}

// PurgeExpiredSessions removes up to limit expired or revoked sessions older than cutoff.
func (m *MemoryStore) PurgeExpiredSessions(_ context.Context, _ repository.DBTX, cutoff time.Time, limit int) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	ts := cutoff.UTC()
	var deleted int64
	for id, s := range m.sessions {
		if int(deleted) >= limit {
			break
		}
		if (s.RevokedAt != nil && !s.RevokedAt.After(ts)) || (s.RevokedAt == nil && !s.ExpiresAt.After(ts)) {
			delete(m.sessions, id)
			deleted++
		}
	}
	return deleted, nil
}

// UpgradeOnboardingSession upgrades a BOOTSTRAP_ONBOARDING_ONLY session to FULL.
func (m *MemoryStore) UpgradeOnboardingSession(_ context.Context, _ repository.DBTX, sessionID uuid.UUID, userID uuid.UserID, mfaVerifiedAt *time.Time, now time.Time) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[sessionID]
	if !ok || s.UserID != userID || s.RevokedAt != nil || s.Scope != domain.SessionScopeBootstrapOnboardingOnly {
		return false, nil
	}
	s.Scope = domain.SessionScopeFull
	if mfaVerifiedAt != nil {
		ts := mfaVerifiedAt.UTC()
		s.MFAVerifiedAt = &ts
	}
	s.LastPresenceAt = now.UTC()
	m.sessions[sessionID] = s
	return true, nil
}

// StampSessionMFAVerified stamps mfa_verified_at on an active session.
func (m *MemoryStore) StampSessionMFAVerified(_ context.Context, _ repository.DBTX, sessionID uuid.UUID, userID uuid.UserID, mfaVerifiedAt time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[sessionID]
	if !ok || s.UserID != userID || s.RevokedAt != nil {
		return nil
	}
	ts := mfaVerifiedAt.UTC()
	s.MFAVerifiedAt = &ts
	s.LastPresenceAt = ts
	m.sessions[sessionID] = s
	return nil
}

// CountActivePresenceByRole returns active FULL sessions for ACTIVE users of role.
func (m *MemoryStore) CountActivePresenceByRole(_ context.Context, _ repository.DBTX, role domain.Role, presenceCutoff, now time.Time) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var count int64
	for _, s := range m.sessions {
		if s.RevokedAt != nil || s.Scope != domain.SessionScopeFull || !s.ExpiresAt.After(now) || s.LastPresenceAt.Before(presenceCutoff) {
			continue
		}
		if u, ok := m.users[s.UserID]; ok && u.Role == role && u.Status == domain.AccountStatusActive {
			count++
		}
	}
	return count, nil
}

// DeletePendingTOTPCredentials deletes unconfirmed TOTP credentials for userID.
func (m *MemoryStore) DeletePendingTOTPCredentials(_ context.Context, _ repository.DBTX, userID uuid.UserID) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for id, c := range m.mfaCreds {
		if c.UserID == userID && c.Method == domain.MFAMethodTOTP && c.VerifiedAt == nil {
			delete(m.mfaCreds, id)
		}
	}
	return nil
}

// CreateMFACredential stores an MFA factor row.
func (m *MemoryStore) CreateMFACredential(_ context.Context, _ repository.DBTX, cred repository.StoredMFACredential) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, existing := range m.mfaCreds {
		if len(cred.CredentialID) > 0 && bytes.Equal(existing.CredentialID, cred.CredentialID) {
			return domain.ErrConflict
		}
	}
	m.mfaCreds[cred.ID] = cred
	return nil
}

// GetMFACredentialByID fetches a credential owned by userID.
func (m *MemoryStore) GetMFACredentialByID(_ context.Context, _ repository.DBTX, credID uuid.UUID, userID uuid.UserID) (repository.StoredMFACredential, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.mfaCreds[credID]
	if !ok || c.UserID != userID {
		return repository.StoredMFACredential{}, domain.ErrNotFound
	}
	return c, nil
}

// ListVerifiedMFACredentials lists confirmed MFA factors for userID.
func (m *MemoryStore) ListVerifiedMFACredentials(_ context.Context, _ repository.DBTX, userID uuid.UserID) ([]repository.StoredMFACredential, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []repository.StoredMFACredential
	for _, c := range m.mfaCreds {
		if c.UserID == userID && c.VerifiedAt != nil {
			out = append(out, c)
		}
	}
	return out, nil
}

// ConfirmTOTPCredential atomically verifies a pending TOTP credential.
func (m *MemoryStore) ConfirmTOTPCredential(_ context.Context, _ repository.DBTX, credID uuid.UUID, userID uuid.UserID, timestep int64, verifiedAt time.Time) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.mfaCreds[credID]
	if !ok || c.UserID != userID || c.Method != domain.MFAMethodTOTP || c.VerifiedAt != nil {
		return false, nil
	}
	ts := verifiedAt.UTC()
	step := timestep
	c.VerifiedAt = &ts
	c.LastUsedTimestep = &step
	m.mfaCreds[credID] = c
	return true, nil
}

// AdvanceTOTPTimestep advances last_used_timestep if strictly monotonic.
func (m *MemoryStore) AdvanceTOTPTimestep(_ context.Context, _ repository.DBTX, credID uuid.UUID, userID uuid.UserID, timestep int64) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.mfaCreds[credID]
	if !ok || c.UserID != userID || c.Method != domain.MFAMethodTOTP || c.VerifiedAt == nil {
		return false, nil
	}
	if c.LastUsedTimestep != nil && *c.LastUsedTimestep >= timestep {
		return false, nil
	}
	step := timestep
	c.LastUsedTimestep = &step
	m.mfaCreds[credID] = c
	return true, nil
}

// AdvanceWebAuthnSignCount advances sign_count monotonically (allowing 0 -> 0).
func (m *MemoryStore) AdvanceWebAuthnSignCount(_ context.Context, _ repository.DBTX, credID uuid.UUID, userID uuid.UserID, newSignCount uint32) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.mfaCreds[credID]
	if !ok || c.UserID != userID || c.Method != domain.MFAMethodWebAuthn || c.VerifiedAt == nil {
		return false, nil
	}
	if c.SignCount != nil && (*c.SignCount != 0 || newSignCount != 0) && *c.SignCount >= newSignCount {
		return false, nil
	}
	sc := newSignCount
	c.SignCount = &sc
	m.mfaCreds[credID] = c
	return true, nil
}

// DeleteAllMFACredentials removes all MFA credentials for userID.
func (m *MemoryStore) DeleteAllMFACredentials(_ context.Context, _ repository.DBTX, userID uuid.UserID) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for id, c := range m.mfaCreds {
		if c.UserID == userID {
			delete(m.mfaCreds, id)
		}
	}
	return nil
}

// ReplaceRecoveryCodes replaces all recovery codes for userID.
func (m *MemoryStore) ReplaceRecoveryCodes(_ context.Context, _ repository.DBTX, userID uuid.UserID, records []uacrypto.RecoveryCodeRecord) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.recovery[userID] = append([]uacrypto.RecoveryCodeRecord(nil), records...)
	return nil
}

// ListRecoveryCodes lists recovery codes for userID.
func (m *MemoryStore) ListRecoveryCodes(_ context.Context, _ repository.DBTX, userID uuid.UserID) ([]uacrypto.RecoveryCodeRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]uacrypto.RecoveryCodeRecord(nil), m.recovery[userID]...), nil
}

// BurnRecoveryCode atomically consumes a single recovery code.
func (m *MemoryStore) BurnRecoveryCode(_ context.Context, _ repository.DBTX, codeID uuid.UUID, userID uuid.UserID, usedAt time.Time) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	recs := m.recovery[userID]
	for i := range recs {
		if recs[i].ID == codeID {
			if recs[i].UsedAt != nil {
				return false, nil
			}
			ts := usedAt.UTC()
			recs[i].UsedAt = &ts
			m.recovery[userID] = recs
			return true, nil
		}
	}
	return false, nil
}

// DeleteAllRecoveryCodes deletes every recovery code for userID.
func (m *MemoryStore) DeleteAllRecoveryCodes(_ context.Context, _ repository.DBTX, userID uuid.UserID) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.recovery, userID)
	return nil
}

// Record validates zero-PII audit hygiene via [repository.SanitizeAuditEntry] and appends entry.
func (m *MemoryStore) Record(_ context.Context, _ repository.DBTX, entry domain.AuditEntry) (uuid.UUID, error) {
	if err := repository.SanitizeAuditEntry(entry); err != nil {
		return uuid.Nil, fmt.Errorf("audit PII check (%s): %w", entry.Action, err)
	}
	id, err := uuid.NewV7()
	if err != nil {
		return uuid.Nil, err
	}
	entry.ID = id
	m.mu.Lock()
	m.audits = append(m.audits, entry)
	m.mu.Unlock()
	return id, nil
}

// Enqueue validates and appends an outbox event.
func (m *MemoryStore) Enqueue(_ context.Context, _ repository.DBTX, event domain.OutboxEvent) (uuid.UUID, error) {
	if err := event.Validate(); err != nil {
		return uuid.Nil, err
	}
	m.mu.Lock()
	m.outbox = append(m.outbox, event)
	m.mu.Unlock()
	return event.ID, nil
}

// SetActiveSessions records the latest bounded Eco Modus presence gauge value.
func (m *MemoryStore) SetActiveSessions(_ context.Context, role domain.Role, count int64) {
	m.mu.Lock()
	m.gauges[role] = count
	m.mu.Unlock()
}

// DispatchEmailVerification captures the latest verification token for assertions.
func (m *MemoryStore) DispatchEmailVerification(_ context.Context, _ uuid.UserID, _, token string, _ time.Time) error {
	m.mu.Lock()
	m.lastVerifyToken = token
	m.verifySentCount++
	m.mu.Unlock()
	return nil
}

// DispatchPasswordReset captures the latest password reset token for assertions.
func (m *MemoryStore) DispatchPasswordReset(_ context.Context, _ uuid.UserID, _, token string, _ time.Time) error {
	m.mu.Lock()
	m.lastResetToken = token
	m.resetSentCount++
	m.mu.Unlock()
	return nil
}

// UserCount returns the number of stored user rows.
func (m *MemoryStore) UserCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.users)
}

// OutboxEvents returns a snapshot of enqueued outbox events.
func (m *MemoryStore) OutboxEvents() []domain.OutboxEvent {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]domain.OutboxEvent(nil), m.outbox...)
}

// OutboxSubjects returns the ordered list of enqueued outbox subjects.
func (m *MemoryStore) OutboxSubjects() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]string, 0, len(m.outbox))
	for _, ev := range m.outbox {
		out = append(out, ev.Subject)
	}
	return out
}

// Audits returns a snapshot of recorded zero-PII audit entries.
func (m *MemoryStore) Audits() []domain.AuditEntry {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]domain.AuditEntry(nil), m.audits...)
}

// HasAuditAction reports whether an audit entry with action was recorded.
func (m *MemoryStore) HasAuditAction(action string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, a := range m.audits {
		if a.Action == action {
			return true
		}
	}
	return false
}

// GaugeFor returns the latest Eco Modus role presence count for role.
func (m *MemoryStore) GaugeFor(role domain.Role) int64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.gauges[role]
}

// LastVerifyToken returns the most recently dispatched email verification token.
func (m *MemoryStore) LastVerifyToken() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.lastVerifyToken
}

// LastResetToken returns the most recently dispatched password reset token.
func (m *MemoryStore) LastResetToken() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.lastResetToken
}

// ResetSentCount returns how many password reset notifications were dispatched.
func (m *MemoryStore) ResetSentCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.resetSentCount
}

// Harness wires real user-admin quantum-safe crypto engines, [MemoryStore],
// [service.Foundation], [service.AuthService], and [service.UserService] for
// deterministic unit and gRPC transport tests.
type Harness struct {
	// Config is the validated test service configuration.
	Config svccfg.Config

	// Store is the in-memory persistence, audit, outbox, and presence backend.
	Store *MemoryStore

	// Foundation is the wired service foundation.
	Foundation *service.Foundation

	// AuthService is the wired authentication use-case service.
	AuthService *service.AuthService

	// UserService is the wired user profile and MFA use-case service.
	UserService *service.UserService

	// GroupService is the wired campaign Group lifecycle and membership service.
	GroupService *service.GroupService

	// RoleGovernanceService is the wired bootstrap, break-glass, and RBAC governance service.
	RoleGovernanceService *service.RoleGovernanceService

	// EcoPolicyService is the wired Eco Modus policy and presence reconciliation service.
	EcoPolicyService *service.EcoPolicyService

	// GdprService is the wired GDPR consent, export, erasure, restriction, and DSR oversight service.
	GdprService *service.GdprService

	// GdprSweeper executes replica-safe GDPR Art. 5(1)(e) retention sweeps in tests.
	GdprSweeper *service.GdprSweeper

	// AuthorizationService is the wired synchronous defense-in-depth RBAC and
	// Concept §2.10 simulation-start authorization service.
	AuthorizationService *service.AuthorizationService

	// SLAMetrics captures low-cardinality GDPR SLA counter and gauge updates in tests.
	SLAMetrics *RecordingGdprMetrics

	// Challenges exposes the transient MFA/WebAuthn challenge store for prewarming tests.
	Challenges *service.MemoryChallengeStore

	// CharacterVerifier is the configurable test double backing GroupService.
	CharacterVerifier *FakeCharacterVerifier

	// JWTManager verifies minted ML-DSA-65 access tokens in tests.
	JWTManager *uacrypto.JWTManager

	// TOTPEngine generates deterministic RFC 6238 codes in tests.
	TOTPEngine *uacrypto.TOTPEngine

	passwordHasher service.PasswordHasher
	blindIndexer   *uacrypto.BlindIndexer
	erasureKeyMgr  *uacrypto.UserErasureKeyManager

	mu  sync.Mutex
	now time.Time
}

// NewHarness builds a [Harness] with real ML-KEM-1024, AES-256-GCM, Argon2id,
// ML-DSA-65, TOTP, WebAuthn, and recovery-code cryptography engines.
func NewHarness(t *testing.T, kid string, mutateCfg func(*svccfg.Config)) *Harness {
	t.Helper()

	if kid == "" {
		kid = "test-mldsa65-v1"
	}
	baseNow := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	h := &Harness{
		Store: newMemoryStore(),
		now:   baseNow,
	}
	nowFn := h.Now

	cfg := svccfg.Config{
		Service: sharedcfg.ServiceInfo{Name: "user-admin", Environment: sharedcfg.EnvironmentLocal, Namespace: "user-admin"},
		Server: sharedcfg.ServerConfig{
			Host:            "127.0.0.1",
			HTTPPort:        8080,
			GRPCPort:        50051,
			AdminPort:       9090,
			ShutdownTimeout: 5 * time.Second,
		},
		JWT: svccfg.JWTConfig{
			Issuer:          "princesspink.user-admin",
			Audience:        "princesspink.edge",
			AccessTokenTTL:  10 * time.Minute,
			RefreshTokenTTL: 24 * time.Hour,
		},
		Argon2: svccfg.Argon2Config{
			MemoryKiB:     65536,
			Time:          3,
			Parallelism:   2,
			SaltLength:    16,
			KeyLength:     32,
			MaxConcurrent: 4,
		},
		AuthPolicy: svccfg.AuthPolicyConfig{
			RequireEmailVerification:        false,
			RequireAdminMFA:                 true,
			RequireGMMFA:                    false,
			RequireScientistMFA:             false,
			MaxFailedLoginAttempts:          3,
			LockoutDuration:                 15 * time.Minute,
			MFAStepUpMaxAge:                 5 * time.Minute,
			SessionPresenceGrace:            2 * time.Minute,
			GmPromotionTTL:                  168 * time.Hour,
			GroupInvitationTTL:              168 * time.Hour,
			EmailVerificationTTL:            24 * time.Hour,
			PasswordResetTTL:                time.Hour,
			MFAChallengeTTL:                 5 * time.Minute,
			PrewarmTTL:                      90 * time.Second,
			TOTPIssuer:                      "PrincessPink",
			WebAuthnRPID:                    "localhost",
			WebAuthnRPName:                  "PrincessPink",
			WebAuthnAllowedOrigins:          []string{"https://princesspink.example"},
			WebAuthnRequireUserVerification: false,
		},
		GDPR: svccfg.GDPRConfig{
			MinUserAgeYears:      16,
			ErasureGracePeriod:   168 * time.Hour,
			ExportTTL:            72 * time.Hour,
			ExportCooldown:       24 * time.Hour,
			SessionRetentionDays: 30,
			AuditRetentionDays:   730,
			BanHoldRetentionDays: 365,
		},
	}
	if mutateCfg != nil {
		mutateCfg(&cfg)
	}
	h.Config = cfg

	kek, err := sharedTestKEK()
	if err != nil {
		t.Fatalf("DeriveKEKPair: %v", err)
	}
	schemaDEK, err := sharedcrypto.GenerateDEK()
	if err != nil {
		t.Fatalf("GenerateDEK: %v", err)
	}
	schemaRing, err := sharedcrypto.NewKeyRing(sharedcrypto.KeyEntry{
		Version:   1,
		Algorithm: sharedcrypto.AlgAES256GCM,
		Status:    sharedcrypto.KeyStatusActive,
		DEK:       schemaDEK,
	})
	if err != nil {
		t.Fatalf("NewKeyRing: %v", err)
	}
	t.Cleanup(schemaRing.Zeroize)

	bidxRing, err := sharedcrypto.NewBlindIndexRing(sharedcrypto.BlindIndexKeyEntry{
		Version: 1,
		Status:  sharedcrypto.KeyStatusActive,
		Key:     bytes.Repeat([]byte{0x42}, 48),
	})
	if err != nil {
		t.Fatalf("NewBlindIndexRing: %v", err)
	}
	bidx, err := uacrypto.NewBlindIndexer(bidxRing)
	if err != nil {
		t.Fatalf("NewBlindIndexer: %v", err)
	}
	t.Cleanup(bidx.Zeroize)

	erasureMgr, err := uacrypto.NewUserErasureKeyManager(kek, sharedcrypto.AlgAES256GCM, h.Store, uacrypto.WithErasureKeyClock(nowFn))
	if err != nil {
		t.Fatalf("NewUserErasureKeyManager: %v", err)
	}
	pwHasher := newFastTestPasswordHasher(schemaRing)
	mldsaSigner, err := sharedcrypto.GenerateMLDSASigner(sharedcrypto.SigAlgMLDSA65, kid)
	if err != nil {
		t.Fatalf("GenerateMLDSASigner: %v", err)
	}
	jwtMgr, err := uacrypto.NewJWTManager(mldsaSigner, cfg.JWT.Issuer, cfg.JWT.Audience, cfg.JWT.AccessTokenTTL, uacrypto.WithJWTClock(nowFn))
	if err != nil {
		t.Fatalf("NewJWTManager: %v", err)
	}
	t.Cleanup(jwtMgr.Zeroize)

	totpEngine, err := uacrypto.NewTOTPEngine(cfg.AuthPolicy.TOTPIssuer, schemaRing)
	if err != nil {
		t.Fatalf("NewTOTPEngine: %v", err)
	}
	webAuthnEngine, err := uacrypto.NewWebAuthnEngine(uacrypto.WebAuthnConfig{
		RPID:                    cfg.AuthPolicy.WebAuthnRPID,
		RPName:                  cfg.AuthPolicy.WebAuthnRPName,
		AllowedOrigins:          cfg.AuthPolicy.WebAuthnAllowedOrigins,
		RequireUserVerification: cfg.AuthPolicy.WebAuthnRequireUserVerification,
		ChallengeTTL:            cfg.AuthPolicy.MFAChallengeTTL,
	}, schemaRing, uacrypto.WithWebAuthnClock(nowFn))
	if err != nil {
		t.Fatalf("NewWebAuthnEngine: %v", err)
	}
	recoveryEngine, err := uacrypto.NewRecoveryCodeEngine(bidxRing, nil, uacrypto.WithRecoveryCodeClock(nowFn))
	if err != nil {
		t.Fatalf("NewRecoveryCodeEngine: %v", err)
	}

	foundation, err := service.NewFoundation(h.Store, h.Store, h.Store)
	if err != nil {
		t.Fatalf("NewFoundation: %v", err)
	}
	challenges := service.NewMemoryChallengeStore(1000)

	authSvc, err := service.NewAuthService(service.AuthServiceDeps{
		Config:            cfg,
		ServiceVersion:    "0.1.0-test",
		Transactor:        h.Store,
		Users:             h.Store,
		ErasureKeys:       h.Store,
		Consents:          h.Store,
		Tokens:            h.Store,
		Sessions:          h.Store,
		MFA:               h.Store,
		Audit:             h.Store,
		Outbox:            h.Store,
		Passwords:         pwHasher,
		BlindIndex:        bidx,
		ErasureKeyManager: erasureMgr,
		JWT:               jwtMgr,
		TOTP:              totpEngine,
		WebAuthn:          webAuthnEngine,
		RecoveryCodes:     recoveryEngine,
		Challenges:        challenges,
		Presence:          h.Store,
		Notifications:     h.Store,
		Now:               nowFn,
	})
	if err != nil {
		t.Fatalf("NewAuthService: %v", err)
	}
	userSvc, err := service.NewUserService(service.UserServiceDeps{
		Config:              cfg,
		ServiceVersion:      "0.1.0-test",
		Transactor:          h.Store,
		Users:               h.Store,
		ErasureKeys:         h.Store,
		Sessions:            h.Store,
		MFA:                 h.Store,
		Audit:               h.Store,
		Outbox:              h.Store,
		Passwords:           pwHasher,
		ErasureKeyManager:   erasureMgr,
		JWT:                 jwtMgr,
		TOTP:                totpEngine,
		WebAuthn:            webAuthnEngine,
		RecoveryCodes:       recoveryEngine,
		Challenges:          challenges,
		EmailChangeTokens:   h.Store,
		BlindIndex:          bidx,
		EmailChangeNotifier: h.Store,
		Presence:            h.Store,
		Now:                 nowFn,
	})
	if err != nil {
		t.Fatalf("NewUserService: %v", err)
	}

	charVerifier := newFakeCharacterVerifier()
	groupSvc, err := service.NewGroupService(service.GroupServiceDeps{
		Config:            cfg,
		ServiceVersion:    "0.1.0-test",
		Transactor:        h.Store,
		Users:             h.Store,
		Sessions:          h.Store,
		Groups:            h.Store,
		Audit:             h.Store,
		Outbox:            h.Store,
		CharacterVerifier: charVerifier,
		Now:               nowFn,
	})
	if err != nil {
		t.Fatalf("NewGroupService: %v", err)
	}

	govSvc, err := service.NewRoleGovernanceService(service.RoleGovernanceServiceDeps{
		Config:            cfg,
		ServiceVersion:    "0.1.0-test",
		Transactor:        h.Store,
		Users:             h.Store,
		ErasureKeys:       h.Store,
		Governance:        h.Store,
		EcoPolicies:       h.Store,
		Groups:            h.Store,
		Sessions:          h.Store,
		MFA:               h.Store,
		Tokens:            h.Store,
		Audit:             h.Store,
		Outbox:            h.Store,
		Passwords:         pwHasher,
		BlindIndex:        bidx,
		ErasureKeyManager: erasureMgr,
		CharacterVerifier: charVerifier,
		Presence:          h.Store,
		Now:               nowFn,
	})
	if err != nil {
		t.Fatalf("NewRoleGovernanceService: %v", err)
	}

	ecoSvc, err := service.NewEcoPolicyService(service.EcoPolicyServiceDeps{
		Config:         cfg,
		ServiceVersion: "0.1.0-test",
		Transactor:     h.Store,
		Users:          h.Store,
		Sessions:       h.Store,
		Groups:         h.Store,
		EcoPolicies:    h.Store,
		Prewarming:     challenges,
		Audit:          h.Store,
		Outbox:         h.Store,
		Now:            nowFn,
	})
	if err != nil {
		t.Fatalf("NewEcoPolicyService: %v", err)
	}

	slaMetrics := newRecordingGdprMetrics()
	gdprSvc, err := service.NewGdprService(service.GdprServiceDeps{
		Config:            cfg,
		ServiceVersion:    "0.1.0-test",
		Transactor:        h.Store,
		Users:             h.Store,
		ErasureKeys:       h.Store,
		Consents:          h.Store,
		Sessions:          h.Store,
		MFA:               h.Store,
		Tokens:            h.Store,
		Groups:            h.Store,
		Governance:        h.Store,
		Gdpr:              h.Store,
		Audit:             h.Store,
		Outbox:            h.Store,
		Presence:          h.Store,
		SLAMetrics:        slaMetrics,
		Passwords:         pwHasher,
		TOTP:              totpEngine,
		ErasureKeyManager: erasureMgr,
		Now:               nowFn,
	})
	if err != nil {
		t.Fatalf("NewGdprService: %v", err)
	}
	gdprSweeper, err := service.NewGdprSweeper(service.GdprSweeperDeps{
		Config:      cfg.GDPR,
		Transactor:  h.Store,
		GdprService: gdprSvc,
		Gdpr:        h.Store,
		Sessions:    h.Store,
		Tokens:      h.Store,
		Groups:      h.Store,
		Governance:  h.Store,
		SLAMetrics:  slaMetrics,
		Now:         nowFn,
	})
	if err != nil {
		t.Fatalf("NewGdprSweeper: %v", err)
	}
	authzSvc, err := service.NewAuthorizationService(service.AuthorizationServiceDeps{
		Config:         cfg,
		ServiceVersion: "0.1.0-test",
		Users:          h.Store,
		Sessions:       h.Store,
		Groups:         h.Store,
		Now:            nowFn,
	})
	if err != nil {
		t.Fatalf("NewAuthorizationService: %v", err)
	}

	h.Foundation = foundation
	h.AuthService = authSvc
	h.UserService = userSvc
	h.GroupService = groupSvc
	h.RoleGovernanceService = govSvc
	h.EcoPolicyService = ecoSvc
	h.GdprService = gdprSvc
	h.GdprSweeper = gdprSweeper
	h.AuthorizationService = authzSvc
	h.SLAMetrics = slaMetrics
	h.Challenges = challenges
	h.CharacterVerifier = charVerifier
	h.JWTManager = jwtMgr
	h.TOTPEngine = totpEngine
	h.passwordHasher = pwHasher
	h.blindIndexer = bidx
	h.erasureKeyMgr = erasureMgr
	return h
}

// Now returns the harness's controlled UTC wall clock.
func (h *Harness) Now() time.Time {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.now
}

// Advance moves the controlled UTC wall clock forward by d.
func (h *Harness) Advance(d time.Duration) {
	h.mu.Lock()
	h.now = h.now.Add(d)
	h.mu.Unlock()
}

// PasswordHasher returns the password hasher used by h for test fixtures.
func (h *Harness) PasswordHasher() service.PasswordHasher {
	return h.passwordHasher
}

// ErasureKeyManager returns the per-user PII DEK manager used by h for test fixtures.
func (h *Harness) ErasureKeyManager() *uacrypto.UserErasureKeyManager {
	return h.erasureKeyMgr
}

// SeedDirectUser inserts an encrypted user and per-user erasure key directly
// into [Harness.Store] for role/status states created outside public SignUp
// (such as SYSTEM_ADMIN, BANNED, RESTRICTED, ERASURE_PENDING, or DELETED).
func (h *Harness) SeedDirectUser(t *testing.T, email, password, displayName string, role domain.Role, status domain.AccountStatus, mustChangePW bool) uuid.UserID {
	t.Helper()
	ctx := context.Background()
	uid, err := uuid.NewUserID()
	if err != nil {
		t.Fatalf("NewUserID: %v", err)
	}
	normEmail, err := domain.NormalizeAndValidateEmail(email)
	if err != nil {
		t.Fatalf("NormalizeAndValidateEmail: %v", err)
	}
	bidxRes, err := h.blindIndexer.ComputeUserEmail(normEmail)
	if err != nil {
		t.Fatalf("ComputeUserEmail: %v", err)
	}
	pwEnc, err := h.passwordHasher.HashPassword(ctx, uid, password)
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	keyRec, err := h.erasureKeyMgr.GenerateWrappedUserKey(uid)
	if err != nil {
		t.Fatalf("GenerateWrappedUserKey: %v", err)
	}
	emailEnc, err := h.erasureKeyMgr.SealUserPIIWithRecord(ctx, keyRec, uacrypto.PIIColumnUserEmail, uid.UUID(), []byte(normEmail))
	if err != nil {
		t.Fatalf("Seal email: %v", err)
	}
	displayEnc, err := h.erasureKeyMgr.SealUserPIIWithRecord(ctx, keyRec, uacrypto.PIIColumnUserDisplayName, uid.UUID(), []byte(displayName))
	if err != nil {
		t.Fatalf("Seal display_name: %v", err)
	}
	now := h.Now()
	if err := h.Store.CreateUser(ctx, nil, repository.StoredUser{
		ID:                 uid,
		EmailEnc:           emailEnc,
		EmailBidx:          bidxRes.Digest[:],
		BidxKeyVersion:     1,
		DisplayNameEnc:     displayEnc,
		Role:               role,
		Status:             status,
		PasswordHashEnc:    pwEnc,
		MustChangePassword: mustChangePW,
		EmailVerifiedAt:    &now,
		CreatedAt:          now,
		UpdatedAt:          now,
	}); err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	if err := h.Store.Create(ctx, nil, keyRec); err != nil {
		t.Fatalf("Create erasure key: %v", err)
	}
	return uid
}

// EnrollAndConfirmTOTP runs EnrollTOTP + ConfirmTOTP for actor and returns the
// decoded raw TOTP secret alongside the ConfirmTOTP result.
func (h *Harness) EnrollAndConfirmTOTP(ctx context.Context, t *testing.T, actor service.Actor) ([]byte, service.ConfirmTOTPOutput) {
	t.Helper()
	enrollOut, err := h.UserService.EnrollTOTP(ctx, service.EnrollTOTPInput{Actor: actor})
	if err != nil {
		t.Fatalf("EnrollTOTP error: %v", err)
	}
	secret := extractTOTPSecretFromURI(t, enrollOut.OTPAuthURI)
	code, _, err := h.TOTPEngine.GenerateCode(secret, h.Now())
	if err != nil {
		t.Fatalf("GenerateCode: %v", err)
	}
	confirmOut, err := h.UserService.ConfirmTOTP(ctx, service.ConfirmTOTPInput{
		Actor:        actor,
		CredentialID: enrollOut.CredentialID,
		TOTPCode:     code,
	})
	if err != nil {
		t.Fatalf("ConfirmTOTP error: %v", err)
	}
	return secret, confirmOut
}

func extractTOTPSecretFromURI(t *testing.T, otpauthURI string) []byte {
	t.Helper()
	parsed, err := url.Parse(otpauthURI)
	if err != nil {
		t.Fatalf("url.Parse(otpauthURI): %v", err)
	}
	raw := parsed.Query().Get("secret")
	if raw == "" {
		t.Fatalf("missing secret query parameter in %q", otpauthURI)
	}
	secret, err := decodeBase32NoPad(raw)
	if err != nil {
		t.Fatalf("decode totp secret: %v", err)
	}
	return secret
}

func decodeBase32NoPad(s string) ([]byte, error) {
	const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567"
	s = strings.ToUpper(strings.TrimRight(s, "="))
	var (
		buf  uint64
		bits uint
		out  []byte
	)
	for _, r := range s {
		idx := strings.IndexRune(alphabet, r)
		if idx < 0 {
			return nil, fmt.Errorf("invalid base32 char %q", r)
		}
		buf = (buf << 5) | uint64(idx)
		bits += 5
		if bits >= 8 {
			bits -= 8
			out = append(out, byte((buf>>bits)&0xff))
		}
	}
	return out, nil
}

// RecordingGdprMetrics is a concurrency-safe [service.GdprSLAMetricsRecorder]
// test double capturing GDPR DSR transition counts and overdue gauge readings.
type RecordingGdprMetrics struct {
	mu          sync.Mutex
	transitions map[string]int64
	overdue     int64
}

var _ service.GdprSLAMetricsRecorder = (*RecordingGdprMetrics)(nil)

func newRecordingGdprMetrics() *RecordingGdprMetrics {
	return &RecordingGdprMetrics{
		transitions: make(map[string]int64),
	}
}

// RecordRequestTransition increments the recorded transition count for (reqType, status).
func (r *RecordingGdprMetrics) RecordRequestTransition(_ context.Context, reqType domain.GdprRequestType, status domain.GdprRequestStatus) {
	r.mu.Lock()
	r.transitions[reqType.String()+":"+status.String()]++
	r.mu.Unlock()
}

// SetOverdueRequests stores the latest overdue DSR gauge count.
func (r *RecordingGdprMetrics) SetOverdueRequests(_ context.Context, overdue int64) {
	r.mu.Lock()
	r.overdue = overdue
	r.mu.Unlock()
}

// TransitionCount returns how many transitions occurred for (reqType, status).
func (r *RecordingGdprMetrics) TransitionCount(reqType domain.GdprRequestType, status domain.GdprRequestStatus) int64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.transitions[reqType.String()+":"+status.String()]
}

// OverdueCount returns the latest recorded overdue DSR gauge value.
func (r *RecordingGdprMetrics) OverdueCount() int64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.overdue
}

var sharedTestKEK = sync.OnceValues(func() (*sharedcrypto.KEKPrivateKey, error) {
	return sharedcrypto.DeriveKEKPair([]byte("testkit-root-kek-material-exceeding-32-bytes-for-user-admin"))
})

// fastTestPasswordHasher implements [service.PasswordHasher] with real schema-DEK
// ppenc1 AEAD encryption and user_id ColumnAAD binding while substituting
// salted HMAC-SHA-384 for 64 MiB Argon2id so service and transport tests run
// rapidly under -race (real Argon2id is tested exhaustively in internal/crypto).
type fastTestPasswordHasher struct {
	schemaRing *sharedcrypto.KeyRing
	key        []byte
}

func newFastTestPasswordHasher(schemaRing *sharedcrypto.KeyRing) *fastTestPasswordHasher {
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		panic(fmt.Sprintf("testkit fastTestPasswordHasher rand.Read: %v", err))
	}
	return &fastTestPasswordHasher{
		schemaRing: schemaRing,
		key:        key,
	}
}

func (f *fastTestPasswordHasher) passwordAAD(userID uuid.UserID) sharedcrypto.AAD {
	return sharedcrypto.ColumnAAD("user_admin", "users", "password_hash_enc", userID.String())
}

func (f *fastTestPasswordHasher) mac(salt []byte, password string) []byte {
	h := hmac.New(sha512.New384, f.key)
	h.Write(salt)
	h.Write([]byte{0})
	h.Write([]byte(password))
	return h.Sum(nil)
}

func (f *fastTestPasswordHasher) HashPassword(ctx context.Context, userID uuid.UserID, password string) ([]byte, error) {
	if userID.IsNil() {
		return nil, fmt.Errorf("%w: user_id must not be nil", domain.ErrInvalidArgument)
	}
	if password == "" || len(password) > uacrypto.MaxPasswordBytes {
		return nil, fmt.Errorf("%w: invalid password length", domain.ErrInvalidArgument)
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return nil, fmt.Errorf("generate test password salt: %w", err)
	}
	digest := f.mac(salt, password)
	payload := fmt.Sprintf("fast-hmac384$%s$%s", hex.EncodeToString(salt), hex.EncodeToString(digest))
	return f.schemaRing.Seal(ctx, f.passwordAAD(userID), []byte(payload))
}

func (f *fastTestPasswordHasher) VerifyPassword(ctx context.Context, userID uuid.UserID, password string, sealedHash []byte) (uacrypto.PasswordVerifyResult, error) {
	if userID.IsNil() {
		return uacrypto.PasswordVerifyResult{}, fmt.Errorf("%w: user_id must not be nil", domain.ErrInvalidArgument)
	}
	if password == "" || len(password) > uacrypto.MaxPasswordBytes {
		return uacrypto.PasswordVerifyResult{}, fmt.Errorf("%w: invalid password length", domain.ErrInvalidArgument)
	}
	if len(sealedHash) == 0 {
		return uacrypto.PasswordVerifyResult{}, fmt.Errorf("%w: sealed password hash is empty", uacrypto.ErrInvalidPasswordHash)
	}
	plain, err := f.schemaRing.Open(ctx, f.passwordAAD(userID), sealedHash)
	if err != nil {
		return uacrypto.PasswordVerifyResult{}, err
	}
	raw := string(plain)
	if strings.HasPrefix(raw, "DELETED_TOMBSTONE:") {
		return uacrypto.PasswordVerifyResult{}, uacrypto.ErrInvalidPasswordHash
	}
	parts := strings.Split(raw, "$")
	if len(parts) != 3 || parts[0] != "fast-hmac384" {
		return uacrypto.PasswordVerifyResult{}, uacrypto.ErrInvalidPasswordHash
	}
	salt, err := hex.DecodeString(parts[1])
	if err != nil {
		return uacrypto.PasswordVerifyResult{}, uacrypto.ErrInvalidPasswordHash
	}
	expected, err := hex.DecodeString(parts[2])
	if err != nil {
		return uacrypto.PasswordVerifyResult{}, uacrypto.ErrInvalidPasswordHash
	}
	got := f.mac(salt, password)
	if subtle.ConstantTimeCompare(got, expected) != 1 {
		return uacrypto.PasswordVerifyResult{Matched: false}, nil
	}
	needsRehash, err := f.schemaRing.NeedsReencryption(sealedHash)
	if err != nil {
		return uacrypto.PasswordVerifyResult{}, err
	}
	return uacrypto.PasswordVerifyResult{Matched: true, NeedsRehash: needsRehash}, nil
}

func (f *fastTestPasswordHasher) VerifyDummy(ctx context.Context, candidatePassword string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	_ = f.mac([]byte("dummy-salt-012345"), candidatePassword)
	return nil
}

func (f *fastTestPasswordHasher) SealTombstonePassword(ctx context.Context, userID uuid.UserID) ([]byte, error) {
	if userID.IsNil() {
		return nil, fmt.Errorf("%w: user_id must not be nil", domain.ErrInvalidArgument)
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return nil, fmt.Errorf("generate tombstone bytes: %w", err)
	}
	return f.schemaRing.Seal(ctx, f.passwordAAD(userID), []byte("DELETED_TOMBSTONE:"+hex.EncodeToString(raw)))
}
