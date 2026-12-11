// SPDX-License-Identifier: BSD-3-Clause

package service

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/ladrost/princesspink/libs/uuid"
	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
)

// EraAliveCharacterCheck carries the parameters passed to
// [CharacterOwnershipVerifier.VerifyEraAliveOwnedCharacter] when validating a
// Player's single PC seat selection for a campaign Group (Concept §2.2, §2.7,
// §2.8, ADR-0010).
type EraAliveCharacterCheck struct {
	// GroupID identifies the campaign Group the character is entering.
	GroupID uuid.GroupID

	// OwnerUserID identifies the authenticated PLAYER selecting the character.
	OwnerUserID uuid.UserID

	// CharacterID identifies the candidate Character in character-registry.
	CharacterID uuid.CharacterID

	// ReferenceSimDate optionally specifies the Group's planned or active
	// simulated calendar date T_sim (nil only while a LOBBY Group has not yet
	// configured a preview sim_start_date).
	ReferenceSimDate *domain.SimDate

	// CorrelationID propagates request correlation across Phase 2 mTLS gRPC hops.
	CorrelationID uuid.CorrelationID
}

// CharacterEligibilityResult summarizes the authoritative response from
// [CharacterOwnershipVerifier.VerifyEraAliveOwnedCharacter].
type CharacterEligibilityResult struct {
	// DenialCode carries a bounded machine-readable denial code when Eligible
	// is false (such as "NOT_OWNED", "ERA_NOT_ALIVE",
	// "ORIGIN_GROUP_CHILD_FORBIDDEN", or "LIVE_PRIMARY_CONFLICT").
	DenialCode string

	// Eligible is true strictly when owner_user_id == OwnerUserID, the
	// character is not a child conceived/born in GroupID, date_of_birth IS NOT
	// NULL, date_of_birth <= T_sim < date_of_death, and no LIVE_PRIMARY
	// conflict exists in another ACTIVE Group.
	Eligible bool

	// ReplayImmutable indicates that the character's primary life simulation
	// has completed and it enters the Group strictly in REPLAY_IMMUTABLE mode.
	ReplayImmutable bool
}

// UnownedNPCCheck carries the parameters passed to
// [CharacterOwnershipVerifier.VerifyUnownedNpcEligible] when a managing GM
// activates an existing unowned NPC or approves an NPC_OWNERSHIP_CLAIM
// (Concept §2.8.4–§2.8.5, ADR-0010).
type UnownedNPCCheck struct {
	// GroupID identifies the campaign Group activating or claiming the NPC.
	GroupID uuid.GroupID

	// CharacterID identifies the candidate unowned Character in character-registry.
	CharacterID uuid.CharacterID

	// ReferenceSimDate optionally specifies the Group's simulated calendar date T_sim.
	ReferenceSimDate *domain.SimDate

	// ClaimantUserID is non-nil when verifying a Player NPC_OWNERSHIP_CLAIM
	// approval (confirming zero era-alive owned PCs and no pending parental
	// OWNERSHIP_AGREEMENT). Nil for GM ActivateGroupNpc.
	ClaimantUserID *uuid.UserID

	// AllowSameGroupGMNPC mirrors GROUP.simulation_config.npc_ownership_claim.allow_same_group_gm_npc.
	AllowSameGroupGMNPC bool

	// CorrelationID propagates request correlation across Phase 2 mTLS gRPC hops.
	CorrelationID uuid.CorrelationID
}

// NPCEligibilityResult summarizes the authoritative response from
// [CharacterOwnershipVerifier.VerifyUnownedNpcEligible].
type NPCEligibilityResult struct {
	// DenialCode carries a bounded machine-readable denial code when Eligible
	// is false (such as "CHARACTER_IS_OWNED", "ERA_NOT_ALIVE",
	// "PENDING_OWNERSHIP_AGREEMENT", or "LIVE_PRIMARY_CONFLICT").
	DenialCode string

	// Eligible is true strictly when owner_user_id IS NULL, the character is
	// alive at ReferenceSimDate, and no conflicting LIVE_PRIMARY lock or
	// pending parental custody agreement blocks activation or takeover.
	Eligible bool

	// ReplayImmutable indicates that the unowned NPC enters strictly in
	// REPLAY_IMMUTABLE mode.
	ReplayImmutable bool
}

// SealGroupTransfersResult summarizes the outcome of sealing completed
// IN_GROUP CHARACTER_TRANSFER records permanently non-reversible upon Group
// archival (Concept §2.11.3).
type SealGroupTransfersResult struct {
	// SealedTransferCount is the number of COMPLETED IN_GROUP transfers marked
	// is_reversible = false in character-registry.
	SealedTransferCount int32

	// CanceledPendingCount is the number of open PENDING IN_GROUP offers
	// canceled with GROUP_ENDED upon Group archival.
	CanceledPendingCount int32
}

// CharacterOwnershipVerifier is the focused consumer-side interface decoupling
// [GroupService] from Phase 2's character-registry microservice (ADR-0010 §4,
// Concept §2.2, §2.8, §2.11).
//
// In Phase 1, user-admin binds [Phase1CharacterOwnershipVerifierStub]. In
// Phase 2, cmd/user-admin swaps in the real character-registry mTLS gRPC
// client without modifying GroupService business logic.
type CharacterOwnershipVerifier interface {
	// VerifyEraAliveOwnedCharacter confirms that CharacterID is owned by
	// OwnerUserID, is not a child conceived/born in GroupID, is alive during
	// GroupID's simulated time period, and has no LIVE_PRIMARY conflict.
	VerifyEraAliveOwnedCharacter(ctx context.Context, check EraAliveCharacterCheck) (CharacterEligibilityResult, error)

	// VerifyUnownedNpcEligible confirms that CharacterID currently has no owner
	// (owner_user_id IS NULL), is alive during GroupID's simulated time period,
	// and satisfies activation or NPC_OWNERSHIP_CLAIM preconditions.
	VerifyUnownedNpcEligible(ctx context.Context, check UnownedNPCCheck) (NPCEligibilityResult, error)

	// SealGroupTransfersIrreversible notifies character-registry to mark all
	// COMPLETED IN_GROUP transfers for groupID permanently non-reversible and
	// cancel any remaining PENDING offers when groupID transitions to ARCHIVED.
	SealGroupTransfersIrreversible(ctx context.Context, groupID uuid.GroupID, archivedAt time.Time, correlationID uuid.CorrelationID) (SealGroupTransfersResult, error)
}

// Phase1CharacterOwnershipVerifierStub is the documented Phase 1 stub adapter
// implementing [CharacterOwnershipVerifier] until Phase 2 delivers
// services/character-registry (ADR-0010 §4).
//
// The stub validates that all required RFC 9562 UUIDv7 inputs are non-nil,
// emits non-PII structured debug telemetry noting stub execution, and permits
// structurally valid requests while remaining safe and idempotent on
// SealGroupTransfersIrreversible.
type Phase1CharacterOwnershipVerifierStub struct {
	logger *slog.Logger
}

// Compile-time compliance assertion.
var _ CharacterOwnershipVerifier = (*Phase1CharacterOwnershipVerifierStub)(nil)

// NewPhase1CharacterOwnershipVerifierStub constructs a Phase 1 stub adapter
// for [CharacterOwnershipVerifier]. When logger is nil, [slog.Default] is used
// strictly for non-PII debug logs.
func NewPhase1CharacterOwnershipVerifierStub(logger *slog.Logger) *Phase1CharacterOwnershipVerifierStub {
	if logger == nil {
		logger = slog.Default()
	}
	return &Phase1CharacterOwnershipVerifierStub{logger: logger}
}

// VerifyEraAliveOwnedCharacter validates UUIDv7 inputs and returns an eligible
// Phase 1 stub verdict pending Phase 2 character-registry integration.
func (s *Phase1CharacterOwnershipVerifierStub) VerifyEraAliveOwnedCharacter(
	ctx context.Context,
	check EraAliveCharacterCheck,
) (CharacterEligibilityResult, error) {
	if check.GroupID.IsNil() || check.OwnerUserID.IsNil() || check.CharacterID.IsNil() {
		return CharacterEligibilityResult{}, fmt.Errorf("%w: group_id, owner_user_id, and character_id must not be nil", domain.ErrInvalidArgument)
	}
	if check.ReferenceSimDate != nil {
		if err := check.ReferenceSimDate.Validate(); err != nil {
			return CharacterEligibilityResult{}, err
		}
	}
	s.logger.DebugContext(
		ctx,
		"phase1 character-ownership verifier stub permitted era-alive owned character check",
		slog.String("character_uuid", check.CharacterID.String()),
	)
	return CharacterEligibilityResult{
		Eligible:        true,
		ReplayImmutable: false,
	}, nil
}

// VerifyUnownedNpcEligible validates UUIDv7 inputs and returns an eligible
// Phase 1 stub verdict pending Phase 2 character-registry integration.
func (s *Phase1CharacterOwnershipVerifierStub) VerifyUnownedNpcEligible(
	ctx context.Context,
	check UnownedNPCCheck,
) (NPCEligibilityResult, error) {
	if check.GroupID.IsNil() || check.CharacterID.IsNil() {
		return NPCEligibilityResult{}, fmt.Errorf("%w: group_id and character_id must not be nil", domain.ErrInvalidArgument)
	}
	if check.ReferenceSimDate != nil {
		if err := check.ReferenceSimDate.Validate(); err != nil {
			return NPCEligibilityResult{}, err
		}
	}
	if check.ClaimantUserID != nil && check.ClaimantUserID.IsNil() {
		return NPCEligibilityResult{}, fmt.Errorf("%w: claimant_user_id must not be nil when provided", domain.ErrInvalidArgument)
	}
	s.logger.DebugContext(
		ctx,
		"phase1 character-ownership verifier stub permitted unowned npc check",
		slog.String("character_uuid", check.CharacterID.String()),
	)
	return NPCEligibilityResult{
		Eligible:        true,
		ReplayImmutable: false,
	}, nil
}

// SealGroupTransfersIrreversible validates groupID and returns a zero-count
// idempotent Phase 1 stub verdict pending Phase 2 character-registry integration.
func (s *Phase1CharacterOwnershipVerifierStub) SealGroupTransfersIrreversible(
	ctx context.Context,
	groupID uuid.GroupID,
	archivedAt time.Time,
	_ uuid.CorrelationID,
) (SealGroupTransfersResult, error) {
	if groupID.IsNil() {
		return SealGroupTransfersResult{}, fmt.Errorf("%w: group_id must not be nil", domain.ErrInvalidArgument)
	}
	if archivedAt.IsZero() {
		return SealGroupTransfersResult{}, fmt.Errorf("%w: archived_at must not be zero", domain.ErrInvalidArgument)
	}
	s.logger.DebugContext(
		ctx,
		"phase1 character-ownership verifier stub acknowledged group transfer archival seal",
		slog.String("group_id", groupID.String()),
	)
	return SealGroupTransfersResult{}, nil
}
