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
	svccfg "github.com/ladrost/princesspink/services/attr-muscle-condition/internal/config"
	"github.com/ladrost/princesspink/services/attr-muscle-condition/internal/domain"
	"github.com/ladrost/princesspink/services/attr-muscle-condition/internal/service"
)

func startTestServer(t *testing.T) (attributev1.AttributeCalculatorServiceClient, healthpb.HealthClient) {
	t.Helper()

	calc, err := service.NewCalculator("0.1.0", nil, nil)
	if err != nil {
		t.Fatalf("NewCalculator: %v", err)
	}

	cfg := svccfg.Config{
		Service: sharedcfg.ServiceInfo{
			Name:        "attr-muscle-condition",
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

func TestGRPCCalculateAllFourTiersDependenciesAndHealth(t *testing.T) {
	t.Parallel()

	client, healthClient := startTestServer(t)

	healthResp, err := healthClient.Check(t.Context(), &healthpb.HealthCheckRequest{})
	if err != nil {
		t.Fatalf("health.Check: %v", err)
	}
	if healthResp.GetStatus() != healthpb.HealthCheckResponse_SERVING {
		t.Fatalf("health status = %v, want SERVING", healthResp.GetStatus())
	}

	simTime := time.Date(2026, time.October, 10, 0, 0, 0, 0, time.UTC)
	charUUID := newTestUUID(t)
	groupUUID := newTestUUID(t)

	tests := []struct {
		name               string
		mc                 characterv1.MuscleCondition
		dob                *commonv1.SimDate
		wantValue          string
		wantTier           string
		wantMuscularActive bool
		wantGrowthPhase    string
	}{
		{
			name:               "elder WEAK",
			mc:                 characterv1.MuscleCondition_MUSCLE_CONDITION_WEAK,
			dob:                &commonv1.SimDate{Year: 1952, Month: 10, Day: 10},
			wantValue:          "Weak",
			wantTier:           "WEAK",
			wantMuscularActive: false,
			wantGrowthPhase:    "ELDER_SARCOPENIA_WINDOW",
		},
		{
			name:               "child NORMAL",
			mc:                 characterv1.MuscleCondition_MUSCLE_CONDITION_NORMAL,
			dob:                &commonv1.SimDate{Year: 2018, Month: 10, Day: 10},
			wantValue:          "Normal",
			wantTier:           "NORMAL",
			wantMuscularActive: false,
			wantGrowthPhase:    "CHILDHOOD_GROWTH",
		},
		{
			name:               "adolescent SPORTY",
			mc:                 characterv1.MuscleCondition_MUSCLE_CONDITION_SPORTY,
			dob:                &commonv1.SimDate{Year: 2010, Month: 10, Day: 10},
			wantValue:          "Sporty",
			wantTier:           "SPORTY",
			wantMuscularActive: true,
			wantGrowthPhase:    "PUBERTAL_ACCRUAL",
		},
		{
			name:               "adult BODY_BUILDER",
			mc:                 characterv1.MuscleCondition_MUSCLE_CONDITION_BODY_BUILDER,
			dob:                &commonv1.SimDate{Year: 1996, Month: 10, Day: 10},
			wantValue:          "Body Builder",
			wantTier:           "BODY_BUILDER",
			wantMuscularActive: true,
			wantGrowthPhase:    "PEAK_ADULT_MASS",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			resp, callErr := client.Calculate(t.Context(), &attributev1.CalculateRequest{
				CharacterId: charUUID,
				GroupId:     groupUUID,
				SimTick: &commonv1.SimTick{
					TickNumber: 42,
					SimTime:    timestamppb.New(simTime),
					GroupId:    groupUUID,
				},
				DiscoveryMode: characterv1.DiscoveryMode_DISCOVERY_MODE_REALISTIC_FOG,
				ContextSnapshot: &characterv1.CharacterStateSnapshot{
					Identity: &characterv1.CharacterIdentity{
						CharacterId:    charUUID,
						Gender:         characterv1.Gender_GENDER_MALE,
						LifecycleState: characterv1.LifecycleState_LIFECYCLE_STATE_ALIVE,
						DateOfBirth:    tc.dob,
					},
					AtSim:          timestamppb.New(simTime),
					SimulationMode: characterv1.SimulationMode_SIMULATION_MODE_LIVE_PRIMARY,
					Health: &characterv1.HealthProfileSnapshot{
						MuscleCondition: tc.mc,
						UpdatedAtSim:    timestamppb.New(simTime),
					},
				},
			})
			if callErr != nil {
				t.Fatalf("Calculate(%s) error: %v", tc.name, callErr)
			}
			if resp.GetAttributeKey() != domain.AttributeKey || resp.GetDisplayName() != domain.DisplayName {
				t.Errorf("unexpected key/display: (%q, %q)", resp.GetAttributeKey(), resp.GetDisplayName())
			}
			if !resp.GetApplicable() || resp.GetValue() != tc.wantValue || resp.GetServiceVersion() != "0.1.0" {
				t.Errorf("unexpected response: applicable=%v value=%q ver=%q", resp.GetApplicable(), resp.GetValue(), resp.GetServiceVersion())
			}

			fields := resp.GetStructuredPayload().GetFields()
			if got := fields["muscle_condition"].GetStringValue(); got != tc.wantTier {
				t.Errorf("structured muscle_condition = %q, want %q", got, tc.wantTier)
			}
			if got := fields["muscular_weight_distinction_active"].GetBoolValue(); got != tc.wantMuscularActive {
				t.Errorf("muscular_weight_distinction_active = %v, want %v", got, tc.wantMuscularActive)
			}
			devFields := fields["developmental_context"].GetStructValue().GetFields()
			if got := devFields["growth_phase"].GetStringValue(); got != tc.wantGrowthPhase {
				t.Errorf("growth_phase = %q, want %q", got, tc.wantGrowthPhase)
			}
			bmiFields := fields["bmi_interpretation_guidance"].GetStructValue().GetFields()
			if bmiFields["target_calculator"].GetStringValue() != "attr-bmi" {
				t.Errorf("bmi_interpretation_guidance target_calculator = %q, want attr-bmi", bmiFields["target_calculator"].GetStringValue())
			}
			bfFields := fields["body_fat_index_guidance"].GetStructValue().GetFields()
			if bfFields["target_calculator"].GetStringValue() != "attr-body-fat-index" {
				t.Errorf("body_fat_index_guidance target_calculator = %q, want attr-body-fat-index", bfFields["target_calculator"].GetStringValue())
			}
			vitFields := fields["health_vitality_guidance"].GetStructValue().GetFields()
			if vitFields["target_calculator"].GetStringValue() != "attr-health-vitality" {
				t.Errorf("health_vitality_guidance target_calculator = %q, want attr-health-vitality", vitFields["target_calculator"].GetStringValue())
			}
		})
	}
}

func TestGRPCCalculateDependenciesTrainingAndRealisticFog(t *testing.T) {
	t.Parallel()

	client, _ := startTestServer(t)

	simTime := time.Date(2026, time.October, 10, 0, 0, 0, 0, time.UTC)
	charUUID := newTestUUID(t)
	viewerUUID := newTestUUID(t)
	corrUUID := newTestUUID(t)

	req := &attributev1.CalculateRequest{
		CharacterId:   charUUID,
		ViewerUserId:  viewerUUID,
		CorrelationId: corrUUID,
		SimTick: &commonv1.SimTick{
			TickNumber: 100,
			SimTime:    timestamppb.New(simTime),
		},
		DiscoveryMode: characterv1.DiscoveryMode_DISCOVERY_MODE_REALISTIC_FOG,
		ContextSnapshot: &characterv1.CharacterStateSnapshot{
			Identity: &characterv1.CharacterIdentity{
				CharacterId:    charUUID,
				Gender:         characterv1.Gender_GENDER_FEMALE,
				LifecycleState: characterv1.LifecycleState_LIFECYCLE_STATE_ALIVE,
				DateOfBirth:    &commonv1.SimDate{Year: 1998, Month: 10, Day: 10},
			},
			AtSim:          timestamppb.New(simTime),
			SimulationMode: characterv1.SimulationMode_SIMULATION_MODE_LIVE_PRIMARY,
			Anthropometrics: &characterv1.AnthropometricState{
				HeightCm:     new(float32(170.0)),
				WeightKg:     new(float32(66.0)),
				UpdatedAtSim: timestamppb.New(simTime),
			},
			ActivePregnancy: &characterv1.PregnancyRecord{
				StartedAtSim:           timestamppb.New(simTime.Add(-15 * 24 * time.Hour)),
				Outcome:                characterv1.PregnancyOutcome_PREGNANCY_OUTCOME_ONGOING,
				IsClinicallyRecognized: false,
			},
		},
		DependencyValues: []*attributev1.DependencyAttributeValue{
			{
				AttributeKey: "attr-biological-age",
				NumericValue: new(28.0),
				StructuredData: mustStruct(t, map[string]any{
					"developmental_stage":       "ADULT",
					"developmental_stage_enum":  6,
					"is_born":                   true,
					"is_deceased":               false,
					"is_prenatal_loss":          false,
					"effective_lifecycle_state": "ALIVE",
				}),
			},
			{
				AttributeKey: "rp-lifestyle-profile",
				StructuredData: mustStruct(t, map[string]any{
					"strength_training_level":  "MODERATE",
					"activity_status":          "ACTIVE",
					"weekly_strength_minutes":  180,
					"training_consistency_pct": 85.0,
					"sustained_weeks":          10,
					"updated_at_sim":           simTime.Add(-24 * time.Hour).Format(time.RFC3339),
				}),
			},
		},
	}

	resp, err := client.Calculate(t.Context(), req)
	if err != nil {
		t.Fatalf("Calculate(deps+fog): %v", err)
	}
	if !resp.GetFogFiltered() {
		t.Errorf("FogFiltered = false, want true for unconfirmed pregnancy")
	}
	fields := resp.GetStructuredPayload().GetFields()
	if fields["muscle_condition"].GetStringValue() != "SPORTY" {
		t.Errorf("muscle_condition = %q, want SPORTY", fields["muscle_condition"].GetStringValue())
	}
	if fields["muscle_condition_source"].GetStringValue() != "TRAINING_INFERRED" {
		t.Errorf("muscle_condition_source = %q, want TRAINING_INFERRED", fields["muscle_condition_source"].GetStringValue())
	}
	if fields["age_source"].GetStringValue() != "DEPENDENCY_BIOLOGICAL_AGE" {
		t.Errorf("age_source = %q, want DEPENDENCY_BIOLOGICAL_AGE", fields["age_source"].GetStringValue())
	}
	if fields["gestational_musculoskeletal_load_active"].GetBoolValue() {
		t.Errorf("gestational_musculoskeletal_load_active leaked under REALISTIC_FOG")
	}

	// Concurrent RPC determinism check.
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			got, callErr := client.Calculate(t.Context(), req)
			if callErr != nil {
				t.Errorf("concurrent Calculate error: %v", callErr)
				return
			}
			if !proto.Equal(got, resp) {
				t.Errorf("concurrent Calculate response diverged")
			}
		})
	}
	wg.Wait()
}

func TestGRPCCalculateValidationErrorsAndHelpers(t *testing.T) {
	t.Parallel()

	client, _ := startTestServer(t)
	simTime := time.Date(2026, time.October, 10, 0, 0, 0, 0, time.UTC)
	charUUID := newTestUUID(t)
	otherUUID := newTestUUID(t)

	invalidReqs := []struct {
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
			req:  &attributev1.CalculateRequest{CharacterId: charUUID},
		},
		{
			name: "missing snapshot identity",
			req: &attributev1.CalculateRequest{
				CharacterId: charUUID,
				SimTick:     &commonv1.SimTick{SimTime: timestamppb.New(simTime)},
			},
		},
		{
			name: "mismatched identity character_id",
			req: &attributev1.CalculateRequest{
				CharacterId: charUUID,
				SimTick:     &commonv1.SimTick{SimTime: timestamppb.New(simTime)},
				ContextSnapshot: &characterv1.CharacterStateSnapshot{
					Identity: &characterv1.CharacterIdentity{
						CharacterId:    otherUUID,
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
				CharacterId: charUUID,
				SimTick:     &commonv1.SimTick{SimTime: timestamppb.New(simTime)},
				ContextSnapshot: &characterv1.CharacterStateSnapshot{
					Identity: &characterv1.CharacterIdentity{
						CharacterId:    charUUID,
						Gender:         characterv1.Gender_GENDER_MALE,
						LifecycleState: characterv1.LifecycleState_LIFECYCLE_STATE_ALIVE,
						DateOfBirth:    &commonv1.SimDate{Year: 2000, Month: 1, Day: 1},
					},
				},
				DependencyValues: []*attributev1.DependencyAttributeValue{
					{AttributeKey: "rp-lifestyle-profile", Value: "MODERATE"},
					{AttributeKey: "rp-lifestyle-profile", Value: "LIGHT"},
				},
			},
		},
		{
			name: "conflicting attr-biological-age stage string vs enum",
			req: &attributev1.CalculateRequest{
				CharacterId: charUUID,
				SimTick:     &commonv1.SimTick{SimTime: timestamppb.New(simTime)},
				ContextSnapshot: &characterv1.CharacterStateSnapshot{
					Identity: &characterv1.CharacterIdentity{
						CharacterId:    charUUID,
						Gender:         characterv1.Gender_GENDER_MALE,
						LifecycleState: characterv1.LifecycleState_LIFECYCLE_STATE_ALIVE,
						DateOfBirth:    &commonv1.SimDate{Year: 2000, Month: 1, Day: 1},
					},
				},
				DependencyValues: []*attributev1.DependencyAttributeValue{
					{
						AttributeKey: "attr-biological-age",
						StructuredData: mustStruct(t, map[string]any{
							"developmental_stage":      "ADULT",
							"developmental_stage_enum": 4,
						}),
					},
				},
			},
		},
	}

	for _, tc := range invalidReqs {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			_, err := client.Calculate(t.Context(), tc.req)
			if status.Code(err) != codes.InvalidArgument {
				t.Fatalf("Calculate(%s) status = %v (%v), want InvalidArgument", tc.name, status.Code(err), err)
			}
		})
	}

	if _, err := NewGRPCServer(svccfg.Config{}, sharedcfg.BuildInfo{}, nil, nil, nil); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("NewGRPCServer(nil calc) err = %v, want ErrInvalidArgument", err)
	}
	if status.Code(mapDomainError(errors.New("boom"))) != codes.Internal {
		t.Fatalf("mapDomainError(unknown) should map to Internal")
	}
}
