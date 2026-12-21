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
		_ = toProtoAttributeDomain(dom)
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
		_ = toProtoHistoryChangeSource(src)
	}
}
