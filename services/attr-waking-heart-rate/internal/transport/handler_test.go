// SPDX-License-Identifier: BSD-3-Clause

package transport

import (
	"context"
	"errors"
	"net"
	"strings"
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
	svccfg "github.com/ladrost/princesspink/services/attr-waking-heart-rate/internal/config"
	"github.com/ladrost/princesspink/services/attr-waking-heart-rate/internal/domain"
	"github.com/ladrost/princesspink/services/attr-waking-heart-rate/internal/service"
)

func startTestServer(t *testing.T) (attributev1.AttributeCalculatorServiceClient, healthpb.HealthClient) {
	t.Helper()

	calc, err := service.NewCalculator("0.1.0", nil, nil)
	if err != nil {
		t.Fatalf("NewCalculator: %v", err)
	}

	cfg := svccfg.Config{
		Service: sharedcfg.ServiceInfo{
			Name:        "attr-waking-heart-rate",
			Namespace:   "character-sheet",
			Environment: sharedcfg.EnvironmentLocal,
		},
		Server: sharedcfg.ServerConfig{
			Host:            "127.0.0.1",
			GRPCPort:        0,
			ShutdownTimeout: 2 * time.Second,
		},
	}

	srv, err := NewGRPCServer(cfg, sharedcfg.NewBuildInfo("0.1.0", "test", "2027-01-02T00:00:00Z"), calc, nil, nil)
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
		tierCode  string
		hrBPM     float32
		wantVal   string
		wantMin   float64
		wantMax   float64
		wantMid   float64
		wantConc  string
	}{
		{characterv1.HeartHealth_HEART_HEALTH_HEALTHY_SPORTY, "HEALTHY_SPORTY", 52, "52.0", 45, 59, 52, "ALIGNED"},
		{characterv1.HeartHealth_HEART_HEALTH_HEALTHY_NORMAL, "HEALTHY_NORMAL", 66, "66.0", 60, 74, 67, "ALIGNED"},
		{characterv1.HeartHealth_HEART_HEALTH_HEALTHY_NOT_SPORTY, "HEALTHY_NOT_SPORTY", 82, "82.0", 75, 90, 82, "ALIGNED"},
		{characterv1.HeartHealth_HEART_HEALTH_ILL, "ILL", 98, "98.0", 91, 115, 100, "UNSTABLE_ILL_ELEVATED"},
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
					Gender:         characterv1.Gender_GENDER_MALE,
					LifecycleState: characterv1.LifecycleState_LIFECYCLE_STATE_ALIVE,
					DateOfBirth:    &commonv1.SimDate{Year: 1996, Month: 7, Day: 1},
				},
				SimulationMode: characterv1.SimulationMode_SIMULATION_MODE_LIVE_PRIMARY,
				Health: &characterv1.HealthProfileSnapshot{
					HeartHealth:          tc.protoTier,
					WakingHeartRateBpm:   tc.hrBPM,
					SleepRecoveryQuality: characterv1.SleepRecoveryQuality_SLEEP_RECOVERY_QUALITY_GOOD,
					StressLevel:          characterv1.StressLevel_STRESS_LEVEL_MODERATE,
					UpdatedAtSim:         timestamppb.New(simTime.Add(-2 * time.Hour)),
				},
				MedicalDrugs: []*characterv1.ActiveMedicalDrug{
					{
						DrugCode:     characterv1.MedicalDrugCode_MEDICAL_DRUG_CODE_VIAGRA,
						IsActive:     true,
						StartedAtSim: timestamppb.New(simTime.Add(-24 * time.Hour)),
					},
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
					AttributeKey: heartHealthDependencyKey,
					StructuredData: mustStruct(t, map[string]any{
						"heart_health":      tc.tierCode,
						"heart_health_enum": float64(tc.protoTier),
						"waking_heart_rate_guidance": map[string]any{
							"expected_min_bpm":          tc.wantMin,
							"expected_max_bpm":          tc.wantMax,
							"target_midpoint_bpm":       tc.wantMid,
							"training_hr_trend":         "DECREASING",
							"baseline_instability_flag": tc.tierCode == "ILL",
						},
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
			t.Fatalf("Calculate(%s) error: %v", tc.tierCode, callErr)
		}
		if resp.GetAttributeKey() != domain.AttributeKey || resp.GetDisplayName() != domain.DisplayName {
			t.Fatalf("unexpected header: key=%q display=%q", resp.GetAttributeKey(), resp.GetDisplayName())
		}
		if resp.GetValue() != tc.wantVal || resp.GetUnit() != domain.UnitBPM || !resp.GetApplicable() {
			t.Fatalf("tier=%s: value=%q unit=%q applicable=%v", tc.tierCode, resp.GetValue(), resp.GetUnit(), resp.GetApplicable())
		}
		fields := resp.GetStructuredPayload().GetFields()
		if fields["calibrated_min_bpm"].GetNumberValue() != tc.wantMin ||
			fields["calibrated_max_bpm"].GetNumberValue() != tc.wantMax {
			t.Errorf("tier=%s calibrated band = %.0f-%.0f, want %.0f-%.0f",
				tc.tierCode,
				fields["calibrated_min_bpm"].GetNumberValue(),
				fields["calibrated_max_bpm"].GetNumberValue(),
				tc.wantMin, tc.wantMax)
		}
		if got := fields["band_concordance"].GetStringValue(); got != tc.wantConc {
			t.Errorf("tier=%s concordance = %q, want %q", tc.tierCode, got, tc.wantConc)
		}
		cond := fields["conditioning_trend"].GetStructValue()
		if cond == nil || cond.GetFields()["narrative"].GetStringValue() == "" {
			t.Errorf("tier=%s expected non-empty conditioning_trend.narrative", tc.tierCode)
		}
	}
}

func TestGRPCGestationalFogFilteringReappearanceAndDeterminism(t *testing.T) {
	t.Parallel()

	client, _ := startTestServer(t)
	charID := newTestUUID(t)
	reappID := newTestUUID(t)
	simTime := time.Date(2026, time.September, 1, 0, 0, 0, 0, time.UTC)

	// Unconfirmed pregnancy under REALISTIC_FOG omits gestational_elevation payload.
	unconfirmedReq := &attributev1.CalculateRequest{
		CharacterId:   charID,
		SimTick:       &commonv1.SimTick{SimTime: timestamppb.New(simTime)},
		DiscoveryMode: characterv1.DiscoveryMode_DISCOVERY_MODE_REALISTIC_FOG,
		ContextSnapshot: &characterv1.CharacterStateSnapshot{
			Identity: &characterv1.CharacterIdentity{
				CharacterId:    charID,
				Gender:         characterv1.Gender_GENDER_FEMALE,
				LifecycleState: characterv1.LifecycleState_LIFECYCLE_STATE_ALIVE,
				DateOfBirth:    &commonv1.SimDate{Year: 1995, Month: 9, Day: 1},
			},
			Health: &characterv1.HealthProfileSnapshot{
				HeartHealth:        characterv1.HeartHealth_HEART_HEALTH_HEALTHY_NORMAL,
				WakingHeartRateBpm: 80,
			},
			ActivePregnancy: &characterv1.PregnancyRecord{
				PregnancyId:            reappID,
				StartedAtSim:           timestamppb.New(simTime.Add(-70 * 24 * time.Hour)),
				Outcome:                characterv1.PregnancyOutcome_PREGNANCY_OUTCOME_ONGOING,
				IsClinicallyRecognized: false,
			},
			FemaleReproduction: &characterv1.FemaleReproductiveSnapshot{
				CurrentCyclePhase: characterv1.OvarianCyclePhase_OVARIAN_CYCLE_PHASE_PREGNANT,
			},
		},
	}

	fogResp, err := client.Calculate(t.Context(), unconfirmedReq)
	if err != nil {
		t.Fatalf("Calculate(unconfirmed FOG) error: %v", err)
	}
	if !fogResp.GetFogFiltered() || strings.Contains(strings.ToLower(fogResp.GetConfidenceOrRange()), "pregnan") {
		t.Fatalf("unconfirmed FOG leaked pregnancy cue: fog=%v range=%q",
			fogResp.GetFogFiltered(), fogResp.GetConfidenceOrRange())
	}
	if _, hasGest := fogResp.GetStructuredPayload().GetFields()["gestational_elevation"]; hasGest {
		t.Fatalf("expected gestational_elevation to be omitted under REALISTIC_FOG")
	}

	// Confirmed reappearance pregnancy in REPLAY_IMMUTABLE exposes pregnancy-adjusted band + concurrent determinism.
	confirmedReq := proto.CloneOf(unconfirmedReq)
	confirmedReq.IsImmutableReplay = true
	confirmedReq.ContextSnapshot.SimulationMode = characterv1.SimulationMode_SIMULATION_MODE_REPLAY_IMMUTABLE
	confirmedReq.ContextSnapshot.Identity.LifeSimulationStatus = characterv1.LifeSimulationStatus_LIFE_SIMULATION_STATUS_COMPLETED
	confirmedReq.ContextSnapshot.ActiveReappearancePregnancyId = reappID
	confirmedReq.ContextSnapshot.ActivePregnancy.IsClinicallyRecognized = true
	confirmedReq.ContextSnapshot.ActivePregnancy.IsReappearancePregnancy = true

	firstResp, err := client.Calculate(t.Context(), confirmedReq)
	if err != nil {
		t.Fatalf("Calculate(confirmed reappearance) error: %v", err)
	}
	pFields := firstResp.GetStructuredPayload().GetFields()
	if !pFields["gestational_elevation_revealed"].GetBoolValue() ||
		!pFields["reappearance_pregnancy_write_window_open"].GetBoolValue() ||
		pFields["waking_hr_lock_state"].GetStringValue() != string(domain.LockStateReplayImmutablePregnancyMutable) {
		t.Fatalf("unexpected confirmed reappearance fields: %v", pFields)
	}
	if !strings.Contains(firstResp.GetConfidenceOrRange(), "+10–20 bpm") {
		t.Errorf("ConfidenceOrRange = %q, want +10–20 bpm elevation", firstResp.GetConfidenceOrRange())
	}

	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			got, callErr := client.Calculate(t.Context(), confirmedReq)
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
			name: "duplicate attr-heart-health dependency",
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
					{AttributeKey: heartHealthDependencyKey, Value: "Healthy (Normal)"},
					{AttributeKey: heartHealthDependencyKey, Value: "Healthy (Sporty)"},
				},
			},
		},
		{
			name: "out-of-range waking_heart_rate_bpm",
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
					Health: &characterv1.HealthProfileSnapshot{
						WakingHeartRateBpm: 250,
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
