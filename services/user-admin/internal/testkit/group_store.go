// SPDX-License-Identifier: BSD-3-Clause

package testkit

import (
	"bytes"
	"context"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/ladrost/princesspink/libs/uuid"
	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
	"github.com/ladrost/princesspink/services/user-admin/internal/repository"
	"github.com/ladrost/princesspink/services/user-admin/internal/service"
)

type storedGroupInvitation struct {
	inv       domain.GroupInvitation
	tokenHash []byte
}

// Compile-time assertions that MemoryStore satisfies GroupStore and GroupGovernanceStore.
var (
	_ service.GroupGovernanceStore = (*MemoryStore)(nil)
	_ service.GroupStore           = (*MemoryStore)(nil)
)

// CreateGroup inserts a campaign Group into the in-memory store.
func (m *MemoryStore) CreateGroup(_ context.Context, _ repository.DBTX, group domain.Group) (domain.Group, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, exists := m.groups[group.ID]; exists {
		return domain.Group{}, domain.ErrConflict
	}
	cp := cloneGroup(group)
	m.groups[group.ID] = cp
	return cloneGroup(cp), nil
}

// GetGroupByID retrieves a Group by ID.
func (m *MemoryStore) GetGroupByID(_ context.Context, _ repository.DBTX, groupID uuid.GroupID) (domain.Group, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	g, ok := m.groups[groupID]
	if !ok {
		return domain.Group{}, domain.ErrNotFound
	}
	return cloneGroup(g), nil
}

// GetGroupByIDForUpdate retrieves a Group by ID.
func (m *MemoryStore) GetGroupByIDForUpdate(ctx context.Context, db repository.DBTX, groupID uuid.GroupID) (domain.Group, error) {
	return m.GetGroupByID(ctx, db, groupID)
}

// ListGroupsForUser returns cursor-paginated Groups owned or joined by userID ordered newest UUIDv7 first.
func (m *MemoryStore) ListGroupsForUser(
	_ context.Context,
	_ repository.DBTX,
	userID uuid.UserID,
	statusFilter *domain.GroupStatus,
	cursor *uuid.GroupID,
	pageSize int,
) ([]domain.Group, *uuid.GroupID, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if pageSize < 1 {
		pageSize = 25
	}
	if pageSize > 100 {
		pageSize = 100
	}

	matched := make([]domain.Group, 0)
	for _, g := range m.groups {
		if statusFilter != nil && g.Status != *statusFilter {
			continue
		}
		if cursor != nil && g.ID.String() >= cursor.String() {
			continue
		}
		isMember := g.GameMasterID == userID
		if !isMember {
			for _, mem := range m.memberships {
				if mem.GroupID == g.ID && mem.UserID == userID && mem.RemovedAt == nil {
					isMember = true
					break
				}
			}
		}
		if isMember {
			matched = append(matched, cloneGroup(g))
		}
	}

	sort.Slice(matched, func(i, j int) bool {
		return matched[i].ID.String() > matched[j].ID.String()
	})

	hasMore := len(matched) > pageSize
	if hasMore {
		matched = matched[:pageSize]
	}
	var nextCursor *uuid.GroupID
	if hasMore && len(matched) > 0 {
		last := matched[len(matched)-1].ID
		nextCursor = &last
	}
	return matched, nextCursor, hasMore, nil
}

// UpdateGroupConfig updates mutable fields on a LOBBY or ACTIVE Group.
func (m *MemoryStore) UpdateGroupConfig(
	_ context.Context,
	_ repository.DBTX,
	groupID uuid.GroupID,
	name string,
	simStartDate *domain.SimDate,
	cfg domain.SimulationConfig,
	now time.Time,
) (repository.GroupTransition, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	g, ok := m.groups[groupID]
	if !ok {
		return repository.GroupTransition{}, domain.ErrNotFound
	}
	if g.Status != domain.GroupStatusLobby && g.Status != domain.GroupStatusActive {
		return repository.GroupTransition{}, fmt.Errorf("%w: group status is %s", domain.ErrInvalidTransition, g.Status)
	}
	oldState := groupAuditState(g)
	g.Name = name
	g.SimStartDate = cloneSimDate(simStartDate)
	g.SimulationConfig = cfg.Clone()
	g.UpdatedAt = now.UTC()
	m.groups[groupID] = g
	return repository.GroupTransition{
		Group: cloneGroup(g),
		Old:   oldState,
		New:   groupAuditState(g),
	}, nil
}

// StartGroup transitions LOBBY -> ACTIVE with simStartDate.
func (m *MemoryStore) StartGroup(
	_ context.Context,
	_ repository.DBTX,
	groupID uuid.GroupID,
	simStartDate domain.SimDate,
	now time.Time,
) (repository.GroupTransition, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	g, ok := m.groups[groupID]
	if !ok {
		return repository.GroupTransition{}, domain.ErrNotFound
	}
	if g.Status != domain.GroupStatusLobby {
		return repository.GroupTransition{}, fmt.Errorf("%w: group status is %s", domain.ErrInvalidTransition, g.Status)
	}
	oldState := groupAuditState(g)
	d := simStartDate
	g.Status = domain.GroupStatusActive
	g.SimStartDate = &d
	g.UpdatedAt = now.UTC()
	m.groups[groupID] = g
	return repository.GroupTransition{
		Group: cloneGroup(g),
		Old:   oldState,
		New:   groupAuditState(g),
	}, nil
}

// ArchiveGroup transitions LOBBY or ACTIVE -> ARCHIVED.
func (m *MemoryStore) ArchiveGroup(
	_ context.Context,
	_ repository.DBTX,
	groupID uuid.GroupID,
	now time.Time,
) (repository.GroupTransition, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	g, ok := m.groups[groupID]
	if !ok {
		return repository.GroupTransition{}, domain.ErrNotFound
	}
	if g.Status != domain.GroupStatusLobby && g.Status != domain.GroupStatusActive {
		return repository.GroupTransition{}, fmt.Errorf("%w: group status is %s", domain.ErrInvalidTransition, g.Status)
	}
	oldState := groupAuditState(g)
	g.Status = domain.GroupStatusArchived
	if g.SimStartDate == nil {
		fallback := domain.SimDateFromTime(now.UTC())
		g.SimStartDate = &fallback
	}
	g.UpdatedAt = now.UTC()
	m.groups[groupID] = g
	return repository.GroupTransition{
		Group: cloneGroup(g),
		Old:   oldState,
		New:   groupAuditState(g),
	}, nil
}

// PauseActiveGroupsForGM transitions all ACTIVE Groups owned by gmUserID to PAUSED_NO_GM.
func (m *MemoryStore) PauseActiveGroupsForGM(
	_ context.Context,
	_ repository.DBTX,
	gmUserID uuid.UserID,
	now time.Time,
) ([]repository.GroupTransition, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]repository.GroupTransition, 0)
	for id, g := range m.groups {
		if g.GameMasterID == gmUserID && g.Status == domain.GroupStatusActive {
			oldState := groupAuditState(g)
			g.Status = domain.GroupStatusPausedNoGM
			g.UpdatedAt = now.UTC()
			m.groups[id] = g
			out = append(out, repository.GroupTransition{
				Group: cloneGroup(g),
				Old:   oldState,
				New:   groupAuditState(g),
			})
		}
	}
	return out, nil
}

// ReassignPausedGroupGM transitions a PAUSED_NO_GM Group to ACTIVE under newGMUserID.
func (m *MemoryStore) ReassignPausedGroupGM(
	_ context.Context,
	_ repository.DBTX,
	groupID uuid.GroupID,
	newGMUserID uuid.UserID,
	now time.Time,
) (repository.GroupTransition, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	g, ok := m.groups[groupID]
	if !ok {
		return repository.GroupTransition{}, domain.ErrNotFound
	}
	if g.Status != domain.GroupStatusPausedNoGM {
		return repository.GroupTransition{}, fmt.Errorf("%w: group status is %s", domain.ErrInvalidTransition, g.Status)
	}
	oldState := groupAuditState(g)
	oldGMID := g.GameMasterID
	g.GameMasterID = newGMUserID
	g.Status = domain.GroupStatusActive
	g.UpdatedAt = now.UTC()
	m.groups[groupID] = g

	ts := now.UTC()
	if oldGMID != newGMUserID {
		for id, mem := range m.memberships {
			if mem.GroupID == groupID && mem.UserID == oldGMID && mem.MemberRole == domain.GroupMemberRoleGameMaster && mem.RemovedAt == nil {
				mem.RemovedAt = &ts
				m.memberships[id] = mem
			}
		}
	}
	promoted := false
	for id, mem := range m.memberships {
		if mem.GroupID == groupID && mem.UserID == newGMUserID && mem.RemovedAt == nil {
			mem.MemberRole = domain.GroupMemberRoleGameMaster
			mem.SelectedCharacterID = nil
			mem.SelectionLockedAt = nil
			m.memberships[id] = mem
			promoted = true
			break
		}
	}
	if !promoted {
		memID, err := uuid.NewV7()
		if err != nil {
			return repository.GroupTransition{}, err
		}
		m.memberships[memID] = domain.GroupMembership{
			ID:         memID,
			GroupID:    groupID,
			UserID:     newGMUserID,
			MemberRole: domain.GroupMemberRoleGameMaster,
			JoinedAt:   ts,
		}
	}

	return repository.GroupTransition{
		Group: cloneGroup(g),
		Old:   oldState,
		New:   groupAuditState(g),
	}, nil
}

// ArchivePausedGroup transitions a PAUSED_NO_GM Group into terminal ARCHIVED status.
func (m *MemoryStore) ArchivePausedGroup(
	_ context.Context,
	_ repository.DBTX,
	groupID uuid.GroupID,
	now time.Time,
) (repository.GroupTransition, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	g, ok := m.groups[groupID]
	if !ok {
		return repository.GroupTransition{}, domain.ErrNotFound
	}
	if g.Status != domain.GroupStatusPausedNoGM {
		return repository.GroupTransition{}, fmt.Errorf("%w: group status is %s", domain.ErrInvalidTransition, g.Status)
	}
	oldState := groupAuditState(g)
	g.Status = domain.GroupStatusArchived
	g.UpdatedAt = now.UTC()
	m.groups[groupID] = g

	for id, rec := range m.invitations {
		if rec.inv.GroupID == groupID && rec.inv.Status == domain.InvitationStatusPending {
			rec.inv.Status = domain.InvitationStatusRevoked
			m.invitations[id] = rec
		}
	}

	return repository.GroupTransition{
		Group: cloneGroup(g),
		Old:   oldState,
		New:   groupAuditState(g),
	}, nil
}

// CountActiveGroups counts ACTIVE Groups in the in-memory store.
func (m *MemoryStore) CountActiveGroups(_ context.Context, _ repository.DBTX) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var count int64
	for _, g := range m.groups {
		if g.Status == domain.GroupStatusActive {
			count++
		}
	}
	return count, nil
}

// CreateMembership inserts an active GroupMembership enforcing role trigger and partial unique indexes.
func (m *MemoryStore) CreateMembership(_ context.Context, _ repository.DBTX, mem domain.GroupMembership) (domain.GroupMembership, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if u, ok := m.users[mem.UserID]; ok {
		if u.Role == domain.RoleSystemAdmin {
			return domain.GroupMembership{}, domain.ErrSystemAdminRoleImmutable
		}
		if !u.Role.CanJoinGroups() {
			return domain.GroupMembership{}, domain.ErrInvalidArgument
		}
	}
	if mem.RemovedAt == nil {
		for _, existing := range m.memberships {
			if existing.GroupID == mem.GroupID && existing.RemovedAt == nil {
				if existing.UserID == mem.UserID {
					return domain.GroupMembership{}, domain.ErrConflict
				}
				if mem.SelectedCharacterID != nil && existing.SelectedCharacterID != nil && *existing.SelectedCharacterID == *mem.SelectedCharacterID {
					return domain.GroupMembership{}, domain.ErrConflict
				}
			}
		}
	}
	cp := cloneMembership(mem)
	m.memberships[mem.ID] = cp
	return cloneMembership(cp), nil
}

// GetActiveMembership returns the active membership for (groupID, userID).
func (m *MemoryStore) GetActiveMembership(_ context.Context, _ repository.DBTX, groupID uuid.GroupID, userID uuid.UserID) (domain.GroupMembership, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, mem := range m.memberships {
		if mem.GroupID == groupID && mem.UserID == userID && mem.RemovedAt == nil {
			return cloneMembership(mem), nil
		}
	}
	return domain.GroupMembership{}, domain.ErrNotFound
}

// GetActiveMembershipForUpdate returns the active membership for (groupID, userID).
func (m *MemoryStore) GetActiveMembershipForUpdate(ctx context.Context, db repository.DBTX, groupID uuid.GroupID, userID uuid.UserID) (domain.GroupMembership, error) {
	return m.GetActiveMembership(ctx, db, groupID, userID)
}

// ListActiveMembers returns cursor-paginated active memberships ordered by membership ID ascending.
func (m *MemoryStore) ListActiveMembers(
	_ context.Context,
	_ repository.DBTX,
	groupID uuid.GroupID,
	cursor *uuid.UUID,
	pageSize int,
) ([]domain.GroupMembership, *uuid.UUID, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if pageSize < 1 {
		pageSize = 50
	}
	if pageSize > 100 {
		pageSize = 100
	}
	matched := make([]domain.GroupMembership, 0)
	for _, mem := range m.memberships {
		if mem.GroupID == groupID && mem.RemovedAt == nil {
			if cursor != nil && mem.ID.String() <= cursor.String() {
				continue
			}
			matched = append(matched, cloneMembership(mem))
		}
	}
	sort.Slice(matched, func(i, j int) bool {
		return matched[i].ID.String() < matched[j].ID.String()
	})
	hasMore := len(matched) > pageSize
	if hasMore {
		matched = matched[:pageSize]
	}
	var nextCursor *uuid.UUID
	if hasMore && len(matched) > 0 {
		last := matched[len(matched)-1].ID
		nextCursor = &last
	}
	return matched, nextCursor, hasMore, nil
}

// ListAllActiveMembersForUpdate returns all active memberships in groupID ordered by ID ascending.
func (m *MemoryStore) ListAllActiveMembersForUpdate(_ context.Context, _ repository.DBTX, groupID uuid.GroupID) ([]domain.GroupMembership, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	matched := make([]domain.GroupMembership, 0)
	for _, mem := range m.memberships {
		if mem.GroupID == groupID && mem.RemovedAt == nil {
			matched = append(matched, cloneMembership(mem))
		}
	}
	sort.Slice(matched, func(i, j int) bool {
		return matched[i].ID.String() < matched[j].ID.String()
	})
	return matched, nil
}

// SelectCharacter binds charID to userID's active PLAYER membership enforcing unique character seat per Group.
func (m *MemoryStore) SelectCharacter(
	_ context.Context,
	_ repository.DBTX,
	groupID uuid.GroupID,
	userID uuid.UserID,
	charID uuid.CharacterID,
	lockSelection bool,
	now time.Time,
) (repository.MembershipTransition, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	var targetID uuid.UUID
	var found bool
	for id, mem := range m.memberships {
		if mem.GroupID != groupID || mem.RemovedAt != nil {
			continue
		}
		if mem.UserID == userID {
			targetID = id
			found = true
		} else if mem.SelectedCharacterID != nil && *mem.SelectedCharacterID == charID {
			return repository.MembershipTransition{}, domain.ErrConflict
		}
	}
	if !found {
		return repository.MembershipTransition{}, domain.ErrPermissionDenied
	}
	mem := m.memberships[targetID]
	if mem.MemberRole != domain.GroupMemberRolePlayer {
		return repository.MembershipTransition{}, domain.ErrPermissionDenied
	}
	if mem.SelectionLockedAt != nil {
		return repository.MembershipTransition{}, domain.ErrFailedPrecondition
	}
	oldState := membershipAuditState(mem)
	cid := charID
	mem.SelectedCharacterID = &cid
	if lockSelection {
		ts := now.UTC()
		mem.SelectionLockedAt = &ts
	}
	m.memberships[targetID] = mem
	return repository.MembershipTransition{
		Membership: cloneMembership(mem),
		Old:        oldState,
		New:        membershipAuditState(mem),
	}, nil
}

// LockPlayerCharacterSelections stamps selection_locked_at on all selected active PLAYER seats.
func (m *MemoryStore) LockPlayerCharacterSelections(_ context.Context, _ repository.DBTX, groupID uuid.GroupID, lockedAt time.Time) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var count int64
	ts := lockedAt.UTC()
	for id, mem := range m.memberships {
		if mem.GroupID == groupID && mem.MemberRole == domain.GroupMemberRolePlayer && mem.RemovedAt == nil && mem.SelectedCharacterID != nil {
			if mem.SelectionLockedAt == nil {
				tCopy := ts
				mem.SelectionLockedAt = &tCopy
				m.memberships[id] = mem
			}
			count++
		}
	}
	return count, nil
}

// RemoveMembership soft-removes an active membership row.
func (m *MemoryStore) RemoveMembership(
	_ context.Context,
	_ repository.DBTX,
	groupID uuid.GroupID,
	userID uuid.UserID,
	removedAt time.Time,
) (repository.MembershipTransition, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for id, mem := range m.memberships {
		if mem.GroupID == groupID && mem.UserID == userID && mem.RemovedAt == nil {
			oldState := membershipAuditState(mem)
			ts := removedAt.UTC()
			mem.RemovedAt = &ts
			m.memberships[id] = mem
			return repository.MembershipTransition{
				Membership: cloneMembership(mem),
				Old:        oldState,
				New:        membershipAuditState(mem),
			}, nil
		}
	}
	return repository.MembershipTransition{}, domain.ErrNotFound
}

// TransferCharacterSeat atomically hands off charID from fromUserID to toUserID inside groupID.
func (m *MemoryStore) TransferCharacterSeat(
	_ context.Context,
	_ repository.DBTX,
	groupID uuid.GroupID,
	charID uuid.CharacterID,
	fromUserID uuid.UserID,
	toUserID uuid.UserID,
	isActiveGroup bool,
	now time.Time,
) ([]repository.MembershipTransition, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	var fromID, toID uuid.UUID
	var hasFrom, hasTo bool
	for id, mem := range m.memberships {
		if mem.GroupID != groupID || mem.RemovedAt != nil {
			continue
		}
		if mem.SelectedCharacterID != nil && *mem.SelectedCharacterID == charID && mem.UserID != fromUserID {
			return nil, domain.ErrConflict
		}
		if mem.UserID == fromUserID {
			fromID = id
			hasFrom = true
		}
		if mem.UserID == toUserID {
			toID = id
			hasTo = true
		}
	}
	if !hasFrom {
		return nil, nil
	}
	fromMem := m.memberships[fromID]
	if fromMem.SelectedCharacterID == nil || *fromMem.SelectedCharacterID != charID {
		return nil, nil
	}
	if isActiveGroup {
		if !hasTo || m.memberships[toID].MemberRole != domain.GroupMemberRolePlayer {
			return nil, domain.ErrFailedPrecondition
		}
		if m.memberships[toID].SelectedCharacterID != nil {
			return nil, domain.ErrConflict
		}
	}

	oldFrom := membershipAuditState(fromMem)
	fromMem.SelectedCharacterID = nil
	fromMem.SelectionLockedAt = nil
	m.memberships[fromID] = fromMem
	transitions := []repository.MembershipTransition{{
		Membership: cloneMembership(fromMem),
		Old:        oldFrom,
		New:        membershipAuditState(fromMem),
	}}

	if hasTo {
		toMem := m.memberships[toID]
		if toMem.MemberRole == domain.GroupMemberRolePlayer && toMem.SelectedCharacterID == nil {
			oldTo := membershipAuditState(toMem)
			cid := charID
			toMem.SelectedCharacterID = &cid
			if isActiveGroup {
				ts := now.UTC()
				toMem.SelectionLockedAt = &ts
			} else {
				toMem.SelectionLockedAt = nil
			}
			m.memberships[toID] = toMem
			transitions = append(transitions, repository.MembershipTransition{
				Membership: cloneMembership(toMem),
				Old:        oldTo,
				New:        membershipAuditState(toMem),
			})
		}
	}
	return transitions, nil
}

// CreateInvitation inserts a SHA-384-hashed invitation into the in-memory store.
func (m *MemoryStore) CreateInvitation(
	_ context.Context,
	_ repository.DBTX,
	inv domain.GroupInvitation,
	tokenHash []byte,
) (domain.GroupInvitation, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(tokenHash) != 48 {
		return domain.GroupInvitation{}, domain.ErrInvalidArgument
	}
	for _, rec := range m.invitations {
		if bytes.Equal(rec.tokenHash, tokenHash) {
			return domain.GroupInvitation{}, domain.ErrConflict
		}
	}
	cp := cloneInvitation(inv)
	m.invitations[inv.ID] = storedGroupInvitation{
		inv:       cp,
		tokenHash: append([]byte(nil), tokenHash...),
	}
	return cloneInvitation(cp), nil
}

// ConsumeInvitationByTokenHash atomically validates and accepts a PENDING invitation.
func (m *MemoryStore) ConsumeInvitationByTokenHash(
	_ context.Context,
	_ repository.DBTX,
	tokenHash []byte,
	acceptingUserID uuid.UserID,
	now time.Time,
) (domain.GroupInvitation, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for id, rec := range m.invitations {
		if !bytes.Equal(rec.tokenHash, tokenHash) {
			continue
		}
		if rec.inv.Status != domain.InvitationStatusPending {
			return domain.GroupInvitation{}, domain.ErrFailedPrecondition
		}
		if !rec.inv.ExpiresAt.After(now.UTC()) {
			return domain.GroupInvitation{}, domain.ErrFailedPrecondition
		}
		if rec.inv.InviteeUserID != nil && *rec.inv.InviteeUserID != acceptingUserID {
			return domain.GroupInvitation{}, domain.ErrPermissionDenied
		}
		rec.inv.Status = domain.InvitationStatusAccepted
		if rec.inv.InviteeUserID == nil {
			uid := acceptingUserID
			rec.inv.InviteeUserID = &uid
		}
		m.invitations[id] = rec
		return cloneInvitation(rec.inv), nil
	}
	return domain.GroupInvitation{}, domain.ErrNotFound
}

// RevokePendingInvitationsForGroup marks all PENDING invitations in groupID REVOKED.
func (m *MemoryStore) RevokePendingInvitationsForGroup(_ context.Context, _ repository.DBTX, groupID uuid.GroupID) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var count int64
	for id, rec := range m.invitations {
		if rec.inv.GroupID == groupID && rec.inv.Status == domain.InvitationStatusPending {
			rec.inv.Status = domain.InvitationStatusRevoked
			m.invitations[id] = rec
			count++
		}
	}
	return count, nil
}

// CancelPendingInvitationsForUser revokes PENDING invitations sent by or to userID.
func (m *MemoryStore) CancelPendingInvitationsForUser(_ context.Context, _ repository.DBTX, userID uuid.UserID) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var count int64
	for id, rec := range m.invitations {
		if rec.inv.Status != domain.InvitationStatusPending {
			continue
		}
		if rec.inv.InvitedByUserID == userID || (rec.inv.InviteeUserID != nil && *rec.inv.InviteeUserID == userID) {
			rec.inv.Status = domain.InvitationStatusRevoked
			m.invitations[id] = rec
			count++
		}
	}
	return count, nil
}

// ExpireStalePendingInvitations transitions up to limit expired PENDING invitations to EXPIRED.
func (m *MemoryStore) ExpireStalePendingInvitations(_ context.Context, _ repository.DBTX, now time.Time, limit int) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	ts := now.UTC()
	var count int64
	for id, rec := range m.invitations {
		if int(count) >= limit {
			break
		}
		if rec.inv.Status == domain.InvitationStatusPending && !rec.inv.ExpiresAt.After(ts) {
			rec.inv.Status = domain.InvitationStatusExpired
			m.invitations[id] = rec
			count++
		}
	}
	return count, nil
}

// SealCall records a single invocation of [FakeCharacterVerifier.SealGroupTransfersIrreversible].
type SealCall struct {
	// GroupID is the archived Group UUIDv7.
	GroupID uuid.GroupID

	// ArchivedAt is the archival UTC timestamp.
	ArchivedAt time.Time

	// CorrelationID is the propagated correlation UUIDv7.
	CorrelationID uuid.CorrelationID
}

// FakeCharacterVerifier is a concurrency-safe [service.CharacterOwnershipVerifier]
// test double that delegates to [service.Phase1CharacterOwnershipVerifierStub]
// by default while allowing tests to inject eligibility denials, transport
// errors, and assert archival seal invocations.
type FakeCharacterVerifier struct {
	mu       sync.Mutex
	delegate *service.Phase1CharacterOwnershipVerifierStub

	// VerifyOwnedFn optionally overrides VerifyEraAliveOwnedCharacter behavior.
	VerifyOwnedFn func(ctx context.Context, check service.EraAliveCharacterCheck) (service.CharacterEligibilityResult, error)

	// VerifyNPCFn optionally overrides VerifyUnownedNpcEligible behavior.
	VerifyNPCFn func(ctx context.Context, check service.UnownedNPCCheck) (service.NPCEligibilityResult, error)

	// SealFn optionally overrides SealGroupTransfersIrreversible behavior.
	SealFn func(ctx context.Context, groupID uuid.GroupID, archivedAt time.Time, corrID uuid.CorrelationID) (service.SealGroupTransfersResult, error)

	sealCalls []SealCall
}

// Compile-time compliance assertion.
var _ service.CharacterOwnershipVerifier = (*FakeCharacterVerifier)(nil)

// newFakeCharacterVerifier constructs a [FakeCharacterVerifier] backed by the
// Phase 1 stub adapter.
func newFakeCharacterVerifier() *FakeCharacterVerifier {
	return &FakeCharacterVerifier{
		delegate: service.NewPhase1CharacterOwnershipVerifierStub(nil),
	}
}

// VerifyEraAliveOwnedCharacter delegates to VerifyOwnedFn when set, or to the Phase 1 stub.
func (f *FakeCharacterVerifier) VerifyEraAliveOwnedCharacter(ctx context.Context, check service.EraAliveCharacterCheck) (service.CharacterEligibilityResult, error) {
	f.mu.Lock()
	fn := f.VerifyOwnedFn
	f.mu.Unlock()
	if fn != nil {
		return fn(ctx, check)
	}
	return f.delegate.VerifyEraAliveOwnedCharacter(ctx, check)
}

// VerifyUnownedNpcEligible delegates to VerifyNPCFn when set, or to the Phase 1 stub.
func (f *FakeCharacterVerifier) VerifyUnownedNpcEligible(ctx context.Context, check service.UnownedNPCCheck) (service.NPCEligibilityResult, error) {
	f.mu.Lock()
	fn := f.VerifyNPCFn
	f.mu.Unlock()
	if fn != nil {
		return fn(ctx, check)
	}
	return f.delegate.VerifyUnownedNpcEligible(ctx, check)
}

// SealGroupTransfersIrreversible records the invocation and delegates to SealFn or the Phase 1 stub.
func (f *FakeCharacterVerifier) SealGroupTransfersIrreversible(
	ctx context.Context,
	groupID uuid.GroupID,
	archivedAt time.Time,
	correlationID uuid.CorrelationID,
) (service.SealGroupTransfersResult, error) {
	f.mu.Lock()
	f.sealCalls = append(f.sealCalls, SealCall{
		GroupID:       groupID,
		ArchivedAt:    archivedAt,
		CorrelationID: correlationID,
	})
	fn := f.SealFn
	f.mu.Unlock()
	if fn != nil {
		return fn(ctx, groupID, archivedAt, correlationID)
	}
	return f.delegate.SealGroupTransfersIrreversible(ctx, groupID, archivedAt, correlationID)
}

// SealCalls returns a snapshot of recorded SealGroupTransfersIrreversible calls.
func (f *FakeCharacterVerifier) SealCalls() []SealCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]SealCall(nil), f.sealCalls...)
}

func cloneSimDate(d *domain.SimDate) *domain.SimDate {
	if d == nil {
		return nil
	}
	cp := *d
	return &cp
}

func cloneGroup(g domain.Group) domain.Group {
	g.SimStartDate = cloneSimDate(g.SimStartDate)
	g.SimulationConfig = g.SimulationConfig.Clone()
	return g
}

func cloneMembership(m domain.GroupMembership) domain.GroupMembership {
	if m.SelectedCharacterID != nil {
		cid := *m.SelectedCharacterID
		m.SelectedCharacterID = &cid
	}
	if m.SelectionLockedAt != nil {
		t := *m.SelectionLockedAt
		m.SelectionLockedAt = &t
	}
	if m.RemovedAt != nil {
		t := *m.RemovedAt
		m.RemovedAt = &t
	}
	return m
}

func cloneInvitation(inv domain.GroupInvitation) domain.GroupInvitation {
	if inv.InviteeUserID != nil {
		uid := *inv.InviteeUserID
		inv.InviteeUserID = &uid
	}
	return inv
}

func groupAuditState(g domain.Group) repository.GroupAuditState {
	return repository.GroupAuditState{
		GroupID:      g.ID,
		GameMasterID: g.GameMasterID,
		Status:       g.Status,
		SimStartDate: cloneSimDate(g.SimStartDate),
	}
}

func membershipAuditState(m domain.GroupMembership) repository.MembershipAuditState {
	cp := cloneMembership(m)
	return repository.MembershipAuditState{
		MembershipID:        cp.ID,
		GroupID:             cp.GroupID,
		UserID:              cp.UserID,
		MemberRole:          cp.MemberRole,
		SelectedCharacterID: cp.SelectedCharacterID,
		SelectionLockedAt:   cp.SelectionLockedAt,
		RemovedAt:           cp.RemovedAt,
	}
}
