// SPDX-License-Identifier: BSD-3-Clause

package transport

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	sharedcfg "github.com/ladrost/princesspink/libs/config"
	characterv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/character/v1"
	commonv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/common/v1"
	"github.com/ladrost/princesspink/libs/uuid"
	svccfg "github.com/ladrost/princesspink/services/character-registry/internal/config"
	"github.com/ladrost/princesspink/services/character-registry/internal/domain"
	"github.com/ladrost/princesspink/services/character-registry/internal/refdata"
	"github.com/ladrost/princesspink/services/character-registry/internal/repository"
	"github.com/ladrost/princesspink/services/character-registry/internal/service"
)

type fakeRegistryStore struct {
	input domain.StateReconstructionInput
	err   error
}

func (f *fakeRegistryStore) LoadCharacterStateInput(_ context.Context, _ repository.LoadStateParams) (domain.StateReconstructionInput, error) {
	if f.err != nil {
		return domain.StateReconstructionInput{}, f.err
	}
	return f.input, nil
}

func (f *fakeRegistryStore) AppendAttributeHistory(_ context.Context, _ repository.AppendHistoryParams) (domain.AttributeHistoryEntry, error) {
	return domain.AttributeHistoryEntry{}, nil
}

func (f *fakeRegistryStore) LoadAndVerifyEraAlive(_ context.Context, _, _, _ uuid.UUID, _ domain.SimDate) (domain.EligibilityVerdict, error) {
	return domain.EligibilityVerdict{Eligible: true}, f.err
}

func (f *fakeRegistryStore) LoadAndVerifyUnownedNPC(_ context.Context, _, _ uuid.UUID, _ domain.SimDate, _ *uuid.UUID, _ bool, _ int) (domain.EligibilityVerdict, error) {
	return domain.EligibilityVerdict{Eligible: true}, f.err
}

func (f *fakeRegistryStore) ListOwnedCharacters(_ context.Context, _ uuid.UUID, _ *domain.SimDate, _ *uuid.UUID, _ bool, _ string, _ int) ([]domain.PlayerCharacterListItem, string, bool, error) {
	return []domain.PlayerCharacterListItem{{Identity: f.input.Identity, EraEligible: true}}, "", false, f.err
}

func (f *fakeRegistryStore) ValidateFemaleWindowLocked(_ context.Context, _ repository.ValidateFemaleWindowParams) (domain.ValidateFemaleWindowResult, error) {
	return domain.ValidateFemaleWindowResult{Eligible: true, AvailableEggCount: 50}, f.err
}

func (f *fakeRegistryStore) ValidateSimulationPairLocked(_ context.Context, _ repository.ValidatePairParams, _ *refdata.LoadedDatasets) (domain.ValidateSimulationPairResult, error) {
	return domain.ValidateSimulationPairResult{Valid: true, FemaleBiologicalWindowEligible: true}, f.err
}

func (f *fakeRegistryStore) LoadDesireEvaluationPair(_ context.Context, _ repository.LoadStateParams, _ *uuid.UUID) (repository.DesirePairInputs, error) {
	return repository.DesirePairInputs{Character: f.input}, f.err
}

func (f *fakeRegistryStore) ApplyWeightAdjustment(_ context.Context, p repository.ApplyWeightParams) (repository.ApplyWeightResult, error) {
	return repository.ApplyWeightResult{WeightKG: p.NewWeightKG, UpdatedAtSim: p.AtSim}, f.err
}

func (f *fakeRegistryStore) ApplyHealthAdjustment(_ context.Context, _ repository.ApplyHealthParams) (repository.ApplyHealthResult, error) {
	return repository.ApplyHealthResult{Health: domain.HealthProfile{HeartHealth: "HEALTHY_SPORTY"}}, f.err
}

func (f *fakeRegistryStore) ToggleMedicalDrug(_ context.Context, p repository.ToggleDrugParams) (repository.ToggleDrugResult, error) {
	return repository.ToggleDrugResult{Drug: domain.MedicalDrugInterval{DrugCode: p.DrugCode, IsActive: p.Active, StartedAtSim: p.AtSim}}, f.err
}

func (f *fakeRegistryStore) ClaimUnownedNPC(_ context.Context, _ repository.ClaimNPCParams) (repository.ClaimNPCResult, error) {
	return repository.ClaimNPCResult{Character: f.input.Identity, ClaimStatus: "CLAIMED"}, f.err
}

func (f *fakeRegistryStore) ResolveOwnershipAgreement(_ context.Context, p repository.ResolveAgreementParams) (repository.ResolveAgreementResult, error) {
	return repository.ResolveAgreementResult{
		Agreement: domain.OwnershipAgreement{ID: p.AgreementID, ChildCharacterID: f.input.Identity.ID, Status: domain.AgreementStatusAgreed},
		Child:     f.input.Identity,
	}, f.err
}

func (f *fakeRegistryStore) ListOwnershipAgreements(_ context.Context, _ uuid.UUID, _ *domain.OwnershipAgreementStatus, _ string, _ int) ([]domain.OwnershipAgreement, string, bool, error) {
	return []domain.OwnershipAgreement{{ChildCharacterID: f.input.Identity.ID, Status: domain.AgreementStatusPending}}, "", false, f.err
}

func (f *fakeRegistryStore) CollectUserDataExport(_ context.Context, userID uuid.UUID, _ time.Time) (domain.UserDataExport, error) {
	return domain.UserDataExport{UserID: userID.String(), OwnedCharacters: []domain.ExportOwnedCharacter{{CharacterID: f.input.Identity.ID.String()}}}, f.err
}

func (f *fakeRegistryStore) ApplyUserErasure(_ context.Context, _ uuid.UUID, _ time.Time, _ func(repository.CancelledTransferRef) (*domain.OutboxEvent, error)) (domain.ErasureResult, error) {
	return domain.ErasureResult{}, f.err
}

func (f *fakeRegistryStore) GetCharacterLineageTree(_ context.Context, p repository.GetCharacterLineageTreeParams) (domain.LineageTreeResult, error) {
	return domain.LineageTreeResult{FocalNode: domain.OwnedLineageNode{ID: p.FocalCharacterID, Name: "Focal", Gender: domain.GenderFemale, BloodType: domain.BloodTypeAPos}}, f.err
}

func (f *fakeRegistryStore) GetGroupLineageTree(_ context.Context, p repository.GetGroupLineageTreeParams) (domain.GroupLineageTreeResult, error) {
	return domain.GroupLineageTreeResult{GroupID: p.GroupID}, f.err
}

func (f *fakeRegistryStore) ExpandLineageBranch(_ context.Context, _ repository.ExpandLineageBranchParams) (domain.ExpandLineageBranchResult, error) {
	return domain.ExpandLineageBranchResult{}, f.err
}

func (f *fakeRegistryStore) ListCharacterChildren(_ context.Context, _ repository.ListCharacterChildrenParams) ([]domain.ChildWithCoparent, string, bool, error) {
	return nil, "", false, f.err
}

func (f *fakeRegistryStore) ListPlayerLineageRoots(_ context.Context, _ uuid.UUID, _ string, _ int) ([]domain.OwnedLineageNode, string, bool, error) {
	return []domain.OwnedLineageNode{{ID: f.input.Identity.ID, Name: "Root"}}, "", false, f.err
}

func (f *fakeRegistryStore) InitiateTransfer(_ context.Context, p repository.InitiateTransferParams) (domain.CharacterTransfer, bool, error) {
	return domain.CharacterTransfer{ID: mustTestTransferID(), CharacterID: p.CharacterID, TransferType: p.TransferType, TransferScope: domain.TransferScopeOutsideGroup, FromUserID: p.Actor.UserID, ToUserID: p.CounterpartyUserID, InitiatorUserID: p.Actor.UserID, Status: domain.TransferStatusPending, ExpiresAt: p.Now.Add(7 * 24 * time.Hour), CreatedAt: p.Now}, false, f.err
}

func (f *fakeRegistryStore) AcceptTransfer(_ context.Context, p repository.AcceptTransferParams) (repository.AcceptTransferResult, error) {
	return repository.AcceptTransferResult{Transfer: domain.CharacterTransfer{ID: p.TransferID, Status: domain.TransferStatusCompleted, ExpiresAt: p.Now.Add(7 * 24 * time.Hour), CreatedAt: p.Now}}, f.err
}

func (f *fakeRegistryStore) ProlongTransfer(_ context.Context, p repository.ProlongTransferParams) (repository.ProlongTransferResult, error) {
	return repository.ProlongTransferResult{Transfer: domain.CharacterTransfer{ID: p.TransferID, Status: domain.TransferStatusPending, ProlongationCount: 1, ExpiresAt: p.Now.Add(14 * 24 * time.Hour), CreatedAt: p.Now}}, f.err
}

func (f *fakeRegistryStore) DeclineTransfer(_ context.Context, p repository.ClosePendingTransferParams) (repository.ClosePendingTransferResult, error) {
	return repository.ClosePendingTransferResult{Transfer: domain.CharacterTransfer{ID: p.TransferID, Status: domain.TransferStatusDeclined, ExpiresAt: p.Now.Add(7 * 24 * time.Hour), CreatedAt: p.Now}}, f.err
}

func (f *fakeRegistryStore) CancelTransfer(_ context.Context, p repository.ClosePendingTransferParams) (repository.ClosePendingTransferResult, error) {
	return repository.ClosePendingTransferResult{Transfer: domain.CharacterTransfer{ID: p.TransferID, Status: domain.TransferStatusCancelled, CancellationReason: domain.TransferCancelInitiatorWithdrawn, ExpiresAt: p.Now.Add(7 * 24 * time.Hour), CreatedAt: p.Now}}, f.err
}

func (f *fakeRegistryStore) RevertGroupTransfer(_ context.Context, p repository.RevertGroupTransferParams) (domain.CharacterTransfer, error) {
	gid := p.GroupID
	return domain.CharacterTransfer{ID: p.TransferID, GroupID: &gid, TransferScope: domain.TransferScopeInGroup, Status: domain.TransferStatusReverted, ReversionReason: p.ReversionReason, ExpiresAt: p.Now.Add(7 * 24 * time.Hour), CreatedAt: p.Now}, f.err
}

func (f *fakeRegistryStore) GetTransfer(_ context.Context, transferID uuid.UUID, now time.Time, _ string, _ func(domain.CharacterTransfer) (*domain.OutboxEvent, error)) (domain.CharacterTransfer, bool, error) {
	return domain.CharacterTransfer{ID: transferID, FromUserID: f.input.Identity.ID, ToUserID: f.input.Identity.ID, Status: domain.TransferStatusPending, ExpiresAt: now.Add(7 * 24 * time.Hour), CreatedAt: now}, false, f.err
}

func (f *fakeRegistryStore) ListTransfers(_ context.Context, _ repository.ListTransfersParams) (repository.ListTransfersResult, error) {
	return repository.ListTransfersResult{}, f.err
}

func (f *fakeRegistryStore) SealGroupTransfersIrreversible(_ context.Context, _ repository.SealGroupTransfersParams) (domain.SealGroupTransfersResult, error) {
	return domain.SealGroupTransfersResult{SealedTransferCount: 2, CancelledPendingCount: 1}, f.err
}

func (f *fakeRegistryStore) CancelPendingTransfersForUser(_ context.Context, _ uuid.UUID, _ string, _ func(domain.CharacterTransfer) (*domain.OutboxEvent, error)) (int, error) {
	return 0, f.err
}

func (f *fakeRegistryStore) ExpireOverdueTransfers(_ context.Context, _ time.Time, _ int, _ string, _ func(domain.CharacterTransfer) (*domain.OutboxEvent, error)) (int, error) {
	return 0, f.err
}

func mustTestTransferID() uuid.UUID {
	id, err := uuid.NewV7()
	if err != nil {
		panic(err)
	}
	return id
}

func mustTestUUID(t *testing.T) uuid.UUID {
	t.Helper()
	id, err := uuid.NewV7()
	if err != nil {
		t.Fatalf("uuid.NewV7: %v", err)
	}
	return id
}

func TestRegistryHandlerGetCharacterStateAtSimTick(t *testing.T) {
	t.Parallel()

	charID := mustTestUUID(t)
	pregID := mustTestUUID(t)
	simRunID := mustTestUUID(t)
	childID := mustTestUUID(t)
	groupID := mustTestUUID(t)
	userID := mustTestUUID(t)
	atSim := time.Date(1950, 6, 1, 0, 0, 0, 0, time.UTC)

	store := &fakeRegistryStore{
		input: domain.StateReconstructionInput{
			Identity: domain.CharacterIdentity{
				ID:                   charID,
				CreationSource:       domain.CreationSourceSystemSeed,
				Gender:               domain.GenderFemale,
				BloodType:            domain.BloodTypeOPos,
				LifecycleState:       domain.LifecycleAlive,
				LifeSimulationStatus: domain.LifeSimulationStatusCompleted,
				DateOfBirth:          &domain.SimDate{Year: 1925, Month: 1, Day: 1},
			},
			AtSim: atSim,
			BaselineBreast: &domain.BreastProfile{
				BreastVolumeML:           520,
				BreastSizeBand:           domain.BreastSizeMedium,
				BreastAgeAppearanceStage: domain.BreastStageMatureBalanced,
				BreastFirmnessIndex:      68,
				BreastCancerGeneticRisk:  1.9,
			},
			Pregnancies: []domain.PregnancyRecord{
				{
					ID:                      pregID,
					ChildCharacterID:        childID,
					MotherID:                charID,
					GroupID:                 &groupID,
					SimulationRunID:         simRunID,
					Outcome:                 domain.PregnancyOutcomeOngoing,
					IsClinicallyRecognized:  true,
					StartedAtSim:            time.Date(1950, 2, 1, 0, 0, 0, 0, time.UTC),
					RecoveryEndSim:          time.Date(1950, 12, 1, 0, 0, 0, 0, time.UTC),
					IsReappearancePregnancy: true,
					RiskBand:                "LOW",
				},
			},
		},
	}
	svc, err := service.NewRegistryService(store, nil, nil, "0.1.0")
	if err != nil {
		t.Fatalf("NewRegistryService: %v", err)
	}
	handler, err := newRegistryHandler(svc)
	if err != nil {
		t.Fatalf("newRegistryHandler: %v", err)
	}

	resp, err := handler.GetCharacterStateAtSimTick(context.Background(), &characterv1.GetCharacterStateAtSimTickRequest{
		CharacterId:   &commonv1.Uuid{Value: charID.String()},
		AtSim:         timestamppb.New(atSim),
		GroupId:       &commonv1.Uuid{Value: groupID.String()},
		DiscoveryMode: characterv1.DiscoveryMode_DISCOVERY_MODE_REALISTIC_FOG,
	})
	if err != nil {
		t.Fatalf("GetCharacterStateAtSimTick: %v", err)
	}
	if !resp.GetIsImmutableReplay() || resp.GetActiveReappearancePregnancyId().GetValue() != pregID.String() {
		t.Fatalf("unexpected response metadata: %+v", resp)
	}
	if resp.GetSnapshot().GetBreastProfile().GetBreastCancerGeneticRisk() != 0 {
		t.Fatal("expected genetic breast cancer risk omitted under REALISTIC_FOG")
	}

	// Missing character_id -> InvalidArgument.
	_, err = handler.GetCharacterStateAtSimTick(context.Background(), &characterv1.GetCharacterStateAtSimTickRequest{
		AtSim: timestamppb.New(atSim),
	})
	if status.Code(err) != codes.InvalidArgument {
		t.Fatalf("expected InvalidArgument for missing character_id, got %v", err)
	}

	// SCIENTIST caller -> PermissionDenied.
	_, err = handler.GetCharacterStateAtSimTick(context.Background(), &characterv1.GetCharacterStateAtSimTickRequest{
		Actor: &commonv1.ActorContext{
			UserId: &commonv1.Uuid{Value: userID.String()},
			Role:   commonv1.Role_ROLE_SCIENTIST,
		},
		CharacterId: &commonv1.Uuid{Value: charID.String()},
		AtSim:       timestamppb.New(atSim),
	})
	if status.Code(err) != codes.PermissionDenied {
		t.Fatalf("expected PermissionDenied for SCIENTIST, got %v", err)
	}
}

func TestConverterFullSnapshotAndErrorMapping(t *testing.T) {
	t.Parallel()

	charID := mustTestUUID(t)
	groupID := mustTestUUID(t)
	bondID := mustTestUUID(t)
	partnerID := mustTestUUID(t)
	pregID := mustTestUUID(t)
	simRunID := mustTestUUID(t)
	userID := mustTestUUID(t)
	corrID := mustTestUUID(t)
	atSim := time.Date(1950, 6, 1, 0, 0, 0, 0, time.UTC)
	hVal := float32(168.0)
	wVal := float32(61.5)
	mult := float32(0.85)

	store := &fakeRegistryStore{
		input: domain.StateReconstructionInput{
			Identity: domain.CharacterIdentity{
				ID:                   charID,
				OwnerUserID:          &userID,
				OriginGroupID:        &groupID,
				CreationSource:       domain.CreationSourceConception,
				Name:                 "Clara",
				Gender:               domain.GenderFemale,
				BloodType:            domain.BloodTypeABNeg,
				LifecycleState:       domain.LifecycleAlive,
				LifeSimulationStatus: domain.LifeSimulationStatusLiveSimulating,
				ConceivedAtSim:       &atSim,
				DateOfBirth:          &domain.SimDate{Year: 1922, Month: 3, Day: 10},
				HeightCM:             &hVal,
				WeightKG:             &wVal,
			},
			AtSim:               atSim,
			GroupID:             &groupID,
			DiscoveryMode:       domain.DiscoveryModeClinicalTransparent,
			IncludeGenomeDigest: true,
			Genome: &domain.GenomeSummary{
				GenomeSchemaVersion:       "1.0",
				ABOAlleles:                "AB",
				RhDAlleles:                "dd",
				HasBreastCancerRiskMarker: true,
			},
			BaselineHealth: &domain.HealthProfile{
				HeartHealth:                "HEALTHY_SPORTY",
				WakingHeartRateBPM:         54,
				MuscleCondition:            "SPORTY",
				BloodPressureSystolicMMHg:  114,
				BloodPressureDiastolicMMHg: 72,
				RespiratoryHealth:          "ATHLETIC",
				VO2MaxMLKgMin:              48,
				MetabolicHealth:            "OPTIMAL",
				ImmuneHealth:               "ROBUST",
				SleepRecoveryQuality:       "GOOD",
				StressLevel:                "LOW",
				UpdatedAtSim:               atSim,
			},
			BaselineIntercourse: &domain.IntercourseProfile{
				FertilityScore:      0,
				DesirePointsMax:     30,
				DesirePointsCurrent: 20,
				UpdatedAtSim:        atSim,
			},
			BaselineFemaleRepro: &domain.FemaleReproductiveProfile{
				RhSensitized:            true,
				DateOfFirstMenstruation: &domain.SimDate{Year: 1935, Month: 1, Day: 1},
				DateOfFirstOvulation:    &domain.SimDate{Year: 1936, Month: 1, Day: 1},
				ClimacteriumState:       domain.ClimacteriumReproductive,
				UpdatedAtSim:            atSim,
			},
			BaselineBreast: &domain.BreastProfile{
				BreastVolumeML:           480,
				BreastSizeBand:           domain.BreastSizeMediumLarge,
				BreastAgeAppearanceStage: domain.BreastStageMatureBalanced,
				BreastFirmnessIndex:      70,
				BreastAcheSeverity:       domain.BreastAcheModerate,
				BreastAcheScore:          42,
				DesireComfortFactor:      mult,
				BreastCancerGeneticRisk:  3.1,
				UpdatedAtSim:             atSim,
			},
			Pregnancies: []domain.PregnancyRecord{
				{
					ID:                     pregID,
					MotherID:               charID,
					FatherID:               partnerID,
					GroupID:                &groupID,
					SimulationRunID:        simRunID,
					Outcome:                domain.PregnancyOutcomeOngoing,
					IsClinicallyRecognized: true,
					RiskBand:               "MODERATE",
					StartedAtSim:           atSim.Add(-30 * 24 * time.Hour),
					RecoveryEndSim:         atSim.Add(240 * 24 * time.Hour),
				},
			},
			MedicalDrugs: []domain.MedicalDrugInterval{
				{DrugCode: domain.MedicalDrugContraceptionPill, IsActive: true, StartedAtSim: atSim.Add(-10 * 24 * time.Hour)},
			},
			PartnerBonds: []domain.PartnerBond{
				{ID: bondID, GroupID: groupID, CharacterAID: charID, CharacterBID: partnerID, BondType: domain.PartnerBondSpouse, SynchronyScore: 92, EstablishedAtSim: atSim.Add(-365 * 24 * time.Hour), UpdatedAtSim: atSim},
			},
		},
	}

	svc, err := service.NewRegistryService(store, nil, nil, "0.1.0")
	if err != nil {
		t.Fatalf("NewRegistryService: %v", err)
	}
	handler, err := newRegistryHandler(svc)
	if err != nil {
		t.Fatalf("newRegistryHandler: %v", err)
	}

	resp, err := handler.GetCharacterStateAtSimTick(context.Background(), &characterv1.GetCharacterStateAtSimTickRequest{
		Actor: &commonv1.ActorContext{
			UserId:        &commonv1.Uuid{Value: userID.String()},
			Role:          commonv1.Role_ROLE_PLAYER,
			CorrelationId: &commonv1.Uuid{Value: corrID.String()},
		},
		CharacterId:         &commonv1.Uuid{Value: charID.String()},
		AtSim:               timestamppb.New(atSim),
		GroupId:             &commonv1.Uuid{Value: groupID.String()},
		DiscoveryMode:       characterv1.DiscoveryMode_DISCOVERY_MODE_CLINICAL_TRANSPARENT,
		IncludeGenomeDigest: true,
		CorrelationId:       &commonv1.Uuid{Value: corrID.String()},
	})
	if err != nil {
		t.Fatalf("GetCharacterStateAtSimTick full snapshot: %v", err)
	}
	if resp.GetSnapshot().GetBreastProfile().GetBreastCancerGeneticRisk() == 0 || !resp.GetSnapshot().GetGenomeDigest().GetHasBreastCancerRiskMarker() {
		t.Fatal("expected clinical transparent genetic markers populated")
	}

	// Verify NewGRPCServer constructs local gRPC server cleanly.
	grpcSrv, err := NewGRPCServer(
		svccfg.Config{
			Service: sharedcfg.ServiceInfo{Name: "character-registry", Namespace: "character-sheet", Environment: sharedcfg.EnvironmentLocal},
			Server:  sharedcfg.ServerConfig{Host: "127.0.0.1", HTTPPort: 8080, GRPCPort: 50051, AdminPort: 9090, ReadTimeout: time.Second, WriteTimeout: time.Second, IdleTimeout: time.Second, ShutdownTimeout: time.Second},
		},
		sharedcfg.NewBuildInfo("0.1.0", "test", "now"),
		svc,
		nil,
		nil,
	)
	if err != nil {
		t.Fatalf("NewGRPCServer: %v", err)
	}
	grpcSrv.MarkNotServing()

	// Verify mapDomainError mappings.
	for _, tc := range []struct {
		err  error
		want codes.Code
	}{
		{domain.ErrInvalidArgument, codes.InvalidArgument},
		{domain.ErrUnauthenticated, codes.Unauthenticated},
		{domain.ErrPermissionDenied, codes.PermissionDenied},
		{domain.ErrNotFound, codes.NotFound},
		{domain.ErrConflict, codes.AlreadyExists},
		{domain.ErrReplayImmutable, codes.FailedPrecondition},
		{errors.New("boom"), codes.Internal},
	} {
		if got := status.Code(mapDomainError(tc.err)); got != tc.want {
			t.Fatalf("mapDomainError(%v) = %s, want %s", tc.err, got, tc.want)
		}
	}

	// Verify male snapshot conversion and enum mappers cover all variants cleanly.
	maleSnap := toProtoSnapshot(domain.CharacterStateSnapshot{
		Identity: domain.CharacterIdentity{
			ID:                   charID,
			CreationSource:       domain.CreationSourceGMNPC,
			Gender:               domain.GenderMale,
			BloodType:            domain.BloodTypeBPos,
			LifecycleState:       domain.LifecycleAlive,
			LifeSimulationStatus: domain.LifeSimulationStatusCompleted,
			NaturalCauseCategory: domain.NaturalCauseBreastNeoplasm,
		},
		AtSim:          atSim,
		SimulationMode: domain.SimulationModeReplayImmutable,
		DiscoveryMode:  domain.DiscoveryModeRealisticFog,
		MaleReproduction: &domain.MaleReproductiveProfile{
			DateOfFirstFertility:     &domain.SimDate{Year: 1934, Month: 1, Day: 1},
			DesireRefractoryUntilSim: &atSim,
			PreferredBreastSizeBand:  domain.BreastSizeLarge,
			UpdatedAtSim:             atSim,
		},
		RecentEjaculationTimestamps: []time.Time{atSim},
		Desire: &domain.DesireSnapshot{
			CharacterID:        charID,
			DesireState:        domain.DesireStatePeakDesire,
			RefractoryUntilSim: &atSim,
		},
	})
	if maleSnap.GetMaleReproduction().GetPreferredBreastSizeBand() != characterv1.BreastSizeBand_BREAST_SIZE_BAND_LARGE {
		t.Fatal("expected male snapshot breast preference mapped")
	}
	assertProtoEnumAll(t, toProtoBloodType, []domain.BloodType{
		domain.BloodTypeAPos, domain.BloodTypeANeg, domain.BloodTypeBPos, domain.BloodTypeBNeg,
		domain.BloodTypeABPos, domain.BloodTypeABNeg, domain.BloodTypeOPos, domain.BloodTypeONeg,
	})
	assertProtoEnumAll(t, toProtoDesireState, []domain.DesireState{
		domain.DesireStatePrePubertal, domain.DesireStateRefractorySatisfied, domain.DesireStateRefractoryLocked,
		domain.DesireStateSatisfied, domain.DesireStateLowDesire, domain.DesireStateReceptive,
		domain.DesireStateHighDesire, domain.DesireStatePeakDesire, domain.DesireStateDeceased,
	})
	assertProtoEnumAll(t, toProtoCyclePhase, []domain.OvarianCyclePhase{
		domain.OvarianPhasePreMenarche, domain.OvarianPhaseMenstrual, domain.OvarianPhaseFollicular,
		domain.OvarianPhaseOvulation, domain.OvarianPhaseLuteal, domain.OvarianPhasePregnant,
		domain.OvarianPhasePostpartumRecovery, domain.OvarianPhasePostLossRecovery,
		domain.OvarianPhasePerimenopausal, domain.OvarianPhaseClimacteric,
	})
	for _, tc := range []struct {
		role    commonv1.Role
		wantErr bool
	}{
		{commonv1.Role_ROLE_PLAYER, false},
		{commonv1.Role_ROLE_GAME_MASTER, false},
		{commonv1.Role_ROLE_SYSTEM_ADMIN, false},
		{commonv1.Role_ROLE_SCIENTIST, false},
		{commonv1.Role_ROLE_UNSPECIFIED, true},
	} {
		if _, roleErr := fromProtoRole(tc.role); (roleErr != nil) != tc.wantErr {
			t.Fatalf("fromProtoRole(%s) err=%v wantErr=%v", tc.role, roleErr, tc.wantErr)
		}
	}
	assertProtoEnumAll(t, toProtoNaturalCause, []domain.NaturalCauseCategory{
		domain.NaturalCauseBreastNeoplasm, domain.NaturalCauseCardiovascular, domain.NaturalCauseRespiratory,
		domain.NaturalCauseMetabolic, domain.NaturalCauseInfectious, domain.NaturalCauseSenescence,
		domain.NaturalCausePrenatalLoss, domain.NaturalCauseOther,
	})
	assertProtoEnumAll(t, toProtoBreastSizeBand, []domain.BreastSizeBand{
		domain.BreastSizePrePubertal, domain.BreastSizeDeveloping, domain.BreastSizeVerySmall,
		domain.BreastSizeSmall, domain.BreastSizeSmallMedium, domain.BreastSizeMedium,
		domain.BreastSizeMediumLarge, domain.BreastSizeLarge, domain.BreastSizeVeryLarge,
	})
	assertProtoEnumAll(t, toProtoBreastStage, []domain.BreastAgeAppearanceStage{
		domain.BreastStagePrePubertal, domain.BreastStageAdolescentMaturing, domain.BreastStageYouthfulFirm,
		domain.BreastStageMatureBalanced, domain.BreastStagePerimenopausalInvoluting, domain.BreastStagePostmenopausalAtrophic,
	})
	assertProtoEnumAll(t, toProtoBreastAcheSeverity, []domain.BreastAcheSeverity{
		domain.BreastAcheNone, domain.BreastAcheMild, domain.BreastAcheModerate,
		domain.BreastAcheSevere, domain.BreastAcheAcuteEngorgement,
	})
	assertProtoEnumAll(t, toProtoClimacteriumState, []domain.ClimacteriumState{
		domain.ClimacteriumPreMenarche, domain.ClimacteriumReproductive,
		domain.ClimacteriumPerimenopausal, domain.ClimacteriumClimacteric,
	})
	assertProtoEnumAll(t, toProtoPregnancyOutcome, []domain.PregnancyOutcome{
		domain.PregnancyOutcomeOngoing, domain.PregnancyOutcomeLiveBirth, domain.PregnancyOutcomePrenatalLoss,
	})
	assertProtoEnumAll(t, toProtoPrenatalLossStage, []domain.PrenatalLossStage{
		domain.PrenatalLossPreImplantation, domain.PrenatalLossEarlyMiscarriage,
		domain.PrenatalLossLateMiscarriage, domain.PrenatalLossStillbirth,
	})
	assertProtoEnumAll(t, toProtoBondType, []domain.PartnerBondType{
		domain.PartnerBondAcquaintance, domain.PartnerBondPartner,
		domain.PartnerBondSpouse, domain.PartnerBondCoParent,
	})
	for _, rb := range []string{"LOW", "MODERATE", "ELEVATED", "HIGH", "OTHER"} {
		_ = toProtoClinicalRiskBand(rb)
	}
	for _, hh := range []string{"ILL", "HEALTHY_NOT_SPORTY", "HEALTHY_NORMAL", "HEALTHY_SPORTY"} {
		_ = toProtoHeartHealth(hh)
		_ = toProtoMuscleCondition("WEAK")
		_ = toProtoRespiratoryHealth("IMPAIRED")
		_ = toProtoMetabolicHealth("IMPAIRED")
		_ = toProtoImmuneHealth("COMPROMISED")
		_ = toProtoSleepQuality("POOR")
		_ = toProtoStressLevel("MODERATE")
	}
	_ = toProtoDrugCode(domain.MedicalDrugViagra)
	_ = toProtoCreationSource(domain.CreationSourcePlayerNewFamily)
	_ = toProtoCreationSource(domain.CreationSourcePlayerGroupJoin)
	_ = toProtoLifecycleState(domain.LifecycleConceived)
	_ = toProtoLifecycleState(domain.LifecycleDeceased)
}

func TestRegistryHandlerPhase2RPCs(t *testing.T) {
	t.Parallel()

	refDir := filepath.Join("..", "..", "..", "..", "data", "refdata")
	ds, err := refdata.LoadAndVerify(context.Background(), filepath.Join(refDir, "manifest.json"), filepath.Join(refDir, "desire_reference_curves.sqlite"), filepath.Join(refDir, "mammary_reference_curves.sqlite"))
	if err != nil {
		t.Fatalf("LoadAndVerify: %v", err)
	}

	charID := mustTestUUID(t)
	partnerID := mustTestUUID(t)
	groupID := mustTestUUID(t)
	userID := mustTestUUID(t)
	agrID := mustTestUUID(t)
	corrID := mustTestUUID(t)
	atSim := time.Date(1955, 6, 1, 14, 0, 0, 0, time.UTC)

	store := &fakeRegistryStore{
		input: domain.StateReconstructionInput{
			Identity: domain.CharacterIdentity{
				ID:                   charID,
				OwnerUserID:          &userID,
				CreationSource:       domain.CreationSourceSystemSeed,
				Name:                 "Arthur",
				Gender:               domain.GenderMale,
				BloodType:            domain.BloodTypeAPos,
				LifecycleState:       domain.LifecycleAlive,
				LifeSimulationStatus: domain.LifeSimulationStatusLiveSimulating,
				DateOfBirth:          &domain.SimDate{Year: 1930, Month: 1, Day: 1},
			},
			AtSim: atSim,
			BaselineIntercourse: &domain.IntercourseProfile{
				FertilityScore:           85,
				DesirePointsMax:          40,
				DesirePointsCurrent:      20,
				DesireGeneticTemperament: 1.0,
				LastDesireUpdatedAtSim:   atSim.Add(-time.Hour),
			},
			BaselineMaleRepro: &domain.MaleReproductiveProfile{
				DateOfFirstFertility: &domain.SimDate{Year: 1944, Month: 1, Day: 1},
				ErectionQuality:      85,
			},
		},
	}

	svc, err := service.NewRegistryService(store, ds, nil, "0.2.0")
	if err != nil {
		t.Fatalf("NewRegistryService: %v", err)
	}
	handler, err := newRegistryHandler(svc)
	if err != nil {
		t.Fatalf("newRegistryHandler: %v", err)
	}

	gmActor := &commonv1.ActorContext{UserId: &commonv1.Uuid{Value: userID.String()}, Role: commonv1.Role_ROLE_GAME_MASTER, CorrelationId: &commonv1.Uuid{Value: corrID.String()}}
	playerActor := &commonv1.ActorContext{UserId: &commonv1.Uuid{Value: userID.String()}, Role: commonv1.Role_ROLE_PLAYER, CorrelationId: &commonv1.Uuid{Value: corrID.String()}}
	simDatePB := &commonv1.SimDate{Year: 1955, Month: 6, Day: 1}

	if r, rErr := handler.ListPlayerCharacters(context.Background(), &characterv1.ListPlayerCharactersRequest{Actor: playerActor, ReferenceSimDate: simDatePB}); rErr != nil || len(r.GetCharacters()) != 1 {
		t.Fatalf("ListPlayerCharacters: r=%+v err=%v", r, rErr)
	}
	if r, rErr := handler.VerifyEraAliveOwnedCharacter(context.Background(), &characterv1.VerifyEraAliveOwnedCharacterRequest{
		GroupId: &commonv1.Uuid{Value: groupID.String()}, OwnerUserId: &commonv1.Uuid{Value: userID.String()}, CharacterId: &commonv1.Uuid{Value: charID.String()}, ReferenceSimDate: simDatePB,
	}); rErr != nil || !r.GetEligible() {
		t.Fatalf("VerifyEraAliveOwnedCharacter: r=%+v err=%v", r, rErr)
	}
	if r, rErr := handler.VerifyUnownedNpcEligible(context.Background(), &characterv1.VerifyUnownedNpcEligibleRequest{
		GroupId: &commonv1.Uuid{Value: groupID.String()}, CharacterId: &commonv1.Uuid{Value: charID.String()}, ReferenceSimDate: simDatePB,
	}); rErr != nil || !r.GetEligible() {
		t.Fatalf("VerifyUnownedNpcEligible: r=%+v err=%v", r, rErr)
	}
	if r, rErr := handler.ValidateSimulationPairAndTimelines(context.Background(), &characterv1.ValidateSimulationPairAndTimelinesRequest{
		Actor: gmActor, Scope: commonv1.SimulationScope_SIMULATION_SCOPE_GROUP, GroupId: &commonv1.Uuid{Value: groupID.String()},
		MaleCharacterId: &commonv1.Uuid{Value: charID.String()}, FemaleCharacterId: &commonv1.Uuid{Value: partnerID.String()},
		SimulatedAtSim: timestamppb.New(atSim), Protection: characterv1.EncounterProtection_ENCOUNTER_PROTECTION_NONE,
	}); rErr != nil || !r.GetValid() {
		t.Fatalf("ValidateSimulationPairAndTimelines: r=%+v err=%v", r, rErr)
	}
	if r, rErr := handler.ValidateFemaleBiologicalWindow(context.Background(), &characterv1.ValidateFemaleBiologicalWindowRequest{
		MotherId: &commonv1.Uuid{Value: charID.String()}, CandidateConceptionSim: timestamppb.New(atSim),
		ProjectedBirthDate: &commonv1.SimDate{Year: 1956, Month: 3, Day: 1}, ProjectedRecoveryEndSim: timestamppb.New(atSim.Add(320 * 24 * time.Hour)),
	}); rErr != nil || !r.GetEligible() {
		t.Fatalf("ValidateFemaleBiologicalWindow: r=%+v err=%v", r, rErr)
	}
	if r, rErr := handler.EvaluateDesireState(context.Background(), &characterv1.EvaluateDesireStateRequest{
		Actor: playerActor, CharacterId: &commonv1.Uuid{Value: charID.String()}, AtSim: timestamppb.New(atSim),
	}); rErr != nil || r.GetDesireSnapshot().GetCurrentDp() <= 0 {
		t.Fatalf("EvaluateDesireState: r=%+v err=%v", r, rErr)
	}
	if r, rErr := handler.ApplyWeightAdjustment(context.Background(), &characterv1.ApplyWeightAdjustmentRequest{
		Actor: gmActor, GroupId: &commonv1.Uuid{Value: groupID.String()}, CharacterId: &commonv1.Uuid{Value: charID.String()},
		NewWeightKg: 75.0, Reason: "Gradual conditioning", AtSim: timestamppb.New(atSim),
	}); rErr != nil || r.GetAnthropometrics().GetWeightKg() != 75.0 {
		t.Fatalf("ApplyWeightAdjustment: r=%+v err=%v", r, rErr)
	}
	if r, rErr := handler.ApplyHealthAdjustment(context.Background(), &characterv1.ApplyHealthAdjustmentRequest{
		Actor: playerActor, GroupId: &commonv1.Uuid{Value: groupID.String()}, CharacterId: &commonv1.Uuid{Value: charID.String()},
		IndicatorCode: characterv1.HealthIndicatorCode_HEALTH_INDICATOR_CODE_HEART_HEALTH, NewValue: "HEALTHY_SPORTY",
		Reason: "Cardio endurance routine", AtSim: timestamppb.New(atSim),
	}); rErr != nil || r.GetHealth() == nil {
		t.Fatalf("ApplyHealthAdjustment: r=%+v err=%v", r, rErr)
	}
	if r, rErr := handler.ToggleMedicalDrug(context.Background(), &characterv1.ToggleMedicalDrugRequest{
		Actor: playerActor, GroupId: &commonv1.Uuid{Value: groupID.String()}, CharacterId: &commonv1.Uuid{Value: charID.String()},
		DrugCode: characterv1.MedicalDrugCode_MEDICAL_DRUG_CODE_VIAGRA, Active: true, AtSim: timestamppb.New(atSim),
	}); rErr != nil || !r.GetDrug().GetIsActive() {
		t.Fatalf("ToggleMedicalDrug: r=%+v err=%v", r, rErr)
	}
	if r, rErr := handler.ClaimUnownedNpc(context.Background(), &characterv1.ClaimUnownedNpcRequest{
		Actor: playerActor, TargetGroupId: &commonv1.Uuid{Value: groupID.String()}, CharacterId: &commonv1.Uuid{Value: charID.String()}, ReferenceSimDate: simDatePB,
	}); rErr != nil || r.GetClaimStatus() != "CLAIMED" {
		t.Fatalf("ClaimUnownedNpc: r=%+v err=%v", r, rErr)
	}
	if r, rErr := handler.ResolveOwnershipAgreement(context.Background(), &characterv1.ResolveOwnershipAgreementRequest{
		Actor: playerActor, AgreementId: &commonv1.Uuid{Value: agrID.String()}, Accept: true,
	}); rErr != nil || r.GetAgreement().GetStatus() != characterv1.OwnershipAgreementStatus_OWNERSHIP_AGREEMENT_STATUS_AGREED {
		t.Fatalf("ResolveOwnershipAgreement: r=%+v err=%v", r, rErr)
	}
	if r, rErr := handler.ListOwnershipAgreements(context.Background(), &characterv1.ListOwnershipAgreementsRequest{
		Actor: playerActor, StatusFilter: characterv1.OwnershipAgreementStatus_OWNERSHIP_AGREEMENT_STATUS_PENDING,
	}); rErr != nil || len(r.GetAgreements()) != 1 {
		t.Fatalf("ListOwnershipAgreements: r=%+v err=%v", r, rErr)
	}
	if r, rErr := handler.CollectUserDataExport(context.Background(), &characterv1.CollectUserDataExportRequest{
		UserId: &commonv1.Uuid{Value: userID.String()}, Role: commonv1.Role_ROLE_PLAYER,
	}); rErr != nil || !r.GetHasData() {
		t.Fatalf("CollectUserDataExport: r=%+v err=%v", r, rErr)
	}

	// Nil request guard coverage.
	if _, err := handler.ValidateSimulationPairAndTimelines(context.Background(), nil); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("expected InvalidArgument on nil request, got %v", err)
	}
	if _, err := handler.CollectUserDataExport(context.Background(), nil); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("expected InvalidArgument on nil CollectUserDataExport, got %v", err)
	}
}

func assertProtoEnumAll[In any, Out comparable](t *testing.T, fn func(In) Out, vals []In) {
	t.Helper()
	var zero Out
	for _, v := range vals {
		if got := fn(v); got == zero {
			t.Fatalf("unexpected zero proto enum mapping for %v", v)
		}
	}
}
