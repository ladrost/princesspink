// SPDX-License-Identifier: BSD-3-Clause

package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/ladrost/princesspink/libs/logging"
	commonv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/common/v1"
	useradminv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/useradmin/v1"
	"github.com/ladrost/princesspink/libs/uuid"
	svccfg "github.com/ladrost/princesspink/services/user-admin/internal/config"
	uacrypto "github.com/ladrost/princesspink/services/user-admin/internal/crypto"
	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
	"github.com/ladrost/princesspink/services/user-admin/internal/repository"
)

const (
	defaultGroupInvitationTTL = 7 * 24 * time.Hour
	defaultGroupPageSize      = 25
	defaultMemberPageSize     = 50
	maxPageSize               = 100
)

// CreateGroupInput carries validated parameters for [GroupService.CreateGroup].
type CreateGroupInput struct {
	// Actor identifies the authenticated managing GAME_MASTER creating the Group.
	Actor Actor

	// Name is the campaign Group display name (3..100 runes, zero-violence/zero-nudity).
	Name string

	// SimStartDate optionally sets a preview LOBBY start date (dd/MM/YYYY).
	SimStartDate *domain.SimDate

	// SimulationConfigOverrides optionally overrides defaults in [domain.DefaultSimulationConfig].
	SimulationConfigOverrides map[string]any
}

// CreateGroupOutput returns the newly created LOBBY campaign Group.
type CreateGroupOutput struct {
	// Group is the newly persisted LOBBY Group.
	Group domain.Group

	// ServiceVersion is the embedded user-admin SemVer string.
	ServiceVersion string
}

// GetGroupInput carries parameters for [GroupService.GetGroup].
type GetGroupInput struct {
	// Actor identifies the authenticated member or managing GM.
	Actor Actor

	// GroupID identifies the target Group.
	GroupID uuid.GroupID
}

// GetGroupOutput returns the requested campaign Group.
type GetGroupOutput struct {
	// Group is the decrypted campaign Group (with gm_private_notes stripped for non-GM members).
	Group domain.Group

	// ServiceVersion is the embedded user-admin SemVer string.
	ServiceVersion string
}

// ListUserGroupsInput carries pagination and filter options for [GroupService.ListUserGroups].
type ListUserGroupsInput struct {
	// Actor identifies the authenticated PLAYER or GAME_MASTER.
	Actor Actor

	// StatusFilter optionally restricts results to a single [domain.GroupStatus].
	StatusFilter *domain.GroupStatus

	// PageSize requests the page size (clamped to [1, 100]).
	PageSize int

	// Cursor optionally specifies the previous page's trailing Group UUIDv7.
	Cursor string
}

// ListUserGroupsOutput returns a cursor-paginated slice of campaign Groups.
type ListUserGroupsOutput struct {
	// Groups lists the matching campaign Groups.
	Groups []domain.Group

	// NextCursor carries the pagination cursor for the next page when HasMore is true.
	NextCursor string

	// HasMore indicates whether additional pages exist.
	HasMore bool

	// ServiceVersion is the embedded user-admin SemVer string.
	ServiceVersion string
}

// UpdateGroupConfigInput carries mutable configuration fields for [GroupService.UpdateGroupConfig].
type UpdateGroupConfigInput struct {
	// Actor identifies the managing GAME_MASTER.
	Actor Actor

	// GroupID identifies the target Group.
	GroupID uuid.GroupID

	// Name optionally renames the campaign Group.
	Name *string

	// SimStartDate optionally updates the LOBBY preview start date (rejected once ACTIVE).
	SimStartDate *domain.SimDate

	// SimulationConfigOverrides optionally merges validated updates into simulation_config.
	SimulationConfigOverrides map[string]any
}

// UpdateGroupConfigOutput returns the updated campaign Group.
type UpdateGroupConfigOutput struct {
	// Group is the post-update Group record.
	Group domain.Group

	// ServiceVersion is the embedded user-admin SemVer string.
	ServiceVersion string
}

// StartGroupInput carries mandatory start-date inputs for [GroupService.StartGroup].
type StartGroupInput struct {
	// Actor identifies the managing GAME_MASTER.
	Actor Actor

	// GroupID identifies the LOBBY Group to start.
	GroupID uuid.GroupID

	// SimStartDate is the mandatory dd/MM/YYYY start date initializing sim-clock at 00:00 h.
	SimStartDate *domain.SimDate
}

// StartGroupOutput returns the started ACTIVE Group.
type StartGroupOutput struct {
	// Group is the newly ACTIVE campaign Group.
	Group domain.Group

	// ServiceVersion is the embedded user-admin SemVer string.
	ServiceVersion string
}

// ArchiveGroupInput carries parameters for [GroupService.ArchiveGroup].
type ArchiveGroupInput struct {
	// Actor identifies the managing GAME_MASTER.
	Actor Actor

	// GroupID identifies the Group to permanently archive.
	GroupID uuid.GroupID

	// Reason is an optional bounded non-explicit archival note (never copied raw into audit_logs).
	Reason string
}

// ArchiveGroupOutput returns the archived Group.
type ArchiveGroupOutput struct {
	// Group is the permanently ARCHIVED Group record.
	Group domain.Group

	// ServiceVersion is the embedded user-admin SemVer string.
	ServiceVersion string
}

// CreateInvitationInput carries parameters for [GroupService.CreateInvitation].
type CreateInvitationInput struct {
	// Actor identifies the managing GAME_MASTER issuing the invitation.
	Actor Actor

	// GroupID identifies the campaign Group.
	GroupID uuid.GroupID

	// InviteeUserID optionally targets a specific PLAYER or GAME_MASTER user.
	InviteeUserID *uuid.UserID
}

// CreateInvitationOutput returns the persisted invitation metadata and one-time token.
type CreateInvitationOutput struct {
	// Invitation holds the persisted invitation metadata.
	Invitation domain.GroupInvitation

	// InviteToken is the one-time 256-bit crypto/rand token (only its SHA-384 hash is stored).
	InviteToken string

	// ServiceVersion is the embedded user-admin SemVer string.
	ServiceVersion string
}

// AcceptInvitationInput carries parameters for [GroupService.AcceptInvitation].
type AcceptInvitationInput struct {
	// Actor identifies the accepting PLAYER or GAME_MASTER (SYSTEM_ADMIN/SCIENTIST rejected).
	Actor Actor

	// InviteToken is the one-time 256-bit crypto/rand invitation token.
	InviteToken string
}

// AcceptInvitationOutput returns the newly created Group membership.
type AcceptInvitationOutput struct {
	// Membership is the newly created active PLAYER membership.
	Membership domain.GroupMembership

	// ServiceVersion is the embedded user-admin SemVer string.
	ServiceVersion string
}

// RemoveMemberInput carries parameters for [GroupService.RemoveMember].
type RemoveMemberInput struct {
	// Actor identifies either the managing GAME_MASTER or the member leaving voluntarily.
	Actor Actor

	// GroupID identifies the campaign Group.
	GroupID uuid.GroupID

	// TargetUserID identifies the member being removed.
	TargetUserID uuid.UserID

	// Reason is an optional bounded non-explicit removal note.
	Reason string
}

// RemoveMemberOutput returns the closed Group membership.
type RemoveMemberOutput struct {
	// Membership is the updated membership with RemovedAt populated.
	Membership domain.GroupMembership

	// ServiceVersion is the embedded user-admin SemVer string.
	ServiceVersion string
}

// ListGroupMembersInput carries pagination parameters for [GroupService.ListGroupMembers].
type ListGroupMembersInput struct {
	// Actor identifies the managing GM or an active member of GroupID.
	Actor Actor

	// GroupID identifies the campaign Group.
	GroupID uuid.GroupID

	// PageSize requests the page size (clamped to [1, 100]).
	PageSize int

	// Cursor optionally specifies the previous page's trailing membership UUIDv7.
	Cursor string
}

// ListGroupMembersOutput returns a cursor-paginated slice of active memberships.
type ListGroupMembersOutput struct {
	// Members lists active members in GroupID.
	Members []domain.GroupMembership

	// NextCursor carries the next pagination cursor when HasMore is true.
	NextCursor string

	// HasMore indicates whether additional pages exist.
	HasMore bool

	// ServiceVersion is the embedded user-admin SemVer string.
	ServiceVersion string
}

// SelectGroupCharacterInput carries parameters for [GroupService.SelectGroupCharacter].
type SelectGroupCharacterInput struct {
	// Actor identifies the active PLAYER member selecting their single PC seat.
	Actor Actor

	// GroupID identifies the campaign Group.
	GroupID uuid.GroupID

	// CharacterID identifies the owned era-alive Character selected for GroupID.
	CharacterID uuid.CharacterID
}

// SelectGroupCharacterOutput returns the updated Group membership.
type SelectGroupCharacterOutput struct {
	// Membership is the updated membership holding SelectedCharacterID.
	Membership domain.GroupMembership

	// ServiceVersion is the embedded user-admin SemVer string.
	ServiceVersion string
}

// TransferGroupCharacterSeatInput carries parameters for [GroupService.TransferGroupCharacterSeat].
type TransferGroupCharacterSeatInput struct {
	// Actor optionally identifies the initiating caller (required as managing GM when IsReversal is true).
	Actor *Actor

	// GroupID identifies the non-ARCHIVED Group where the IN_GROUP transfer occurred.
	GroupID uuid.GroupID

	// CharacterID identifies the transferred Character.
	CharacterID uuid.CharacterID

	// FromUserID identifies the outgoing owner releasing the seat.
	FromUserID uuid.UserID

	// ToUserID identifies the incoming owner receiving the seat (if an eligible member).
	ToUserID uuid.UserID

	// TransferID identifies the CHARACTER_TRANSFER row in character-registry for audit correlation.
	TransferID uuid.UUID

	// IsReversal is true when invoked during a managing GM reversal of an IN_GROUP transfer.
	IsReversal bool

	// CorrelationID links cross-service audit logs and NATS events.
	CorrelationID uuid.CorrelationID
}

// TransferGroupCharacterSeatOutput returns the updated membership rows.
type TransferGroupCharacterSeatOutput struct {
	// UpdatedMemberships lists every membership modified by the atomic seat hand-off.
	UpdatedMemberships []domain.GroupMembership

	// ServiceVersion is the embedded user-admin SemVer string.
	ServiceVersion string
}

// ActivateGroupNPCInput carries parameters for [GroupService.ActivateGroupNPC].
type ActivateGroupNPCInput struct {
	// Actor identifies the managing GAME_MASTER.
	Actor Actor

	// GroupID identifies the campaign Group.
	GroupID uuid.GroupID

	// NPCCharacterID identifies the unowned era-alive Character to activate as an NPC.
	NPCCharacterID uuid.CharacterID
}

// ActivateGroupNPCOutput returns the activated NPC confirmation.
type ActivateGroupNPCOutput struct {
	// GroupID is the campaign Group UUIDv7.
	GroupID uuid.GroupID

	// NPCCharacterID is the activated NPC UUIDv7.
	NPCCharacterID uuid.CharacterID

	// ServiceVersion is the embedded user-admin SemVer string.
	ServiceVersion string
}

// ApproveNPCOwnershipClaimInput carries parameters for [GroupService.ApproveNPCOwnershipClaim].
type ApproveNPCOwnershipClaimInput struct {
	// Actor identifies the managing GAME_MASTER.
	Actor Actor

	// GroupID identifies the campaign Group.
	GroupID uuid.GroupID

	// ClaimID identifies the NPC_OWNERSHIP_CLAIM record in character-registry.
	ClaimID uuid.UUID

	// ClaimantUserID identifies the active PLAYER member claiming the NPC.
	ClaimantUserID uuid.UserID

	// NPCCharacterID identifies the unowned era-alive Character being claimed.
	NPCCharacterID uuid.CharacterID
}

// ApproveNPCOwnershipClaimOutput returns the GM approval timestamp.
type ApproveNPCOwnershipClaimOutput struct {
	// ApprovedAt records the UTC timestamp when GM policy approval succeeded.
	ApprovedAt time.Time

	// ServiceVersion is the embedded user-admin SemVer string.
	ServiceVersion string
}

// GroupServiceDeps bundles dependencies required to construct [GroupService].
type GroupServiceDeps struct {
	// Config holds validated user-admin runtime settings.
	Config svccfg.Config

	// ServiceVersion is the embedded SemVer string.
	ServiceVersion string

	// ReadDB is an optional non-transactional DBTX (such as *pgxpool.Pool).
	ReadDB repository.DBTX

	// Transactor coordinates atomic PostgreSQL 19+ transactions.
	Transactor Transactor

	// Users reads live account roles and statuses from user_admin.users.
	Users UserStore

	// Sessions verifies live session validity, scope, and MFA status.
	Sessions SessionStore

	// Groups persists campaign Groups, memberships, and invitations.
	Groups GroupStore

	// Audit records strictly zero-PII encrypted audit logs.
	Audit AuditWriter

	// Outbox enqueues encrypted group.* USERS_GOVERNANCE events.
	Outbox OutboxEnqueuer

	// CharacterVerifier validates era-alive owned PCs, unowned NPCs, and seals
	// IN_GROUP transfers upon Group archival (defaults to Phase 1 stub when nil).
	CharacterVerifier CharacterOwnershipVerifier

	// Logger emits strictly non-PII structured logs via libs/logging.
	Logger *slog.Logger

	// Now overrides the UTC wall clock for deterministic testing.
	Now func() time.Time
}

// GroupService implements campaign Group lifecycle management, controlled
// single-use invitations, 1-PC-per-Player seat enforcement, IN_GROUP character
// seat hand-offs, unowned NPC activation, and NPC claim approval (ADR-0010,
// Concept §2.2, §2.8, §2.11).
type GroupService struct {
	cfg          svccfg.Config
	version      string
	readDB       repository.DBTX
	tx           Transactor
	users        UserStore
	sessions     SessionStore
	groups       GroupStore
	audit        AuditWriter
	outbox       OutboxEnqueuer
	charVerifier CharacterOwnershipVerifier
	logger       *slog.Logger
	nowFn        func() time.Time
}

// NewGroupService validates dependencies and constructs a [GroupService].
func NewGroupService(deps GroupServiceDeps) (*GroupService, error) {
	if deps.Transactor == nil || deps.Users == nil || deps.Sessions == nil || deps.Groups == nil || deps.Audit == nil {
		return nil, fmt.Errorf("%w: GroupService requires transactor, user, session, group, and audit stores", domain.ErrInvalidArgument)
	}
	_, logger, nowFn, version := resolveServiceDefaults(nil, deps.Logger, deps.Now, deps.ServiceVersion)

	verifier := deps.CharacterVerifier
	if verifier == nil {
		verifier = NewPhase1CharacterOwnershipVerifierStub(logger)
	}

	return &GroupService{
		cfg:          deps.Config,
		version:      version,
		readDB:       deps.ReadDB,
		tx:           deps.Transactor,
		users:        deps.Users,
		sessions:     deps.Sessions,
		groups:       deps.Groups,
		audit:        deps.Audit,
		outbox:       deps.Outbox,
		charVerifier: verifier,
		logger:       logger,
		nowFn:        nowFn,
	}, nil
}

func (s *GroupService) now() time.Time {
	return s.nowFn().UTC()
}

func (s *GroupService) invitationTTL() time.Duration {
	if s.cfg.AuthPolicy.GroupInvitationTTL > 0 {
		return s.cfg.AuthPolicy.GroupInvitationTTL
	}
	return defaultGroupInvitationTTL
}

// CreateGroup creates a new campaign Group in LOBBY status owned by the calling
// active GAME_MASTER, inserts the GM membership row, writes a zero-PII audit
// record, and emits group.created via transactional outbox (ADR-0010).
func (s *GroupService) CreateGroup(ctx context.Context, in CreateGroupInput) (CreateGroupOutput, error) {
	ctx, corrID := resolveCorrelationID(ctx, in.Actor.CorrelationID)
	now := s.now()

	gmUser, err := s.verifyGameplayActor(ctx, in.Actor, true, now)
	if err != nil {
		return CreateGroupOutput{}, err
	}

	cleanName, err := domain.ValidateGroupName(in.Name)
	if err != nil {
		return CreateGroupOutput{}, err
	}
	var simStartCopy *domain.SimDate
	if in.SimStartDate != nil {
		if valErr := in.SimStartDate.Validate(); valErr != nil {
			return CreateGroupOutput{}, valErr
		}
		d := *in.SimStartDate
		simStartCopy = &d
	}
	simCfg, err := domain.MergeAndValidateSimulationConfig(domain.DefaultSimulationConfig(), in.SimulationConfigOverrides)
	if err != nil {
		return CreateGroupOutput{}, err
	}

	groupID, err := uuid.NewGroupID()
	if err != nil {
		return CreateGroupOutput{}, fmt.Errorf("generate group_id: %w", err)
	}
	gmMembershipID, err := uuid.NewV7()
	if err != nil {
		return CreateGroupOutput{}, fmt.Errorf("generate gm membership_id: %w", err)
	}
	ctx = logging.WithGroupID(ctx, groupID)

	var created domain.Group
	err = runTx(ctx, s.tx, func(txCtx context.Context, tx repository.DBTX) error {
		var createErr error
		created, createErr = s.groups.CreateGroup(txCtx, tx, domain.Group{
			ID:               groupID,
			Name:             cleanName,
			GameMasterID:     gmUser.ID,
			Status:           domain.GroupStatusLobby,
			SimStartDate:     simStartCopy,
			SimulationConfig: simCfg,
			CreatedAt:        now,
			UpdatedAt:        now,
		})
		if createErr != nil {
			return createErr
		}

		if _, memErr := s.groups.CreateMembership(txCtx, tx, domain.GroupMembership{
			ID:         gmMembershipID,
			GroupID:    groupID,
			UserID:     gmUser.ID,
			MemberRole: domain.GroupMemberRoleGameMaster,
			JoinedAt:   now,
		}); memErr != nil {
			return memErr
		}

		targetUUID := groupID.UUID()
		role := gmUser.Role
		auditState := repository.GroupAuditState{
			GroupID:      created.ID,
			GameMasterID: created.GameMasterID,
			Status:       created.Status,
			SimStartDate: created.SimStartDate,
		}
		if auditErr := recordAudit(txCtx, s.audit, tx, domain.AuditEntry{
			ActorUserID:    &gmUser.ID,
			ActorRole:      &role,
			Action:         "GROUP_CREATED",
			TargetType:     "group",
			TargetID:       &targetUUID,
			GroupID:        &groupID,
			CorrelationID:  corrID,
			ServiceVersion: s.version,
			NewState:       auditState.ToAuditMap(),
			Metadata: map[string]any{
				"group_id": groupID.String(),
			},
		}); auditErr != nil {
			return auditErr
		}

		return enqueueGroupDomainEvent(txCtx, s.outbox, tx, SubjectGroupCreated, s.version, groupID, corrID, now, &useradminv1.GroupCreatedEvent{
			GroupId:      &commonv1.Uuid{Value: groupID.String()},
			GameMasterId: &commonv1.Uuid{Value: gmUser.ID.String()},
		})
	})
	if err != nil {
		return CreateGroupOutput{}, err
	}

	s.logger.InfoContext(ctx, "campaign group created in LOBBY")
	return CreateGroupOutput{
		Group:          created,
		ServiceVersion: s.version,
	}, nil
}

// GetGroup returns Group metadata for the managing GAME_MASTER or an active
// member of groupID, stripping GM-only private notes for non-GM Players.
func (s *GroupService) GetGroup(ctx context.Context, in GetGroupInput) (GetGroupOutput, error) {
	_, actorUser, grp, err := s.loadAuthorizedGroupForRead(ctx, in.Actor, in.GroupID)
	if err != nil {
		return GetGroupOutput{}, err
	}
	if grp.GameMasterID != actorUser.ID {
		grp.SimulationConfig.GMPrivateNotes = ""
	}
	return GetGroupOutput{
		Group:          grp,
		ServiceVersion: s.version,
	}, nil
}

// ListUserGroups returns cursor-paginated Groups where the authenticated
// PLAYER or GAME_MASTER is either managing GM or an active member.
func (s *GroupService) ListUserGroups(ctx context.Context, in ListUserGroupsInput) (ListUserGroupsOutput, error) {
	ctx, _ = resolveCorrelationID(ctx, in.Actor.CorrelationID)
	now := s.now()

	actorUser, err := s.verifyGameplayActor(ctx, in.Actor, false, now)
	if err != nil {
		return ListUserGroupsOutput{}, err
	}

	if in.StatusFilter != nil && !in.StatusFilter.IsValid() {
		return ListUserGroupsOutput{}, fmt.Errorf("%w: invalid group status filter", domain.ErrInvalidArgument)
	}
	pageSize := clampPageSize(in.PageSize, defaultGroupPageSize)

	var cursor *uuid.GroupID
	if trimmed := strings.TrimSpace(in.Cursor); trimmed != "" {
		parsed, parseErr := uuid.ParseGroupID(trimmed)
		if parseErr != nil {
			return ListUserGroupsOutput{}, fmt.Errorf("%w: invalid cursor", domain.ErrInvalidArgument)
		}
		cursor = &parsed
	}

	groups, nextCursor, hasMore, err := s.groups.ListGroupsForUser(ctx, s.readDB, actorUser.ID, in.StatusFilter, cursor, pageSize)
	if err != nil {
		return ListUserGroupsOutput{}, err
	}
	for i := range groups {
		if groups[i].GameMasterID != actorUser.ID {
			groups[i].SimulationConfig.GMPrivateNotes = ""
		}
	}

	nextCursorStr := ""
	if nextCursor != nil {
		nextCursorStr = nextCursor.String()
	}
	return ListUserGroupsOutput{
		Groups:         groups,
		NextCursor:     nextCursorStr,
		HasMore:        hasMore,
		ServiceVersion: s.version,
	}, nil
}

// UpdateGroupConfig updates the campaign name, LOBBY preview sim_start_date,
// and/or bounded simulation_config strictly for the Group's managing GM.
func (s *GroupService) UpdateGroupConfig(ctx context.Context, in UpdateGroupConfigInput) (UpdateGroupConfigOutput, error) {
	ctx, corrID := resolveCorrelationID(ctx, in.Actor.CorrelationID)
	if in.GroupID.IsNil() {
		return UpdateGroupConfigOutput{}, fmt.Errorf("%w: group_id is required", domain.ErrInvalidArgument)
	}
	now := s.now()

	gmUser, err := s.verifyGameplayActor(ctx, in.Actor, true, now)
	if err != nil {
		return UpdateGroupConfigOutput{}, err
	}
	ctx = logging.WithGroupID(ctx, in.GroupID)

	var validatedName *string
	if in.Name != nil {
		cleanName, nameErr := domain.ValidateGroupName(*in.Name)
		if nameErr != nil {
			return UpdateGroupConfigOutput{}, nameErr
		}
		validatedName = &cleanName
	}
	if in.SimStartDate != nil {
		if valErr := in.SimStartDate.Validate(); valErr != nil {
			return UpdateGroupConfigOutput{}, valErr
		}
	}

	var updated domain.Group
	err = runTx(ctx, s.tx, func(txCtx context.Context, tx repository.DBTX) error {
		existing, getErr := s.groups.GetGroupByIDForUpdate(txCtx, tx, in.GroupID)
		if getErr != nil {
			return getErr
		}
		if existing.GameMasterID != gmUser.ID {
			return fmt.Errorf("%w: only the managing GAME_MASTER may update group configuration", domain.ErrPermissionDenied)
		}
		if existing.Status == domain.GroupStatusArchived || existing.Status == domain.GroupStatusPausedNoGM {
			return fmt.Errorf("%w: cannot update configuration when group status is %s", domain.ErrFailedPrecondition, existing.Status)
		}

		nextName := existing.Name
		nameChanged := false
		if validatedName != nil {
			nameChanged = *validatedName != existing.Name
			nextName = *validatedName
		}

		nextSimStart := existing.SimStartDate
		simDateChanged := false
		if in.SimStartDate != nil {
			if existing.Status != domain.GroupStatusLobby {
				if existing.SimStartDate == nil || *existing.SimStartDate != *in.SimStartDate {
					return fmt.Errorf("%w: sim_start_date is immutable once the group has started", domain.ErrFailedPrecondition)
				}
			} else {
				simDateChanged = existing.SimStartDate == nil || *existing.SimStartDate != *in.SimStartDate
				d := *in.SimStartDate
				nextSimStart = &d
			}
		}

		nextCfg, cfgErr := domain.MergeAndValidateSimulationConfig(existing.SimulationConfig, in.SimulationConfigOverrides)
		if cfgErr != nil {
			return cfgErr
		}

		tr, updErr := s.groups.UpdateGroupConfig(txCtx, tx, in.GroupID, nextName, nextSimStart, nextCfg, now)
		if updErr != nil {
			return updErr
		}
		updated = tr.Group

		targetUUID := in.GroupID.UUID()
		role := gmUser.Role
		if auditErr := recordAudit(txCtx, s.audit, tx, domain.AuditEntry{
			ActorUserID:    &gmUser.ID,
			ActorRole:      &role,
			Action:         "GROUP_CONFIG_UPDATED",
			TargetType:     "group",
			TargetID:       &targetUUID,
			GroupID:        &in.GroupID,
			CorrelationID:  corrID,
			ServiceVersion: s.version,
			OldState:       tr.Old.ToAuditMap(),
			NewState:       tr.New.ToAuditMap(),
			Metadata: map[string]any{
				"group_id":               in.GroupID.String(),
				"group_name_changed":     nameChanged,
				"sim_start_date_changed": simDateChanged,
				"config_changed":         len(in.SimulationConfigOverrides) > 0,
			},
		}); auditErr != nil {
			return auditErr
		}

		return enqueueGroupDomainEvent(txCtx, s.outbox, tx, SubjectGroupConfigUpdated, s.version, in.GroupID, corrID, now, &useradminv1.GroupConfigUpdatedEvent{
			GroupId:       &commonv1.Uuid{Value: in.GroupID.String()},
			UpdatedByGmId: &commonv1.Uuid{Value: gmUser.ID.String()},
		})
	})
	if err != nil {
		return UpdateGroupConfigOutput{}, err
	}

	return UpdateGroupConfigOutput{
		Group:          updated,
		ServiceVersion: s.version,
	}, nil
}

// StartGroup validates the mandatory dd/MM/YYYY simulated start date and every
// active Player's era-alive selected character, locks Player character seats,
// transitions LOBBY -> ACTIVE, records RETURNING OLD, NEW audit state, and
// emits group.started for sim-clock at 00:00 h (ADR-0010, Concept §2.2).
func (s *GroupService) StartGroup(ctx context.Context, in StartGroupInput) (StartGroupOutput, error) {
	ctx, corrID := resolveCorrelationID(ctx, in.Actor.CorrelationID)
	if in.GroupID.IsNil() {
		return StartGroupOutput{}, fmt.Errorf("%w: group_id is required", domain.ErrInvalidArgument)
	}
	if in.SimStartDate == nil {
		return StartGroupOutput{}, fmt.Errorf("%w: sim_start_date (dd/MM/YYYY) is mandatory to start a group", domain.ErrInvalidArgument)
	}
	if err := in.SimStartDate.Validate(); err != nil {
		return StartGroupOutput{}, err
	}
	startDate := *in.SimStartDate
	now := s.now()

	gmUser, err := s.verifyGameplayActor(ctx, in.Actor, true, now)
	if err != nil {
		return StartGroupOutput{}, err
	}
	ctx = logging.WithGroupID(ctx, in.GroupID)

	var started domain.Group
	err = runTx(ctx, s.tx, func(txCtx context.Context, tx repository.DBTX) error {
		existing, getErr := s.groups.GetGroupByIDForUpdate(txCtx, tx, in.GroupID)
		if getErr != nil {
			return getErr
		}
		if existing.GameMasterID != gmUser.ID {
			return fmt.Errorf("%w: only the managing GAME_MASTER may start this group", domain.ErrPermissionDenied)
		}
		if existing.Status != domain.GroupStatusLobby {
			return fmt.Errorf("%w: cannot start group from status %s", domain.ErrInvalidTransition, existing.Status)
		}

		members, memErr := s.groups.ListAllActiveMembersForUpdate(txCtx, tx, in.GroupID)
		if memErr != nil {
			return memErr
		}
		for _, m := range members {
			if m.MemberRole != domain.GroupMemberRolePlayer {
				continue
			}
			if m.SelectedCharacterID == nil {
				return fmt.Errorf("%w: all active players must select an era-alive character before starting the group", domain.ErrFailedPrecondition)
			}
			elig, verErr := s.charVerifier.VerifyEraAliveOwnedCharacter(txCtx, EraAliveCharacterCheck{
				GroupID:          in.GroupID,
				OwnerUserID:      m.UserID,
				CharacterID:      *m.SelectedCharacterID,
				ReferenceSimDate: &startDate,
				CorrelationID:    corrID,
			})
			if verErr != nil {
				return fmt.Errorf("verify player character era liveness: %w", verErr)
			}
			if !elig.Eligible {
				return fmt.Errorf("%w: player selected character is not era-alive for start date %s (%s)", domain.ErrFailedPrecondition, startDate.FormatDDMMYYYY(), elig.DenialCode)
			}
		}

		lockedCount, lockErr := s.groups.LockPlayerCharacterSelections(txCtx, tx, in.GroupID, now)
		if lockErr != nil {
			return lockErr
		}

		tr, startErr := s.groups.StartGroup(txCtx, tx, in.GroupID, startDate, now)
		if startErr != nil {
			return startErr
		}
		started = tr.Group

		targetUUID := in.GroupID.UUID()
		role := gmUser.Role
		if auditErr := recordAudit(txCtx, s.audit, tx, domain.AuditEntry{
			ActorUserID:    &gmUser.ID,
			ActorRole:      &role,
			Action:         "GROUP_STARTED",
			TargetType:     "group",
			TargetID:       &targetUUID,
			GroupID:        &in.GroupID,
			CorrelationID:  corrID,
			ServiceVersion: s.version,
			OldState:       tr.Old.ToAuditMap(),
			NewState:       tr.New.ToAuditMap(),
			Metadata: map[string]any{
				"group_id":       in.GroupID.String(),
				"sim_start_date": startDate.FormatISO(),
				"locked_count":   lockedCount,
			},
		}); auditErr != nil {
			return auditErr
		}

		pbSimDate, sdErr := simDateToProto(startDate)
		if sdErr != nil {
			return sdErr
		}
		return enqueueGroupDomainEvent(txCtx, s.outbox, tx, SubjectGroupStarted, s.version, in.GroupID, corrID, now, &useradminv1.GroupStartedEvent{
			GroupId:                 &commonv1.Uuid{Value: in.GroupID.String()},
			GameMasterId:            &commonv1.Uuid{Value: gmUser.ID.String()},
			SimStartDate:            pbSimDate,
			TickRateSimYearsPer_24H: started.SimulationConfig.TickRateSimYearsPer24h,
		})
	})
	if err != nil {
		return StartGroupOutput{}, err
	}

	s.logger.InfoContext(ctx, "campaign group started", slog.String("sim_start_date", startDate.FormatISO()))
	return StartGroupOutput{
		Group:          started,
		ServiceVersion: s.version,
	}, nil
}

// ArchiveGroup permanently transitions a LOBBY or ACTIVE Group into ARCHIVED,
// revokes pending invitations, emits group.archived via transactional outbox,
// and synchronously invokes [CharacterOwnershipVerifier.SealGroupTransfersIrreversible]
// so all completed IN_GROUP transfers become permanently non-reversible
// (Concept §2.11.3, ADR-0010).
func (s *GroupService) ArchiveGroup(ctx context.Context, in ArchiveGroupInput) (ArchiveGroupOutput, error) {
	ctx, corrID := resolveCorrelationID(ctx, in.Actor.CorrelationID)
	if in.GroupID.IsNil() {
		return ArchiveGroupOutput{}, fmt.Errorf("%w: group_id is required", domain.ErrInvalidArgument)
	}
	if _, err := domain.ValidateBoundedSafeText("reason", in.Reason, domain.MaxGroupReasonLength, false); err != nil {
		return ArchiveGroupOutput{}, err
	}
	now := s.now()

	gmUser, err := s.verifyGameplayActor(ctx, in.Actor, true, now)
	if err != nil {
		return ArchiveGroupOutput{}, err
	}
	ctx = logging.WithGroupID(ctx, in.GroupID)

	var archived domain.Group
	err = runTx(ctx, s.tx, func(txCtx context.Context, tx repository.DBTX) error {
		existing, getErr := s.groups.GetGroupByIDForUpdate(txCtx, tx, in.GroupID)
		if getErr != nil {
			return getErr
		}
		if existing.GameMasterID != gmUser.ID {
			return fmt.Errorf("%w: only the managing GAME_MASTER may archive this group", domain.ErrPermissionDenied)
		}
		if existing.Status == domain.GroupStatusArchived {
			return fmt.Errorf("%w: group is already archived", domain.ErrInvalidTransition)
		}
		if existing.Status == domain.GroupStatusPausedNoGM {
			return fmt.Errorf("%w: PAUSED_NO_GM groups must be archived via RoleGovernanceService", domain.ErrFailedPrecondition)
		}

		revokedInvites, revErr := s.groups.RevokePendingInvitationsForGroup(txCtx, tx, in.GroupID)
		if revErr != nil {
			return revErr
		}

		tr, archErr := s.groups.ArchiveGroup(txCtx, tx, in.GroupID, now)
		if archErr != nil {
			return archErr
		}
		archived = tr.Group

		targetUUID := in.GroupID.UUID()
		role := gmUser.Role
		if auditErr := recordAudit(txCtx, s.audit, tx, domain.AuditEntry{
			ActorUserID:    &gmUser.ID,
			ActorRole:      &role,
			Action:         "GROUP_ARCHIVED",
			TargetType:     "group",
			TargetID:       &targetUUID,
			GroupID:        &in.GroupID,
			CorrelationID:  corrID,
			ServiceVersion: s.version,
			OldState:       tr.Old.ToAuditMap(),
			NewState:       tr.New.ToAuditMap(),
			Metadata: map[string]any{
				"group_id":                 in.GroupID.String(),
				"reason_code":              "GM_ARCHIVED",
				"revoked_invitation_count": revokedInvites,
				"archived_at":              now,
			},
		}); auditErr != nil {
			return auditErr
		}

		return enqueueGroupDomainEvent(txCtx, s.outbox, tx, SubjectGroupArchived, s.version, in.GroupID, corrID, now, &useradminv1.GroupArchivedEvent{
			GroupId:          &commonv1.Uuid{Value: in.GroupID.String()},
			ArchivedByUserId: &commonv1.Uuid{Value: gmUser.ID.String()},
			ArchivedAt:       timestamppb.New(now),
		})
	})
	if err != nil {
		return ArchiveGroupOutput{}, err
	}

	// Synchronously instruct character-registry to seal all IN_GROUP transfers
	// permanently non-reversible. Even if Tier 2 character-registry is cold or
	// transiently unreachable under Eco Modus, group.archived is already
	// committed in outbox_events and user-admin immediately sees ARCHIVED.
	sealRes, sealErr := s.charVerifier.SealGroupTransfersIrreversible(ctx, in.GroupID, now, corrID)
	if sealErr != nil {
		s.logger.WarnContext(
			ctx,
			"synchronous SealGroupTransfersIrreversible failed after durable group archival; group.archived outbox event will reconcile idempotently",
			slog.String("error", sealErr.Error()),
		)
	} else {
		s.logger.InfoContext(
			ctx,
			"campaign group archived and IN_GROUP transfers sealed",
			slog.Int("sealed_transfer_count", int(sealRes.SealedTransferCount)),
			slog.Int("canceled_pending_count", int(sealRes.CanceledPendingCount)),
		)
	}

	return ArchiveGroupOutput{
		Group:          archived,
		ServiceVersion: s.version,
	}, nil
}

// CreateInvitation issues a single-use >=256-bit crypto/rand Group invitation
// token (storing strictly its 48-byte SHA-384 digest) on behalf of the Group's
// managing GAME_MASTER (ADR-0007, ADR-0010).
func (s *GroupService) CreateInvitation(ctx context.Context, in CreateInvitationInput) (CreateInvitationOutput, error) {
	ctx, corrID := resolveCorrelationID(ctx, in.Actor.CorrelationID)
	if in.GroupID.IsNil() {
		return CreateInvitationOutput{}, fmt.Errorf("%w: group_id is required", domain.ErrInvalidArgument)
	}
	if in.InviteeUserID != nil && in.InviteeUserID.IsNil() {
		return CreateInvitationOutput{}, fmt.Errorf("%w: invitee_user_id must not be nil when provided", domain.ErrInvalidArgument)
	}
	now := s.now()

	gmUser, err := s.verifyGameplayActor(ctx, in.Actor, true, now)
	if err != nil {
		return CreateInvitationOutput{}, err
	}
	ctx = logging.WithGroupID(ctx, in.GroupID)

	tok, err := uacrypto.GenerateOpaqueToken(uacrypto.TokenKindGroupInvitation)
	if err != nil {
		return CreateInvitationOutput{}, fmt.Errorf("generate group invitation token: %w", err)
	}
	invID, err := uuid.NewV7()
	if err != nil {
		return CreateInvitationOutput{}, fmt.Errorf("generate invitation_id: %w", err)
	}
	expiresAt := now.Add(s.invitationTTL())

	var created domain.GroupInvitation
	err = runTx(ctx, s.tx, func(txCtx context.Context, tx repository.DBTX) error {
		grp, getErr := s.groups.GetGroupByIDForUpdate(txCtx, tx, in.GroupID)
		if getErr != nil {
			return getErr
		}
		if grp.GameMasterID != gmUser.ID {
			return fmt.Errorf("%w: only the managing GAME_MASTER may create invitations", domain.ErrPermissionDenied)
		}
		if grp.Status != domain.GroupStatusLobby && grp.Status != domain.GroupStatusActive {
			return fmt.Errorf("%w: cannot invite players when group status is %s", domain.ErrFailedPrecondition, grp.Status)
		}

		if in.InviteeUserID != nil {
			invitee, uErr := s.users.GetUserByID(txCtx, tx, *in.InviteeUserID)
			if uErr != nil {
				return uErr
			}
			if !invitee.Role.CanJoinGroups() {
				return fmt.Errorf("%w: users with role %s cannot join campaign groups", domain.ErrPermissionDenied, invitee.Role)
			}
			if invitee.Status != domain.AccountStatusActive {
				return fmt.Errorf("%w: invitee account must be ACTIVE", domain.ErrFailedPrecondition)
			}
			if invitee.ID == grp.GameMasterID {
				return fmt.Errorf("%w: managing GAME_MASTER is already a member of this group", domain.ErrConflict)
			}
			if _, mErr := s.groups.GetActiveMembership(txCtx, tx, in.GroupID, invitee.ID); mErr == nil {
				return fmt.Errorf("%w: invitee is already an active member of this group", domain.ErrConflict)
			} else if !errors.Is(mErr, domain.ErrNotFound) {
				return mErr
			}
		}

		var createErr error
		created, createErr = s.groups.CreateInvitation(txCtx, tx, domain.GroupInvitation{
			ID:              invID,
			GroupID:         in.GroupID,
			InvitedByUserID: gmUser.ID,
			InviteeUserID:   in.InviteeUserID,
			Status:          domain.InvitationStatusPending,
			ExpiresAt:       expiresAt,
			CreatedAt:       now,
		}, tok.DigestBytes())
		if createErr != nil {
			return createErr
		}

		meta := map[string]any{
			"invitation_id": invID.String(),
			"group_id":      in.GroupID.String(),
			"expires_at":    expiresAt,
		}
		if in.InviteeUserID != nil {
			meta["invitee_user_id"] = in.InviteeUserID.String()
		}
		role := gmUser.Role
		return recordAudit(txCtx, s.audit, tx, domain.AuditEntry{
			ActorUserID:    &gmUser.ID,
			ActorRole:      &role,
			Action:         "GROUP_INVITATION_CREATED",
			TargetType:     "group_invitation",
			TargetID:       &invID,
			GroupID:        &in.GroupID,
			CorrelationID:  corrID,
			ServiceVersion: s.version,
			Metadata:       meta,
		})
	})
	if err != nil {
		return CreateInvitationOutput{}, err
	}

	return CreateInvitationOutput{
		Invitation:     created,
		InviteToken:    tok.Plaintext,
		ServiceVersion: s.version,
	}, nil
}

// AcceptInvitation consumes a valid single-use invitation token to add an
// active PLAYER or GAME_MASTER user to the Group as a PLAYER member, strictly
// rejecting SYSTEM_ADMIN and SCIENTIST accounts with PermissionDenied and an
// audit entry (ADR-0010, ADR-0015).
func (s *GroupService) AcceptInvitation(ctx context.Context, in AcceptInvitationInput) (AcceptInvitationOutput, error) {
	ctx, corrID := resolveCorrelationID(ctx, in.Actor.CorrelationID)
	now := s.now()

	actorUser, err := s.verifyGameplayActorWithRoleAudit(ctx, in.Actor, corrID, now)
	if err != nil {
		return AcceptInvitationOutput{}, err
	}

	tokenDigest, err := uacrypto.HashOpaqueToken(in.InviteToken)
	if err != nil {
		return AcceptInvitationOutput{}, fmt.Errorf("%w: invalid invitation token", domain.ErrInvalidArgument)
	}

	memID, err := uuid.NewV7()
	if err != nil {
		return AcceptInvitationOutput{}, fmt.Errorf("generate group membership_id: %w", err)
	}

	var membership domain.GroupMembership
	err = runTx(ctx, s.tx, func(txCtx context.Context, tx repository.DBTX) error {
		inv, consumeErr := s.groups.ConsumeInvitationByTokenHash(txCtx, tx, tokenDigest[:], actorUser.ID, now)
		if consumeErr != nil {
			return consumeErr
		}
		txCtx = logging.WithGroupID(txCtx, inv.GroupID)

		grp, grpErr := s.groups.GetGroupByIDForUpdate(txCtx, tx, inv.GroupID)
		if grpErr != nil {
			return grpErr
		}
		if grp.Status != domain.GroupStatusLobby && grp.Status != domain.GroupStatusActive {
			return fmt.Errorf("%w: cannot join group while status is %s", domain.ErrFailedPrecondition, grp.Status)
		}
		if grp.GameMasterID == actorUser.ID {
			return fmt.Errorf("%w: managing GAME_MASTER cannot join own group as a duplicate PLAYER", domain.ErrConflict)
		}

		var createErr error
		membership, createErr = s.groups.CreateMembership(txCtx, tx, domain.GroupMembership{
			ID:         memID,
			GroupID:    inv.GroupID,
			UserID:     actorUser.ID,
			MemberRole: domain.GroupMemberRolePlayer,
			JoinedAt:   now,
		})
		if createErr != nil {
			return createErr
		}

		role := actorUser.Role
		auditState := repository.MembershipAuditState{
			MembershipID: membership.ID,
			GroupID:      membership.GroupID,
			UserID:       membership.UserID,
			MemberRole:   membership.MemberRole,
		}
		if auditErr := recordAudit(txCtx, s.audit, tx, domain.AuditEntry{
			ActorUserID:    &actorUser.ID,
			ActorRole:      &role,
			Action:         "GROUP_MEMBER_JOINED",
			TargetType:     "group_membership",
			TargetID:       &membership.ID,
			GroupID:        &inv.GroupID,
			CorrelationID:  corrID,
			ServiceVersion: s.version,
			NewState:       auditState.ToAuditMap(),
			Metadata: map[string]any{
				"invitation_id": inv.ID.String(),
				"group_id":      inv.GroupID.String(),
				"member_role":   domain.GroupMemberRolePlayer,
			},
		}); auditErr != nil {
			return auditErr
		}

		return enqueueGroupDomainEvent(txCtx, s.outbox, tx, SubjectGroupMemberJoined, s.version, inv.GroupID, corrID, now, &useradminv1.GroupMemberJoinedEvent{
			GroupId:    &commonv1.Uuid{Value: inv.GroupID.String()},
			UserId:     &commonv1.Uuid{Value: actorUser.ID.String()},
			MemberRole: useradminv1.GroupMemberRole_GROUP_MEMBER_ROLE_PLAYER,
		})
	})
	if err != nil {
		return AcceptInvitationOutput{}, err
	}

	return AcceptInvitationOutput{
		Membership:     membership,
		ServiceVersion: s.version,
	}, nil
}

// RemoveMember removes targetUserID from groupID (invoked by the managing GM
// or voluntarily by the member themselves), freeing their character seat and
// emitting group.member.removed via transactional outbox.
func (s *GroupService) RemoveMember(ctx context.Context, in RemoveMemberInput) (RemoveMemberOutput, error) {
	ctx, corrID := resolveCorrelationID(ctx, in.Actor.CorrelationID)
	if in.GroupID.IsNil() || in.TargetUserID.IsNil() {
		return RemoveMemberOutput{}, fmt.Errorf("%w: group_id and target_user_id are required", domain.ErrInvalidArgument)
	}
	if _, err := domain.ValidateBoundedSafeText("reason", in.Reason, domain.MaxGroupReasonLength, false); err != nil {
		return RemoveMemberOutput{}, err
	}
	now := s.now()

	actorUser, err := s.verifyGameplayActor(ctx, in.Actor, false, now)
	if err != nil {
		return RemoveMemberOutput{}, err
	}
	ctx = logging.WithGroupID(ctx, in.GroupID)

	var removed domain.GroupMembership
	err = runTx(ctx, s.tx, func(txCtx context.Context, tx repository.DBTX) error {
		grp, grpErr := s.groups.GetGroupByIDForUpdate(txCtx, tx, in.GroupID)
		if grpErr != nil {
			return grpErr
		}
		if grp.Status == domain.GroupStatusArchived {
			return fmt.Errorf("%w: cannot remove members from an archived group", domain.ErrFailedPrecondition)
		}

		isSelfLeave := in.TargetUserID == actorUser.ID
		isManagingGM := grp.GameMasterID == actorUser.ID && actorUser.Role == domain.RoleGameMaster
		if !isSelfLeave && !isManagingGM {
			return fmt.Errorf("%w: only the managing GAME_MASTER or the member themselves may remove a membership", domain.ErrPermissionDenied)
		}
		if isManagingGM && !isSelfLeave && s.cfg.AuthPolicy.RequireGMMFA {
			if mfaErr := s.verifyActorMFA(txCtx, tx, actorUser, in.Actor, now); mfaErr != nil {
				return mfaErr
			}
		}
		if in.TargetUserID == grp.GameMasterID {
			return fmt.Errorf("%w: managing GAME_MASTER cannot be removed via RemoveMember", domain.ErrFailedPrecondition)
		}

		tr, remErr := s.groups.RemoveMembership(txCtx, tx, in.GroupID, in.TargetUserID, now)
		if remErr != nil {
			return remErr
		}
		removed = tr.Membership

		reasonCode := "GM_REMOVED"
		if isSelfLeave {
			reasonCode = "SELF_LEAVE"
		}
		meta := map[string]any{
			"group_id":       in.GroupID.String(),
			"target_user_id": in.TargetUserID.String(),
			"reason_code":    reasonCode,
		}
		ev := &useradminv1.GroupMemberRemovedEvent{
			GroupId: &commonv1.Uuid{Value: in.GroupID.String()},
			UserId:  &commonv1.Uuid{Value: in.TargetUserID.String()},
		}
		if tr.Old.SelectedCharacterID != nil {
			meta["released_character_id"] = tr.Old.SelectedCharacterID.String()
			ev.ReleasedCharacterId = &commonv1.Uuid{Value: tr.Old.SelectedCharacterID.String()}
		}

		role := actorUser.Role
		if auditErr := recordAudit(txCtx, s.audit, tx, domain.AuditEntry{
			ActorUserID:    &actorUser.ID,
			ActorRole:      &role,
			Action:         "GROUP_MEMBER_REMOVED",
			TargetType:     "group_membership",
			TargetID:       &removed.ID,
			GroupID:        &in.GroupID,
			CorrelationID:  corrID,
			ServiceVersion: s.version,
			OldState:       tr.Old.ToAuditMap(),
			NewState:       tr.New.ToAuditMap(),
			Metadata:       meta,
		}); auditErr != nil {
			return auditErr
		}

		return enqueueGroupDomainEvent(txCtx, s.outbox, tx, SubjectGroupMemberRemoved, s.version, in.GroupID, corrID, now, ev)
	})
	if err != nil {
		return RemoveMemberOutput{}, err
	}

	return RemoveMemberOutput{
		Membership:     removed,
		ServiceVersion: s.version,
	}, nil
}

// ListGroupMembers lists active members of groupID for its managing GM or any
// active member of the Group.
func (s *GroupService) ListGroupMembers(ctx context.Context, in ListGroupMembersInput) (ListGroupMembersOutput, error) {
	ctx, _, _, err := s.loadAuthorizedGroupForRead(ctx, in.Actor, in.GroupID)
	if err != nil {
		return ListGroupMembersOutput{}, err
	}

	pageSize := clampPageSize(in.PageSize, defaultMemberPageSize)
	var cursor *uuid.UUID
	if trimmed := strings.TrimSpace(in.Cursor); trimmed != "" {
		parsed, parseErr := uuid.ParseNonNil(trimmed)
		if parseErr != nil {
			return ListGroupMembersOutput{}, fmt.Errorf("%w: invalid cursor", domain.ErrInvalidArgument)
		}
		cursor = &parsed
	}

	members, nextCursor, hasMore, err := s.groups.ListActiveMembers(ctx, s.readDB, in.GroupID, cursor, pageSize)
	if err != nil {
		return ListGroupMembersOutput{}, err
	}
	nextCursorStr := ""
	if nextCursor != nil {
		nextCursorStr = nextCursor.String()
	}
	return ListGroupMembersOutput{
		Members:        members,
		NextCursor:     nextCursorStr,
		HasMore:        hasMore,
		ServiceVersion: s.version,
	}, nil
}

func (s *GroupService) loadAuthorizedGroupForRead(
	ctx context.Context,
	actor Actor,
	groupID uuid.GroupID,
) (context.Context, repository.StoredUser, domain.Group, error) {
	ctx, _ = resolveCorrelationID(ctx, actor.CorrelationID)
	if groupID.IsNil() {
		return ctx, repository.StoredUser{}, domain.Group{}, fmt.Errorf("%w: group_id is required", domain.ErrInvalidArgument)
	}
	now := s.now()

	actorUser, err := s.verifyGameplayActor(ctx, actor, false, now)
	if err != nil {
		return ctx, repository.StoredUser{}, domain.Group{}, err
	}
	ctx = logging.WithGroupID(ctx, groupID)

	grp, err := s.groups.GetGroupByID(ctx, s.readDB, groupID)
	if err != nil {
		return ctx, repository.StoredUser{}, domain.Group{}, err
	}
	if grp.GameMasterID != actorUser.ID {
		if _, memErr := s.groups.GetActiveMembership(ctx, s.readDB, groupID, actorUser.ID); memErr != nil {
			if errors.Is(memErr, domain.ErrNotFound) {
				return ctx, repository.StoredUser{}, domain.Group{}, fmt.Errorf("%w: caller is not an active member of this group", domain.ErrPermissionDenied)
			}
			return ctx, repository.StoredUser{}, domain.Group{}, memErr
		}
	}
	return ctx, actorUser, grp, nil
}

// SelectGroupCharacter binds an active PLAYER member's single owned era-alive
// character seat in groupID, enforcing PostgreSQL UNIQUE (group_id, user_id)
// and UNIQUE (group_id, selected_character_id) invariants, verifying ownership
// and era liveness through [CharacterOwnershipVerifier], and emitting
// group.character.selected via transactional outbox (ADR-0010, Concept §2.2).
func (s *GroupService) SelectGroupCharacter(ctx context.Context, in SelectGroupCharacterInput) (SelectGroupCharacterOutput, error) {
	ctx, corrID := resolveCorrelationID(ctx, in.Actor.CorrelationID)
	if in.GroupID.IsNil() || in.CharacterID.IsNil() {
		return SelectGroupCharacterOutput{}, fmt.Errorf("%w: group_id and character_id are required", domain.ErrInvalidArgument)
	}
	now := s.now()

	actorUser, err := s.verifyGameplayActor(ctx, in.Actor, false, now)
	if err != nil {
		return SelectGroupCharacterOutput{}, err
	}
	ctx = logging.WithGroupID(ctx, in.GroupID)

	var updated domain.GroupMembership
	err = runTx(ctx, s.tx, func(txCtx context.Context, tx repository.DBTX) error {
		grp, grpErr := s.groups.GetGroupByIDForUpdate(txCtx, tx, in.GroupID)
		if grpErr != nil {
			return grpErr
		}
		if grp.Status != domain.GroupStatusLobby && grp.Status != domain.GroupStatusActive {
			return fmt.Errorf("%w: cannot select character when group status is %s", domain.ErrFailedPrecondition, grp.Status)
		}

		member, memErr := s.groups.GetActiveMembershipForUpdate(txCtx, tx, in.GroupID, actorUser.ID)
		if memErr != nil {
			if errors.Is(memErr, domain.ErrNotFound) {
				return fmt.Errorf("%w: caller is not an active member of this group", domain.ErrPermissionDenied)
			}
			return memErr
		}
		if member.MemberRole != domain.GroupMemberRolePlayer {
			return fmt.Errorf("%w: only PLAYER members may select a group character seat", domain.ErrPermissionDenied)
		}
		if member.SelectionLockedAt != nil {
			return fmt.Errorf("%w: character selection is already locked for this group", domain.ErrFailedPrecondition)
		}

		elig, verErr := s.charVerifier.VerifyEraAliveOwnedCharacter(txCtx, EraAliveCharacterCheck{
			GroupID:          in.GroupID,
			OwnerUserID:      actorUser.ID,
			CharacterID:      in.CharacterID,
			ReferenceSimDate: grp.SimStartDate,
			CorrelationID:    corrID,
		})
		if verErr != nil {
			return fmt.Errorf("verify era-alive owned character: %w", verErr)
		}
		if !elig.Eligible {
			if elig.DenialCode == "NOT_OWNED" {
				return fmt.Errorf("%w: character is not owned by caller", domain.ErrPermissionDenied)
			}
			return fmt.Errorf("%w: character is ineligible for group seat (%s)", domain.ErrFailedPrecondition, elig.DenialCode)
		}

		lockSelection := grp.Status == domain.GroupStatusActive
		tr, selErr := s.groups.SelectCharacter(txCtx, tx, in.GroupID, actorUser.ID, in.CharacterID, lockSelection, now)
		if selErr != nil {
			return selErr
		}
		updated = tr.Membership

		modeCode := "LIVE_PRIMARY"
		if elig.ReplayImmutable {
			modeCode = "REPLAY_IMMUTABLE"
		}
		role := actorUser.Role
		if auditErr := recordAudit(txCtx, s.audit, tx, domain.AuditEntry{
			ActorUserID:    &actorUser.ID,
			ActorRole:      &role,
			Action:         "GROUP_CHARACTER_SELECTED",
			TargetType:     "group_membership",
			TargetID:       &updated.ID,
			GroupID:        &in.GroupID,
			CorrelationID:  corrID,
			ServiceVersion: s.version,
			OldState:       tr.Old.ToAuditMap(),
			NewState:       tr.New.ToAuditMap(),
			Metadata: map[string]any{
				"group_id":     in.GroupID.String(),
				"character_id": in.CharacterID.String(),
				"reason_code":  modeCode,
			},
		}); auditErr != nil {
			return auditErr
		}

		return enqueueGroupDomainEvent(txCtx, s.outbox, tx, SubjectGroupCharacterSelected, s.version, in.GroupID, corrID, now, &useradminv1.GroupCharacterSelectedEvent{
			GroupId:     &commonv1.Uuid{Value: in.GroupID.String()},
			UserId:      &commonv1.Uuid{Value: actorUser.ID.String()},
			CharacterId: &commonv1.Uuid{Value: in.CharacterID.String()},
		})
	})
	if err != nil {
		return SelectGroupCharacterOutput{}, err
	}

	return SelectGroupCharacterOutput{
		Membership:     updated,
		ServiceVersion: s.version,
	}, nil
}

// TransferGroupCharacterSeat atomically synchronizes user_admin.group_memberships
// seats during an IN_GROUP CHARACTER_TRANSFER acceptance or managing-GM
// reversal while enforcing 1-PC-per-Player uniqueness and Group non-ARCHIVED
// invariants (Concept §2.11.3, ADR-0010).
func (s *GroupService) TransferGroupCharacterSeat(ctx context.Context, in TransferGroupCharacterSeatInput) (TransferGroupCharacterSeatOutput, error) {
	corrSeed := in.CorrelationID
	if corrSeed.IsNil() && in.Actor != nil {
		corrSeed = in.Actor.CorrelationID
	}
	ctx, corrID := resolveCorrelationID(ctx, corrSeed)
	if in.GroupID.IsNil() || in.CharacterID.IsNil() || in.FromUserID.IsNil() || in.ToUserID.IsNil() || in.TransferID.IsNil() {
		return TransferGroupCharacterSeatOutput{}, fmt.Errorf("%w: group_id, character_id, from_user_id, to_user_id, and transfer_id are required", domain.ErrInvalidArgument)
	}
	if in.FromUserID == in.ToUserID {
		return TransferGroupCharacterSeatOutput{}, fmt.Errorf("%w: from_user_id and to_user_id must be distinct", domain.ErrInvalidArgument)
	}
	now := s.now()
	ctx = logging.WithGroupID(ctx, in.GroupID)

	var actorUser *repository.StoredUser
	if in.IsReversal {
		if in.Actor == nil {
			return TransferGroupCharacterSeatOutput{}, fmt.Errorf("%w: managing GAME_MASTER actor is required for transfer reversal", domain.ErrPermissionDenied)
		}
		u, err := s.verifyGameplayActor(ctx, *in.Actor, true, now)
		if err != nil {
			return TransferGroupCharacterSeatOutput{}, err
		}
		actorUser = &u
	} else if in.Actor != nil {
		u, err := s.verifyGameplayActor(ctx, *in.Actor, false, now)
		if err != nil {
			return TransferGroupCharacterSeatOutput{}, err
		}
		actorUser = &u
	}

	var updatedMemberships []domain.GroupMembership
	err := runTx(ctx, s.tx, func(txCtx context.Context, tx repository.DBTX) error {
		grp, grpErr := s.groups.GetGroupByIDForUpdate(txCtx, tx, in.GroupID)
		if grpErr != nil {
			return grpErr
		}
		if grp.Status == domain.GroupStatusArchived {
			return fmt.Errorf("%w: group is archived; all IN_GROUP transfers are permanently non-reversible", domain.ErrFailedPrecondition)
		}
		if grp.Status == domain.GroupStatusPausedNoGM {
			return fmt.Errorf("%w: seat hand-offs are paused while group status is PAUSED_NO_GM", domain.ErrFailedPrecondition)
		}
		if in.IsReversal && (actorUser == nil || actorUser.ID != grp.GameMasterID) {
			return fmt.Errorf("%w: only the managing GAME_MASTER of this group may revert an IN_GROUP transfer", domain.ErrPermissionDenied)
		}

		fromUser, fErr := s.users.GetUserByID(txCtx, tx, in.FromUserID)
		if fErr != nil {
			return fErr
		}
		if !fromUser.Role.CanJoinGroups() {
			return fmt.Errorf("%w: outgoing user role %s cannot participate in character transfers", domain.ErrPermissionDenied, fromUser.Role)
		}
		toUser, tErr := s.users.GetUserByID(txCtx, tx, in.ToUserID)
		if tErr != nil {
			return tErr
		}
		if !toUser.Role.CanJoinGroups() {
			return fmt.Errorf("%w: incoming user role %s cannot participate in character transfers", domain.ErrPermissionDenied, toUser.Role)
		}
		if toUser.Status != domain.AccountStatusActive {
			return fmt.Errorf("%w: incoming owner account must be ACTIVE", domain.ErrFailedPrecondition)
		}

		transitions, trErr := s.groups.TransferCharacterSeat(
			txCtx,
			tx,
			in.GroupID,
			in.CharacterID,
			in.FromUserID,
			in.ToUserID,
			grp.Status == domain.GroupStatusActive,
			now,
		)
		if trErr != nil {
			return trErr
		}

		updatedMemberships = make([]domain.GroupMembership, 0, len(transitions))
		recipientAssigned := false
		for _, tr := range transitions {
			updatedMemberships = append(updatedMemberships, tr.Membership)
			if tr.Membership.UserID == in.ToUserID && tr.Membership.SelectedCharacterID != nil && *tr.Membership.SelectedCharacterID == in.CharacterID {
				recipientAssigned = true
			}
		}

		action := "GROUP_CHARACTER_SEAT_TRANSFERRED"
		reasonCode := "IN_GROUP_TRANSFER"
		if in.IsReversal {
			action = "GROUP_CHARACTER_SEAT_REVERTED"
			reasonCode = "GM_REVERSAL"
		}
		var actorIDPtr *uuid.UserID
		var actorRolePtr *domain.Role
		if actorUser != nil {
			idCopy := actorUser.ID
			roleCopy := actorUser.Role
			actorIDPtr = &idCopy
			actorRolePtr = &roleCopy
		}
		targetUUID := in.TransferID
		if auditErr := recordAudit(txCtx, s.audit, tx, domain.AuditEntry{
			ActorUserID:    actorIDPtr,
			ActorRole:      actorRolePtr,
			Action:         action,
			TargetType:     "character_transfer",
			TargetID:       &targetUUID,
			GroupID:        &in.GroupID,
			CorrelationID:  corrID,
			ServiceVersion: s.version,
			Metadata: map[string]any{
				"group_id":      in.GroupID.String(),
				"transfer_id":   in.TransferID.String(),
				"character_id":  in.CharacterID.String(),
				"from_user_id":  in.FromUserID.String(),
				"to_user_id":    in.ToUserID.String(),
				"updated_count": len(updatedMemberships),
				"reason_code":   reasonCode,
			},
		}); auditErr != nil {
			return auditErr
		}

		if recipientAssigned {
			return enqueueGroupDomainEvent(txCtx, s.outbox, tx, SubjectGroupCharacterSelected, s.version, in.GroupID, corrID, now, &useradminv1.GroupCharacterSelectedEvent{
				GroupId:     &commonv1.Uuid{Value: in.GroupID.String()},
				UserId:      &commonv1.Uuid{Value: in.ToUserID.String()},
				CharacterId: &commonv1.Uuid{Value: in.CharacterID.String()},
			})
		}
		return nil
	})
	if err != nil {
		return TransferGroupCharacterSeatOutput{}, err
	}

	return TransferGroupCharacterSeatOutput{
		UpdatedMemberships: updatedMemberships,
		ServiceVersion:     s.version,
	}, nil
}

// ActivateGroupNPC validates that npcCharacterID is strictly unowned
// (owner_user_id IS NULL) and era-alive via [CharacterOwnershipVerifier],
// records a zero-PII audit log, and emits group.npc.activated for the managing
// GAME_MASTER (Concept §2.8.4, ADR-0010).
func (s *GroupService) ActivateGroupNPC(ctx context.Context, in ActivateGroupNPCInput) (ActivateGroupNPCOutput, error) {
	ctx, corrID := resolveCorrelationID(ctx, in.Actor.CorrelationID)
	if in.GroupID.IsNil() || in.NPCCharacterID.IsNil() {
		return ActivateGroupNPCOutput{}, fmt.Errorf("%w: group_id and npc_character_id are required", domain.ErrInvalidArgument)
	}
	now := s.now()

	gmUser, err := s.verifyGameplayActor(ctx, in.Actor, true, now)
	if err != nil {
		return ActivateGroupNPCOutput{}, err
	}
	ctx = logging.WithGroupID(ctx, in.GroupID)

	err = runTx(ctx, s.tx, func(txCtx context.Context, tx repository.DBTX) error {
		grp, grpErr := s.groups.GetGroupByIDForUpdate(txCtx, tx, in.GroupID)
		if grpErr != nil {
			return grpErr
		}
		if grp.GameMasterID != gmUser.ID {
			return fmt.Errorf("%w: only the managing GAME_MASTER may activate NPCs in this group", domain.ErrPermissionDenied)
		}
		if grp.Status != domain.GroupStatusLobby && grp.Status != domain.GroupStatusActive {
			return fmt.Errorf("%w: cannot activate NPC when group status is %s", domain.ErrFailedPrecondition, grp.Status)
		}

		elig, verErr := s.charVerifier.VerifyUnownedNpcEligible(txCtx, UnownedNPCCheck{
			GroupID:          in.GroupID,
			CharacterID:      in.NPCCharacterID,
			ReferenceSimDate: grp.SimStartDate,
			CorrelationID:    corrID,
		})
		if verErr != nil {
			return fmt.Errorf("verify unowned npc eligibility: %w", verErr)
		}
		if !elig.Eligible {
			if elig.DenialCode == "CHARACTER_IS_OWNED" {
				return fmt.Errorf("%w: game masters may never activate player-owned characters as NPCs", domain.ErrPermissionDenied)
			}
			return fmt.Errorf("%w: unowned npc is ineligible for activation (%s)", domain.ErrFailedPrecondition, elig.DenialCode)
		}

		targetUUID := in.NPCCharacterID.UUID()
		role := gmUser.Role
		if auditErr := recordAudit(txCtx, s.audit, tx, domain.AuditEntry{
			ActorUserID:    &gmUser.ID,
			ActorRole:      &role,
			Action:         "GROUP_NPC_ACTIVATED",
			TargetType:     "character",
			TargetID:       &targetUUID,
			GroupID:        &in.GroupID,
			CorrelationID:  corrID,
			ServiceVersion: s.version,
			Metadata: map[string]any{
				"group_id":         in.GroupID.String(),
				"game_master_id":   gmUser.ID.String(),
				"npc_character_id": in.NPCCharacterID.String(),
			},
		}); auditErr != nil {
			return auditErr
		}

		return enqueueGroupDomainEvent(txCtx, s.outbox, tx, SubjectGroupNPCActivated, s.version, in.GroupID, corrID, now, &useradminv1.GroupNpcActivatedEvent{
			GroupId:        &commonv1.Uuid{Value: in.GroupID.String()},
			GameMasterId:   &commonv1.Uuid{Value: gmUser.ID.String()},
			NpcCharacterId: &commonv1.Uuid{Value: in.NPCCharacterID.String()},
		})
	})
	if err != nil {
		return ActivateGroupNPCOutput{}, err
	}

	return ActivateGroupNPCOutput{
		GroupID:        in.GroupID,
		NPCCharacterID: in.NPCCharacterID,
		ServiceVersion: s.version,
	}, nil
}

// ApproveNPCOwnershipClaim records managing-GM approval for a Player's
// NPC_OWNERSHIP_CLAIM when configured in GROUP.simulation_config, verifying
// claimant active membership with an open PC seat and unowned NPC eligibility
// (Concept §2.8.5, ADR-0010).
func (s *GroupService) ApproveNPCOwnershipClaim(ctx context.Context, in ApproveNPCOwnershipClaimInput) (ApproveNPCOwnershipClaimOutput, error) {
	ctx, corrID := resolveCorrelationID(ctx, in.Actor.CorrelationID)
	if in.GroupID.IsNil() || in.ClaimID.IsNil() || in.ClaimantUserID.IsNil() || in.NPCCharacterID.IsNil() {
		return ApproveNPCOwnershipClaimOutput{}, fmt.Errorf("%w: group_id, claim_id, claimant_user_id, and npc_character_id are required", domain.ErrInvalidArgument)
	}
	now := s.now()

	gmUser, err := s.verifyGameplayActor(ctx, in.Actor, true, now)
	if err != nil {
		return ApproveNPCOwnershipClaimOutput{}, err
	}
	ctx = logging.WithGroupID(ctx, in.GroupID)

	err = runTx(ctx, s.tx, func(txCtx context.Context, tx repository.DBTX) error {
		grp, grpErr := s.groups.GetGroupByIDForUpdate(txCtx, tx, in.GroupID)
		if grpErr != nil {
			return grpErr
		}
		if grp.GameMasterID != gmUser.ID {
			return fmt.Errorf("%w: only the managing GAME_MASTER may approve NPC ownership claims", domain.ErrPermissionDenied)
		}
		if grp.Status != domain.GroupStatusLobby && grp.Status != domain.GroupStatusActive {
			return fmt.Errorf("%w: cannot approve NPC claim when group status is %s", domain.ErrFailedPrecondition, grp.Status)
		}
		if !grp.SimulationConfig.NPCOwnershipClaim.Enabled {
			return fmt.Errorf("%w: npc_ownership_claim is disabled in group simulation_config", domain.ErrFailedPrecondition)
		}

		claimantUser, uErr := s.users.GetUserByID(txCtx, tx, in.ClaimantUserID)
		if uErr != nil {
			return uErr
		}
		if !claimantUser.Role.CanJoinGroups() {
			return fmt.Errorf("%w: users with role %s cannot claim NPC ownership", domain.ErrPermissionDenied, claimantUser.Role)
		}
		if claimantUser.Status != domain.AccountStatusActive {
			return fmt.Errorf("%w: claimant account must be ACTIVE", domain.ErrFailedPrecondition)
		}

		claimantMember, mErr := s.groups.GetActiveMembershipForUpdate(txCtx, tx, in.GroupID, in.ClaimantUserID)
		if mErr != nil {
			if errors.Is(mErr, domain.ErrNotFound) {
				return fmt.Errorf("%w: claimant is not an active member of this group", domain.ErrFailedPrecondition)
			}
			return mErr
		}
		if claimantMember.MemberRole != domain.GroupMemberRolePlayer {
			return fmt.Errorf("%w: claimant must hold PLAYER membership in this group", domain.ErrFailedPrecondition)
		}
		if claimantMember.SelectedCharacterID != nil {
			return fmt.Errorf("%w: claimant already holds a selected character seat in this group", domain.ErrFailedPrecondition)
		}

		claimantID := in.ClaimantUserID
		elig, verErr := s.charVerifier.VerifyUnownedNpcEligible(txCtx, UnownedNPCCheck{
			GroupID:             in.GroupID,
			CharacterID:         in.NPCCharacterID,
			ReferenceSimDate:    grp.SimStartDate,
			ClaimantUserID:      &claimantID,
			AllowSameGroupGMNPC: grp.SimulationConfig.NPCOwnershipClaim.AllowSameGroupGMNPC,
			CorrelationID:       corrID,
		})
		if verErr != nil {
			return fmt.Errorf("verify npc ownership claim eligibility: %w", verErr)
		}
		if !elig.Eligible {
			if elig.DenialCode == "CHARACTER_IS_OWNED" {
				return fmt.Errorf("%w: target character is already owned", domain.ErrPermissionDenied)
			}
			return fmt.Errorf("%w: target npc is ineligible for ownership claim (%s)", domain.ErrFailedPrecondition, elig.DenialCode)
		}

		role := gmUser.Role
		claimID := in.ClaimID
		return recordAudit(txCtx, s.audit, tx, domain.AuditEntry{
			ActorUserID:    &gmUser.ID,
			ActorRole:      &role,
			Action:         "GROUP_NPC_OWNERSHIP_CLAIM_APPROVED",
			TargetType:     "npc_ownership_claim",
			TargetID:       &claimID,
			GroupID:        &in.GroupID,
			CorrelationID:  corrID,
			ServiceVersion: s.version,
			Metadata: map[string]any{
				"group_id":         in.GroupID.String(),
				"claim_id":         in.ClaimID.String(),
				"claimant_user_id": in.ClaimantUserID.String(),
				"npc_character_id": in.NPCCharacterID.String(),
				"approved_at":      now,
			},
		})
	})
	if err != nil {
		return ApproveNPCOwnershipClaimOutput{}, err
	}

	return ApproveNPCOwnershipClaimOutput{
		ApprovedAt:     now,
		ServiceVersion: s.version,
	}, nil
}

func (s *GroupService) verifyGameplayActor(
	ctx context.Context,
	actor Actor,
	requireGM bool,
	now time.Time,
) (repository.StoredUser, error) {
	user, err := s.loadAndVerifyGameplayUser(ctx, actor, now)
	if err != nil {
		return repository.StoredUser{}, err
	}
	if !user.Role.CanJoinGroups() {
		return repository.StoredUser{}, fmt.Errorf("%w: role %s is strictly barred from campaign groups", domain.ErrPermissionDenied, user.Role)
	}
	if requireGM {
		if user.Role != domain.RoleGameMaster {
			return repository.StoredUser{}, fmt.Errorf("%w: active GAME_MASTER role is required", domain.ErrPermissionDenied)
		}
		if s.cfg.AuthPolicy.RequireGMMFA {
			if err := s.verifyActorMFA(ctx, s.readDB, user, actor, now); err != nil {
				return repository.StoredUser{}, err
			}
		}
	}
	return user, nil
}

func (s *GroupService) verifyGameplayActorWithRoleAudit(
	ctx context.Context,
	actor Actor,
	corrID uuid.CorrelationID,
	now time.Time,
) (repository.StoredUser, error) {
	user, err := s.loadAndVerifyGameplayUser(ctx, actor, now)
	if err != nil {
		return repository.StoredUser{}, err
	}
	if !user.Role.CanJoinGroups() {
		role := user.Role
		targetUUID := user.ID.UUID()
		if auditErr := runTx(ctx, s.tx, func(txCtx context.Context, tx repository.DBTX) error {
			return recordAudit(txCtx, s.audit, tx, domain.AuditEntry{
				ActorUserID:    &user.ID,
				ActorRole:      &role,
				Action:         "GROUP_MEMBERSHIP_ROLE_REJECTED",
				TargetType:     "user",
				TargetID:       &targetUUID,
				CorrelationID:  corrID,
				ServiceVersion: s.version,
				Metadata: map[string]any{
					"role":        role,
					"reason_code": "NON_GAMEPLAY_ROLE",
				},
			})
		}); auditErr != nil {
			s.logger.WarnContext(ctx, "failed to record GROUP_MEMBERSHIP_ROLE_REJECTED audit", slog.String("error", auditErr.Error()))
		}
		return repository.StoredUser{}, fmt.Errorf("%w: role %s is strictly barred from joining campaign groups", domain.ErrPermissionDenied, user.Role)
	}
	return user, nil
}

func (s *GroupService) loadAndVerifyGameplayUser(
	ctx context.Context,
	actor Actor,
	now time.Time,
) (repository.StoredUser, error) {
	if actor.UserID.IsNil() {
		return repository.StoredUser{}, fmt.Errorf("%w: authenticated actor user_id is required", domain.ErrUnauthenticated)
	}
	ctx = logging.WithUserID(ctx, actor.UserID)

	storedUser, err := s.users.GetUserByID(ctx, s.readDB, actor.UserID)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return repository.StoredUser{}, fmt.Errorf("%w: actor account not found", domain.ErrUnauthenticated)
		}
		return repository.StoredUser{}, err
	}
	if storedUser.Status.RequiresPrivacyOnlyScope() {
		return repository.StoredUser{}, fmt.Errorf("%w: account in %s status is restricted to GDPR privacy endpoints", domain.ErrPermissionDenied, storedUser.Status)
	}
	if storedUser.Status != domain.AccountStatusActive {
		return repository.StoredUser{}, fmt.Errorf("%w: actor account is not ACTIVE", domain.ErrUnauthenticated)
	}

	if !actor.SessionID.IsNil() {
		sess, sessErr := s.sessions.GetSessionByID(ctx, s.readDB, actor.SessionID)
		if sessErr != nil || sess.UserID != actor.UserID || sess.RevokedAt != nil || !sess.ExpiresAt.After(now) {
			return repository.StoredUser{}, fmt.Errorf("%w: active session required", domain.ErrUnauthenticated)
		}
		if sess.Scope != domain.SessionScopeFull {
			return repository.StoredUser{}, fmt.Errorf("%w: FULL session scope is required for group operations", domain.ErrPermissionDenied)
		}
	}
	return storedUser, nil
}

func (s *GroupService) verifyActorMFA(
	ctx context.Context,
	db repository.DBTX,
	user repository.StoredUser,
	actor Actor,
	now time.Time,
) error {
	if !user.MFAEnabled {
		return fmt.Errorf("%w: MFA enrollment is required for GAME_MASTER operations", domain.ErrPermissionDenied)
	}
	if !actor.SessionID.IsNil() {
		sess, err := s.sessions.GetSessionByID(ctx, db, actor.SessionID)
		if err != nil || sess.UserID != actor.UserID || sess.RevokedAt != nil || !sess.ExpiresAt.After(now) {
			return fmt.Errorf("%w: active session required", domain.ErrUnauthenticated)
		}
		if sess.MFAVerifiedAt == nil {
			return fmt.Errorf("%w: MFA-verified session is required for GAME_MASTER operations", domain.ErrPermissionDenied)
		}
		return nil
	}
	if !actor.MFAVerified {
		return fmt.Errorf("%w: MFA verification is required for GAME_MASTER operations", domain.ErrPermissionDenied)
	}
	return nil
}

func clampPageSize(requested, fallback int) int {
	if requested <= 0 {
		return fallback
	}
	if requested > maxPageSize {
		return maxPageSize
	}
	return requested
}

func simDateToProto(d domain.SimDate) (*commonv1.SimDate, error) {
	if err := d.Validate(); err != nil {
		return nil, err
	}
	// Bounds are guaranteed by d.Validate(): Year in [1, 9999], Month in [1, 12], Day in [1, 31].
	return &commonv1.SimDate{
		Year:  int32(d.Year),  //nolint:gosec // Validate guarantees Year in [1, 9999].
		Month: int32(d.Month), //nolint:gosec // Validate guarantees Month in [1, 12].
		Day:   int32(d.Day),   //nolint:gosec // Validate guarantees Day in [1, 31].
	}, nil
}
