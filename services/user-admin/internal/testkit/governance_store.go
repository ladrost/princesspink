// SPDX-License-Identifier: BSD-3-Clause

package testkit

import (
	"context"
	"fmt"
	"sort"
	"time"

	"github.com/ladrost/princesspink/libs/uuid"
	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
	"github.com/ladrost/princesspink/services/user-admin/internal/repository"
	"github.com/ladrost/princesspink/services/user-admin/internal/service"
)

var (
	_ service.GovernanceUserStore        = (*MemoryStore)(nil)
	_ service.GovernanceStore            = (*MemoryStore)(nil)
	_ service.GovernanceTokenInvalidator = (*MemoryStore)(nil)
	_ service.GovernanceSessionStore     = (*MemoryStore)(nil)
	_ service.GovernanceMFAStore         = (*MemoryStore)(nil)
	_ service.EcoPolicyStore             = (*MemoryStore)(nil)
)

// CountActiveUsersByRole returns the live count of ACTIVE users holding role.
func (m *MemoryStore) CountActiveUsersByRole(_ context.Context, _ repository.DBTX, role domain.Role) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var count int64
	for _, u := range m.users {
		if u.Role == role && u.Status == domain.AccountStatusActive {
			count++
		}
	}
	return count, nil
}

// UpdateUserRole atomically transitions an ACTIVE user between PLAYER and GAME_MASTER.
func (m *MemoryStore) UpdateUserRole(_ context.Context, _ repository.DBTX, userID uuid.UserID, expectedRole, newRole domain.Role, now time.Time) (repository.UserAuthTransition, error) {
	if err := domain.ValidateRoleTransition(expectedRole, newRole); err != nil {
		return repository.UserAuthTransition{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	u, ok := m.users[userID]
	if !ok || u.Role != expectedRole || u.Status != domain.AccountStatusActive {
		return repository.UserAuthTransition{}, domain.ErrNotFound
	}
	if u.Role == domain.RoleSystemAdmin || newRole == domain.RoleSystemAdmin {
		return repository.UserAuthTransition{}, domain.ErrSystemAdminRoleImmutable
	}
	oldState := userToAuthState(u)
	u.Role = newRole
	u.UpdatedAt = now.UTC()
	m.users[userID] = u
	return repository.UserAuthTransition{Old: oldState, New: userToAuthState(u)}, nil
}

// BanUserAccount atomically transitions a non-SYSTEM_ADMIN account to BANNED.
func (m *MemoryStore) BanUserAccount(_ context.Context, _ repository.DBTX, userID uuid.UserID, stripGMRole bool, now time.Time) (repository.UserAuthTransition, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	u, ok := m.users[userID]
	if !ok {
		return repository.UserAuthTransition{}, domain.ErrNotFound
	}
	if u.Role == domain.RoleSystemAdmin {
		return repository.UserAuthTransition{}, domain.ErrSystemAdminRoleImmutable
	}
	if u.Status == domain.AccountStatusDeleted {
		return repository.UserAuthTransition{}, domain.ErrUserDeletedImmutable
	}
	if u.Status == domain.AccountStatusBanned {
		return repository.UserAuthTransition{}, domain.ErrFailedPrecondition
	}
	oldState := userToAuthState(u)
	u.Status = domain.AccountStatusBanned
	if stripGMRole && u.Role == domain.RoleGameMaster {
		u.Role = domain.RolePlayer
	}
	u.UpdatedAt = now.UTC()
	m.users[userID] = u
	return repository.UserAuthTransition{Old: oldState, New: userToAuthState(u)}, nil
}

// UnbanUserAccount atomically reinstates a BANNED account to ACTIVE without restoring GM role.
func (m *MemoryStore) UnbanUserAccount(_ context.Context, _ repository.DBTX, userID uuid.UserID, now time.Time) (repository.UserAuthTransition, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	u, ok := m.users[userID]
	if !ok || u.Status != domain.AccountStatusBanned {
		return repository.UserAuthTransition{}, domain.ErrNotFound
	}
	oldState := userToAuthState(u)
	u.Status = domain.AccountStatusActive
	u.FailedLoginAttempts = 0
	u.LockedUntil = nil
	u.UpdatedAt = now.UTC()
	m.users[userID] = u
	return repository.UserAuthTransition{Old: oldState, New: userToAuthState(u)}, nil
}

// ResetAdminMFAForBreakGlass resets mfa_enabled=false and must_change_password=true on a SYSTEM_ADMIN.
func (m *MemoryStore) ResetAdminMFAForBreakGlass(_ context.Context, _ repository.DBTX, userID uuid.UserID, now time.Time) (repository.UserAuthTransition, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	u, ok := m.users[userID]
	if !ok || u.Role != domain.RoleSystemAdmin || u.Status == domain.AccountStatusBanned || u.Status == domain.AccountStatusDeleted {
		return repository.UserAuthTransition{}, domain.ErrNotFound
	}
	oldState := userToAuthState(u)
	u.MFAEnabled = false
	u.MustChangePassword = true
	u.FailedLoginAttempts = 0
	u.LockedUntil = nil
	if u.Status == domain.AccountStatusLocked {
		u.Status = domain.AccountStatusActive
	}
	u.UpdatedAt = now.UTC()
	m.users[userID] = u
	return repository.UserAuthTransition{Old: oldState, New: userToAuthState(u)}, nil
}

// GetSystemState reads the sealed singleton system_state row.
func (m *MemoryStore) GetSystemState(_ context.Context, _ repository.DBTX) (domain.SystemState, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.systemState == nil {
		return domain.SystemState{}, domain.ErrNotFound
	}
	return cloneSystemState(*m.systemState), nil
}

// GetSystemStateForUpdate reads the sealed singleton system_state row under WithTx serialization.
func (m *MemoryStore) GetSystemStateForUpdate(ctx context.Context, db repository.DBTX) (domain.SystemState, error) {
	return m.GetSystemState(ctx, db)
}

// CreateSystemState seals the singleton system_state row once.
func (m *MemoryStore) CreateSystemState(_ context.Context, _ repository.DBTX, state domain.SystemState) (domain.SystemState, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.systemState != nil {
		return domain.SystemState{}, domain.ErrBootstrapAlreadySealed
	}
	cp := cloneSystemState(state)
	cp.BootstrapCompletedAt = cp.BootstrapCompletedAt.UTC()
	m.systemState = &cp
	return cloneSystemState(cp), nil
}

// RecordInitialGMNomination updates strictly initial_gm_nominated_at and initial_gm_user_id.
func (m *MemoryStore) RecordInitialGMNomination(_ context.Context, _ repository.DBTX, gmUserID uuid.UserID, nominatedAt time.Time) (repository.SystemStateTransition, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.systemState == nil {
		return repository.SystemStateTransition{}, domain.ErrNotFound
	}
	oldState := systemStateToAudit(*m.systemState)
	ts := nominatedAt.UTC()
	gid := gmUserID
	m.systemState.InitialGMNominatedAt = &ts
	m.systemState.InitialGMUserID = &gid
	return repository.SystemStateTransition{
		State: cloneSystemState(*m.systemState),
		Old:   oldState,
		New:   systemStateToAudit(*m.systemState),
	}, nil
}

// CreateGmPromotionRequest inserts a PENDING peer GM promotion request enforcing max 1 PENDING per requester.
func (m *MemoryStore) CreateGmPromotionRequest(_ context.Context, _ repository.DBTX, req repository.StoredGmPromotionRequest) (repository.StoredGmPromotionRequest, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if req.RequesterUserID == req.TargetGMUserID {
		return repository.StoredGmPromotionRequest{}, fmt.Errorf("%w: requester cannot equal target", domain.ErrInvalidArgument)
	}
	if req.Status == domain.GmPromotionStatusPending {
		for _, existing := range m.promotions {
			if existing.RequesterUserID == req.RequesterUserID && existing.Status == domain.GmPromotionStatusPending {
				return repository.StoredGmPromotionRequest{}, domain.ErrConflict
			}
		}
	}
	cp := cloneStoredPromotion(req)
	m.promotions[cp.ID] = cp
	return cloneStoredPromotion(cp), nil
}

// GetGmPromotionRequestByIDForUpdate retrieves a promotion request by UUIDv7.
func (m *MemoryStore) GetGmPromotionRequestByIDForUpdate(_ context.Context, _ repository.DBTX, reqID uuid.UUID) (repository.StoredGmPromotionRequest, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	req, ok := m.promotions[reqID]
	if !ok {
		return repository.StoredGmPromotionRequest{}, domain.ErrNotFound
	}
	return cloneStoredPromotion(req), nil
}

// ListGmPromotionRequests returns cursor-paginated promotion requests ordered newest UUIDv7 first.
func (m *MemoryStore) ListGmPromotionRequests(_ context.Context, _ repository.DBTX, filter repository.GmPromotionListFilter) ([]repository.StoredGmPromotionRequest, *uuid.UUID, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	pageSize := filter.PageSize
	if pageSize <= 0 {
		pageSize = 25
	}
	if pageSize > 100 {
		pageSize = 100
	}

	var matched []repository.StoredGmPromotionRequest
	for _, r := range m.promotions {
		visible := r.RequesterUserID == filter.ActorUserID || (filter.IncludeIncoming && r.TargetGMUserID == filter.ActorUserID)
		if !visible {
			continue
		}
		if filter.StatusFilter != nil && r.Status != *filter.StatusFilter {
			continue
		}
		if filter.Cursor != nil && !filter.Cursor.IsNil() && r.ID.String() >= filter.Cursor.String() {
			continue
		}
		matched = append(matched, cloneStoredPromotion(r))
	}
	return paginateUUIDv7(matched, pageSize, true, func(r repository.StoredGmPromotionRequest) uuid.UUID {
		return r.ID
	})
}

func paginateUUIDv7[T any](items []T, pageSize int, descending bool, getID func(T) uuid.UUID) ([]T, *uuid.UUID, bool, error) {
	sort.Slice(items, func(i, j int) bool {
		if descending {
			return getID(items[i]).String() > getID(items[j]).String()
		}
		return getID(items[i]).String() < getID(items[j]).String()
	})
	hasMore := len(items) > pageSize
	if hasMore {
		items = items[:pageSize]
	}
	var nextCursor *uuid.UUID
	if hasMore && len(items) > 0 {
		last := getID(items[len(items)-1])
		nextCursor = &last
	}
	return items, nextCursor, hasMore, nil
}

// ResolveGmPromotionRequest transitions a promotion request from expectedStatus to newStatus.
func (m *MemoryStore) ResolveGmPromotionRequest(_ context.Context, _ repository.DBTX, reqID uuid.UUID, expectedStatus, newStatus domain.GmPromotionStatus, decisionReason string, decidedAt time.Time) (repository.GmPromotionTransition, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	req, ok := m.promotions[reqID]
	if !ok || req.Status != expectedStatus {
		return repository.GmPromotionTransition{}, domain.ErrNotFound
	}
	oldAudit := promotionToAudit(req)
	req.Status = newStatus
	if decisionReason != "" {
		req.DecisionReason = decisionReason
	}
	ts := decidedAt.UTC()
	req.DecidedAt = &ts
	m.promotions[reqID] = req
	return repository.GmPromotionTransition{
		Request: cloneStoredPromotion(req),
		Old:     oldAudit,
		New:     promotionToAudit(req),
	}, nil
}

// ExpireStalePendingPromotionsForRequester marks expired PENDING requests by requesterID as EXPIRED.
func (m *MemoryStore) ExpireStalePendingPromotionsForRequester(_ context.Context, _ repository.DBTX, requesterID uuid.UserID, now time.Time) ([]repository.GmPromotionTransition, error) {
	ts := now.UTC()
	return m.bulkTransitionPendingPromotions(domain.GmPromotionStatusExpired, ts, func(req repository.StoredGmPromotionRequest) bool {
		return req.RequesterUserID == requesterID && !req.ExpiresAt.After(ts)
	}), nil
}

// CancelPendingPromotionsForTargetGM cancels all PENDING requests addressed to targetGMID.
func (m *MemoryStore) CancelPendingPromotionsForTargetGM(_ context.Context, _ repository.DBTX, targetGMID uuid.UserID, decidedAt time.Time) ([]repository.GmPromotionTransition, error) {
	return m.bulkTransitionPendingPromotions(domain.GmPromotionStatusCancelled, decidedAt, func(req repository.StoredGmPromotionRequest) bool {
		return req.TargetGMUserID == targetGMID
	}), nil
}

// CancelPendingPromotionsForRequester cancels any PENDING request opened by requesterID.
func (m *MemoryStore) CancelPendingPromotionsForRequester(_ context.Context, _ repository.DBTX, requesterID uuid.UserID, decidedAt time.Time) ([]repository.GmPromotionTransition, error) {
	return m.bulkTransitionPendingPromotions(domain.GmPromotionStatusCancelled, decidedAt, func(req repository.StoredGmPromotionRequest) bool {
		return req.RequesterUserID == requesterID
	}), nil
}

func (m *MemoryStore) bulkTransitionPendingPromotions(
	newStatus domain.GmPromotionStatus,
	decidedAt time.Time,
	match func(repository.StoredGmPromotionRequest) bool,
) []repository.GmPromotionTransition {
	m.mu.Lock()
	defer m.mu.Unlock()
	ts := decidedAt.UTC()
	var out []repository.GmPromotionTransition
	for id, req := range m.promotions {
		if req.Status != domain.GmPromotionStatusPending || !match(req) {
			continue
		}
		oldAudit := promotionToAudit(req)
		req.Status = newStatus
		req.DecidedAt = &ts
		m.promotions[id] = req
		out = append(out, repository.GmPromotionTransition{
			Request: cloneStoredPromotion(req),
			Old:     oldAudit,
			New:     promotionToAudit(req),
		})
	}
	return out
}

// CreateUserBan inserts an immutable user ban record enforcing at most one active ban per user.
func (m *MemoryStore) CreateUserBan(_ context.Context, _ repository.DBTX, ban domain.UserBan) (domain.UserBan, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if ban.PriorRole == domain.RoleSystemAdmin || ban.UserID == ban.BannedByAdminID {
		return domain.UserBan{}, domain.ErrSystemAdminRoleImmutable
	}
	for _, existing := range m.bans {
		if existing.UserID == ban.UserID && existing.LiftedAt == nil {
			return domain.UserBan{}, domain.ErrConflict
		}
	}
	cp := ban
	cp.BannedAt = cp.BannedAt.UTC()
	m.bans[cp.ID] = cp
	return cp, nil
}

// LiftActiveUserBan atomically lifts the active ban record for userID.
func (m *MemoryStore) LiftActiveUserBan(_ context.Context, _ repository.DBTX, userID, liftedByAdminID uuid.UserID, liftReason string, liftedAt time.Time) (repository.UserBanTransition, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for id, ban := range m.bans {
		if ban.UserID == userID && ban.LiftedAt == nil {
			oldAudit := banToAudit(ban)
			ts := liftedAt.UTC()
			adminID := liftedByAdminID
			ban.LiftedAt = &ts
			ban.LiftedByAdminID = &adminID
			ban.LiftReason = liftReason
			m.bans[id] = ban
			return repository.UserBanTransition{
				Ban: ban,
				Old: oldAudit,
				New: banToAudit(ban),
			}, nil
		}
	}
	return repository.UserBanTransition{}, domain.ErrNotFound
}

// ScrubPromotionNotesForUser clears request_note_enc on all promotions authored by userID.
func (m *MemoryStore) ScrubPromotionNotesForUser(_ context.Context, _ repository.DBTX, userID uuid.UserID) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var scrubbed int64
	for id, req := range m.promotions {
		if req.RequesterUserID == userID && len(req.RequestNoteEnc) > 0 {
			req.RequestNoteEnc = nil
			m.promotions[id] = req
			scrubbed++
		}
	}
	return scrubbed, nil
}

// ScrubExpiredTerminalPromotionNotes clears notes on up to limit terminal promotions older than cutoff.
func (m *MemoryStore) ScrubExpiredTerminalPromotionNotes(_ context.Context, _ repository.DBTX, cutoff time.Time, limit int) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	ts := cutoff.UTC()
	var scrubbed int64
	for id, req := range m.promotions {
		if int(scrubbed) >= limit {
			break
		}
		if req.Status == domain.GmPromotionStatusPending {
			continue
		}
		ref := req.ExpiresAt
		if req.DecidedAt != nil {
			ref = *req.DecidedAt
		}
		if !ref.After(ts) && (len(req.RequestNoteEnc) > 0 || req.DecisionReason != "") {
			req.RequestNoteEnc = nil
			req.DecisionReason = ""
			m.promotions[id] = req
			scrubbed++
		}
	}
	return scrubbed, nil
}

// HasActiveBanForUserForUpdate reports whether userID has an un-lifted ban.
func (m *MemoryStore) HasActiveBanForUserForUpdate(_ context.Context, _ repository.DBTX, userID uuid.UserID) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, b := range m.bans {
		if b.UserID == userID && b.LiftedAt == nil {
			return true, nil
		}
	}
	return false, nil
}

// SetActiveBanRetentionExpiry stamps retention_expires_at on userID's active ban.
func (m *MemoryStore) SetActiveBanRetentionExpiry(_ context.Context, _ repository.DBTX, userID uuid.UserID, retentionExpiresAt time.Time) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	ts := retentionExpiresAt.UTC()
	for id, b := range m.bans {
		if b.UserID == userID && b.LiftedAt == nil {
			b.RetentionExpiresAt = &ts
			m.bans[id] = b
			return true, nil
		}
	}
	return false, nil
}

// ScrubExpiredBanHolds clears up to limit expired Art. 17(3)(e) user_bans holds.
func (m *MemoryStore) ScrubExpiredBanHolds(_ context.Context, _ repository.DBTX, now time.Time, limit int) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	ts := now.UTC()
	var cleared int64
	for id, b := range m.bans {
		if int(cleared) >= limit {
			break
		}
		if b.RetentionExpiresAt != nil && !b.RetentionExpiresAt.After(ts) {
			b.Reason = "ART_17_3_E_HOLD_EXPIRED"
			b.LiftReason = ""
			b.RetentionExpiresAt = nil
			m.bans[id] = b
			cleared++
		}
	}
	return cleared, nil
}

// GetEcoModePolicy reads singleton eco_mode_policies (id = 1).
func (m *MemoryStore) GetEcoModePolicy(_ context.Context, _ repository.DBTX) (domain.EcoModePolicy, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.ecoPolicy == nil {
		return domain.EcoModePolicy{}, domain.ErrNotFound
	}
	return m.ecoPolicy.Clone(), nil
}

// GetEcoModePolicyForUpdate reads singleton eco_mode_policies (id = 1) under WithTx serialization.
func (m *MemoryStore) GetEcoModePolicyForUpdate(ctx context.Context, db repository.DBTX) (domain.EcoModePolicy, error) {
	return m.GetEcoModePolicy(ctx, db)
}

// EnsureDefaultEcoModePolicy idempotently seeds a default Eco Modus policy if absent.
func (m *MemoryStore) EnsureDefaultEcoModePolicy(_ context.Context, _ repository.DBTX, profile domain.EcoModeProfile, adminID uuid.UserID, now time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.ecoPolicy != nil {
		return nil
	}
	p := domain.EcoModePolicy{
		Profile:          profile,
		UpdatedByAdminID: adminID,
		UpdatedAt:        now.UTC(),
	}
	m.ecoPolicy = &p
	return nil
}

// UpsertEcoModePolicy atomically saves policy and returns OLD/NEW audit snapshots.
func (m *MemoryStore) UpsertEcoModePolicy(_ context.Context, _ repository.DBTX, policy domain.EcoModePolicy) (repository.EcoPolicyTransition, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := policy.Clone()
	cp.UpdatedAt = cp.UpdatedAt.UTC()
	tr := repository.EcoPolicyTransition{
		Policy: cp.Clone(),
		New:    repository.BuildEcoPolicyAuditState(cp),
	}
	if m.ecoPolicy != nil {
		tr.HasOld = true
		tr.Old = repository.BuildEcoPolicyAuditState(*m.ecoPolicy)
	}
	m.ecoPolicy = &cp
	return tr, nil
}

func cloneSystemState(s domain.SystemState) domain.SystemState {
	cp := s
	if s.InitialGMNominatedAt != nil {
		ts := s.InitialGMNominatedAt.UTC()
		cp.InitialGMNominatedAt = &ts
	}
	if s.InitialGMUserID != nil {
		id := *s.InitialGMUserID
		cp.InitialGMUserID = &id
	}
	return cp
}

func systemStateToAudit(s domain.SystemState) repository.SystemStateAuditState {
	cp := cloneSystemState(s)
	return repository.SystemStateAuditState{
		Environment:          cp.Environment,
		InitialSystemAdminID: cp.InitialSystemAdminID,
		BootstrapCompletedAt: cp.BootstrapCompletedAt,
		InitialGMUserID:      cp.InitialGMUserID,
		InitialGMNominatedAt: cp.InitialGMNominatedAt,
	}
}

func cloneStoredPromotion(r repository.StoredGmPromotionRequest) repository.StoredGmPromotionRequest {
	cp := r
	cp.RequestNoteEnc = append([]byte(nil), r.RequestNoteEnc...)
	if r.DecidedAt != nil {
		ts := r.DecidedAt.UTC()
		cp.DecidedAt = &ts
	}
	return cp
}

func promotionToAudit(r repository.StoredGmPromotionRequest) repository.GmPromotionAuditState {
	cp := cloneStoredPromotion(r)
	return repository.GmPromotionAuditState{
		RequestID:       cp.ID,
		RequesterUserID: cp.RequesterUserID,
		TargetGMUserID:  cp.TargetGMUserID,
		Status:          cp.Status,
		DecidedAt:       cp.DecidedAt,
		ExpiresAt:       cp.ExpiresAt,
	}
}

func banToAudit(b domain.UserBan) repository.UserBanAuditState {
	out := repository.UserBanAuditState{
		BanID:           b.ID,
		UserID:          b.UserID,
		BannedByAdminID: b.BannedByAdminID,
		PriorRole:       b.PriorRole,
		BannedAt:        b.BannedAt,
	}
	if b.LiftedAt != nil {
		ts := b.LiftedAt.UTC()
		out.LiftedAt = &ts
	}
	if b.LiftedByAdminID != nil {
		id := *b.LiftedByAdminID
		out.LiftedByAdminID = &id
	}
	return out
}
