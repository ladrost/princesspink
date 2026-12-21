// SPDX-License-Identifier: BSD-3-Clause

package transport

import (
	"context"
	"errors"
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

func assertProtoEnumAll[In any, Out comparable](t *testing.T, fn func(In) Out, vals []In) {
	t.Helper()
	var zero Out
	for _, v := range vals {
		if got := fn(v); got == zero {
			t.Fatalf("unexpected zero proto enum mapping for %v", v)
		}
	}
}
