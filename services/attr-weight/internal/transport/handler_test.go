// SPDX-License-Identifier: BSD-3-Clause

package transport

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	sharedcfg "github.com/ladrost/princesspink/libs/config"
	attributev1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/attribute/v1"
	characterv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/character/v1"
	commonv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/common/v1"
	"github.com/ladrost/princesspink/libs/proto/grpcutil"
	"github.com/ladrost/princesspink/libs/uuid"
	svccfg "github.com/ladrost/princesspink/services/attr-weight/internal/config"
	"github.com/ladrost/princesspink/services/attr-weight/internal/domain"
	"github.com/ladrost/princesspink/services/attr-weight/internal/service"
)

func startTestServer(t *testing.T) (attributev1.AttributeCalculatorServiceClient, healthpb.HealthClient) {
	t.Helper()

	calc, err := service.NewCalculator("0.1.0", nil, nil)
	if err != nil {
		t.Fatalf("NewCalculator: %v", err)
	}

	cfg := svccfg.Config{
		Service: sharedcfg.ServiceInfo{
			Name:        "attr-weight",
			Namespace:   "character-sheet",
			Environment: sharedcfg.EnvironmentLocal,
		},
		Server: sharedcfg.ServerConfig{
			Host:            "127.0.0.1",
			GRPCPort:        0,
			ShutdownTimeout: 2 * time.Second,
		},
	}

	srv, err := NewGRPCServer(cfg, sharedcfg.NewBuildInfo("0.1.0", "test", "2026-12-31T00:00:00Z"), calc, nil, nil)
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
		t.Fatalf("Health.Check status = %v, want SERVING", healthResp.GetStatus())
	}

	charID := &commonv1.Uuid{Value: uuid.MustNew().String()}
	viewerID := &commonv1.Uuid{Value: uuid.MustNew().String()}
	groupID := &commonv1.Uuid{Value: uuid.MustNew().String()}
	corrID := &commonv1.Uuid{Value: uuid.MustNew().String()}
	gmID := uuid.MustNew().String()
	adjID := uuid.MustNew().String()
	pregID := &commonv1.Uuid{Value: uuid.MustNew().String()}
	pregStart := time.Date(2025, time.January, 1, 0, 0, 0, 0, time.UTC)
	simTime := pregStart.AddDate(0, 0, 168) // 24 weeks gestation
	adjTime := time.Date(2024, time.October, 1, 0, 0, 0, 0, time.UTC)

	// 1. Clinically recognized reappearance pregnancy + historical LIVE_PRIMARY GM weight adjustment
	//    + upstream attr-biological-age and attr-height dependencies.
	resp, err := client.Calculate(t.Context(), &attributev1.CalculateRequest{
		CharacterId:   charID,
		ViewerUserId:  viewerID,
		GroupId:       groupID,
		CorrelationId: corrID,
		SimTick: &commonv1.SimTick{
			GroupId:    groupID,
			TickNumber: 90,
			SimTime:    timestamppb.New(simTime),
		},
		DiscoveryMode:     characterv1.DiscoveryMode_DISCOVERY_MODE_REALISTIC_FOG,
		IsImmutableReplay: true,
		ContextSnapshot: &characterv1.CharacterStateSnapshot{
			Identity: &characterv1.CharacterIdentity{
				CharacterId:          charID,
				Gender:               characterv1.Gender_GENDER_FEMALE,
				LifecycleState:       characterv1.LifecycleState_LIFECYCLE_STATE_ALIVE,
				LifeSimulationStatus: characterv1.LifeSimulationStatus_LIFE_SIMULATION_STATUS_COMPLETED,
				DateOfBirth:          &commonv1.SimDate{Year: 1995, Month: 6, Day: 18},
			},
			SimulationMode:                characterv1.SimulationMode_SIMULATION_MODE_REPLAY_IMMUTABLE,
			IsImmutableReplay:             true,
			ActiveReappearancePregnancyId: pregID,
			Anthropometrics: &characterv1.AnthropometricState{
				WeightKg:     new(float32(68.5)),
				UpdatedAtSim: timestamppb.New(simTime),
			},
			ActivePregnancy: &characterv1.PregnancyRecord{
				PregnancyId:             pregID,
				StartedAtSim:            timestamppb.New(pregStart),
				Outcome:                 characterv1.PregnancyOutcome_PREGNANCY_OUTCOME_ONGOING,
				IsClinicallyRecognized:  true,
				IsReappearancePregnancy: true,
			},
		},
		DependencyValues: []*attributev1.DependencyAttributeValue{
			{
				AttributeKey: "attr-biological-age",
				Value:        "30 years",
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
				AttributeKey: "attr-height",
				Value:        "165.0",
				Unit:         "cm",
				StructuredData: mustStruct(t, map[string]any{
					"height_cm": 165.0,
				}),
			},
			{
				AttributeKey: "weight-adjustment",
				Value:        "62.0",
				Unit:         "kg",
				StructuredData: mustStruct(t, map[string]any{
					"adjustment_id":          adjID,
					"group_id":               groupID.GetValue(),
					"adjusted_by_gm_id":      gmID,
					"previous_weight_kg":     60.0,
					"new_weight_kg":          62.0,
					"adjusted_at_sim":        adjTime.Format(time.RFC3339),
					"reason":                 "Autumn harvest conditioning",
					"origin_simulation_mode": "LIVE_PRIMARY",
					"adjustment_count":       float64(1),
				}),
			},
		},
	})
	if err != nil {
		t.Fatalf("Calculate(gestational+provenance): %v", err)
	}
	if resp.GetAttributeKey() != domain.AttributeKey || resp.GetDisplayName() != domain.DisplayName {
		t.Fatalf("unexpected key/name: %q / %q", resp.GetAttributeKey(), resp.GetDisplayName())
	}
	if !resp.GetApplicable() || resp.GetValue() != "68.5" || resp.GetUnit() != domain.UnitKG || resp.GetFogFiltered() {
		t.Fatalf("unexpected scalar: applicable=%v value=%q unit=%q fog=%v",
			resp.GetApplicable(), resp.GetValue(), resp.GetUnit(), resp.GetFogFiltered())
	}
	fields := resp.GetStructuredPayload().GetFields()
	if fields["weight_phase"].GetStringValue() != string(domain.WeightPhaseGestationalGain) {
		t.Errorf("weight_phase = %q, want GESTATIONAL_GAIN", fields["weight_phase"].GetStringValue())
	}
	if fields["weight_lock_state"].GetStringValue() != string(domain.LockStateReplayImmutablePregnancyMutable) {
		t.Errorf("weight_lock_state = %q, want REPLAY_IMMUTABLE_PREGNANCY_MUTABLE", fields["weight_lock_state"].GetStringValue())
	}
	if fields["manual_weight_adjustment_allowed"].GetBoolValue() || !fields["reappearance_pregnancy_write_window_open"].GetBoolValue() {
		t.Errorf("unexpected lock booleans in payload: %v", fields)
	}
	gestMap := fields["gestational_context"].GetStructValue().GetFields()
	if gestMap["trimester"].GetNumberValue() != 2 || gestMap["gestational_delta_kg"].GetNumberValue() <= 4.0 {
		t.Errorf("unexpected gestational_context: %v", gestMap)
	}
	adjMap := fields["weight_adjustment_provenance"].GetStructValue().GetFields()
	if adjMap["delta_kg"].GetNumberValue() != 2.0 || !adjMap["locked_by_replay_immutable"].GetBoolValue() || !adjMap["superseded_by_later_tick"].GetBoolValue() {
		t.Errorf("unexpected weight_adjustment_provenance: %v", adjMap)
	}

	// 2. Unconfirmed pregnancy under REALISTIC_FOG omits gestational_context and sets fog_filtered=true.
	fogResp, err := client.Calculate(t.Context(), &attributev1.CalculateRequest{
		CharacterId:   charID,
		SimTick:       &commonv1.SimTick{SimTime: timestamppb.New(pregStart.AddDate(0, 0, 35))},
		DiscoveryMode: characterv1.DiscoveryMode_DISCOVERY_MODE_REALISTIC_FOG,
		ContextSnapshot: &characterv1.CharacterStateSnapshot{
			Identity: &characterv1.CharacterIdentity{
				CharacterId:    charID,
				Gender:         characterv1.Gender_GENDER_FEMALE,
				LifecycleState: characterv1.LifecycleState_LIFECYCLE_STATE_ALIVE,
				DateOfBirth:    &commonv1.SimDate{Year: 1995, Month: 6, Day: 18},
			},
			Anthropometrics: &characterv1.AnthropometricState{
				WeightKg: new(float32(61.0)),
			},
			ActivePregnancy: &characterv1.PregnancyRecord{
				PregnancyId:            pregID,
				StartedAtSim:           timestamppb.New(pregStart),
				Outcome:                characterv1.PregnancyOutcome_PREGNANCY_OUTCOME_ONGOING,
				IsClinicallyRecognized: false,
			},
		},
	})
	if err != nil {
		t.Fatalf("Calculate(fog unconfirmed): %v", err)
	}
	if !fogResp.GetFogFiltered() || fogResp.GetValue() != "61.0" {
		t.Fatalf("expected fog_filtered=true and scale value 61.0, got fog=%v val=%q", fogResp.GetFogFiltered(), fogResp.GetValue())
	}
	fogFields := fogResp.GetStructuredPayload().GetFields()
	if _, hasGest := fogFields["gestational_context"]; hasGest {
		t.Fatalf("gestational_context leaked under REALISTIC_FOG")
	}
	if fogFields["weight_phase"].GetStringValue() != string(domain.WeightPhaseAdultBaseline) {
		t.Errorf("weight_phase leaked under REALISTIC_FOG: %q", fogFields["weight_phase"].GetStringValue())
	}

	// 3. Pre-birth CONCEIVED character returns applicable=false, value="N/A", empty unit.
	preResp, err := client.Calculate(t.Context(), &attributev1.CalculateRequest{
		CharacterId:   charID,
		SimTick:       &commonv1.SimTick{SimTime: timestamppb.New(time.Date(2025, time.April, 1, 0, 0, 0, 0, time.UTC))},
		DiscoveryMode: characterv1.DiscoveryMode_DISCOVERY_MODE_REALISTIC_FOG,
		ContextSnapshot: &characterv1.CharacterStateSnapshot{
			Identity: &characterv1.CharacterIdentity{
				CharacterId:    charID,
				Gender:         characterv1.Gender_GENDER_MALE,
				LifecycleState: characterv1.LifecycleState_LIFECYCLE_STATE_CONCEIVED,
				ConceivedAtSim: timestamppb.New(time.Date(2025, time.March, 15, 0, 0, 0, 0, time.UTC)),
			},
		},
	})
	if err != nil {
		t.Fatalf("Calculate(prenatal): %v", err)
	}
	if preResp.GetApplicable() || preResp.GetValue() != "N/A" || preResp.GetUnit() != "" || !preResp.GetFogFiltered() {
		t.Fatalf("unexpected prenatal response: applicable=%v value=%q unit=%q fog=%v",
			preResp.GetApplicable(), preResp.GetValue(), preResp.GetUnit(), preResp.GetFogFiltered())
	}
}

func TestGRPCValidationAndErrorMapping(t *testing.T) {
	t.Parallel()

	client, _ := startTestServer(t)
	charID := &commonv1.Uuid{Value: uuid.MustNew().String()}
	simTick := &commonv1.SimTick{SimTime: timestamppb.New(time.Date(2025, time.January, 1, 0, 0, 0, 0, time.UTC))}
	validSnap := &characterv1.CharacterStateSnapshot{
		Identity: &characterv1.CharacterIdentity{
			CharacterId:    charID,
			Gender:         characterv1.Gender_GENDER_FEMALE,
			LifecycleState: characterv1.LifecycleState_LIFECYCLE_STATE_ALIVE,
			DateOfBirth:    &commonv1.SimDate{Year: 2000, Month: 1, Day: 1},
		},
	}

	badReqs := []struct {
		name string
		req  *attributev1.CalculateRequest
	}{
		{
			name: "missing character_id",
			req:  &attributev1.CalculateRequest{SimTick: simTick, ContextSnapshot: validSnap},
		},
		{
			name: "mismatched identity character_id",
			req: &attributev1.CalculateRequest{
				CharacterId: &commonv1.Uuid{Value: uuid.MustNew().String()},
				SimTick:     simTick,
				ContextSnapshot: &characterv1.CharacterStateSnapshot{
					Identity: &characterv1.CharacterIdentity{
						CharacterId:    charID,
						Gender:         characterv1.Gender_GENDER_FEMALE,
						LifecycleState: characterv1.LifecycleState_LIFECYCLE_STATE_ALIVE,
						DateOfBirth:    &commonv1.SimDate{Year: 2000, Month: 1, Day: 1},
					},
				},
			},
		},
		{
			name: "duplicate weight-adjustment dependency",
			req: &attributev1.CalculateRequest{
				CharacterId:     charID,
				SimTick:         simTick,
				ContextSnapshot: validSnap,
				DependencyValues: []*attributev1.DependencyAttributeValue{
					{
						AttributeKey: "weight-adjustment",
						StructuredData: mustStruct(t, map[string]any{
							"previous_weight_kg": 60.0,
							"new_weight_kg":      62.0,
							"adjusted_at_sim":    "2024-06-01T00:00:00Z",
						}),
					},
					{
						AttributeKey: "weight-adjustment",
						StructuredData: mustStruct(t, map[string]any{
							"previous_weight_kg": 62.0,
							"new_weight_kg":      63.0,
							"adjusted_at_sim":    "2024-07-01T00:00:00Z",
						}),
					},
				},
			},
		},
		{
			name: "invalid weight-adjustment timestamp",
			req: &attributev1.CalculateRequest{
				CharacterId:     charID,
				SimTick:         simTick,
				ContextSnapshot: validSnap,
				DependencyValues: []*attributev1.DependencyAttributeValue{
					{
						AttributeKey: "weight-adjustment",
						StructuredData: mustStruct(t, map[string]any{
							"previous_weight_kg": 60.0,
							"new_weight_kg":      62.0,
							"adjusted_at_sim":    "not-a-timestamp",
						}),
					},
				},
			},
		},
		{
			name: "invalid weight-adjustment adjustment_id UUID",
			req: &attributev1.CalculateRequest{
				CharacterId:     charID,
				SimTick:         simTick,
				ContextSnapshot: validSnap,
				DependencyValues: []*attributev1.DependencyAttributeValue{
					{
						AttributeKey: "weight-adjustment",
						StructuredData: mustStruct(t, map[string]any{
							"adjustment_id":      "not-a-uuid",
							"previous_weight_kg": 60.0,
							"new_weight_kg":      62.0,
							"adjusted_at_sim":    "2024-06-01T00:00:00Z",
						}),
					},
				},
			},
		},
		{
			name: "unsupported gender",
			req: &attributev1.CalculateRequest{
				CharacterId: charID,
				SimTick:     simTick,
				ContextSnapshot: &characterv1.CharacterStateSnapshot{
					Identity: &characterv1.CharacterIdentity{
						CharacterId:    charID,
						Gender:         characterv1.Gender_GENDER_UNSPECIFIED,
						LifecycleState: characterv1.LifecycleState_LIFECYCLE_STATE_ALIVE,
						DateOfBirth:    &commonv1.SimDate{Year: 2000, Month: 1, Day: 1},
					},
				},
			},
		},
	}

	for _, tc := range badReqs {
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
		t.Fatalf("mapDomainError(unknown) want codes.Internal")
	}
}
