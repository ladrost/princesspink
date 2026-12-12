// SPDX-License-Identifier: BSD-3-Clause

package service

import (
	"context"
	"fmt"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/ladrost/princesspink/libs/logging"
	commonv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/common/v1"
	"github.com/ladrost/princesspink/libs/telemetry"
	"github.com/ladrost/princesspink/libs/uuid"
	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
	"github.com/ladrost/princesspink/services/user-admin/internal/repository"
)

const (
	// Identifies services/user-admin in EventEnvelope metadata.
	producerServiceName = "user-admin"

	// Identifies the v1 Protobuf event contract schema.
	eventSchemaVersionV1 = "v1"

	// SubjectSystemBootstrapCompleted is emitted once when initial SYSTEM_ADMIN bootstrap seals user_admin.system_state (ADR-0017).
	SubjectSystemBootstrapCompleted = "system.bootstrap.completed"

	// SubjectUserRegistered is the USERS_GOVERNANCE subject emitted on public SignUp.
	SubjectUserRegistered = "user.registered"

	// SubjectUserProfileRectified is the USERS_GOVERNANCE subject emitted on profile/email rectification.
	SubjectUserProfileRectified = "user.profile.rectified"

	// SubjectUserSessionPrewarming is the Eco Modus pre-warm subject emitted when a user enters MFA (ADR-0018).
	SubjectUserSessionPrewarming = "user.session.prewarming"

	// SubjectUserSessionStarted is the Eco Modus active-presence subject emitted on FULL session creation/extension (ADR-0018).
	SubjectUserSessionStarted = "user.session.started"

	// SubjectUserSessionEnded is the Eco Modus subject emitted when a FULL session terminates (ADR-0018).
	SubjectUserSessionEnded = "user.session.ended"

	// SubjectUserSessionRevoked is the security revocation subject consumed by edge gateways and WebSocket servers (ADR-0010, ADR-0022).
	SubjectUserSessionRevoked = "user.session.revoked"

	// SubjectUserRoleUpdated is emitted whenever a user transitions between PLAYER and GAME_MASTER (ADR-0010).
	SubjectUserRoleUpdated = "user.role.updated"

	// SubjectUserGmPromotionRequested is emitted when an active PLAYER submits a peer GM promotion request (ADR-0010).
	SubjectUserGmPromotionRequested = "user.gm_promotion.requested"

	// SubjectUserGmPromotionApproved is emitted when the addressed GAME_MASTER approves a peer GM promotion request (ADR-0010).
	SubjectUserGmPromotionApproved = "user.gm_promotion.approved"

	// SubjectUserGmPromotionRejected is emitted when the addressed GAME_MASTER rejects a peer GM promotion request (ADR-0010).
	SubjectUserGmPromotionRejected = "user.gm_promotion.rejected"

	// SubjectUserGmPromotionCanceled is emitted when a pending peer GM promotion request is canceled (ADR-0010).
	SubjectUserGmPromotionCanceled = "user.gm_promotion.cancelled"

	// SubjectUserGmPromotionExpired is emitted when a pending peer GM promotion request passes its review deadline (ADR-0010).
	SubjectUserGmPromotionExpired = "user.gm_promotion.expired"

	// SubjectUserGmInitialNominated is emitted when SYSTEM_ADMIN nominates the first GAME_MASTER at active_gm_count == 0 (ADR-0010, ADR-0017).
	SubjectUserGmInitialNominated = "user.gm.initial_nominated"

	// SubjectUserGmRoleRevoked is emitted when SYSTEM_ADMIN removes the GAME_MASTER role from a user (ADR-0010, ADR-0019).
	SubjectUserGmRoleRevoked = "user.gm_role.revoked"

	// SubjectUserBanned is emitted when SYSTEM_ADMIN bans a PLAYER, GAME_MASTER, or SCIENTIST account (ADR-0010).
	SubjectUserBanned = "user.banned"

	// SubjectUserUnbanned is emitted when SYSTEM_ADMIN lifts an active user ban (ADR-0010).
	SubjectUserUnbanned = "user.unbanned"

	// SubjectEcoConfigUpdated is emitted whenever SYSTEM_ADMIN updates Eco Modus profile, cooldowns, or tier pins (ADR-0018).
	SubjectEcoConfigUpdated = "eco.config.updated"

	// SubjectGroupCreated is emitted when a GAME_MASTER creates a campaign Group in LOBBY.
	SubjectGroupCreated = "group.created"

	// SubjectGroupStarted is emitted when a GAME_MASTER starts a Group (consumed by sim-clock).
	SubjectGroupStarted = "group.started"

	// SubjectGroupPausedNoGM is emitted when an ACTIVE Group pauses into PAUSED_NO_GM after its managing GM is revoked or banned (ADR-0010).
	SubjectGroupPausedNoGM = "group.paused_no_gm"

	// SubjectGroupGMReassigned is emitted when SYSTEM_ADMIN reassigns a PAUSED_NO_GM Group to another active GAME_MASTER (ADR-0010).
	SubjectGroupGMReassigned = "group.gm_reassigned"

	// SubjectGroupArchived is emitted when a Group transitions permanently into ARCHIVED.
	SubjectGroupArchived = "group.archived"

	// SubjectGroupConfigUpdated is emitted when a managing GAME_MASTER updates Group config.
	SubjectGroupConfigUpdated = "group.config.updated"

	// SubjectGroupMemberJoined is emitted when a PLAYER accepts a Group invitation.
	SubjectGroupMemberJoined = "group.member.joined"

	// SubjectGroupMemberRemoved is emitted when a member leaves or is removed from a Group.
	SubjectGroupMemberRemoved = "group.member.removed"

	// SubjectGroupCharacterSelected is emitted when a Player selects or receives a Group PC seat.
	SubjectGroupCharacterSelected = "group.character.selected"

	// SubjectGroupNPCActivated is emitted when a managing GM activates an unowned NPC in a Group.
	SubjectGroupNPCActivated = "group.npc.activated"

	// SubjectUserConsentUpdated is emitted when a user grants or withdraws an optional Art. 6(1)(a) consent or acknowledges a Privacy Policy revision (ADR-0025).
	SubjectUserConsentUpdated = "user.consent.updated"

	// SubjectUserGdprExportRequested is emitted when an Art. 15 / Art. 20 personal data export DSR is opened (ADR-0025).
	SubjectUserGdprExportRequested = "user.gdpr.export.requested"

	// SubjectUserGdprProcessingRestricted is emitted when GDPR Art. 18 restriction activates (ADR-0025).
	SubjectUserGdprProcessingRestricted = "user.gdpr.processing_restricted"

	// SubjectUserGdprProcessingRestrictionLifted is emitted when GDPR Art. 18 restriction ends (ADR-0025).
	SubjectUserGdprProcessingRestrictionLifted = "user.gdpr.processing_restriction_lifted"

	// SubjectUserGdprErasureRequested is emitted when a user enters Art. 17 ERASURE_PENDING grace period (ADR-0025).
	SubjectUserGdprErasureRequested = "user.gdpr.erasure.requested"

	// SubjectUserGdprErasureCancelled is emitted when a user cancels scheduled erasure before execute_after (ADR-0025).
	SubjectUserGdprErasureCancelled = "user.gdpr.erasure.cancelled"

	// SubjectUserGdprErasureCompleted is emitted when irreversible Phase B crypto-shredding completes (ADR-0025).
	SubjectUserGdprErasureCompleted = "user.gdpr.erasure.completed"

	// SubjectUserGdprObjectionSubmitted is emitted when a user submits a GDPR Art. 21 objection (ADR-0025).
	SubjectUserGdprObjectionSubmitted = "user.gdpr.objection.submitted"

	// SubjectUserGdprRequestResolved is emitted when an MFA-verified SYSTEM_ADMIN resolves a tracked DSR (ADR-0025).
	SubjectUserGdprRequestResolved = "user.gdpr.request.resolved"
)

// enqueueDomainEvent wraps a strictly non-PII Protobuf payload inside
// [commonv1.EventEnvelope], propagates W3C Trace Context and correlation
// headers, and enqueues the encrypted event into user_admin.outbox_events
// inside tx.
func enqueueDomainEvent(
	ctx context.Context,
	outbox OutboxEnqueuer,
	tx repository.DBTX,
	subject string,
	serviceVersion string,
	correlationID uuid.CorrelationID,
	occurredAt time.Time,
	payload proto.Message,
) error {
	return enqueueScopedDomainEvent(ctx, outbox, tx, subject, serviceVersion, nil, correlationID, occurredAt, payload)
}

// enqueueGroupDomainEvent wraps a Group-scoped strictly non-PII Protobuf
// payload inside [commonv1.EventEnvelope] with GroupId populated and enqueues
// the encrypted event into user_admin.outbox_events inside tx.
func enqueueGroupDomainEvent(
	ctx context.Context,
	outbox OutboxEnqueuer,
	tx repository.DBTX,
	subject string,
	serviceVersion string,
	groupID uuid.GroupID,
	correlationID uuid.CorrelationID,
	occurredAt time.Time,
	payload proto.Message,
) error {
	gid := groupID
	return enqueueScopedDomainEvent(ctx, outbox, tx, subject, serviceVersion, &gid, correlationID, occurredAt, payload)
}

func enqueueScopedDomainEvent(
	ctx context.Context,
	outbox OutboxEnqueuer,
	tx repository.DBTX,
	subject string,
	serviceVersion string,
	groupID *uuid.GroupID,
	correlationID uuid.CorrelationID,
	occurredAt time.Time,
	payload proto.Message,
) error {
	if outbox == nil {
		return nil
	}
	if payload == nil {
		return fmt.Errorf("%w: outbox event payload is nil", domain.ErrInvalidArgument)
	}

	eventID, err := uuid.NewV7()
	if err != nil {
		return fmt.Errorf("generate outbox event UUIDv7: %w", err)
	}
	if correlationID.IsNil() {
		if ctxCorr, ok := logging.CorrelationIDFromContext(ctx); ok {
			correlationID = ctxCorr
		} else if genCorr, genErr := uuid.NewCorrelationID(); genErr == nil {
			correlationID = genCorr
		}
	}
	if occurredAt.IsZero() {
		occurredAt = time.Now().UTC()
	} else {
		occurredAt = occurredAt.UTC()
	}

	packed, err := anypb.New(payload)
	if err != nil {
		return fmt.Errorf("pack %s event into Any: %w", subject, err)
	}

	// Capture W3C Trace Context headers from ctx for both EventEnvelope fields
	// and outbox_events.headers JSONB propagation.
	traceCarrier := telemetry.InjectNATSHeaders(ctx, nil)
	traceparent := telemetry.NATSHeaderCarrier(traceCarrier).Get("traceparent")
	tracestate := telemetry.NATSHeaderCarrier(traceCarrier).Get("tracestate")

	envelope := &commonv1.EventEnvelope{
		EventId:         &commonv1.Uuid{Value: eventID.String()},
		Subject:         subject,
		OccurredAt:      timestamppb.New(occurredAt),
		CorrelationId:   &commonv1.Uuid{Value: correlationID.String()},
		ProducerService: producerServiceName,
		ServiceVersion:  serviceVersion,
		SchemaVersion:   eventSchemaVersionV1,
		Traceparent:     traceparent,
		Tracestate:      tracestate,
		Payload:         packed,
	}
	if groupID != nil && !groupID.IsNil() {
		envelope.GroupId = &commonv1.Uuid{Value: groupID.String()}
	}
	wireBytes, err := proto.Marshal(envelope)
	if err != nil {
		return fmt.Errorf("marshal EventEnvelope for %s: %w", subject, err)
	}

	headers := map[string]string{
		logging.HeaderCorrelationID: correlationID.String(),
	}
	if traceparent != "" {
		headers["traceparent"] = traceparent
	}
	if tracestate != "" {
		headers["tracestate"] = tracestate
	}

	_, err = outbox.Enqueue(ctx, tx, domain.OutboxEvent{
		ID:        eventID,
		Subject:   subject,
		Payload:   wireBytes,
		Headers:   headers,
		CreatedAt: occurredAt,
	})
	return err
}
