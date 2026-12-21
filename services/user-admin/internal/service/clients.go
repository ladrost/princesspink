// SPDX-License-Identifier: BSD-3-Clause

package service

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	sharedcfg "github.com/ladrost/princesspink/libs/config"
	characterv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/character/v1"
	chatv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/chat/v1"
	commonv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/common/v1"
	websitev1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/website/v1"
	"github.com/ladrost/princesspink/libs/proto/grpcutil"
	"github.com/ladrost/princesspink/libs/telemetry"
	"github.com/ladrost/princesspink/libs/uuid"
	svccfg "github.com/ladrost/princesspink/services/user-admin/internal/config"
	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
)

const (
	// Canonical context names exposed inside princesspink.gdpr.export.v1.
	gdprContextCharacterRegistry = "character-registry"
	gdprContextChatService       = "chat-service"
	gdprContextWebsiteService    = "website-service"

	defaultUpstreamRPCTimeout = 5 * time.Second
)

// BuildClientTLSConfig derives outbound gRPC [grpcutil.TLSConfig] from explicit
// client overrides falling back to server mTLS paths and ADR-0024 PQ policy.
func BuildClientTLSConfig(
	cfg svccfg.UpstreamClientsConfig,
	serverCfg sharedcfg.ServerConfig,
	encCfg sharedcfg.EncryptionConfig,
) grpcutil.TLSConfig {
	base := grpcutil.TLSConfigFromServerConfig(serverCfg)
	if cfg.ClientTLSEnabled != nil {
		base.Enabled = *cfg.ClientTLSEnabled
	}
	if cfg.ClientMTLSEnabled != nil {
		base.MTLSEnabled = *cfg.ClientMTLSEnabled
	}
	base.MinVersion = cmp.Or(strings.TrimSpace(cfg.ClientTLSMinVersion), base.MinVersion)
	base.CertFile = cmp.Or(strings.TrimSpace(cfg.ClientTLSCertFile), base.CertFile)
	base.KeyFile = cmp.Or(strings.TrimSpace(cfg.ClientTLSKeyFile), base.KeyFile)
	base.CAFile = cmp.Or(strings.TrimSpace(cfg.ClientTLSCAFile), base.CAFile)
	base.ServerName = cmp.Or(strings.TrimSpace(cfg.ClientTLSServerName), base.ServerName)
	pqRequired := encCfg.TLSRequirePQ
	base.RequirePQ = &pqRequired
	base.AllowPureMLKEM1024 = encCfg.TLSAllowPureMLKEM1024
	return base
}

// DialGRPCClient establishes a Post-Quantum Hybrid mTLS gRPC client connection
// to an internal Phase 2 microservice via [grpcutil.NewClient] (ADR-0012,
// ADR-0024).
func DialGRPCClient(
	target string,
	env sharedcfg.Environment,
	serviceVersion string,
	callTimeout time.Duration,
	tlsCfg grpcutil.TLSConfig,
	rt *telemetry.Runtime,
) (*grpc.ClientConn, error) {
	var opts []grpcutil.ClientOption
	if rt != nil {
		opts = append(opts, grpcutil.WithClientTelemetry(rt))
	}
	return grpcutil.NewClient(grpcutil.ClientConfig{
		Target:         strings.TrimSpace(target),
		Environment:    env,
		ServiceVersion: serviceVersion,
		TLS:            tlsCfg,
		DefaultTimeout: effectiveTimeout(callTimeout),
	}, opts...)
}

// CharacterRegistryOwnershipVerifier adapts a Phase 2
// [characterv1.CharacterRegistryServiceClient] to [CharacterOwnershipVerifier]
// over Post-Quantum Hybrid mTLS with strict per-RPC deadlines and fail-closed
// ABORT/Unavailable error mapping (Concept §2.7, §2.8, §2.11, ADR-0010).
type CharacterRegistryOwnershipVerifier struct {
	client      characterv1.CharacterRegistryServiceClient
	callTimeout time.Duration
}

// Compile-time compliance assertion.
var _ CharacterOwnershipVerifier = (*CharacterRegistryOwnershipVerifier)(nil)

// NewCharacterRegistryOwnershipVerifier validates client and constructs a
// production [CharacterRegistryOwnershipVerifier].
func NewCharacterRegistryOwnershipVerifier(
	client characterv1.CharacterRegistryServiceClient,
	callTimeout time.Duration,
) (*CharacterRegistryOwnershipVerifier, error) {
	if client == nil {
		return nil, fmt.Errorf("%w: character-registry CharacterRegistryServiceClient must not be nil", domain.ErrInvalidArgument)
	}
	return &CharacterRegistryOwnershipVerifier{
		client:      client,
		callTimeout: effectiveTimeout(callTimeout),
	}, nil
}

// VerifyEraAliveOwnedCharacter synchronously calls
// character-registry.VerifyEraAliveOwnedCharacter with a bounded deadline,
// failing closed if reference_sim_date is unset or character-registry is
// unreachable or aborts.
func (v *CharacterRegistryOwnershipVerifier) VerifyEraAliveOwnedCharacter(
	ctx context.Context,
	check EraAliveCharacterCheck,
) (CharacterEligibilityResult, error) {
	if v == nil || v.client == nil {
		return CharacterEligibilityResult{}, fmt.Errorf("%w: character ownership verifier is not initialized", domain.ErrUpstreamUnavailable)
	}
	if check.GroupID.IsNil() || check.OwnerUserID.IsNil() || check.CharacterID.IsNil() {
		return CharacterEligibilityResult{}, fmt.Errorf("%w: group_id, owner_user_id, and character_id must not be nil", domain.ErrInvalidArgument)
	}
	if check.ReferenceSimDate == nil {
		return CharacterEligibilityResult{}, fmt.Errorf("%w: group sim_start_date preview must be configured before verifying character era liveness", domain.ErrFailedPrecondition)
	}
	pbRefDate, err := simDateToProto(*check.ReferenceSimDate)
	if err != nil {
		return CharacterEligibilityResult{}, err
	}

	callCtx, corrID := resolveCorrelationID(ctx, check.CorrelationID)
	callCtx, cancel := context.WithTimeout(callCtx, v.callTimeout)
	defer cancel()

	resp, err := v.client.VerifyEraAliveOwnedCharacter(callCtx, &characterv1.VerifyEraAliveOwnedCharacterRequest{
		GroupId:          &commonv1.Uuid{Value: check.GroupID.String()},
		OwnerUserId:      &commonv1.Uuid{Value: check.OwnerUserID.String()},
		CharacterId:      &commonv1.Uuid{Value: check.CharacterID.String()},
		ReferenceSimDate: pbRefDate,
		CorrelationId:    &commonv1.Uuid{Value: corrID.String()},
	})
	if err != nil {
		return CharacterEligibilityResult{}, mapUpstreamGRPCError("verify era-alive owned character via character-registry", err)
	}
	return CharacterEligibilityResult{
		DenialCode:      strings.TrimSpace(resp.GetDenialCode()),
		Eligible:        resp.GetEligible(),
		ReplayImmutable: resp.GetReplayImmutable(),
	}, nil
}

// VerifyUnownedNpcEligible synchronously calls
// character-registry.VerifyUnownedNpcEligible with a bounded deadline, failing
// closed if reference_sim_date is unset or character-registry is unreachable or
// aborts.
func (v *CharacterRegistryOwnershipVerifier) VerifyUnownedNpcEligible(
	ctx context.Context,
	check UnownedNPCCheck,
) (NPCEligibilityResult, error) {
	if v == nil || v.client == nil {
		return NPCEligibilityResult{}, fmt.Errorf("%w: character ownership verifier is not initialized", domain.ErrUpstreamUnavailable)
	}
	if check.GroupID.IsNil() || check.CharacterID.IsNil() {
		return NPCEligibilityResult{}, fmt.Errorf("%w: group_id and character_id must not be nil", domain.ErrInvalidArgument)
	}
	if check.ClaimantUserID != nil && check.ClaimantUserID.IsNil() {
		return NPCEligibilityResult{}, fmt.Errorf("%w: claimant_user_id must not be nil when provided", domain.ErrInvalidArgument)
	}
	if check.ReferenceSimDate == nil {
		return NPCEligibilityResult{}, fmt.Errorf("%w: group sim_start_date preview must be configured before verifying unowned NPC era liveness", domain.ErrFailedPrecondition)
	}
	pbRefDate, err := simDateToProto(*check.ReferenceSimDate)
	if err != nil {
		return NPCEligibilityResult{}, err
	}

	callCtx, corrID := resolveCorrelationID(ctx, check.CorrelationID)
	callCtx, cancel := context.WithTimeout(callCtx, v.callTimeout)
	defer cancel()

	req := &characterv1.VerifyUnownedNpcEligibleRequest{
		GroupId:             &commonv1.Uuid{Value: check.GroupID.String()},
		CharacterId:         &commonv1.Uuid{Value: check.CharacterID.String()},
		ReferenceSimDate:    pbRefDate,
		AllowSameGroupGmNpc: check.AllowSameGroupGMNPC,
		CorrelationId:       &commonv1.Uuid{Value: corrID.String()},
	}
	if check.ClaimantUserID != nil {
		req.ClaimantUserId = &commonv1.Uuid{Value: check.ClaimantUserID.String()}
	}

	resp, err := v.client.VerifyUnownedNpcEligible(callCtx, req)
	if err != nil {
		return NPCEligibilityResult{}, mapUpstreamGRPCError("verify unowned NPC eligibility via character-registry", err)
	}
	return NPCEligibilityResult{
		DenialCode:      strings.TrimSpace(resp.GetDenialCode()),
		Eligible:        resp.GetEligible(),
		ReplayImmutable: resp.GetReplayImmutable(),
	}, nil
}

// SealGroupTransfersIrreversible synchronously notifies
// character-registry.SealGroupTransfersIrreversible with a bounded deadline to
// mark completed IN_GROUP transfers non-reversible and cancel open PENDING
// offers upon Group archival.
func (v *CharacterRegistryOwnershipVerifier) SealGroupTransfersIrreversible(
	ctx context.Context,
	groupID uuid.GroupID,
	archivedAt time.Time,
	correlationID uuid.CorrelationID,
) (SealGroupTransfersResult, error) {
	if v == nil || v.client == nil {
		return SealGroupTransfersResult{}, fmt.Errorf("%w: character ownership verifier is not initialized", domain.ErrUpstreamUnavailable)
	}
	if groupID.IsNil() {
		return SealGroupTransfersResult{}, fmt.Errorf("%w: group_id must not be nil", domain.ErrInvalidArgument)
	}
	if archivedAt.IsZero() {
		return SealGroupTransfersResult{}, fmt.Errorf("%w: archived_at must not be zero", domain.ErrInvalidArgument)
	}

	callCtx, corrID := resolveCorrelationID(ctx, correlationID)
	callCtx, cancel := context.WithTimeout(callCtx, v.callTimeout)
	defer cancel()

	resp, err := v.client.SealGroupTransfersIrreversible(callCtx, &characterv1.SealGroupTransfersIrreversibleRequest{
		GroupId:       &commonv1.Uuid{Value: groupID.String()},
		ArchivedAt:    timestamppb.New(archivedAt.UTC()),
		CorrelationId: &commonv1.Uuid{Value: corrID.String()},
	})
	if err != nil {
		return SealGroupTransfersResult{}, mapUpstreamGRPCError("seal group transfers irreversible via character-registry", err)
	}
	return SealGroupTransfersResult{
		SealedTransferCount:  resp.GetSealedTransferCount(),
		CanceledPendingCount: resp.GetCancelledPendingCount(),
	}, nil
}

// FailClosedCharacterOwnershipVerifier denies character-registry verification
// calls whenever CHARACTER_REGISTRY_GRPC_TARGET is unconfigured in local mode.
type FailClosedCharacterOwnershipVerifier struct{}

// Compile-time compliance assertion.
var _ CharacterOwnershipVerifier = FailClosedCharacterOwnershipVerifier{}

// VerifyEraAliveOwnedCharacter fails closed with [domain.ErrUpstreamUnavailable].
func (FailClosedCharacterOwnershipVerifier) VerifyEraAliveOwnedCharacter(
	_ context.Context,
	_ EraAliveCharacterCheck,
) (CharacterEligibilityResult, error) {
	return CharacterEligibilityResult{}, fmt.Errorf("%w: CHARACTER_REGISTRY_GRPC_TARGET is not configured", domain.ErrUpstreamUnavailable)
}

// VerifyUnownedNpcEligible fails closed with [domain.ErrUpstreamUnavailable].
func (FailClosedCharacterOwnershipVerifier) VerifyUnownedNpcEligible(
	_ context.Context,
	_ UnownedNPCCheck,
) (NPCEligibilityResult, error) {
	return NPCEligibilityResult{}, fmt.Errorf("%w: CHARACTER_REGISTRY_GRPC_TARGET is not configured", domain.ErrUpstreamUnavailable)
}

// SealGroupTransfersIrreversible fails closed with [domain.ErrUpstreamUnavailable].
func (FailClosedCharacterOwnershipVerifier) SealGroupTransfersIrreversible(
	_ context.Context,
	_ uuid.GroupID,
	_ time.Time,
	_ uuid.CorrelationID,
) (SealGroupTransfersResult, error) {
	return SealGroupTransfersResult{}, fmt.Errorf("%w: CHARACTER_REGISTRY_GRPC_TARGET is not configured", domain.ErrUpstreamUnavailable)
}

// CharacterRegistryExportCollector implements [UserDataExportCollector] for
// services/character-registry over PQ Hybrid mTLS (ADR-0025).
type CharacterRegistryExportCollector struct {
	client      characterv1.CharacterRegistryServiceClient
	callTimeout time.Duration
}

// Compile-time compliance assertion.
var _ UserDataExportCollector = (*CharacterRegistryExportCollector)(nil)

// NewCharacterRegistryExportCollector constructs a federated GDPR export
// collector backed by [characterv1.CharacterRegistryServiceClient].
func NewCharacterRegistryExportCollector(
	client characterv1.CharacterRegistryServiceClient,
	callTimeout time.Duration,
) (*CharacterRegistryExportCollector, error) {
	if client == nil {
		return nil, fmt.Errorf("%w: character-registry CharacterRegistryServiceClient must not be nil", domain.ErrInvalidArgument)
	}
	return &CharacterRegistryExportCollector{
		client:      client,
		callTimeout: effectiveTimeout(callTimeout),
	}, nil
}

// ContextName returns "character-registry".
func (c *CharacterRegistryExportCollector) ContextName() string {
	return gdprContextCharacterRegistry
}

// CollectUserData fetches the data subject's sanitized GDPR Art. 15/20 JSON
// section from character-registry with a bounded per-RPC deadline.
func (c *CharacterRegistryExportCollector) CollectUserData(
	ctx context.Context,
	req UserDataExportContextRequest,
) (UserDataExportSection, error) {
	if c == nil || c.client == nil {
		return UserDataExportSection{}, fmt.Errorf("%w: character-registry export collector is not initialized", domain.ErrUpstreamUnavailable)
	}
	return collectRemoteExportSection(
		ctx,
		gdprContextCharacterRegistry,
		c.callTimeout,
		req,
		func(callCtx context.Context, userIDProto, corrProto *commonv1.Uuid, roleProto commonv1.Role) (string, []byte, bool, error) {
			resp, err := c.client.CollectUserDataExport(callCtx, &characterv1.CollectUserDataExportRequest{
				UserId:        userIDProto,
				Role:          roleProto,
				CorrelationId: corrProto,
			})
			if err != nil {
				return "", nil, false, err
			}
			return resp.GetContextName(), resp.GetPayloadJson(), resp.GetHasData(), nil
		},
	)
}

// ChatServiceExportCollector implements [UserDataExportCollector] for
// services/chat-service over PQ Hybrid mTLS (ADR-0025).
type ChatServiceExportCollector struct {
	client      chatv1.ChatServiceClient
	callTimeout time.Duration
}

// Compile-time compliance assertion.
var _ UserDataExportCollector = (*ChatServiceExportCollector)(nil)

// NewChatServiceExportCollector constructs a federated GDPR export collector
// backed by [chatv1.ChatServiceClient].
func NewChatServiceExportCollector(
	client chatv1.ChatServiceClient,
	callTimeout time.Duration,
) (*ChatServiceExportCollector, error) {
	if client == nil {
		return nil, fmt.Errorf("%w: chat-service ChatServiceClient must not be nil", domain.ErrInvalidArgument)
	}
	return &ChatServiceExportCollector{
		client:      client,
		callTimeout: effectiveTimeout(callTimeout),
	}, nil
}

// ContextName returns "chat-service".
func (c *ChatServiceExportCollector) ContextName() string {
	return gdprContextChatService
}

// CollectUserData fetches the data subject's sanitized GDPR Art. 15/20 JSON
// section from chat-service with a bounded per-RPC deadline.
func (c *ChatServiceExportCollector) CollectUserData(
	ctx context.Context,
	req UserDataExportContextRequest,
) (UserDataExportSection, error) {
	if c == nil || c.client == nil {
		return UserDataExportSection{}, fmt.Errorf("%w: chat-service export collector is not initialized", domain.ErrUpstreamUnavailable)
	}
	return collectRemoteExportSection(
		ctx,
		gdprContextChatService,
		c.callTimeout,
		req,
		func(callCtx context.Context, userIDProto, corrProto *commonv1.Uuid, roleProto commonv1.Role) (string, []byte, bool, error) {
			resp, err := c.client.CollectUserDataExport(callCtx, &chatv1.CollectUserDataExportRequest{
				UserId:        userIDProto,
				Role:          roleProto,
				CorrelationId: corrProto,
			})
			if err != nil {
				return "", nil, false, err
			}
			return resp.GetContextName(), resp.GetPayloadJson(), resp.GetHasData(), nil
		},
	)
}

// WebsiteServiceExportCollector implements [UserDataExportCollector] for
// services/website-service over PQ Hybrid mTLS (ADR-0025).
type WebsiteServiceExportCollector struct {
	client      websitev1.WebsiteServiceClient
	callTimeout time.Duration
}

// Compile-time compliance assertion.
var _ UserDataExportCollector = (*WebsiteServiceExportCollector)(nil)

// NewWebsiteServiceExportCollector constructs a federated GDPR export collector
// backed by [websitev1.WebsiteServiceClient].
func NewWebsiteServiceExportCollector(
	client websitev1.WebsiteServiceClient,
	callTimeout time.Duration,
) (*WebsiteServiceExportCollector, error) {
	if client == nil {
		return nil, fmt.Errorf("%w: website-service WebsiteServiceClient must not be nil", domain.ErrInvalidArgument)
	}
	return &WebsiteServiceExportCollector{
		client:      client,
		callTimeout: effectiveTimeout(callTimeout),
	}, nil
}

// ContextName returns "website-service".
func (c *WebsiteServiceExportCollector) ContextName() string {
	return gdprContextWebsiteService
}

// CollectUserData fetches the data subject's sanitized GDPR Art. 15/20 JSON
// section from website-service with a bounded per-RPC deadline.
func (c *WebsiteServiceExportCollector) CollectUserData(
	ctx context.Context,
	req UserDataExportContextRequest,
) (UserDataExportSection, error) {
	if c == nil || c.client == nil {
		return UserDataExportSection{}, fmt.Errorf("%w: website-service export collector is not initialized", domain.ErrUpstreamUnavailable)
	}
	return collectRemoteExportSection(
		ctx,
		gdprContextWebsiteService,
		c.callTimeout,
		req,
		func(callCtx context.Context, userIDProto, corrProto *commonv1.Uuid, roleProto commonv1.Role) (string, []byte, bool, error) {
			resp, err := c.client.CollectUserDataExport(callCtx, &websitev1.CollectUserDataExportRequest{
				UserId:        userIDProto,
				Role:          roleProto,
				CorrelationId: corrProto,
			})
			if err != nil {
				return "", nil, false, err
			}
			return resp.GetContextName(), resp.GetPayloadJson(), resp.GetHasData(), nil
		},
	)
}

type remoteExportRPCFn func(
	callCtx context.Context,
	userIDProto, corrProto *commonv1.Uuid,
	roleProto commonv1.Role,
) (contextName string, payloadJSON []byte, hasData bool, err error)

func collectRemoteExportSection(
	ctx context.Context,
	expectedContext string,
	timeout time.Duration,
	req UserDataExportContextRequest,
	rpcFn remoteExportRPCFn,
) (UserDataExportSection, error) {
	if req.UserID.IsNil() {
		return UserDataExportSection{}, fmt.Errorf("%w: user_id is required for federated GDPR export", domain.ErrInvalidArgument)
	}
	roleProto := domainRoleToProto(req.Role)
	if roleProto == commonv1.Role_ROLE_UNSPECIFIED {
		return UserDataExportSection{}, fmt.Errorf("%w: valid user role is required for federated GDPR export", domain.ErrInvalidArgument)
	}

	callCtx, corrID := resolveCorrelationID(ctx, req.CorrelationID)
	callCtx, cancel := context.WithTimeout(callCtx, effectiveTimeout(timeout))
	defer cancel()

	ctxName, rawPayload, hasData, err := rpcFn(
		callCtx,
		&commonv1.Uuid{Value: req.UserID.String()},
		&commonv1.Uuid{Value: corrID.String()},
		roleProto,
	)
	if err != nil {
		return UserDataExportSection{}, mapUpstreamGRPCError("collect "+expectedContext+" GDPR export", err)
	}
	if !hasData {
		return UserDataExportSection{ContextName: expectedContext}, nil
	}

	trimmed := bytes.TrimSpace(rawPayload)
	if len(trimmed) == 0 {
		return UserDataExportSection{ContextName: expectedContext}, nil
	}
	if name := strings.TrimSpace(ctxName); name != "" && name != expectedContext {
		return UserDataExportSection{}, fmt.Errorf("%w: %s returned mismatched export context %q", domain.ErrFailedPrecondition, expectedContext, name)
	}
	if !json.Valid(trimmed) {
		return UserDataExportSection{}, fmt.Errorf("%w: %s returned invalid GDPR export JSON", domain.ErrFailedPrecondition, expectedContext)
	}
	return UserDataExportSection{
		ContextName: expectedContext,
		Payload:     bytes.Clone(trimmed),
	}, nil
}

func effectiveTimeout(d time.Duration) time.Duration {
	if d <= 0 {
		return defaultUpstreamRPCTimeout
	}
	return d
}

// mapUpstreamGRPCError translates outbound gRPC status errors into sanitized
// user-admin domain sentinels without passing through raw upstream status errors.
func mapUpstreamGRPCError(op string, err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.Canceled) {
		return fmt.Errorf("%s: %w", op, context.Canceled)
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("%s: %w", op, context.DeadlineExceeded)
	}

	st := status.Convert(err)
	msg := st.Message()
	switch st.Code() {
	case codes.Canceled:
		return fmt.Errorf("%s: %w", op, context.Canceled)
	case codes.DeadlineExceeded:
		return fmt.Errorf("%s: %w", op, context.DeadlineExceeded)
	case codes.Aborted:
		return fmt.Errorf("%w: %s: %s", domain.ErrUpstreamAborted, op, msg)
	case codes.Unavailable, codes.ResourceExhausted, codes.Unknown, codes.Internal, codes.DataLoss, codes.Unimplemented:
		return fmt.Errorf("%w: %s: %s", domain.ErrUpstreamUnavailable, op, msg)
	case codes.InvalidArgument:
		return fmt.Errorf("%w: %s: %s", domain.ErrInvalidArgument, op, msg)
	case codes.Unauthenticated:
		return fmt.Errorf("%w: %s: %s", domain.ErrUnauthenticated, op, msg)
	case codes.PermissionDenied:
		return fmt.Errorf("%w: %s: %s", domain.ErrPermissionDenied, op, msg)
	case codes.NotFound:
		return fmt.Errorf("%w: %s: %s", domain.ErrNotFound, op, msg)
	case codes.AlreadyExists:
		return fmt.Errorf("%w: %s: %s", domain.ErrConflict, op, msg)
	case codes.FailedPrecondition:
		return fmt.Errorf("%w: %s: %s", domain.ErrFailedPrecondition, op, msg)
	default:
		return fmt.Errorf("%w: %s: %s", domain.ErrUpstreamUnavailable, op, msg)
	}
}
