// SPDX-License-Identifier: BSD-3-Clause

package testkit

import (
	"bytes"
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
	_ service.EmailChangeTokenStore  = (*MemoryStore)(nil)
	_ service.EmailChangeNotifier    = (*MemoryStore)(nil)
	_ service.GdprStore              = (*MemoryStore)(nil)
	_ service.GdprSweepDryRunCounter = (*MemoryStore)(nil)
)

// ListConsentsNewestFirst returns all append-only consent rows for userID
// ordered newest first (RecordedAt DESC, ID DESC).
func (m *MemoryStore) ListConsentsNewestFirst(_ context.Context, _ repository.DBTX, userID uuid.UserID) ([]domain.UserConsent, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := append([]domain.UserConsent(nil), m.consents[userID]...)
	sort.Slice(cp, func(i, j int) bool {
		if !cp[i].RecordedAt.Equal(cp[j].RecordedAt) {
			return cp[i].RecordedAt.After(cp[j].RecordedAt)
		}
		return cp[i].ID.String() > cp[j].ID.String()
	})
	return cp, nil
}

// UpdateUserEmail atomically updates email_enc, email_bidx, bidx_key_version,
// and email_verified_at for an eligible account in [MemoryStore].
func (m *MemoryStore) UpdateUserEmail(
	_ context.Context,
	_ repository.DBTX,
	userID uuid.UserID,
	emailEnc []byte,
	emailBidx []byte,
	bidxKeyVersion uint16,
	verifiedAt time.Time,
	now time.Time,
) (repository.UserAuthTransition, error) {
	if userID.IsNil() || len(emailEnc) == 0 || len(emailBidx) != 48 || bidxKeyVersion == 0 {
		return repository.UserAuthTransition{}, fmt.Errorf("%w: invalid email update parameters", domain.ErrInvalidArgument)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	u, ok := m.users[userID]
	if !ok ||
		u.Status == domain.AccountStatusBanned ||
		u.Status == domain.AccountStatusDeleted ||
		u.Status == domain.AccountStatusSuspended ||
		u.Status == domain.AccountStatusPendingVerification {
		return repository.UserAuthTransition{}, domain.ErrNotFound
	}
	for existingID, existing := range m.users {
		if existingID != userID && bytes.Equal(existing.EmailBidx, emailBidx) {
			return repository.UserAuthTransition{}, domain.ErrConflict
		}
	}

	oldState := userToAuthState(u)
	verTS := verifiedAt.UTC()
	u.EmailEnc = append([]byte(nil), emailEnc...)
	u.EmailBidx = append([]byte(nil), emailBidx...)
	u.BidxKeyVersion = int16(bidxKeyVersion) //nolint:gosec // BlindIndex key versions fit SMALLINT in testkit.
	u.EmailVerifiedAt = &verTS
	u.UpdatedAt = now.UTC()
	m.users[userID] = u

	return repository.UserAuthTransition{
		Old: oldState,
		New: userToAuthState(u),
	}, nil
}

// CreateEmailChangeToken persists an encrypted single-use email change token.
func (m *MemoryStore) CreateEmailChangeToken(_ context.Context, _ repository.DBTX, rec repository.EmailChangeTokenRecord) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, existing := range m.emailChangeTokens {
		if bytes.Equal(existing.TokenHash, rec.TokenHash) {
			return domain.ErrConflict
		}
	}
	if rec.ID.IsNil() {
		id, err := uuid.NewV7()
		if err != nil {
			return err
		}
		rec.ID = id
	}
	cp := rec
	cp.NewEmailEnc = append([]byte(nil), rec.NewEmailEnc...)
	cp.NewEmailBidx = append([]byte(nil), rec.NewEmailBidx...)
	cp.TokenHash = append([]byte(nil), rec.TokenHash...)
	cp.ExpiresAt = rec.ExpiresAt.UTC()
	cp.CreatedAt = rec.CreatedAt.UTC()
	m.emailChangeTokens[rec.ID] = cp
	return nil
}

// InvalidateUnusedEmailChangeTokens marks all unused tokens for userID used.
func (m *MemoryStore) InvalidateUnusedEmailChangeTokens(_ context.Context, _ repository.DBTX, userID uuid.UserID, now time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	ts := now.UTC()
	for id, rec := range m.emailChangeTokens {
		if rec.UserID == userID && rec.UsedAt == nil {
			rec.UsedAt = &ts
			m.emailChangeTokens[id] = rec
		}
	}
	return nil
}

// ConsumeEmailChangeTokenForUser atomically burns an unused, unexpired token
// strictly owned by userID.
func (m *MemoryStore) ConsumeEmailChangeTokenForUser(
	_ context.Context,
	_ repository.DBTX,
	userID uuid.UserID,
	tokenHash []byte,
	now time.Time,
) (repository.EmailChangeTokenRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for id, rec := range m.emailChangeTokens {
		if rec.UserID == userID && bytes.Equal(rec.TokenHash, tokenHash) && rec.UsedAt == nil && rec.ExpiresAt.After(now) {
			ts := now.UTC()
			rec.UsedAt = &ts
			m.emailChangeTokens[id] = rec
			return rec, nil
		}
	}
	return repository.EmailChangeTokenRecord{}, domain.ErrNotFound
}

// DispatchEmailChangeVerification captures the latest verification token for assertions.
func (m *MemoryStore) DispatchEmailChangeVerification(_ context.Context, _ uuid.UserID, _, token string, _ time.Time) error {
	m.mu.Lock()
	m.lastEmailChangeToken = token
	m.emailChangeSentCount++
	m.mu.Unlock()
	return nil
}

// DispatchEmailChangeSecurityNotice records security alert dispatch count for assertions.
func (m *MemoryStore) DispatchEmailChangeSecurityNotice(_ context.Context, _ uuid.UserID, _ string, _ time.Time) error {
	m.mu.Lock()
	m.emailChangeNoticeCount++
	m.mu.Unlock()
	return nil
}

// LastEmailChangeToken returns the most recently dispatched email change token.
func (m *MemoryStore) LastEmailChangeToken() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.lastEmailChangeToken
}

// EmailChangeSentCount returns how many email change confirmation messages were dispatched.
func (m *MemoryStore) EmailChangeSentCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.emailChangeSentCount
}

// EmailChangeSecurityNoticeCount returns how many email change security notices were sent.
func (m *MemoryStore) EmailChangeSecurityNoticeCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.emailChangeNoticeCount
}

// HasOpenGdprRequest reports whether userID has an active DSR of type reqType.
func (m *MemoryStore) HasOpenGdprRequest(_ context.Context, _ repository.DBTX, userID uuid.UserID, reqType domain.GdprRequestType) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, r := range m.gdprRequests {
		if r.UserID == userID && r.Type == reqType && r.Status.IsOpen() {
			return true, nil
		}
	}
	return false, nil
}

// GetLatestExportArtifactForUser returns the most recently generated export artifact for userID.
func (m *MemoryStore) GetLatestExportArtifactForUser(_ context.Context, _ repository.DBTX, userID uuid.UserID) (repository.StoredGdprExportArtifact, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var (
		found bool
		best  repository.StoredGdprExportArtifact
	)
	for _, art := range m.gdprExports {
		if art.UserID != userID {
			continue
		}
		if !found || art.GeneratedAt.After(best.GeneratedAt) || (art.GeneratedAt.Equal(best.GeneratedAt) && art.ID.String() > best.ID.String()) {
			best = cloneStoredExportArtifact(art)
			found = true
		}
	}
	if !found {
		return repository.StoredGdprExportArtifact{}, domain.ErrNotFound
	}
	return best, nil
}

// CreateAccessExportRequestAndArtifact persists the DSR and encrypted export artifact atomically.
func (m *MemoryStore) CreateAccessExportRequestAndArtifact(
	_ context.Context,
	_ repository.DBTX,
	req repository.StoredGdprRequest,
	artifact repository.StoredGdprExportArtifact,
) (repository.StoredGdprRequest, repository.StoredGdprExportArtifact, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if req.Status.IsOpen() {
		for _, existing := range m.gdprRequests {
			if existing.UserID == req.UserID && existing.Type == req.Type && existing.Status.IsOpen() {
				return repository.StoredGdprRequest{}, repository.StoredGdprExportArtifact{}, domain.ErrConflict
			}
		}
	}
	if _, exists := m.gdprRequests[req.ID]; exists {
		return repository.StoredGdprRequest{}, repository.StoredGdprExportArtifact{}, domain.ErrConflict
	}
	for _, existingArt := range m.gdprExports {
		if existingArt.ID == artifact.ID || existingArt.RequestID == artifact.RequestID {
			return repository.StoredGdprRequest{}, repository.StoredGdprExportArtifact{}, domain.ErrConflict
		}
	}

	cpReq := cloneStoredGdprRequest(req)
	cpArt := cloneStoredExportArtifact(artifact)
	if cpReq.RequestedAt.IsZero() {
		cpReq.RequestedAt = time.Now().UTC()
	}
	if cpReq.DueAt.IsZero() {
		cpReq.DueAt = cpReq.RequestedAt.Add(30 * 24 * time.Hour)
	}
	if cpReq.UpdatedAt.IsZero() {
		cpReq.UpdatedAt = cpReq.RequestedAt
	}
	if cpArt.GeneratedAt.IsZero() {
		cpArt.GeneratedAt = cpReq.RequestedAt
	}
	if cpArt.ExpiresAt.IsZero() {
		cpArt.ExpiresAt = cpArt.GeneratedAt.Add(72 * time.Hour)
	}
	if len(cpArt.IncludedContexts) == 0 {
		cpArt.IncludedContexts = []string{"user_admin"}
	}

	m.gdprRequests[cpReq.ID] = cpReq
	m.gdprExports[cpArt.ID] = cpArt
	return cloneStoredGdprRequest(cpReq), cloneStoredExportArtifact(cpArt), nil
}

// GetGdprRequestByID retrieves a single DSR and its Art. 19 acknowledgments.
func (m *MemoryStore) GetGdprRequestByID(_ context.Context, _ repository.DBTX, requestID uuid.UUID) (repository.StoredGdprRequest, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	rec, ok := m.gdprRequests[requestID]
	if !ok {
		return repository.StoredGdprRequest{}, domain.ErrNotFound
	}
	cp := cloneStoredGdprRequest(rec)
	cp.RecipientAcknowledgments = append([]domain.GdprRecipientAcknowledgment(nil), m.gdprAcks[requestID]...)
	return cp, nil
}

// CreateGdprRequest inserts a new DSR into MemoryStore, enforcing one open DSR per (user_id, request_type).
func (m *MemoryStore) CreateGdprRequest(_ context.Context, _ repository.DBTX, req repository.StoredGdprRequest) (repository.StoredGdprRequest, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if req.Status.IsOpen() {
		for _, existing := range m.gdprRequests {
			if existing.UserID == req.UserID && existing.Type == req.Type && existing.Status.IsOpen() {
				return repository.StoredGdprRequest{}, domain.ErrConflict
			}
		}
	}
	if _, exists := m.gdprRequests[req.ID]; exists {
		return repository.StoredGdprRequest{}, domain.ErrConflict
	}
	cp := cloneStoredGdprRequest(req)
	if cp.RequestedAt.IsZero() {
		cp.RequestedAt = time.Now().UTC()
	}
	if cp.DueAt.IsZero() {
		cp.DueAt = cp.RequestedAt.Add(30 * 24 * time.Hour)
	}
	if cp.UpdatedAt.IsZero() {
		cp.UpdatedAt = cp.RequestedAt
	}
	m.gdprRequests[cp.ID] = cp
	return cloneStoredGdprRequest(cp), nil
}

// GetGdprRequestByIDForUpdate retrieves a single DSR and its Art. 19 acknowledgments.
func (m *MemoryStore) GetGdprRequestByIDForUpdate(ctx context.Context, db repository.DBTX, requestID uuid.UUID) (repository.StoredGdprRequest, error) {
	return m.GetGdprRequestByID(ctx, db, requestID)
}

// GetOpenGdprRequestByUserAndTypeForUpdate returns the open DSR for (userID, reqType).
func (m *MemoryStore) GetOpenGdprRequestByUserAndTypeForUpdate(_ context.Context, _ repository.DBTX, userID uuid.UserID, reqType domain.GdprRequestType) (repository.StoredGdprRequest, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var (
		found bool
		best  repository.StoredGdprRequest
	)
	for _, r := range m.gdprRequests {
		if r.UserID == userID && r.Type == reqType && r.Status.IsOpen() {
			if !found || r.RequestedAt.After(best.RequestedAt) || (r.RequestedAt.Equal(best.RequestedAt) && r.ID.String() > best.ID.String()) {
				best = cloneStoredGdprRequest(r)
				found = true
			}
		}
	}
	if !found {
		return repository.StoredGdprRequest{}, domain.ErrNotFound
	}
	best.RecipientAcknowledgments = append([]domain.GdprRecipientAcknowledgment(nil), m.gdprAcks[best.ID]...)
	return best, nil
}

// UpdateGdprRequest updates status, deadline, rationale, and legal hold fields in MemoryStore.
func (m *MemoryStore) UpdateGdprRequest(_ context.Context, _ repository.DBTX, req repository.StoredGdprRequest) (repository.StoredGdprRequest, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	existing, ok := m.gdprRequests[req.ID]
	if !ok {
		return repository.StoredGdprRequest{}, domain.ErrNotFound
	}
	cp := cloneStoredGdprRequest(req)
	if len(cp.UserStatementEnc) == 0 {
		cp.UserStatementEnc = append([]byte(nil), existing.UserStatementEnc...)
	}
	if cp.UpdatedAt.IsZero() {
		cp.UpdatedAt = time.Now().UTC()
	}
	m.gdprRequests[cp.ID] = cp
	out := cloneStoredGdprRequest(cp)
	out.RecipientAcknowledgments = append([]domain.GdprRecipientAcknowledgment(nil), m.gdprAcks[out.ID]...)
	return out, nil
}

// ListGdprRequests queries cursor-paginated DSRs matching filter ordered newest first.
func (m *MemoryStore) ListGdprRequests(_ context.Context, _ repository.DBTX, filter repository.GdprRequestFilter) (repository.GdprRequestPage, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	limit := filter.Limit
	if limit <= 0 {
		limit = 25
	}
	if limit > 100 {
		limit = 100
	}
	now := filter.Now.UTC()
	if now.IsZero() {
		now = time.Now().UTC()
	}

	var matched []repository.StoredGdprRequest
	for _, r := range m.gdprRequests {
		if filter.UserID != nil && r.UserID != *filter.UserID {
			continue
		}
		if filter.RequestType != nil && r.Type != *filter.RequestType {
			continue
		}
		if filter.Status != nil && r.Status != *filter.Status {
			continue
		}
		if filter.OverdueOnly {
			if !r.Status.IsOpen() {
				continue
			}
			deadline := r.DueAt
			if r.ExtendedDueAt != nil {
				deadline = *r.ExtendedDueAt
			}
			if !deadline.Before(now) {
				continue
			}
		}
		if filter.Cursor != nil && r.ID.String() >= filter.Cursor.String() {
			continue
		}
		cp := cloneStoredGdprRequest(r)
		cp.RecipientAcknowledgments = append([]domain.GdprRecipientAcknowledgment(nil), m.gdprAcks[r.ID]...)
		matched = append(matched, cp)
	}
	sort.Slice(matched, func(i, j int) bool {
		return matched[i].ID.String() > matched[j].ID.String()
	})

	var (
		hasMore    bool
		nextCursor *uuid.UUID
	)
	if len(matched) > int(limit) {
		hasMore = true
		matched = matched[:limit]
	}
	if hasMore && len(matched) > 0 {
		id := matched[len(matched)-1].ID
		nextCursor = &id
	}
	return repository.GdprRequestPage{
		Requests:   matched,
		NextCursor: nextCursor,
		HasMore:    hasMore,
	}, nil
}

// SeedRecipientAcknowledgments idempotently seeds PENDING Art. 19 ack rows in MemoryStore.
func (m *MemoryStore) SeedRecipientAcknowledgments(_ context.Context, _ repository.DBTX, requestID uuid.UUID, services []string, now time.Time) ([]domain.GdprRecipientAcknowledgment, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	ts := now.UTC()
	if ts.IsZero() {
		ts = time.Now().UTC()
	}
	existing := m.gdprAcks[requestID]
	bySvc := make(map[string]domain.GdprRecipientAcknowledgment, len(existing))
	for _, ack := range existing {
		bySvc[ack.RecipientService] = ack
	}
	for _, svc := range services {
		if _, exists := bySvc[svc]; !exists {
			bySvc[svc] = domain.GdprRecipientAcknowledgment{
				RequestID:        requestID,
				RecipientService: svc,
				Status:           domain.GdprRecipientAckStatusPending,
				UpdatedAt:        ts,
			}
		}
	}
	out := make([]domain.GdprRecipientAcknowledgment, 0, len(bySvc))
	for _, ack := range bySvc {
		out = append(out, ack)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].RecipientService < out[j].RecipientService
	})
	m.gdprAcks[requestID] = out
	return append([]domain.GdprRecipientAcknowledgment(nil), out...), nil
}

// UpsertRecipientAcknowledgment persists an Art. 19 acknowledgment in MemoryStore.
func (m *MemoryStore) UpsertRecipientAcknowledgment(_ context.Context, _ repository.DBTX, ack domain.GdprRecipientAcknowledgment) (domain.GdprRecipientAcknowledgment, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	existing := m.gdprAcks[ack.RequestID]
	replaced := false
	for i := range existing {
		if existing[i].RecipientService == ack.RecipientService {
			existing[i] = ack
			replaced = true
			break
		}
	}
	if !replaced {
		existing = append(existing, ack)
	}
	sort.Slice(existing, func(i, j int) bool {
		return existing[i].RecipientService < existing[j].RecipientService
	})
	m.gdprAcks[ack.RequestID] = existing
	return ack, nil
}

// PurgeUserExportArtifactsForErasure wipes payload_enc on all unpurged exports of userID.
func (m *MemoryStore) PurgeUserExportArtifactsForErasure(_ context.Context, _ repository.DBTX, userID uuid.UserID, purgedAt time.Time) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	ts := purgedAt.UTC()
	var count int64
	for id, art := range m.gdprExports {
		if art.UserID == userID && art.PurgedAt == nil {
			art.PayloadEnc = nil
			art.PayloadSHA384 = ""
			art.PayloadSizeBytes = 0
			art.PurgedAt = &ts
			m.gdprExports[id] = art
			count++
		}
	}
	return count, nil
}

// ScrubUserGdprRequestsForErasure clears user_statement_enc and closes open non-erasure DSRs.
func (m *MemoryStore) ScrubUserGdprRequestsForErasure(_ context.Context, _ repository.DBTX, userID uuid.UserID, excludeRequestID uuid.UUID, closedReason string, now time.Time) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	ts := now.UTC()
	var count int64
	for id, req := range m.gdprRequests {
		if req.UserID != userID {
			continue
		}
		changed := false
		if len(req.UserStatementEnc) > 0 {
			req.UserStatementEnc = nil
			count++
			changed = true
		}
		if id != excludeRequestID && (req.Status == domain.GdprRequestStatusPending || req.Status == domain.GdprRequestStatusInProgress) {
			req.Status = domain.GdprRequestStatusCompleted
			req.ResolutionReason = closedReason
			req.CompletedAt = &ts
			changed = true
		}
		if changed {
			req.UpdatedAt = ts
			m.gdprRequests[id] = req
		}
	}
	return count, nil
}

// ListDueScheduledErasureIDs returns up to limit GRACE_PERIOD ERASURE IDs due at or before now.
func (m *MemoryStore) ListDueScheduledErasureIDs(_ context.Context, _ repository.DBTX, now time.Time, limit int) ([]uuid.UUID, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	ts := now.UTC()
	var due []repository.StoredGdprRequest
	for _, req := range m.gdprRequests {
		if req.Type == domain.GdprRequestTypeErasure && req.Status == domain.GdprRequestStatusGracePeriod && req.ExecuteAfter != nil && !req.ExecuteAfter.After(ts) {
			due = append(due, req)
		}
	}
	sortByTimeAscID(due, func(x repository.StoredGdprRequest) time.Time { return *x.ExecuteAfter }, func(x repository.StoredGdprRequest) uuid.UUID { return x.ID })
	if len(due) > limit {
		due = due[:limit]
	}
	ids := make([]uuid.UUID, 0, len(due))
	for _, r := range due {
		ids = append(ids, r.ID)
	}
	return ids, nil
}

// LockDueScheduledErasureForUpdate claims a due GRACE_PERIOD ERASURE DSR in MemoryStore.
func (m *MemoryStore) LockDueScheduledErasureForUpdate(_ context.Context, _ repository.DBTX, requestID uuid.UUID, now time.Time) (repository.StoredGdprRequest, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	rec, ok := m.gdprRequests[requestID]
	if !ok || rec.Type != domain.GdprRequestTypeErasure || rec.Status != domain.GdprRequestStatusGracePeriod || rec.ExecuteAfter == nil || rec.ExecuteAfter.After(now.UTC()) {
		return repository.StoredGdprRequest{}, domain.ErrNotFound
	}
	cp := cloneStoredGdprRequest(rec)
	cp.RecipientAcknowledgments = append([]domain.GdprRecipientAcknowledgment(nil), m.gdprAcks[requestID]...)
	return cp, nil
}

// PurgeExpiredExportArtifacts wipes payload_enc on up to limit expired export bundles.
func (m *MemoryStore) PurgeExpiredExportArtifacts(_ context.Context, _ repository.DBTX, now time.Time, limit int) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	ts := now.UTC()
	var purged int64
	for id, art := range m.gdprExports {
		if int(purged) >= limit {
			break
		}
		if art.PurgedAt == nil && !art.ExpiresAt.After(ts) {
			art.PayloadEnc = nil
			art.PayloadSHA384 = ""
			art.PayloadSizeBytes = 0
			art.PurgedAt = &ts
			m.gdprExports[id] = art
			purged++
		}
	}
	return purged, nil
}

// CollectGdprSLAMetrics aggregates DSR counts by (request_type, status) and overdue count.
func (m *MemoryStore) CollectGdprSLAMetrics(_ context.Context, _ repository.DBTX, now time.Time) (repository.GdprSLAMetricCounts, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	ts := now.UTC()
	type key struct {
		t domain.GdprRequestType
		s domain.GdprRequestStatus
	}
	grouped := make(map[key]int64)
	var overdue int64
	for _, r := range m.gdprRequests {
		grouped[key{t: r.Type, s: r.Status}]++
		if r.Status.IsOpen() {
			deadline := r.DueAt
			if r.ExtendedDueAt != nil {
				deadline = *r.ExtendedDueAt
			}
			if deadline.Before(ts) {
				overdue++
			}
		}
	}
	out := make([]repository.GdprRequestStatusCount, 0, len(grouped))
	for k, c := range grouped {
		out = append(out, repository.GdprRequestStatusCount{
			Type:   k.t,
			Status: k.s,
			Count:  c,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Type != out[j].Type {
			return out[i].Type < out[j].Type
		}
		return out[i].Status < out[j].Status
	})
	return repository.GdprSLAMetricCounts{
		StatusCounts: out,
		OverdueCount: overdue,
	}, nil
}

// WithSweepAdvisoryLock executes fn inside MemoryStore's serialized transaction lock.
func (m *MemoryStore) WithSweepAdvisoryLock(ctx context.Context, _ int64, fn func(ctx context.Context) error) (bool, error) {
	return true, fn(ctx)
}

// CountPendingSweepCandidates inspects pending GDPR retention and scheduled
// erasure work read-only in MemoryStore without mutating any state.
func (m *MemoryStore) CountPendingSweepCandidates(_ context.Context, _ repository.DBTX, cutoffs repository.GdprSweepCutoffs) (repository.GdprSweepCandidateCounts, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	now := cutoffs.Now.UTC()
	tokCutoff := cutoffs.TokenCutoff.UTC()
	sessCutoff := cutoffs.SessionCutoff.UTC()
	noteCutoff := cutoffs.NoteCutoff.UTC()

	var counts repository.GdprSweepCandidateCounts
	for _, req := range m.gdprRequests {
		if req.Type == domain.GdprRequestTypeErasure && req.Status == domain.GdprRequestStatusGracePeriod &&
			req.ExecuteAfter != nil && !req.ExecuteAfter.After(now) {
			counts.DueErasures++
		}
	}
	for _, art := range m.gdprExports {
		if art.PurgedAt == nil && !art.ExpiresAt.After(now) {
			counts.ExpiredExportArtifacts++
		}
	}
	for _, rec := range m.verifyTokens {
		if !rec.ExpiresAt.After(tokCutoff) {
			counts.ExpiredTokens++
		}
	}
	for _, rec := range m.resetTokens {
		if !rec.ExpiresAt.After(tokCutoff) {
			counts.ExpiredTokens++
		}
	}
	for _, rec := range m.emailChangeTokens {
		if !rec.ExpiresAt.After(tokCutoff) {
			counts.ExpiredTokens++
		}
	}
	for _, s := range m.sessions {
		if (s.RevokedAt != nil && !s.RevokedAt.After(sessCutoff)) || (s.RevokedAt == nil && !s.ExpiresAt.After(sessCutoff)) {
			counts.ExpiredSessions++
		}
	}
	for _, inv := range m.invitations {
		if inv.inv.Status == domain.InvitationStatusPending && !inv.inv.ExpiresAt.After(now) {
			counts.StaleInvitations++
		}
	}
	for _, p := range m.promotions {
		if p.Status == domain.GmPromotionStatusPending {
			continue
		}
		ref := p.ExpiresAt
		if p.DecidedAt != nil {
			ref = *p.DecidedAt
		}
		if !ref.After(noteCutoff) && (len(p.RequestNoteEnc) > 0 || p.DecisionReason != "") {
			counts.ExpiredPromotionNotes++
		}
	}
	for _, b := range m.bans {
		if b.RetentionExpiresAt != nil && !b.RetentionExpiresAt.After(now) {
			counts.ExpiredBanHolds++
		}
	}
	return counts, nil
}

// GetExportArtifactByRequestID fetches the 1:1 export artifact associated with requestID.
func (m *MemoryStore) GetExportArtifactByRequestID(_ context.Context, _ repository.DBTX, requestID uuid.UUID) (repository.StoredGdprExportArtifact, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, art := range m.gdprExports {
		if art.RequestID == requestID {
			return cloneStoredExportArtifact(art), nil
		}
	}
	return repository.StoredGdprExportArtifact{}, domain.ErrNotFound
}

// MarkExportArtifactDownloaded stamps downloaded_at on an unpurged, unexpired artifact.
func (m *MemoryStore) MarkExportArtifactDownloaded(
	_ context.Context,
	_ repository.DBTX,
	artifactID uuid.UUID,
	userID uuid.UserID,
	downloadedAt time.Time,
) (time.Time, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	art, ok := m.gdprExports[artifactID]
	if !ok || art.UserID != userID || art.PurgedAt != nil || !art.ExpiresAt.After(downloadedAt) {
		return time.Time{}, domain.ErrNotFound
	}
	ts := downloadedAt.UTC()
	art.DownloadedAt = &ts
	m.gdprExports[artifactID] = art
	return ts, nil
}

// PurgeExportArtifactForTest simulates gdpr-sweep wiping payload_enc to NULL
// and stamping purged_at on the export artifact associated with requestID.
func (m *MemoryStore) PurgeExportArtifactForTest(requestID uuid.UUID, purgedAt time.Time) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	for id, art := range m.gdprExports {
		if art.RequestID == requestID {
			ts := purgedAt.UTC()
			art.PayloadEnc = nil
			art.PurgedAt = &ts
			m.gdprExports[id] = art
			return true
		}
	}
	return false
}

// SeedOpenGdprRequestForTest injects a DSR record directly into [MemoryStore]
// for negative/collision testing (such as active ACCESS_EXPORT conflict).
func (m *MemoryStore) SeedOpenGdprRequestForTest(req repository.StoredGdprRequest) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.gdprRequests[req.ID] = cloneStoredGdprRequest(req)
}

// CollectUserAdminExportSnapshot builds a sanitized [repository.UserAdminExportSnapshot]
// from [MemoryStore] mirroring the SQL repository filtering rules.
func (m *MemoryStore) CollectUserAdminExportSnapshot(_ context.Context, _ repository.DBTX, userID uuid.UserID) (repository.UserAdminExportSnapshot, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	var snap repository.UserAdminExportSnapshot

	for _, c := range m.mfaCreds {
		if c.UserID == userID {
			snap.MFAFactors = append(snap.MFAFactors, repository.ExportMFAFactor{
				ID:         c.ID,
				Method:     c.Method,
				VerifiedAt: c.VerifiedAt,
				CreatedAt:  c.CreatedAt.UTC(),
			})
		}
	}
	sortByTimeAscID(snap.MFAFactors, func(x repository.ExportMFAFactor) time.Time { return x.CreatedAt }, func(x repository.ExportMFAFactor) uuid.UUID { return x.ID })

	for _, rc := range m.recovery[userID] {
		if rc.UsedAt == nil {
			snap.RecoveryCodesRemainingCount++
		}
	}

	for _, s := range m.sessions {
		if s.UserID == userID {
			revReason := ""
			if s.RevokedReason != nil {
				revReason = *s.RevokedReason
			}
			snap.Sessions = append(snap.Sessions, repository.ExportSessionRecord{
				ID:             s.ID,
				Scope:          s.Scope,
				IPPrefixEnc:    append([]byte(nil), s.IPPrefixEnc...),
				MFAVerifiedAt:  s.MFAVerifiedAt,
				LastPresenceAt: s.LastPresenceAt.UTC(),
				ExpiresAt:      s.ExpiresAt.UTC(),
				RevokedAt:      s.RevokedAt,
				RevokedReason:  revReason,
				CreatedAt:      s.CreatedAt.UTC(),
			})
		}
	}
	sortByTimeAscID(snap.Sessions, func(x repository.ExportSessionRecord) time.Time { return x.CreatedAt }, func(x repository.ExportSessionRecord) uuid.UUID { return x.ID })

	for _, r := range m.gdprRequests {
		if r.UserID == userID {
			snap.GdprRequests = append(snap.GdprRequests, cloneStoredGdprRequest(r))
		}
	}
	sortByTimeAscID(snap.GdprRequests, func(x repository.StoredGdprRequest) time.Time { return x.RequestedAt }, func(x repository.StoredGdprRequest) uuid.UUID { return x.ID })

	for _, gm := range m.memberships {
		if gm.UserID != userID {
			continue
		}
		grp := m.groups[gm.GroupID]
		snap.GroupMemberships = append(snap.GroupMemberships, repository.ExportGroupMembership{
			MembershipID:        gm.ID,
			GroupID:             gm.GroupID,
			GroupName:           grp.Name,
			GroupStatus:         grp.Status,
			MemberRole:          gm.MemberRole,
			SelectedCharacterID: gm.SelectedCharacterID,
			SelectionLockedAt:   gm.SelectionLockedAt,
			JoinedAt:            gm.JoinedAt.UTC(),
			RemovedAt:           gm.RemovedAt,
		})
	}
	sortByTimeAscID(snap.GroupMemberships, func(x repository.ExportGroupMembership) time.Time { return x.JoinedAt }, func(x repository.ExportGroupMembership) uuid.UUID { return x.MembershipID })

	for _, p := range m.promotions {
		switch {
		case p.RequesterUserID == userID:
			snap.GmPromotions = append(snap.GmPromotions, repository.ExportGmPromotion{
				RequestID:      p.ID,
				Direction:      "OUTGOING",
				Status:         p.Status,
				RequestNoteEnc: append([]byte(nil), p.RequestNoteEnc...),
				DecidedAt:      p.DecidedAt,
				ExpiresAt:      p.ExpiresAt.UTC(),
				CreatedAt:      p.CreatedAt.UTC(),
			})
		case p.TargetGMUserID == userID:
			snap.GmPromotions = append(snap.GmPromotions, repository.ExportGmPromotion{
				RequestID:      p.ID,
				Direction:      "INCOMING_REVIEWED",
				Status:         p.Status,
				DecisionReason: p.DecisionReason,
				DecidedAt:      p.DecidedAt,
				ExpiresAt:      p.ExpiresAt.UTC(),
				CreatedAt:      p.CreatedAt.UTC(),
			})
		}
	}
	sortByTimeAscID(snap.GmPromotions, func(x repository.ExportGmPromotion) time.Time { return x.CreatedAt }, func(x repository.ExportGmPromotion) uuid.UUID { return x.RequestID })

	for _, b := range m.bans {
		if b.UserID == userID {
			snap.UserBans = append(snap.UserBans, domain.UserBan{
				ID:                 b.ID,
				UserID:             b.UserID,
				PriorRole:          b.PriorRole,
				Reason:             b.Reason,
				BannedAt:           b.BannedAt.UTC(),
				RetentionExpiresAt: b.RetentionExpiresAt,
				LiftedAt:           b.LiftedAt,
				LiftReason:         b.LiftReason,
			})
		}
	}
	sortByTimeAscID(snap.UserBans, func(x domain.UserBan) time.Time { return x.BannedAt }, func(x domain.UserBan) uuid.UUID { return x.ID })

	for _, a := range m.audits {
		if a.ActorUserID != nil && *a.ActorUserID == userID {
			occAt, _ := a.ID.Time()
			snap.AuditLogs = append(snap.AuditLogs, repository.ExportAuditRecord{
				ID:             a.ID,
				OccurredAt:     occAt.UTC(),
				Action:         a.Action,
				TargetType:     a.TargetType,
				TargetID:       a.TargetID,
				GroupID:        a.GroupID,
				ServiceVersion: a.ServiceVersion,
				OldState:       a.OldState,
				NewState:       a.NewState,
				Metadata:       a.Metadata,
			})
		}
	}

	return snap, nil
}

func cloneStoredGdprRequest(r repository.StoredGdprRequest) repository.StoredGdprRequest {
	cp := r
	cp.UserStatementEnc = append([]byte(nil), r.UserStatementEnc...)
	if r.LegalHoldBasis != nil {
		b := *r.LegalHoldBasis
		cp.LegalHoldBasis = &b
	}
	if r.ResolvedByAdminID != nil {
		id := *r.ResolvedByAdminID
		cp.ResolvedByAdminID = &id
	}
	if r.ExtendedDueAt != nil {
		ts := r.ExtendedDueAt.UTC()
		cp.ExtendedDueAt = &ts
	}
	if r.ExecuteAfter != nil {
		ts := r.ExecuteAfter.UTC()
		cp.ExecuteAfter = &ts
	}
	if r.CompletedAt != nil {
		ts := r.CompletedAt.UTC()
		cp.CompletedAt = &ts
	}
	cp.RecipientAcknowledgments = append([]domain.GdprRecipientAcknowledgment(nil), r.RecipientAcknowledgments...)
	return cp
}

func sortByTimeAscID[T any](items []T, tsFn func(T) time.Time, idFn func(T) uuid.UUID) {
	sort.Slice(items, func(i, j int) bool {
		t1, t2 := tsFn(items[i]), tsFn(items[j])
		if !t1.Equal(t2) {
			return t1.Before(t2)
		}
		return idFn(items[i]).String() < idFn(items[j]).String()
	})
}

func cloneStoredExportArtifact(a repository.StoredGdprExportArtifact) repository.StoredGdprExportArtifact {
	cp := a
	cp.IncludedContexts = append([]string(nil), a.IncludedContexts...)
	cp.PayloadEnc = append([]byte(nil), a.PayloadEnc...)
	if a.DownloadedAt != nil {
		ts := a.DownloadedAt.UTC()
		cp.DownloadedAt = &ts
	}
	if a.PurgedAt != nil {
		ts := a.PurgedAt.UTC()
		cp.PurgedAt = &ts
	}
	return cp
}
