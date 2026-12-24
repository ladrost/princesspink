// SPDX-License-Identifier: BSD-3-Clause

package transport

import (
	"context"
	"errors"
	"net"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	sharedcfg "github.com/ladrost/princesspink/libs/config"
	attributev1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/attribute/v1"
	characterv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/character/v1"
	commonv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/common/v1"
	"github.com/ladrost/princesspink/libs/proto/grpcutil"
	"github.com/ladrost/princesspink/libs/uuid"
	svccfg "github.com/ladrost/princesspink/services/attr-biological-age/internal/config"
	"github.com/ladrost/princesspink/services/attr-biological-age/internal/domain"
	"github.com/ladrost/princesspink/services/attr-biological-age/internal/service"
)

func startTestServer(t *testing.T) (attributev1.AttributeCalculatorServiceClient, healthpb.HealthClient) {
	t.Helper()

	calc, err := service.NewCalculator("0.1.0", nil, nil)
	if err != nil {
		t.Fatalf("NewCalculator: %v", err)
	}

	cfg := svccfg.Config{
		Service: sharedcfg.ServiceInfo{
			Name:        "attr-biological-age",
			Namespace:   "character-sheet",
			Environment: sharedcfg.EnvironmentLocal,
		},
		Server: sharedcfg.ServerConfig{
			Host:            "127.0.0.1",
			GRPCPort:        0,
			ShutdownTimeout: 2 * time.Second,
		},
	}

	srv, err := NewGRPCServer(cfg, sharedcfg.NewBuildInfo("0.1.0", "test", "2026-12-24T00:00:00Z"), calc, nil, nil)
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

	tests := []struct {
		name           string
		req            *attributev1.CalculateRequest
		wantValue      string
		wantStage      string
		wantStageEnum  attributev1.DevelopmentalStage
		wantAdultElig  bool
		wantApplicable bool
		wantFog        bool
		forbidDate     string
	}{
		{
			name: "exact 18th birthday adult eligible",
			req: &attributev1.CalculateRequest{
				CharacterId:   charID,
				SimTick:       &commonv1.SimTick{GroupId: groupID, TickNumber: 42, SimTime: timestamppb.New(time.Date(2018, time.June, 15, 0, 0, 0, 0, time.UTC))},
				ViewerUserId:  viewerID,
				GroupId:       groupID,
				DiscoveryMode: characterv1.DiscoveryMode_DISCOVERY_MODE_REALISTIC_FOG,
				CorrelationId: corrID,
				ContextSnapshot: &characterv1.CharacterStateSnapshot{
					Identity: &characterv1.CharacterIdentity{
						CharacterId:    charID,
						LifecycleState: characterv1.LifecycleState_LIFECYCLE_STATE_ALIVE,
						DateOfBirth:    &commonv1.SimDate{Year: 2000, Month: 6, Day: 15},
					},
				},
			},
			wantValue:      "18 years, 0 months, 0 days",
			wantStage:      "ADULT",
			wantStageEnum:  attributev1.DevelopmentalStage_DEVELOPMENTAL_STAGE_ADULT,
			wantAdultElig:  true,
			wantApplicable: true,
		},
		{
			name: "leap-day birth on 2018-02-28 remains ADOLESCENT ineligible",
			req: &attributev1.CalculateRequest{
				CharacterId: charID,
				SimTick:     &commonv1.SimTick{TickNumber: 99, SimTime: timestamppb.New(time.Date(2018, time.February, 28, 23, 59, 59, 0, time.UTC))},
				ContextSnapshot: &characterv1.CharacterStateSnapshot{
					Identity: &characterv1.CharacterIdentity{
						CharacterId:    charID,
						LifecycleState: characterv1.LifecycleState_LIFECYCLE_STATE_ALIVE,
						DateOfBirth:    &commonv1.SimDate{Year: 2000, Month: 2, Day: 29},
					},
				},
			},
			wantValue:      "17 years, 11 months, 30 days",
			wantStage:      "ADOLESCENT",
			wantStageEnum:  attributev1.DevelopmentalStage_DEVELOPMENTAL_STAGE_ADOLESCENT,
			wantAdultElig:  false,
			wantApplicable: true,
		},
		{
			name: "prenatal loss without date_of_birth",
			req: &attributev1.CalculateRequest{
				CharacterId:   charID,
				SimTick:       &commonv1.SimTick{TickNumber: 120, SimTime: timestamppb.New(time.Date(2026, time.May, 1, 0, 0, 0, 0, time.UTC))},
				DiscoveryMode: characterv1.DiscoveryMode_DISCOVERY_MODE_CLINICAL_TRANSPARENT,
				ContextSnapshot: &characterv1.CharacterStateSnapshot{
					Identity: &characterv1.CharacterIdentity{
						CharacterId:    charID,
						LifecycleState: characterv1.LifecycleState_LIFECYCLE_STATE_DECEASED,
						ConceivedAtSim: timestamppb.New(time.Date(2025, time.March, 1, 0, 0, 0, 0, time.UTC)),
						DateOfDeath:    &commonv1.SimDate{Year: 2025, Month: 4, Day: 10},
					},
				},
			},
			wantValue:      "Prenatal Loss",
			wantStage:      "PRENATAL",
			wantStageEnum:  attributev1.DevelopmentalStage_DEVELOPMENTAL_STAGE_PRENATAL,
			wantAdultElig:  false,
			wantApplicable: true,
		},
		{
			name: "deceased character caps age at death and blocks adult simulation eligibility",
			req: &attributev1.CalculateRequest{
				CharacterId: charID,
				SimTick:     &commonv1.SimTick{TickNumber: 500, SimTime: timestamppb.New(time.Date(2080, time.January, 1, 0, 0, 0, 0, time.UTC))},
				ContextSnapshot: &characterv1.CharacterStateSnapshot{
					Identity: &characterv1.CharacterIdentity{
						CharacterId:    charID,
						LifecycleState: characterv1.LifecycleState_LIFECYCLE_STATE_DECEASED,
						DateOfBirth:    &commonv1.SimDate{Year: 1960, Month: 1, Day: 1},
						DateOfDeath:    &commonv1.SimDate{Year: 2010, Month: 6, Day: 15},
					},
				},
			},
			wantValue:      "50 years, 5 months, 14 days",
			wantStage:      "ADULT",
			wantStageEnum:  attributev1.DevelopmentalStage_DEVELOPMENTAL_STAGE_ADULT,
			wantAdultElig:  false,
			wantApplicable: true,
		},
		{
			name: "replay character with future date_of_death does not leak mortality",
			req: &attributev1.CalculateRequest{
				CharacterId:       charID,
				SimTick:           &commonv1.SimTick{TickNumber: 200, SimTime: timestamppb.New(time.Date(2020, time.June, 10, 0, 0, 0, 0, time.UTC))},
				IsImmutableReplay: true,
				ContextSnapshot: &characterv1.CharacterStateSnapshot{
					DiscoveryMode: characterv1.DiscoveryMode_DISCOVERY_MODE_REALISTIC_FOG,
					Identity: &characterv1.CharacterIdentity{
						CharacterId:    charID,
						LifecycleState: characterv1.LifecycleState_LIFECYCLE_STATE_DECEASED,
						DateOfBirth:    &commonv1.SimDate{Year: 1990, Month: 6, Day: 10},
						DateOfDeath:    &commonv1.SimDate{Year: 2075, Month: 8, Day: 3},
					},
				},
			},
			wantValue:      "30 years, 0 months, 0 days",
			wantStage:      "ADULT",
			wantStageEnum:  attributev1.DevelopmentalStage_DEVELOPMENTAL_STAGE_ADULT,
			wantAdultElig:  true,
			wantApplicable: true,
			forbidDate:     "2075-08-03",
		},
		{
			name: "CONCEIVED character under REALISTIC_FOG sets fog_filtered",
			req: &attributev1.CalculateRequest{
				CharacterId: charID,
				SimTick:     &commonv1.SimTick{TickNumber: 10, SimTime: timestamppb.New(time.Date(2025, time.March, 5, 0, 0, 0, 0, time.UTC))},
				ContextSnapshot: &characterv1.CharacterStateSnapshot{
					Identity: &characterv1.CharacterIdentity{
						CharacterId:    charID,
						LifecycleState: characterv1.LifecycleState_LIFECYCLE_STATE_CONCEIVED,
						ConceivedAtSim: timestamppb.New(time.Date(2025, time.March, 1, 0, 0, 0, 0, time.UTC)),
					},
				},
			},
			wantValue:      "Prenatal",
			wantStage:      "PRENATAL",
			wantStageEnum:  attributev1.DevelopmentalStage_DEVELOPMENTAL_STAGE_PRENATAL,
			wantAdultElig:  false,
			wantApplicable: true,
			wantFog:        true,
		},
		{
			name: "elder stage via gRPC maps DEVELOPMENTAL_STAGE_ELDER",
			req: &attributev1.CalculateRequest{
				CharacterId: charID,
				SimTick:     &commonv1.SimTick{TickNumber: 900, SimTime: timestamppb.New(time.Date(2025, time.May, 1, 0, 0, 0, 0, time.UTC))},
				ContextSnapshot: &characterv1.CharacterStateSnapshot{
					Identity: &characterv1.CharacterIdentity{
						LifecycleState: characterv1.LifecycleState_LIFECYCLE_STATE_ALIVE,
						DateOfBirth:    &commonv1.SimDate{Year: 1955, Month: 5, Day: 1},
					},
				},
			},
			wantValue:      "70 years, 0 months, 0 days",
			wantStage:      "ELDER",
			wantStageEnum:  attributev1.DevelopmentalStage_DEVELOPMENTAL_STAGE_ELDER,
			wantAdultElig:  true,
			wantApplicable: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			resp, callErr := client.Calculate(t.Context(), tc.req)
			if callErr != nil {
				t.Fatalf("Calculate() error: %v", callErr)
			}
			if resp.GetAttributeKey() != domain.AttributeKey {
				t.Errorf("attribute_key = %q, want %q", resp.GetAttributeKey(), domain.AttributeKey)
			}
			if resp.GetDisplayName() != domain.DisplayName {
				t.Errorf("display_name = %q, want %q", resp.GetDisplayName(), domain.DisplayName)
			}
			if resp.GetValue() != tc.wantValue {
				t.Errorf("value = %q, want %q", resp.GetValue(), tc.wantValue)
			}
			if resp.GetApplicable() != tc.wantApplicable {
				t.Errorf("applicable = %v, want %v", resp.GetApplicable(), tc.wantApplicable)
			}
			if resp.GetFogFiltered() != tc.wantFog {
				t.Errorf("fog_filtered = %v, want %v", resp.GetFogFiltered(), tc.wantFog)
			}
			if resp.GetSchemaVersion() != domain.SchemaVersion || resp.GetServiceVersion() != "0.1.0" {
				t.Errorf("versions = (%q, %q), want (%q, %q)", resp.GetSchemaVersion(), resp.GetServiceVersion(), domain.SchemaVersion, "0.1.0")
			}
			if resp.GetComputedAtTick().GetTickNumber() != tc.req.GetSimTick().GetTickNumber() {
				t.Errorf("computed_at_tick.tick_number = %d, want %d", resp.GetComputedAtTick().GetTickNumber(), tc.req.GetSimTick().GetTickNumber())
			}

			fields := resp.GetStructuredPayload().AsMap()
			gotStage, ok := fields["developmental_stage"].(string)
			if !ok || gotStage != tc.wantStage {
				t.Errorf("structured_payload.developmental_stage = %v (%T), want %q", fields["developmental_stage"], fields["developmental_stage"], tc.wantStage)
			}
			gotEnum, ok := fields["developmental_stage_enum"].(float64)
			if !ok || int32(gotEnum) != int32(tc.wantStageEnum) {
				t.Errorf("structured_payload.developmental_stage_enum = %v (%T), want %d", fields["developmental_stage_enum"], fields["developmental_stage_enum"], int32(tc.wantStageEnum))
			}
			gotAdult, ok := fields["adult_simulation_eligible"].(bool)
			if !ok || gotAdult != tc.wantAdultElig {
				t.Errorf("structured_payload.adult_simulation_eligible = %v (%T), want %v", fields["adult_simulation_eligible"], fields["adult_simulation_eligible"], tc.wantAdultElig)
			}
			if tc.forbidDate != "" {
				if _, hasDOD := fields["date_of_death"]; hasDOD {
					t.Errorf("future date_of_death leaked into structured_payload: %v", fields["date_of_death"])
				}
				if strings.Contains(resp.GetValue()+resp.GetSummaryLine()+resp.GetConfidenceOrRange(), tc.forbidDate) {
					t.Errorf("future date %q leaked into response text", tc.forbidDate)
				}
			}
		})
	}
}

func TestGRPCValidationAndErrorMapping(t *testing.T) {
	t.Parallel()

	client, _ := startTestServer(t)

	validID := &commonv1.Uuid{Value: uuid.MustNew().String()}
	otherID := &commonv1.Uuid{Value: uuid.MustNew().String()}
	validTick := &commonv1.SimTick{SimTime: timestamppb.New(time.Date(2025, time.June, 1, 0, 0, 0, 0, time.UTC))}
	validSnap := &characterv1.CharacterStateSnapshot{
		Identity: &characterv1.CharacterIdentity{
			CharacterId:    validID,
			LifecycleState: characterv1.LifecycleState_LIFECYCLE_STATE_ALIVE,
			DateOfBirth:    &commonv1.SimDate{Year: 2000, Month: 1, Day: 1},
		},
	}

	badRequests := []struct {
		name string
		req  *attributev1.CalculateRequest
	}{
		{name: "missing character_id", req: &attributev1.CalculateRequest{SimTick: validTick, ContextSnapshot: validSnap}},
		{name: "invalid character_id", req: &attributev1.CalculateRequest{CharacterId: &commonv1.Uuid{Value: "not-a-uuid"}, SimTick: validTick, ContextSnapshot: validSnap}},
		{name: "nil character_id UUID", req: &attributev1.CalculateRequest{CharacterId: &commonv1.Uuid{Value: "00000000-0000-0000-0000-000000000000"}, SimTick: validTick, ContextSnapshot: validSnap}},
		{name: "missing sim_tick", req: &attributev1.CalculateRequest{CharacterId: validID, ContextSnapshot: validSnap}},
		{name: "invalid sim_tick group_id", req: &attributev1.CalculateRequest{CharacterId: validID, SimTick: &commonv1.SimTick{GroupId: &commonv1.Uuid{Value: "bad"}, SimTime: validTick.GetSimTime()}, ContextSnapshot: validSnap}},
		{name: "invalid viewer_user_id", req: &attributev1.CalculateRequest{CharacterId: validID, SimTick: validTick, ViewerUserId: &commonv1.Uuid{Value: "bad"}, ContextSnapshot: validSnap}},
		{name: "invalid group_id", req: &attributev1.CalculateRequest{CharacterId: validID, SimTick: validTick, GroupId: &commonv1.Uuid{Value: "bad"}, ContextSnapshot: validSnap}},
		{name: "invalid correlation_id", req: &attributev1.CalculateRequest{CharacterId: validID, SimTick: validTick, CorrelationId: &commonv1.Uuid{Value: "bad"}, ContextSnapshot: validSnap}},
		{name: "missing context_snapshot", req: &attributev1.CalculateRequest{CharacterId: validID, SimTick: validTick}},
		{name: "mismatched snapshot character_id", req: &attributev1.CalculateRequest{
			CharacterId: validID,
			SimTick:     validTick,
			ContextSnapshot: &characterv1.CharacterStateSnapshot{
				Identity: &characterv1.CharacterIdentity{
					CharacterId:    otherID,
					LifecycleState: characterv1.LifecycleState_LIFECYCLE_STATE_ALIVE,
					DateOfBirth:    &commonv1.SimDate{Year: 2000, Month: 1, Day: 1},
				},
			},
		}},
		{name: "unspecified lifecycle_state", req: &attributev1.CalculateRequest{
			CharacterId: validID,
			SimTick:     validTick,
			ContextSnapshot: &characterv1.CharacterStateSnapshot{
				Identity: &characterv1.CharacterIdentity{
					CharacterId:    validID,
					LifecycleState: characterv1.LifecycleState_LIFECYCLE_STATE_UNSPECIFIED,
				},
			},
		}},
		{name: "invalid calendar date_of_birth", req: &attributev1.CalculateRequest{
			CharacterId: validID,
			SimTick:     validTick,
			ContextSnapshot: &characterv1.CharacterStateSnapshot{
				Identity: &characterv1.CharacterIdentity{
					CharacterId:    validID,
					LifecycleState: characterv1.LifecycleState_LIFECYCLE_STATE_ALIVE,
					DateOfBirth:    &commonv1.SimDate{Year: 2023, Month: 2, Day: 29},
				},
			},
		}},
	}

	for _, tc := range badRequests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			_, err := client.Calculate(t.Context(), tc.req)
			if status.Code(err) != codes.InvalidArgument {
				t.Fatalf("Calculate(%s) status = %v (err=%v), want InvalidArgument", tc.name, status.Code(err), err)
			}
		})
	}

	if _, err := NewGRPCServer(svccfg.Config{}, sharedcfg.BuildInfo{}, nil, nil, nil); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("NewGRPCServer(nil calc) err = %v, want ErrInvalidArgument", err)
	}
	if err := mapDomainError(nil); err != nil {
		t.Fatalf("mapDomainError(nil) = %v, want nil", err)
	}
	if st := status.Code(mapDomainError(errors.New("unexpected"))); st != codes.Internal {
		t.Fatalf("mapDomainError(unknown) code = %v, want Internal", st)
	}
}
