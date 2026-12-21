// SPDX-License-Identifier: BSD-3-Clause

package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	characterv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/character/v1"
	commonv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/common/v1"
	"github.com/ladrost/princesspink/libs/uuid"
	"github.com/ladrost/princesspink/services/character-registry/internal/domain"
	"github.com/ladrost/princesspink/services/character-registry/internal/refdata"
	"github.com/ladrost/princesspink/services/character-registry/internal/repository"
)

type stubStore struct {
	stateInput domain.StateReconstructionInput
	loadErr    error
	appendErr  error
	lastOutbox *domain.OutboxEvent
}

func (s *stubStore) LoadCharacterStateInput(_ context.Context, _ repository.LoadStateParams) (domain.StateReconstructionInput, error) {
	if s.loadErr != nil {
		return domain.StateReconstructionInput{}, s.loadErr
	}
	return s.stateInput, nil
}

func (s *stubStore) AppendAttributeHistory(_ context.Context, p repository.AppendHistoryParams) (domain.AttributeHistoryEntry, error) {
	if s.appendErr != nil {
		return domain.AttributeHistoryEntry{}, s.appendErr
	}
	id, err := uuid.NewV7()
	if err != nil {
		return domain.AttributeHistoryEntry{}, err
	}
	entry := domain.AttributeHistoryEntry{
		ID:                           id,
		CharacterID:                  p.CharacterID,
		SourceGroupID:                p.SourceGroupID,
		PregnancyID:                  p.PregnancyID,
		EffectiveAtSim:               p.EffectiveAtSim,
		AttributeDomain:              p.AttributeDomain,
		AttributeKey:                 p.AttributeKey,
		PreviousValueJSON:            p.PreviousValueJSON,
		NewValueJSON:                 p.NewValueJSON,
		ChangeSource:                 p.ChangeSource,
		IsReappearancePregnancyWrite: p.IsReappearancePregnancyWrite,
		ServiceVersion:               p.ServiceVersion,
		RecordedAt:                   time.Now().UTC(),
	}
	if p.OutboxBuilder != nil {
		evt, err := p.OutboxBuilder(entry)
		if err != nil {
			return domain.AttributeHistoryEntry{}, err
		}
		s.lastOutbox = evt
	}
	return entry, nil
}

func (s *stubStore) LoadAndVerifyEraAlive(_ context.Context, _, _, _ uuid.UUID, _ domain.SimDate) (domain.EligibilityVerdict, error) {
	return domain.EligibilityVerdict{Eligible: true}, nil
}

func (s *stubStore) LoadAndVerifyUnownedNPC(_ context.Context, _, _ uuid.UUID, _ domain.SimDate, _ *uuid.UUID, _ bool, _ int) (domain.EligibilityVerdict, error) {
	return domain.EligibilityVerdict{Eligible: true}, nil
}

func (s *stubStore) ListOwnedCharacters(_ context.Context, _ uuid.UUID, _ *domain.SimDate, _ *uuid.UUID, _ bool, _ string, _ int) ([]domain.PlayerCharacterListItem, string, bool, error) {
	return nil, "", false, nil
}

func (s *stubStore) ValidateFemaleWindowLocked(_ context.Context, _ repository.ValidateFemaleWindowParams) (domain.ValidateFemaleWindowResult, error) {
	return domain.ValidateFemaleWindowResult{Eligible: true}, nil
}

func (s *stubStore) ValidateSimulationPairLocked(_ context.Context, _ repository.ValidatePairParams, _ *refdata.LoadedDatasets) (domain.ValidateSimulationPairResult, error) {
	return domain.ValidateSimulationPairResult{Valid: true}, nil
}

func (s *stubStore) LoadDesireEvaluationPair(_ context.Context, _ repository.LoadStateParams, _ *uuid.UUID) (repository.DesirePairInputs, error) {
	return repository.DesirePairInputs{Character: s.stateInput}, nil
}

func (s *stubStore) ApplyWeightAdjustment(_ context.Context, _ repository.ApplyWeightParams) (repository.ApplyWeightResult, error) {
	return repository.ApplyWeightResult{}, nil
}

func (s *stubStore) ApplyHealthAdjustment(_ context.Context, _ repository.ApplyHealthParams) (repository.ApplyHealthResult, error) {
	return repository.ApplyHealthResult{}, nil
}

func (s *stubStore) ToggleMedicalDrug(_ context.Context, _ repository.ToggleDrugParams) (repository.ToggleDrugResult, error) {
	return repository.ToggleDrugResult{}, nil
}

func (s *stubStore) ClaimUnownedNPC(_ context.Context, _ repository.ClaimNPCParams) (repository.ClaimNPCResult, error) {
	return repository.ClaimNPCResult{}, nil
}

func (s *stubStore) ResolveOwnershipAgreement(_ context.Context, _ repository.ResolveAgreementParams) (repository.ResolveAgreementResult, error) {
	return repository.ResolveAgreementResult{}, nil
}

func (s *stubStore) ListOwnershipAgreements(_ context.Context, _ uuid.UUID, _ *domain.OwnershipAgreementStatus, _ string, _ int) ([]domain.OwnershipAgreement, string, bool, error) {
	return nil, "", false, nil
}

func (s *stubStore) CollectUserDataExport(_ context.Context, userID uuid.UUID, now time.Time) (domain.UserDataExport, error) {
	return domain.UserDataExport{UserID: userID.String(), GeneratedAt: now.UTC().Format(time.RFC3339)}, nil
}

func (s *stubStore) ApplyUserErasure(_ context.Context, _ uuid.UUID, _ time.Time, _ func(repository.CancelledTransferRef) (*domain.OutboxEvent, error)) (domain.ErasureResult, error) {
	return domain.ErasureResult{}, nil
}

func (s *stubStore) GetCharacterLineageTree(_ context.Context, p repository.GetCharacterLineageTreeParams) (domain.LineageTreeResult, error) {
	return domain.LineageTreeResult{FocalNode: domain.OwnedLineageNode{ID: p.FocalCharacterID}}, nil
}

func (s *stubStore) GetGroupLineageTree(_ context.Context, p repository.GetGroupLineageTreeParams) (domain.GroupLineageTreeResult, error) {
	return domain.GroupLineageTreeResult{GroupID: p.GroupID}, nil
}

func (s *stubStore) ExpandLineageBranch(_ context.Context, _ repository.ExpandLineageBranchParams) (domain.ExpandLineageBranchResult, error) {
	return domain.ExpandLineageBranchResult{}, nil
}

func (s *stubStore) ListCharacterChildren(_ context.Context, _ repository.ListCharacterChildrenParams) ([]domain.ChildWithCoparent, string, bool, error) {
	return nil, "", false, nil
}

func (s *stubStore) ListPlayerLineageRoots(_ context.Context, _ uuid.UUID, _ string, _ int) ([]domain.OwnedLineageNode, string, bool, error) {
	return nil, "", false, nil
}

func (s *stubStore) InitiateTransfer(_ context.Context, p repository.InitiateTransferParams) (domain.CharacterTransfer, bool, error) {
	return domain.CharacterTransfer{CharacterID: p.CharacterID, TransferType: p.TransferType, Status: domain.TransferStatusPending}, false, nil
}

func (s *stubStore) AcceptTransfer(_ context.Context, p repository.AcceptTransferParams) (repository.AcceptTransferResult, error) {
	return repository.AcceptTransferResult{Transfer: domain.CharacterTransfer{ID: p.TransferID, Status: domain.TransferStatusCompleted}}, nil
}

func (s *stubStore) ProlongTransfer(_ context.Context, p repository.ProlongTransferParams) (repository.ProlongTransferResult, error) {
	return repository.ProlongTransferResult{Transfer: domain.CharacterTransfer{ID: p.TransferID, Status: domain.TransferStatusPending, ProlongationCount: 1}}, nil
}

func (s *stubStore) DeclineTransfer(_ context.Context, p repository.ClosePendingTransferParams) (repository.ClosePendingTransferResult, error) {
	return repository.ClosePendingTransferResult{Transfer: domain.CharacterTransfer{ID: p.TransferID, Status: domain.TransferStatusDeclined}}, nil
}

func (s *stubStore) CancelTransfer(_ context.Context, p repository.ClosePendingTransferParams) (repository.ClosePendingTransferResult, error) {
	return repository.ClosePendingTransferResult{Transfer: domain.CharacterTransfer{ID: p.TransferID, Status: domain.TransferStatusCancelled}}, nil
}

func (s *stubStore) RevertGroupTransfer(_ context.Context, p repository.RevertGroupTransferParams) (domain.CharacterTransfer, error) {
	return domain.CharacterTransfer{ID: p.TransferID, Status: domain.TransferStatusReverted}, nil
}

func (s *stubStore) GetTransfer(_ context.Context, transferID uuid.UUID, _ time.Time, _ string, _ func(domain.CharacterTransfer) (*domain.OutboxEvent, error)) (domain.CharacterTransfer, bool, error) {
	return domain.CharacterTransfer{ID: transferID}, false, nil
}

func (s *stubStore) ListTransfers(_ context.Context, _ repository.ListTransfersParams) (repository.ListTransfersResult, error) {
	return repository.ListTransfersResult{}, nil
}

func (s *stubStore) SealGroupTransfersIrreversible(_ context.Context, _ repository.SealGroupTransfersParams) (domain.SealGroupTransfersResult, error) {
	return domain.SealGroupTransfersResult{}, nil
}

func (s *stubStore) CancelPendingTransfersForUser(_ context.Context, _ uuid.UUID, _ string, _ func(domain.CharacterTransfer) (*domain.OutboxEvent, error)) (int, error) {
	return 0, nil
}

func (s *stubStore) ExpireOverdueTransfers(_ context.Context, _ time.Time, _ int, _ string, _ func(domain.CharacterTransfer) (*domain.OutboxEvent, error)) (int, error) {
	return 0, nil
}

type stubNotifier struct {
	notified int
}

func (n *stubNotifier) Notify() {
	n.notified++
}

func TestRegistryServiceRBACComfortCurveAndOutboxEnvelope(t *testing.T) {
	t.Parallel()

	charID, err := uuid.NewV7()
	if err != nil {
		t.Fatalf("uuid.NewV7: %v", err)
	}
	userID, err := uuid.NewV7()
	if err != nil {
		t.Fatalf("uuid.NewV7: %v", err)
	}
	corrID, err := uuid.NewCorrelationID()
	if err != nil {
		t.Fatalf("uuid.NewCorrelationID: %v", err)
	}
	atSim := time.Date(1940, 5, 1, 0, 0, 0, 0, time.UTC)

	datasets := &refdata.LoadedDatasets{
		DesireVersion:  "1.0.0",
		MammaryVersion: "1.0.0",
		MastalgiaComfort: []refdata.MastalgiaComfortBand{
			{AcheScoreMin: 60, AcheScoreMax: 79, SeverityCode: "SEVERE", ComfortFactorLow: 0.45, ComfortFactorHigh: 0.65},
		},
	}

	store := &stubStore{
		stateInput: domain.StateReconstructionInput{
			Identity: domain.CharacterIdentity{
				ID:                   charID,
				CreationSource:       domain.CreationSourceSystemSeed,
				Gender:               domain.GenderFemale,
				BloodType:            domain.BloodTypeAPos,
				LifecycleState:       domain.LifecycleAlive,
				LifeSimulationStatus: domain.LifeSimulationStatusLiveSimulating,
				DateOfBirth:          &domain.SimDate{Year: 1920, Month: 1, Day: 1},
			},
			AtSim: atSim,
			BaselineBreast: &domain.BreastProfile{
				BreastVolumeML:           520,
				BreastSizeBand:           domain.BreastSizeMedium,
				BreastAgeAppearanceStage: domain.BreastStageYouthfulFirm,
				BreastFirmnessIndex:      75,
				BreastAcheScore:          79,
				BreastAcheSeverity:       domain.BreastAcheSevere,
			},
			Pregnancies: []domain.PregnancyRecord{
				{
					MotherID:               charID,
					IsClinicallyRecognized: true,
					Outcome:                domain.PregnancyOutcomeOngoing,
					StartedAtSim:           time.Date(1940, 3, 1, 0, 0, 0, 0, time.UTC),
					RecoveryEndSim:         time.Date(1940, 12, 30, 0, 0, 0, 0, time.UTC),
				},
			},
		},
	}
	notifier := &stubNotifier{}

	svc, err := NewRegistryService(store, datasets, notifier, "0.1.0")
	if err != nil {
		t.Fatalf("NewRegistryService: %v", err)
	}

	// SYSTEM_ADMIN and SCIENTIST must be denied character-level access.
	for _, role := range []domain.Role{domain.RoleSystemAdmin, domain.RoleScientist} {
		_, denyErr := svc.GetCharacterStateAtSimTick(context.Background(), GetCharacterStateParams{
			Actor:       &domain.Actor{UserID: userID, Role: role},
			CharacterID: charID,
			AtSim:       atSim,
		})
		if !errors.Is(denyErr, domain.ErrPermissionDenied) {
			t.Fatalf("expected ErrPermissionDenied for role %s, got %v", role, denyErr)
		}
	}

	// Valid internal call resolves mastalgia comfort factor from verified refdata.
	snap, err := svc.GetCharacterStateAtSimTick(context.Background(), GetCharacterStateParams{
		CharacterID:   charID,
		AtSim:         atSim,
		DiscoveryMode: domain.DiscoveryModeClinicalTransparent,
		CorrelationID: corrID,
	})
	if err != nil {
		t.Fatalf("GetCharacterStateAtSimTick: %v", err)
	}
	if snap.BreastProfile == nil || snap.BreastProfile.DesireComfortFactor < 0.44 || snap.BreastProfile.DesireComfortFactor > 0.46 {
		t.Fatalf("expected comfort factor ~0.45 from SQLite band, got %+v", snap.BreastProfile)
	}

	// AppendAttributeHistory emits signed EventEnvelope and wakes outbox relay.
	_, err = svc.AppendAttributeHistory(context.Background(), AppendHistoryCommand{
		Actor:           &domain.Actor{UserID: userID, Role: domain.RoleGameMaster},
		CharacterID:     charID,
		EffectiveAtSim:  atSim,
		AttributeDomain: domain.AttributeDomainAnthropometric,
		AttributeKey:    "weight_kg",
		NewValueJSON:    []byte("64.0"),
		ChangeSource:    domain.HistorySourceGMAdjustment,
		CorrelationID:   corrID,
	})
	if err != nil {
		t.Fatalf("AppendAttributeHistory: %v", err)
	}
	if notifier.notified != 1 || store.lastOutbox == nil {
		t.Fatalf("expected notifier wake and outbox event, got notified=%d outbox=%v", notifier.notified, store.lastOutbox)
	}

	var env commonv1.EventEnvelope
	if unmErr := proto.Unmarshal(store.lastOutbox.Payload, &env); unmErr != nil {
		t.Fatalf("unmarshal outbox EventEnvelope: %v", unmErr)
	}
	if env.GetSubject() != subjectCharacterHistoryAppended || env.GetProducerService() != serviceProducerName {
		t.Fatalf("unexpected envelope metadata: subject=%q producer=%q", env.GetSubject(), env.GetProducerService())
	}
	var payload characterv1.CharacterHistoryAppendedEvent
	if unmErr := env.GetPayload().UnmarshalTo(&payload); unmErr != nil {
		t.Fatalf("unmarshal Any CharacterHistoryAppendedEvent: %v", unmErr)
	}
	if payload.GetCharacterId().GetValue() != charID.String() {
		t.Fatalf("unexpected payload character_id: %q", payload.GetCharacterId().GetValue())
	}
	if svc.ServiceVersion() != "0.1.0" {
		t.Fatalf("ServiceVersion() = %q, want 0.1.0", svc.ServiceVersion())
	}

	// Verify validation guards on AppendAttributeHistory and constructor.
	if _, cErr := NewRegistryService(nil, nil, nil, ""); cErr == nil {
		t.Fatal("expected error for nil store")
	}
	for _, role := range []domain.Role{domain.RoleSystemAdmin, domain.RoleScientist} {
		if _, appErr := svc.AppendAttributeHistory(context.Background(), AppendHistoryCommand{
			Actor:           &domain.Actor{UserID: userID, Role: role},
			CharacterID:     charID,
			EffectiveAtSim:  atSim,
			AttributeDomain: domain.AttributeDomainAnthropometric,
			AttributeKey:    "weight_kg",
			NewValueJSON:    []byte("64.0"),
			ChangeSource:    domain.HistorySourceGMAdjustment,
		}); !errors.Is(appErr, domain.ErrPermissionDenied) {
			t.Fatalf("expected ErrPermissionDenied on AppendAttributeHistory for %s, got %v", role, appErr)
		}
	}
	for _, dom := range []domain.AttributeDomain{
		domain.AttributeDomainAppearance,
		domain.AttributeDomainAnthropometric,
		domain.AttributeDomainHealth,
		domain.AttributeDomainIntercourse,
		domain.AttributeDomainMedication,
		domain.AttributeDomainReproduction,
		domain.AttributeDomainLifecycle,
		domain.AttributeDomain("OTHER"),
	} {
		_ = ToProtoAttributeDomain(dom)
	}
	for _, src := range []domain.HistoryChangeSource{
		domain.HistorySourceSimTick,
		domain.HistorySourceSimGeneration,
		domain.HistorySourceRPLifestyle,
		domain.HistorySourceRPMedication,
		domain.HistorySourceRPEvent,
		domain.HistorySourceGMAdjustment,
		domain.HistorySourceGestation,
		domain.HistorySourcePrenatalLoss,
		domain.HistorySourceReappearanceGestation,
		domain.HistorySourceReappearancePrenatalLoss,
		domain.HistorySourceLifecycle,
		domain.HistoryChangeSource("OTHER"),
	} {
		_ = ToProtoHistoryChangeSource(src)
	}
}
