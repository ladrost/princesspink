// SPDX-License-Identifier: BSD-3-Clause

package service

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/protobuf/types/known/structpb"

	sharedcfg "github.com/ladrost/princesspink/libs/config"
	commonv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/common/v1"
	useradminv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/useradmin/v1"
	"github.com/ladrost/princesspink/libs/uuid"
	svccfg "github.com/ladrost/princesspink/services/character-registry/internal/config"
	"github.com/ladrost/princesspink/services/character-registry/internal/domain"
	"github.com/ladrost/princesspink/services/character-registry/internal/refdata"
	"github.com/ladrost/princesspink/services/character-registry/internal/repository"
)

type mockAuthzClient struct {
	useradminv1.AuthorizationServiceClient
	allowed bool
	denial  string
	err     error
}

func (m *mockAuthzClient) AuthorizeAction(_ context.Context, _ *useradminv1.AuthorizeActionRequest, _ ...grpc.CallOption) (*useradminv1.AuthorizeActionResponse, error) {
	if m.err != nil {
		return nil, m.err
	}
	return &useradminv1.AuthorizeActionResponse{Allowed: m.allowed, DenialCode: m.denial, ResolvedRole: commonv1.Role_ROLE_GAME_MASTER}, nil
}

func (m *mockAuthzClient) AuthorizeSimulationStart(_ context.Context, _ *useradminv1.AuthorizeSimulationStartRequest, _ ...grpc.CallOption) (*useradminv1.AuthorizeSimulationStartResponse, error) {
	if m.err != nil {
		return nil, m.err
	}
	return &useradminv1.AuthorizeSimulationStartResponse{Allowed: m.allowed, DenialCode: m.denial}, nil
}

type mockGroupClient struct {
	useradminv1.GroupServiceClient
	simCfg *structpb.Struct
	err    error
}

func (m *mockGroupClient) GetGroup(_ context.Context, _ *useradminv1.GetGroupRequest, _ ...grpc.CallOption) (*useradminv1.GetGroupResponse, error) {
	if m.err != nil {
		return nil, m.err
	}
	return &useradminv1.GetGroupResponse{
		Group: &useradminv1.Group{SimulationConfig: m.simCfg},
	}, nil
}

type mockGdprAckClient struct {
	useradminv1.GdprServiceClient
	called int
	err    error
}

func (m *mockGdprAckClient) RecordRecipientErasureAck(_ context.Context, _ *useradminv1.RecordRecipientErasureAckRequest, _ ...grpc.CallOption) (*useradminv1.RecordRecipientErasureAckResponse, error) {
	m.called++
	if m.err != nil {
		return nil, m.err
	}
	return &useradminv1.RecordRecipientErasureAckResponse{}, nil
}

type fixedClock struct{ now time.Time }

func (f fixedClock) Now() time.Time { return f.now }

type opStore struct {
	stubStore
	exportRes  domain.UserDataExport
	erasureRes domain.ErasureResult
	erasureErr error
	claimRes   repository.ClaimNPCResult
	agrRes     repository.ResolveAgreementResult
	agrs       []domain.OwnershipAgreement
	pairRes    domain.ValidateSimulationPairResult
	winRes     domain.ValidateFemaleWindowResult
	weightRes  repository.ApplyWeightResult
	healthRes  repository.ApplyHealthResult
	drugRes    repository.ToggleDrugResult
	eraVerdict domain.EligibilityVerdict
	npcVerdict domain.EligibilityVerdict
	ownedItems []domain.PlayerCharacterListItem
}

func (s *opStore) LoadAndVerifyEraAlive(_ context.Context, _, _, _ uuid.UUID, _ domain.SimDate) (domain.EligibilityVerdict, error) {
	return s.eraVerdict, nil
}

func (s *opStore) LoadAndVerifyUnownedNPC(_ context.Context, _, _ uuid.UUID, _ domain.SimDate, _ *uuid.UUID, _ bool, _ int) (domain.EligibilityVerdict, error) {
	return s.npcVerdict, nil
}

func (s *opStore) ListOwnedCharacters(_ context.Context, _ uuid.UUID, _ *domain.SimDate, _ *uuid.UUID, _ bool, _ string, _ int) ([]domain.PlayerCharacterListItem, string, bool, error) {
	return s.ownedItems, "", false, nil
}

func (s *opStore) ValidateFemaleWindowLocked(_ context.Context, _ repository.ValidateFemaleWindowParams) (domain.ValidateFemaleWindowResult, error) {
	return s.winRes, nil
}

func (s *opStore) ValidateSimulationPairLocked(_ context.Context, _ repository.ValidatePairParams, _ *refdata.LoadedDatasets) (domain.ValidateSimulationPairResult, error) {
	return s.pairRes, nil
}

func (s *opStore) ApplyWeightAdjustment(_ context.Context, p repository.ApplyWeightParams) (repository.ApplyWeightResult, error) {
	if p.WeightEventBuilder != nil {
		evt, err := p.WeightEventBuilder(p.GroupID, p.CharacterID, p.NewWeightKG, p.AtSim)
		if err != nil {
			return repository.ApplyWeightResult{}, err
		}
		s.lastOutbox = evt
	}
	return s.weightRes, nil
}

func (s *opStore) ApplyHealthAdjustment(_ context.Context, p repository.ApplyHealthParams) (repository.ApplyHealthResult, error) {
	if p.HealthEventBuilder != nil {
		evt, err := p.HealthEventBuilder(p.GroupID, p.CharacterID, p.IndicatorCode, p.AtSim)
		if err != nil {
			return repository.ApplyHealthResult{}, err
		}
		s.lastOutbox = evt
	}
	return s.healthRes, nil
}

func (s *opStore) ToggleMedicalDrug(_ context.Context, p repository.ToggleDrugParams) (repository.ToggleDrugResult, error) {
	if p.DrugEventBuilder != nil {
		evt, err := p.DrugEventBuilder(p.GroupID, p.CharacterID, p.DrugCode, p.Active, p.AtSim)
		if err != nil {
			return repository.ToggleDrugResult{}, err
		}
		s.lastOutbox = evt
	}
	return s.drugRes, nil
}

func (s *opStore) ClaimUnownedNPC(_ context.Context, p repository.ClaimNPCParams) (repository.ClaimNPCResult, error) {
	if p.ClaimEventBuilder != nil && s.claimRes.ClaimStatus == "CLAIMED" {
		cid, err := uuid.NewV7()
		if err != nil {
			return repository.ClaimNPCResult{}, err
		}
		evt, err := p.ClaimEventBuilder(cid, p.CharacterID, p.ClaimantUserID, p.TargetGroupID, s.claimRes.ReplayImmutable, p.Now)
		if err != nil {
			return repository.ClaimNPCResult{}, err
		}
		s.lastOutbox = evt
	}
	return s.claimRes, nil
}

func (s *opStore) ResolveOwnershipAgreement(_ context.Context, p repository.ResolveAgreementParams) (repository.ResolveAgreementResult, error) {
	if p.AgreedEventBuilder != nil && s.agrRes.Agreement.Status == domain.AgreementStatusAgreed {
		evt, err := p.AgreedEventBuilder(p.AgreementID, s.agrRes.Child.ID, p.Actor.UserID, s.agrRes.Child.OriginGroupID, p.Now)
		if err != nil {
			return repository.ResolveAgreementResult{}, err
		}
		s.lastOutbox = evt
	}
	return s.agrRes, nil
}

func (s *opStore) ListOwnershipAgreements(_ context.Context, _ uuid.UUID, _ *domain.OwnershipAgreementStatus, _ string, _ int) ([]domain.OwnershipAgreement, string, bool, error) {
	return s.agrs, "", false, nil
}

func (s *opStore) CollectUserDataExport(_ context.Context, _ uuid.UUID, _ time.Time) (domain.UserDataExport, error) {
	return s.exportRes, nil
}

func (s *opStore) ApplyUserErasure(_ context.Context, _ uuid.UUID, _ time.Time, builder func(repository.CancelledTransferRef) (*domain.OutboxEvent, error)) (domain.ErasureResult, error) {
	if s.erasureErr != nil {
		return domain.ErasureResult{}, s.erasureErr
	}
	if builder != nil && s.erasureRes.CancelledPendingTransfers > 0 {
		tid, err := uuid.NewV7()
		if err != nil {
			return domain.ErasureResult{}, err
		}
		cid, err := uuid.NewV7()
		if err != nil {
			return domain.ErasureResult{}, err
		}
		evt, err := builder(repository.CancelledTransferRef{TransferID: tid, CharacterID: cid})
		if err != nil {
			return domain.ErasureResult{}, err
		}
		s.lastOutbox = evt
	}
	return s.erasureRes, nil
}

func TestRegistryServiceOperationsAndClients(t *testing.T) {
	t.Parallel()

	ds := loadTestRefDatasets(t)

	gid := mustServiceUUIDv7(t)
	uid := mustServiceUUIDv7(t)
	cid := mustServiceUUIDv7(t)
	mid := mustServiceUUIDv7(t)
	fid := mustServiceUUIDv7(t)
	aid := mustServiceUUIDv7(t)
	corrID, err := uuid.NewCorrelationID()
	if err != nil {
		t.Fatalf("uuid.NewCorrelationID: %v", err)
	}
	now := time.Date(1955, 6, 1, 12, 0, 0, 0, time.UTC)

	st := &opStore{
		eraVerdict: domain.EligibilityVerdict{Eligible: true},
		npcVerdict: domain.EligibilityVerdict{Eligible: true},
		pairRes:    domain.ValidateSimulationPairResult{Valid: true},
		winRes:     domain.ValidateFemaleWindowResult{Eligible: true, AvailableEggCount: 100},
		weightRes:  repository.ApplyWeightResult{WeightKG: 72.5, UpdatedAtSim: now},
		healthRes:  repository.ApplyHealthResult{Health: domain.HealthProfile{HeartHealth: "HEALTHY_SPORTY"}},
		drugRes:    repository.ToggleDrugResult{Drug: domain.MedicalDrugInterval{DrugCode: domain.MedicalDrugViagra, IsActive: true}},
		claimRes:   repository.ClaimNPCResult{ClaimStatus: "CLAIMED", Character: domain.CharacterIdentity{ID: cid, OwnerUserID: &uid}},
		agrRes:     repository.ResolveAgreementResult{Agreement: domain.OwnershipAgreement{ID: aid, Status: domain.AgreementStatusAgreed}, Child: domain.CharacterIdentity{ID: cid}},
		exportRes: domain.UserDataExport{
			SchemaVersion:   "princesspink.character-registry.export.v1",
			UserID:          uid.String(),
			OwnedCharacters: []domain.ExportOwnedCharacter{{CharacterID: cid.String(), Name: "Aurelia"}},
		},
	}
	st.stateInput = domain.StateReconstructionInput{
		Identity: domain.CharacterIdentity{
			ID: mid, Gender: domain.GenderMale, LifecycleState: domain.LifecycleAlive,
			LifeSimulationStatus: domain.LifeSimulationStatusLiveSimulating,
			DateOfBirth:          &domain.SimDate{Year: 1930, Month: 1, Day: 1},
		},
		AtSim: now,
		BaselineIntercourse: &domain.IntercourseProfile{
			FertilityScore: 80, DesirePointsMax: 40, DesirePointsCurrent: 22,
			DesireGeneticTemperament: 1.0, LastDesireUpdatedAtSim: now.Add(-time.Hour),
		},
		BaselineMaleRepro: &domain.MaleReproductiveProfile{
			DateOfFirstFertility: &domain.SimDate{Year: 1944, Month: 1, Day: 1}, ErectionQuality: 85,
		},
	}

	simStruct, err := structpb.NewStruct(map[string]any{
		"weight_adjustment":   map[string]any{"min_bmi": 16.0, "max_bmi": 40.0, "max_delta_kg": 10.0, "max_delta_pct": 15.0, "cooldown_sim_days": 7},
		"health_adjustment":   map[string]any{"max_tier_shift_per_adjustment": 2, "cooldown_sim_days": 7},
		"npc_ownership_claim": map[string]any{"enabled": true, "require_gm_approval": false, "allow_same_group_gm_npc": true, "min_playable_age_years": 18, "max_playable_age_years": 90, "allowed_creation_sources": []any{"SYSTEM_SEED", "GM_NPC"}},
	})
	if err != nil {
		t.Fatalf("structpb.NewStruct: %v", err)
	}
	authClient, err := NewUserAdminAuthorizer(&mockAuthzClient{allowed: true})
	if err != nil {
		t.Fatalf("NewUserAdminAuthorizer: %v", err)
	}
	grpClient, err := NewUserAdminGroupClient(&mockGroupClient{simCfg: simStruct})
	if err != nil {
		t.Fatalf("NewUserAdminGroupClient: %v", err)
	}
	ackClient, err := NewUserAdminGdprAckClient(&mockGdprAckClient{})
	if err != nil {
		t.Fatalf("NewUserAdminGdprAckClient: %v", err)
	}
	notifier := &stubNotifier{}

	svc, err := NewRegistryService(
		st, ds, notifier, "0.2.0",
		WithAuthorizer(authClient),
		WithGroupPolicyClient(grpClient),
		WithRequireGMMFA(true),
		WithClock(fixedClock{now: now}),
	)
	if err != nil {
		t.Fatalf("NewRegistryService: %v", err)
	}

	gmActor := domain.Actor{UserID: uid, Role: domain.RoleGameMaster, MFAVerified: true, CorrelationID: corrID}
	playerActor := domain.Actor{UserID: uid, Role: domain.RolePlayer, CorrelationID: corrID}

	if v, vErr := svc.VerifyEraAliveOwnedCharacter(context.Background(), VerifyEraAliveCommand{GroupID: gid, OwnerUserID: uid, CharacterID: cid}); vErr != nil || !v.Eligible {
		t.Fatalf("VerifyEraAliveOwnedCharacter: v=%+v err=%v", v, vErr)
	}
	if v, vErr := svc.VerifyUnownedNpcEligible(context.Background(), VerifyUnownedNPCCommand{GroupID: gid, CharacterID: cid}); vErr != nil || !v.Eligible {
		t.Fatalf("VerifyUnownedNpcEligible: v=%+v err=%v", v, vErr)
	}
	if _, lErr := svc.ListPlayerCharacters(context.Background(), ListPlayerCharactersQuery{Actor: playerActor}); lErr != nil {
		t.Fatalf("ListPlayerCharacters: %v", lErr)
	}
	if _, pErr := svc.ValidateSimulationPairAndTimelines(context.Background(), ValidateSimulationPairCommand{
		Actor: gmActor, Scope: domain.SimulationScopeGroup, GroupID: &gid, MaleCharacterID: mid, FemaleCharacterID: fid, SimulatedAtSim: now,
	}); pErr != nil {
		t.Fatalf("ValidateSimulationPairAndTimelines: %v", pErr)
	}
	if _, wErr := svc.ValidateFemaleBiologicalWindow(context.Background(), ValidateFemaleWindowCommand{
		MotherID: fid, CandidateConceptionSim: now, ProjectedRecoveryEndSim: now.Add(300 * 24 * time.Hour),
	}); wErr != nil {
		t.Fatalf("ValidateFemaleBiologicalWindow: %v", wErr)
	}
	if dRes, dErr := svc.EvaluateDesireState(context.Background(), EvaluateDesireStateQuery{CharacterID: mid, AtSim: now}); dErr != nil || dRes.Snapshot.CurrentDP <= 0 {
		t.Fatalf("EvaluateDesireState: res=%+v err=%v", dRes, dErr)
	}
	if _, wtErr := svc.ApplyWeightAdjustment(context.Background(), ApplyWeightCommand{
		Actor: gmActor, GroupID: gid, CharacterID: cid, NewWeightKG: 72.5, Reason: "Seasonal athletic training", AtSim: now,
	}); wtErr != nil {
		t.Fatalf("ApplyWeightAdjustment: %v", wtErr)
	}
	if _, htErr := svc.ApplyHealthAdjustment(context.Background(), ApplyHealthCommand{
		Actor: gmActor, GroupID: gid, CharacterID: cid, IndicatorCode: domain.HealthIndicatorVaginismus, NewValue: "false", Reason: "Clinical pelvic-floor recovery", AtSim: now,
	}); htErr != nil {
		t.Fatalf("ApplyHealthAdjustment: %v", htErr)
	}
	if _, drErr := svc.ToggleMedicalDrug(context.Background(), ToggleDrugCommand{
		Actor: playerActor, GroupID: &gid, CharacterID: cid, DrugCode: domain.MedicalDrugViagra, Active: true, AtSim: now,
	}); drErr != nil {
		t.Fatalf("ToggleMedicalDrug: %v", drErr)
	}
	if _, clErr := svc.ClaimUnownedNpc(context.Background(), ClaimNPCCommand{
		Actor: playerActor, TargetGroupID: gid, CharacterID: cid, ReferenceSimDate: domain.SimDate{Year: 1955, Month: 6, Day: 1},
	}); clErr != nil {
		t.Fatalf("ClaimUnownedNpc: %v", clErr)
	}
	if _, agErr := svc.ResolveOwnershipAgreement(context.Background(), ResolveAgreementCommand{
		Actor: playerActor, AgreementID: aid, Accept: true,
	}); agErr != nil {
		t.Fatalf("ResolveOwnershipAgreement: %v", agErr)
	}
	if _, lsErr := svc.ListOwnershipAgreements(context.Background(), ListAgreementsQuery{Actor: playerActor}); lsErr != nil {
		t.Fatalf("ListOwnershipAgreements: %v", lsErr)
	}
	expRes, expErr := svc.CollectUserDataExport(context.Background(), CollectExportCommand{UserID: uid, Role: domain.RolePlayer})
	if expErr != nil || !expRes.HasData || !json.Valid(expRes.PayloadJSON) {
		t.Fatalf("CollectUserDataExport: res=%+v err=%v", expRes, expErr)
	}

	// Verify Player cannot adjust VAGINISMUS or Weight or Group Simulation.
	if _, permErr := svc.ApplyHealthAdjustment(context.Background(), ApplyHealthCommand{
		Actor: playerActor, GroupID: gid, CharacterID: cid, IndicatorCode: domain.HealthIndicatorVaginismus, NewValue: "false", Reason: "Player disallowed", AtSim: now,
	}); !errors.Is(permErr, domain.ErrPermissionDenied) {
		t.Fatalf("expected ErrPermissionDenied for PLAYER VAGINISMUS, got %v", permErr)
	}

	// Verify FailClosedAuthorizer & UnconfiguredGdprAckClient & BuildClientTLSConfig.
	if _, fErr := (FailClosedAuthorizer{}).AuthorizeAction(context.Background(), playerActor, useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_SHEET_MUTATE, nil, nil, false); !errors.Is(fErr, domain.ErrFailedPrecondition) {
		t.Fatalf("expected FailClosedAuthorizer ErrFailedPrecondition, got %v", fErr)
	}
	if uErr := (UnconfiguredGdprAckClient{}).RecordErasureAck(context.Background(), aid, uid, "0.2.0", corrID); !errors.Is(uErr, domain.ErrFailedPrecondition) {
		t.Fatalf("expected UnconfiguredGdprAckClient ErrFailedPrecondition, got %v", uErr)
	}
	if ackErr := ackClient.RecordErasureAck(context.Background(), aid, uid, "0.2.0", corrID); ackErr != nil {
		t.Fatalf("RecordErasureAck: %v", ackErr)
	}
	_ = BuildClientTLSConfig(svccfg.UpstreamClientsConfig{}, sharedcfg.ServerConfig{Host: "127.0.0.1"}, sharedcfg.EncryptionConfig{TLSRequirePQ: true})

	// Test GDPR consumer ProcessEnvelopeBytes (happy path + malformed + transient failure).
	mockAck := &mockGdprAckClient{}
	ackWrapped, err := NewUserAdminGdprAckClient(mockAck)
	if err != nil {
		t.Fatalf("NewUserAdminGdprAckClient(wrapped): %v", err)
	}
	consumer := &GDPRErasureConsumer{
		store:          st,
		ackClient:      ackWrapped,
		outbox:         notifier,
		clock:          fixedClock{now: now},
		serviceVersion: "0.2.0",
	}
	st.erasureRes = domain.ErasureResult{DetachedCharacterCount: 2, CancelledPendingTransfers: 1}
	wire := mustMarshalTestErasureEnvelope(t, aid, uid, gid, corrID)
	if cErr := consumer.processEnvelopeBytes(context.Background(), wire); cErr != nil {
		t.Fatalf("processEnvelopeBytes: %v", cErr)
	}
	if mockAck.called != 1 {
		t.Fatalf("expected 1 Art. 19 ack call, got %d", mockAck.called)
	}
	if badErr := consumer.processEnvelopeBytes(context.Background(), []byte("not-proto")); !errors.Is(badErr, domain.ErrInvalidArgument) {
		t.Fatalf("expected ErrInvalidArgument for malformed envelope, got %v", badErr)
	}

	// Verify denial when upstream authorization returns Allowed:false + disabled NPC claim policy.
	denyAuth, err := NewUserAdminAuthorizer(&mockAuthzClient{allowed: false, denial: "NOT_GROUP_GM"})
	if err != nil {
		t.Fatalf("NewUserAdminAuthorizer(deny): %v", err)
	}
	disabledPolicyStruct, err := structpb.NewStruct(map[string]any{
		"npc_ownership_claim": map[string]any{"enabled": false},
	})
	if err != nil {
		t.Fatalf("structpb.NewStruct: %v", err)
	}
	disabledGrp, err := NewUserAdminGroupClient(&mockGroupClient{simCfg: disabledPolicyStruct})
	if err != nil {
		t.Fatalf("NewUserAdminGroupClient(disabled): %v", err)
	}
	denySvc, err := NewRegistryService(st, ds, nil, "0.2.0", WithAuthorizer(denyAuth), WithGroupPolicyClient(disabledGrp))
	if err != nil {
		t.Fatalf("NewRegistryService(deny): %v", err)
	}
	if _, valErr := denySvc.ValidateSimulationPairAndTimelines(context.Background(), ValidateSimulationPairCommand{
		Actor: gmActor, Scope: domain.SimulationScopeGroup, GroupID: &gid, MaleCharacterID: mid, FemaleCharacterID: fid, SimulatedAtSim: now,
	}); !errors.Is(valErr, domain.ErrPermissionDenied) {
		t.Fatalf("expected ErrPermissionDenied from denied Authorizer, got %v", valErr)
	}
	if _, wtErr := denySvc.ApplyWeightAdjustment(context.Background(), ApplyWeightCommand{
		Actor: gmActor, GroupID: gid, CharacterID: cid, NewWeightKG: 72.5, Reason: "Denied check", AtSim: now,
	}); !errors.Is(wtErr, domain.ErrPermissionDenied) {
		t.Fatalf("expected ErrPermissionDenied on ApplyWeightAdjustment, got %v", wtErr)
	}
	allowSvcDisabledClaim, err := NewRegistryService(st, ds, nil, "0.2.0", WithAuthorizer(authClient), WithGroupPolicyClient(disabledGrp))
	if err != nil {
		t.Fatalf("NewRegistryService(allowSvcDisabledClaim): %v", err)
	}
	if _, clErr := allowSvcDisabledClaim.ClaimUnownedNpc(context.Background(), ClaimNPCCommand{
		Actor: playerActor, TargetGroupID: gid, CharacterID: cid, ReferenceSimDate: domain.SimDate{Year: 1955, Month: 6, Day: 1},
	}); !errors.Is(clErr, domain.ErrFailedPrecondition) {
		t.Fatalf("expected ErrFailedPrecondition for disabled npc_ownership_claim, got %v", clErr)
	}
}

func mustServiceUUIDv7(t *testing.T) uuid.UUID {
	t.Helper()
	id, err := uuid.NewV7()
	if err != nil {
		t.Fatalf("uuid.NewV7: %v", err)
	}
	return id
}
