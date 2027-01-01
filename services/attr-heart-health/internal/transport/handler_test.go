// SPDX-License-Identifier: BSD-3-Clause

package transport

import (
	"context"
	"errors"
	"net"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	sharedcfg "github.com/ladrost/princesspink/libs/config"
	attributev1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/attribute/v1"
	characterv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/character/v1"
	commonv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/common/v1"
	"github.com/ladrost/princesspink/libs/proto/grpcutil"
	"github.com/ladrost/princesspink/libs/uuid"
	svccfg "github.com/ladrost/princesspink/services/attr-heart-health/internal/config"
	"github.com/ladrost/princesspink/services/attr-heart-health/internal/domain"
	"github.com/ladrost/princesspink/services/attr-heart-health/internal/service"
)

func startTestServer(t *testing.T) (attributev1.AttributeCalculatorServiceClient, healthpb.HealthClient) {
	t.Helper()

	calc, err := service.NewCalculator("0.1.0", nil, nil)
	if err != nil {
		t.Fatalf("NewCalculator: %v", err)
	}

	cfg := svccfg.Config{
		Service: sharedcfg.ServiceInfo{
			Name:        "attr-heart-health",
			Namespace:   "character-sheet",
			Environment: sharedcfg.EnvironmentLocal,
		},
		Server: sharedcfg.ServerConfig{
			Host:            "127.0.0.1",
			GRPCPort:        0,
			ShutdownTimeout: 2 * time.Second,
		},
	}

	srv, err := NewGRPCServer(cfg, sharedcfg.NewBuildInfo("0.1.0", "test", "2027-01-01T00:00:00Z"), calc, nil, nil)
	if err != nil {
		t.Fatalf("NewGRPCServer: %v", err)
	}

	var lc net.ListenConfig
	ln, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen loopback: %v", err)
	}

	serveErrCh := make(chan error, 1)
	go func() {
		serveErrCh <- srv.Serve(ln)
	}()

	conn, err := grpcutil.NewClient(grpcutil.ClientConfig{
		Target:         ln.Addr().String(),
		Environment:    sharedcfg.EnvironmentLocal,
		ServiceVersion: "0.1.0",
		DefaultTimeout: 2 * time.Second,
	})
	if err != nil {
		t.Fatalf("grpcutil.NewClient: %v", err)
	}

	t.Cleanup(func() {
		if closeErr := conn.Close(); closeErr != nil {
			t.Errorf("conn.Close: %v", closeErr)
		}
		shutCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if shutErr := srv.Shutdown(shutCtx); shutErr != nil {
			t.Errorf("srv.Shutdown: %v", shutErr)
		}
		if srvErr := <-serveErrCh; srvErr != nil {
			t.Errorf("srv.Serve: %v", srvErr)
		}
	})

	return attributev1.NewAttributeCalculatorServiceClient(conn), healthpb.NewHealthClient(conn)
}

func mustStruct(t *testing.T, m map[string]any) *structpb.Struct {
	t.Helper()
	st, err := structpb.NewStruct(m)
	if err != nil {
		t.Fatalf("structpb.NewStruct: %v", err)
	}
	return st
}

func newTestUUID(t *testing.T) *commonv1.Uuid {
	t.Helper()
	id, err := uuid.NewV7()
	if err != nil {
		t.Fatalf("uuid.NewV7: %v", err)
	}
	return &commonv1.Uuid{Value: id.String()}
}

func TestGRPCAttributeCalculatorServiceEndToEnd(t *testing.T) {
	t.Parallel()

	client, healthClient := startTestServer(t)

	healthResp, err := healthClient.Check(t.Context(), &healthpb.HealthCheckRequest{
		Service: attributev1.AttributeCalculatorService_ServiceDesc.ServiceName,
	})
	if err != nil {
		t.Fatalf("Health.Check: %v", err)
	}
	if healthResp.GetStatus() != healthpb.HealthCheckResponse_SERVING {
		t.Fatalf("health status = %v, want SERVING", healthResp.GetStatus())
	}

	charID := newTestUUID(t)
	viewerID := newTestUUID(t)
	groupID := newTestUUID(t)
	corrID := newTestUUID(t)
	simTime := time.Date(2026, time.July, 1, 0, 0, 0, 0, time.UTC)

	tierCases := []struct {
		protoTier characterv1.HeartHealth
		wantCode  string
		wantValue string
		wantRank  float64
	}{
		{characterv1.HeartHealth_HEART_HEALTH_ILL, "ILL", "Ill", 1},
		{characterv1.HeartHealth_HEART_HEALTH_HEALTHY_NOT_SPORTY, "HEALTHY_NOT_SPORTY", "Healthy (Not Sporty)", 2},
		{characterv1.HeartHealth_HEART_HEALTH_HEALTHY_NORMAL, "HEALTHY_NORMAL", "Healthy (Normal)", 3},
		{characterv1.HeartHealth_HEART_HEALTH_HEALTHY_SPORTY, "HEALTHY_SPORTY", "Healthy (Sporty)", 4},
	}

	for _, tc := range tierCases {
		resp, callErr := client.Calculate(t.Context(), &attributev1.CalculateRequest{
			CharacterId:   charID,
			ViewerUserId:  viewerID,
			GroupId:       groupID,
			CorrelationId: corrID,
			SimTick: &commonv1.SimTick{
				GroupId: groupID,
				SimTime: timestamppb.New(simTime),
			},
			DiscoveryMode: characterv1.DiscoveryMode_DISCOVERY_MODE_REALISTIC_FOG,
			ContextSnapshot: &characterv1.CharacterStateSnapshot{
				Identity: &characterv1.CharacterIdentity{
					CharacterId:    charID,
					Gender:         characterv1.Gender_GENDER_FEMALE,
					BloodType:      characterv1.BloodType_BLOOD_TYPE_A_POS,
					LifecycleState: characterv1.LifecycleState_LIFECYCLE_STATE_ALIVE,
					DateOfBirth:    &commonv1.SimDate{Year: 1996, Month: 7, Day: 1},
				},
				SimulationMode: characterv1.SimulationMode_SIMULATION_MODE_LIVE_PRIMARY,
				Health: &characterv1.HealthProfileSnapshot{
					HeartHealth:                tc.protoTier,
					WakingHeartRateBpm:         66,
					BloodPressureSystolicMmhg:  118,
					BloodPressureDiastolicMmhg: 76,
					RespiratoryHealth:          characterv1.RespiratoryHealth_RESPIRATORY_HEALTH_NORMAL,
					MuscleCondition:            characterv1.MuscleCondition_MUSCLE_CONDITION_NORMAL,
					MetabolicHealth:            characterv1.MetabolicHealth_METABOLIC_HEALTH_NORMAL,
					ImmuneHealth:               characterv1.ImmuneHealth_IMMUNE_HEALTH_NORMAL,
					SleepRecoveryQuality:       characterv1.SleepRecoveryQuality_SLEEP_RECOVERY_QUALITY_GOOD,
					StressLevel:                characterv1.StressLevel_STRESS_LEVEL_MODERATE,
					UpdatedAtSim:               timestamppb.New(simTime.Add(-2 * time.Hour)),
				},
			},
			DependencyValues: []*attributev1.DependencyAttributeValue{
				{
					AttributeKey: biologicalAgeDependencyKey,
					StructuredData: mustStruct(t, map[string]any{
						"developmental_stage":       "ADULT",
						"developmental_stage_enum":  float64(attributev1.DevelopmentalStage_DEVELOPMENTAL_STAGE_ADULT),
						"age_years_decimal":         30.0,
						"is_born":                   true,
						"is_deceased":               false,
						"is_prenatal_loss":          false,
						"effective_lifecycle_state": "ALIVE",
					}),
				},
				{
					AttributeKey: rpLifestyleDependencyKey,
					StructuredData: mustStruct(t, map[string]any{
						"cardio_training_level":    "ENDURANCE",
						"activity_status":          "ACTIVE",
						"weekly_cardio_minutes":    float64(260),
						"training_consistency_pct": 85.0,
						"sustained_weeks":          float64(12),
						"updated_at_sim":           simTime.Add(-time.Hour).Format(time.RFC3339),
					}),
				},
			},
		})
		if callErr != nil {
			t.Fatalf("Calculate(%s) error: %v", tc.wantCode, callErr)
		}
		if resp.GetAttributeKey() != domain.AttributeKey || resp.GetDisplayName() != domain.DisplayName {
			t.Fatalf("unexpected header metadata: key=%q display=%q", resp.GetAttributeKey(), resp.GetDisplayName())
		}
		if resp.GetValue() != tc.wantValue || !resp.GetApplicable() || resp.GetUnit() != "" {
			t.Fatalf("tier=%s: value=%q applicable=%v unit=%q", tc.wantCode, resp.GetValue(), resp.GetApplicable(), resp.GetUnit())
		}
		if resp.GetServiceVersion() != "0.1.0" || resp.GetSchemaVersion() != domain.SchemaVersion {
			t.Errorf("version/schema = %q/%q", resp.GetServiceVersion(), resp.GetSchemaVersion())
		}

		fields := resp.GetStructuredPayload().GetFields()
		if got := fields["heart_health"].GetStringValue(); got != tc.wantCode {
			t.Errorf("structured heart_health = %q, want %q", got, tc.wantCode)
		}
		if got := fields["heart_health_tier_rank"].GetNumberValue(); got != tc.wantRank {
			t.Errorf("structured rank = %v, want %v", got, tc.wantRank)
		}
		if got := fields["age_source"].GetStringValue(); got != string(domain.AgeSourceDependencyBiologicalAge) {
			t.Errorf("age_source = %q, want DEPENDENCY_BIOLOGICAL_AGE", got)
		}

		for _, guidanceKey := range []string{"waking_heart_rate_guidance", "blood_pressure_guidance", "health_vitality_guidance", "training_adaptation"} {
			sub := fields[guidanceKey].GetStructValue()
			if sub == nil || sub.GetFields()["narrative"].GetStringValue() == "" {
				t.Errorf("tier=%s: expected non-empty %s.narrative", tc.wantCode, guidanceKey)
			}
		}
	}
}

func TestGRPCHandlesMissingProfilePrenatalAndDeterminism(t *testing.T) {
	t.Parallel()

	client, _ := startTestServer(t)
	charID := newTestUUID(t)
	simTime := time.Date(2026, time.September, 1, 0, 0, 0, 0, time.UTC)

	// Missing health profile on born character returns deterministic baseline.
	missingReq := &attributev1.CalculateRequest{
		CharacterId: charID,
		SimTick:     &commonv1.SimTick{SimTime: timestamppb.New(simTime)},
		ContextSnapshot: &characterv1.CharacterStateSnapshot{
			Identity: &characterv1.CharacterIdentity{
				CharacterId:    charID,
				Gender:         characterv1.Gender_GENDER_MALE,
				BloodType:      characterv1.BloodType_BLOOD_TYPE_O_NEG,
				LifecycleState: characterv1.LifecycleState_LIFECYCLE_STATE_ALIVE,
				DateOfBirth:    &commonv1.SimDate{Year: 1995, Month: 9, Day: 1},
			},
		},
	}

	firstResp, err := client.Calculate(t.Context(), missingReq)
	if err != nil {
		t.Fatalf("Calculate(missing health) error: %v", err)
	}
	if !firstResp.GetApplicable() || firstResp.GetValue() != "Healthy (Normal)" {
		t.Fatalf("unexpected missing-profile response: applicable=%v value=%q", firstResp.GetApplicable(), firstResp.GetValue())
	}
	if !firstResp.GetStructuredPayload().GetFields()["profile_missing"].GetBoolValue() {
		t.Errorf("expected profile_missing=true")
	}

	// Verify concurrent deterministic gRPC execution under -race.
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			got, callErr := client.Calculate(t.Context(), missingReq)
			if callErr != nil {
				t.Errorf("concurrent Calculate error: %v", callErr)
				return
			}
			if !proto.Equal(firstResp, got) {
				t.Errorf("concurrent gRPC response diverged from deterministic baseline")
			}
		})
	}
	wg.Wait()

	// Prenatal character returns Applicable == false and value "N/A".
	prenatalResp, err := client.Calculate(t.Context(), &attributev1.CalculateRequest{
		CharacterId: charID,
		SimTick:     &commonv1.SimTick{SimTime: timestamppb.New(simTime)},
		ContextSnapshot: &characterv1.CharacterStateSnapshot{
			Identity: &characterv1.CharacterIdentity{
				CharacterId:    charID,
				Gender:         characterv1.Gender_GENDER_FEMALE,
				LifecycleState: characterv1.LifecycleState_LIFECYCLE_STATE_CONCEIVED,
				ConceivedAtSim: timestamppb.New(simTime.Add(-10 * 24 * time.Hour)),
			},
		},
	})
	if err != nil {
		t.Fatalf("Calculate(prenatal) error: %v", err)
	}
	if prenatalResp.GetApplicable() || prenatalResp.GetValue() != "N/A" || !prenatalResp.GetFogFiltered() {
		t.Fatalf("unexpected prenatal response: applicable=%v value=%q fog=%v",
			prenatalResp.GetApplicable(), prenatalResp.GetValue(), prenatalResp.GetFogFiltered())
	}

	// Confirmed reappearance pregnancy on REPLAY_IMMUTABLE female surfaces gestational guidance over gRPC.
	reappID := newTestUUID(t)
	pregResp, err := client.Calculate(t.Context(), &attributev1.CalculateRequest{
		CharacterId:       charID,
		SimTick:           &commonv1.SimTick{SimTime: timestamppb.New(simTime)},
		DiscoveryMode:     characterv1.DiscoveryMode_DISCOVERY_MODE_REALISTIC_FOG,
		IsImmutableReplay: true,
		ContextSnapshot: &characterv1.CharacterStateSnapshot{
			Identity: &characterv1.CharacterIdentity{
				CharacterId:          charID,
				Gender:               characterv1.Gender_GENDER_FEMALE,
				BloodType:            characterv1.BloodType_BLOOD_TYPE_B_POS,
				LifecycleState:       characterv1.LifecycleState_LIFECYCLE_STATE_ALIVE,
				LifeSimulationStatus: characterv1.LifeSimulationStatus_LIFE_SIMULATION_STATUS_COMPLETED,
				DateOfBirth:          &commonv1.SimDate{Year: 1995, Month: 9, Day: 1},
			},
			SimulationMode:                characterv1.SimulationMode_SIMULATION_MODE_REPLAY_IMMUTABLE,
			ActiveReappearancePregnancyId: reappID,
			Health: &characterv1.HealthProfileSnapshot{
				HeartHealth:        characterv1.HeartHealth_HEART_HEALTH_HEALTHY_NORMAL,
				WakingHeartRateBpm: 78,
			},
			ActivePregnancy: &characterv1.PregnancyRecord{
				StartedAtSim:            timestamppb.New(simTime.Add(-90 * 24 * time.Hour)),
				Outcome:                 characterv1.PregnancyOutcome_PREGNANCY_OUTCOME_ONGOING,
				IsClinicallyRecognized:  true,
				IsReappearancePregnancy: true,
			},
			FemaleReproduction: &characterv1.FemaleReproductiveSnapshot{
				CurrentCyclePhase: characterv1.OvarianCyclePhase_OVARIAN_CYCLE_PHASE_PREGNANT,
			},
		},
	})
	if err != nil {
		t.Fatalf("Calculate(reappearance pregnancy) error: %v", err)
	}
	pFields := pregResp.GetStructuredPayload().GetFields()
	if !pFields["gestational_cardio_load_active"].GetBoolValue() ||
		!pFields["reappearance_pregnancy_write_window_open"].GetBoolValue() {
		t.Fatalf("expected active gestational load & reappearance window, got %v", pFields)
	}
	if got := pFields["heart_health_lock_state"].GetStringValue(); got != string(domain.LockStateReplayImmutablePregnancyMutable) {
		t.Errorf("lock state = %q, want REPLAY_IMMUTABLE_PREGNANCY_MUTABLE", got)
	}
}

func TestGRPCValidationErrorsAndErrorMapping(t *testing.T) {
	t.Parallel()

	client, _ := startTestServer(t)
	charID := newTestUUID(t)
	otherID := newTestUUID(t)
	simTime := time.Date(2026, time.May, 1, 0, 0, 0, 0, time.UTC)

	badRequests := []struct {
		name string
		req  *attributev1.CalculateRequest
	}{
		{
			name: "missing character_id",
			req:  &attributev1.CalculateRequest{SimTick: &commonv1.SimTick{SimTime: timestamppb.New(simTime)}},
		},
		{
			name: "malformed character_id",
			req: &attributev1.CalculateRequest{
				CharacterId: &commonv1.Uuid{Value: "not-a-uuid"},
				SimTick:     &commonv1.SimTick{SimTime: timestamppb.New(simTime)},
			},
		},
		{
			name: "missing sim_tick",
			req:  &attributev1.CalculateRequest{CharacterId: charID},
		},
		{
			name: "missing context_snapshot",
			req: &attributev1.CalculateRequest{
				CharacterId: charID,
				SimTick:     &commonv1.SimTick{SimTime: timestamppb.New(simTime)},
			},
		},
		{
			name: "mismatched identity character_id",
			req: &attributev1.CalculateRequest{
				CharacterId: charID,
				SimTick:     &commonv1.SimTick{SimTime: timestamppb.New(simTime)},
				ContextSnapshot: &characterv1.CharacterStateSnapshot{
					Identity: &characterv1.CharacterIdentity{
						CharacterId:    otherID,
						Gender:         characterv1.Gender_GENDER_MALE,
						LifecycleState: characterv1.LifecycleState_LIFECYCLE_STATE_ALIVE,
						DateOfBirth:    &commonv1.SimDate{Year: 2000, Month: 1, Day: 1},
					},
				},
			},
		},
		{
			name: "duplicate rp-lifestyle-profile dependency",
			req: &attributev1.CalculateRequest{
				CharacterId: charID,
				SimTick:     &commonv1.SimTick{SimTime: timestamppb.New(simTime)},
				ContextSnapshot: &characterv1.CharacterStateSnapshot{
					Identity: &characterv1.CharacterIdentity{
						CharacterId:    charID,
						Gender:         characterv1.Gender_GENDER_MALE,
						LifecycleState: characterv1.LifecycleState_LIFECYCLE_STATE_ALIVE,
						DateOfBirth:    &commonv1.SimDate{Year: 2000, Month: 1, Day: 1},
					},
				},
				DependencyValues: []*attributev1.DependencyAttributeValue{
					{AttributeKey: rpLifestyleDependencyKey, Value: "MODERATE"},
					{AttributeKey: rpLifestyleDependencyKey, Value: "ENDURANCE"},
				},
			},
		},
		{
			name: "malformed rp-lifestyle-profile timestamp",
			req: &attributev1.CalculateRequest{
				CharacterId: charID,
				SimTick:     &commonv1.SimTick{SimTime: timestamppb.New(simTime)},
				ContextSnapshot: &characterv1.CharacterStateSnapshot{
					Identity: &characterv1.CharacterIdentity{
						CharacterId:    charID,
						Gender:         characterv1.Gender_GENDER_FEMALE,
						LifecycleState: characterv1.LifecycleState_LIFECYCLE_STATE_ALIVE,
						DateOfBirth:    &commonv1.SimDate{Year: 2000, Month: 1, Day: 1},
					},
				},
				DependencyValues: []*attributev1.DependencyAttributeValue{
					{
						AttributeKey: rpLifestyleDependencyKey,
						StructuredData: mustStruct(t, map[string]any{
							"cardio_training_level": "MODERATE",
							"updated_at_sim":        "not-a-timestamp",
						}),
					},
				},
			},
		},
		{
			name: "unsupported heart_health proto enum",
			req: &attributev1.CalculateRequest{
				CharacterId: charID,
				SimTick:     &commonv1.SimTick{SimTime: timestamppb.New(simTime)},
				ContextSnapshot: &characterv1.CharacterStateSnapshot{
					Identity: &characterv1.CharacterIdentity{
						CharacterId:    charID,
						Gender:         characterv1.Gender_GENDER_MALE,
						LifecycleState: characterv1.LifecycleState_LIFECYCLE_STATE_ALIVE,
						DateOfBirth:    &commonv1.SimDate{Year: 2000, Month: 1, Day: 1},
					},
					Health: &characterv1.HealthProfileSnapshot{
						HeartHealth: characterv1.HeartHealth(99),
					},
				},
			},
		},
	}

	for _, tc := range badRequests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			_, err := client.Calculate(t.Context(), tc.req)
			if status.Code(err) != codes.InvalidArgument {
				t.Fatalf("Calculate(%s) code = %v (err=%v), want InvalidArgument", tc.name, status.Code(err), err)
			}
		})
	}

	if _, err := NewGRPCServer(svccfg.Config{}, sharedcfg.BuildInfo{}, nil, nil, nil); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("NewGRPCServer(nil calc) err = %v, want ErrInvalidArgument", err)
	}
	if status.Code(mapDomainError(errors.New("unexpected"))) != codes.Internal {
		t.Fatalf("expected Internal code for unknown error")
	}
}
