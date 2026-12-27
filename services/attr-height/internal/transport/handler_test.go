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
	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	sharedcfg "github.com/ladrost/princesspink/libs/config"
	attributev1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/attribute/v1"
	characterv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/character/v1"
	commonv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/common/v1"
	"github.com/ladrost/princesspink/libs/proto/grpcutil"
	"github.com/ladrost/princesspink/libs/uuid"
	svccfg "github.com/ladrost/princesspink/services/attr-height/internal/config"
	"github.com/ladrost/princesspink/services/attr-height/internal/domain"
	"github.com/ladrost/princesspink/services/attr-height/internal/service"
)

func startTestServer(t *testing.T) (attributev1.AttributeCalculatorServiceClient, healthpb.HealthClient) {
	t.Helper()

	calc, err := service.NewCalculator("0.1.0", nil, nil)
	if err != nil {
		t.Fatalf("NewCalculator: %v", err)
	}

	cfg := svccfg.Config{
		Service: sharedcfg.ServiceInfo{
			Name:        "attr-height",
			Namespace:   "character-sheet",
			Environment: sharedcfg.EnvironmentLocal,
		},
		Server: sharedcfg.ServerConfig{
			Host:            "127.0.0.1",
			GRPCPort:        0,
			ShutdownTimeout: 2 * time.Second,
		},
	}

	srv, err := NewGRPCServer(cfg, sharedcfg.NewBuildInfo("0.1.0", "test", "2026-12-27T00:00:00Z"), calc, nil, nil)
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
	simTime := time.Date(2025, time.July, 2, 0, 0, 0, 0, time.UTC)

	// Adolescent male during pubertal growth spurt with attr-biological-age dependency,
	// canonical ledger height, and CLINICAL_TRANSPARENT mode.
	recordedH := float32(166.2)
	resp, err := client.Calculate(t.Context(), &attributev1.CalculateRequest{
		CharacterId:   charID,
		ViewerUserId:  viewerID,
		GroupId:       groupID,
		CorrelationId: corrID,
		SimTick: &commonv1.SimTick{
			GroupId:    groupID,
			TickNumber: 42,
			SimTime:    timestamppb.New(simTime),
		},
		DiscoveryMode:     characterv1.DiscoveryMode_DISCOVERY_MODE_CLINICAL_TRANSPARENT,
		IsImmutableReplay: true,
		ContextSnapshot: &characterv1.CharacterStateSnapshot{
			Identity: &characterv1.CharacterIdentity{
				CharacterId:    charID,
				Gender:         characterv1.Gender_GENDER_MALE,
				LifecycleState: characterv1.LifecycleState_LIFECYCLE_STATE_ALIVE,
				DateOfBirth:    &commonv1.SimDate{Year: 2012, Month: 1, Day: 1},
			},
			Anthropometrics: &characterv1.AnthropometricState{
				HeightCm:     &recordedH,
				UpdatedAtSim: timestamppb.New(simTime),
			},
			GenomeDigest: &characterv1.GenomeSummaryDigest{
				HeightPolygenicScore: 0.75,
			},
		},
		DependencyValues: []*attributev1.DependencyAttributeValue{
			{
				AttributeKey: "attr-blood-type",
				Value:        "O+",
			},
			{
				AttributeKey: "attr-biological-age",
				Value:        "13 years, 6 months, 1 day",
				StructuredData: mustStruct(t, map[string]any{
					"developmental_stage":       "ADOLESCENT",
					"developmental_stage_enum":  float64(attributev1.DevelopmentalStage_DEVELOPMENTAL_STAGE_ADOLESCENT),
					"age_years_decimal":         13.5,
					"is_born":                   true,
					"is_deceased":               false,
					"is_prenatal_loss":          false,
					"effective_lifecycle_state": "ALIVE",
				}),
			},
		},
	})
	if err != nil {
		t.Fatalf("Calculate(adolescent): %v", err)
	}
	if resp.GetAttributeKey() != domain.AttributeKey || resp.GetDisplayName() != domain.DisplayName {
		t.Fatalf("unexpected key/name: %q / %q", resp.GetAttributeKey(), resp.GetDisplayName())
	}
	if !resp.GetApplicable() || resp.GetValue() != "166.2" || resp.GetUnit() != domain.UnitCM {
		t.Fatalf("unexpected response scalar: applicable=%v value=%q unit=%q", resp.GetApplicable(), resp.GetValue(), resp.GetUnit())
	}
	if resp.GetServiceVersion() != "0.1.0" || resp.GetSchemaVersion() != domain.SchemaVersion {
		t.Fatalf("unexpected versions: schema=%q service=%q", resp.GetSchemaVersion(), resp.GetServiceVersion())
	}
	fields := resp.GetStructuredPayload().GetFields()
	if fields["growth_phase"].GetStringValue() != string(domain.GrowthPhaseAdolescentPubertalSpurt) {
		t.Errorf("growth_phase = %q, want ADOLESCENT_PUBERTAL_SPURT", fields["growth_phase"].GetStringValue())
	}
	if fields["age_source"].GetStringValue() != string(domain.AgeSourceDependencyBiologicalAge) {
		t.Errorf("age_source = %q, want DEPENDENCY_BIOLOGICAL_AGE", fields["age_source"].GetStringValue())
	}
	if fields["height_source"].GetStringValue() != string(domain.HeightSourceCanonicalLedger) {
		t.Errorf("height_source = %q, want CANONICAL_LEDGER", fields["height_source"].GetStringValue())
	}
	if !fields["polygenic_score_revealed"].GetBoolValue() || fields["projected_adult_height_cm"].GetNumberValue() < 180.0 {
		t.Errorf("expected clinical polygenic payload revealed, got fields=%v", fields)
	}
	if !fields["is_immutable_replay"].GetBoolValue() {
		t.Errorf("expected is_immutable_replay=true")
	}

	// Prenatal character returns applicable=false, value="N/A", empty unit, no height_cm key.
	preResp, err := client.Calculate(t.Context(), &attributev1.CalculateRequest{
		CharacterId: charID,
		SimTick: &commonv1.SimTick{
			SimTime: timestamppb.New(time.Date(2025, time.April, 1, 0, 0, 0, 0, time.UTC)),
		},
		DiscoveryMode: characterv1.DiscoveryMode_DISCOVERY_MODE_REALISTIC_FOG,
		ContextSnapshot: &characterv1.CharacterStateSnapshot{
			Identity: &characterv1.CharacterIdentity{
				CharacterId:    charID,
				Gender:         characterv1.Gender_GENDER_FEMALE,
				LifecycleState: characterv1.LifecycleState_LIFECYCLE_STATE_CONCEIVED,
				ConceivedAtSim: timestamppb.New(time.Date(2025, time.March, 15, 0, 0, 0, 0, time.UTC)),
			},
		},
	})
	if err != nil {
		t.Fatalf("Calculate(prenatal): %v", err)
	}
	if preResp.GetApplicable() || preResp.GetValue() != "N/A" || preResp.GetUnit() != "" || !preResp.GetFogFiltered() {
		t.Fatalf("unexpected prenatal response: applicable=%v val=%q unit=%q fog=%v",
			preResp.GetApplicable(), preResp.GetValue(), preResp.GetUnit(), preResp.GetFogFiltered())
	}
	if _, hasHeight := preResp.GetStructuredPayload().GetFields()["height_cm"]; hasHeight {
		t.Fatalf("prenatal structured_payload must not expose height_cm")
	}

	// REALISTIC_FOG omits raw polygenic score fields on born characters.
	fogResp, err := client.Calculate(t.Context(), &attributev1.CalculateRequest{
		CharacterId: charID,
		SimTick: &commonv1.SimTick{
			SimTime: timestamppb.New(simTime),
		},
		DiscoveryMode: characterv1.DiscoveryMode_DISCOVERY_MODE_REALISTIC_FOG,
		ContextSnapshot: &characterv1.CharacterStateSnapshot{
			Identity: &characterv1.CharacterIdentity{
				CharacterId:    charID,
				Gender:         characterv1.Gender_GENDER_FEMALE,
				LifecycleState: characterv1.LifecycleState_LIFECYCLE_STATE_ALIVE,
				DateOfBirth:    &commonv1.SimDate{Year: 1995, Month: 1, Day: 1},
			},
			GenomeDigest: &characterv1.GenomeSummaryDigest{
				HeightPolygenicScore: 1.5,
			},
		},
	})
	if err != nil {
		t.Fatalf("Calculate(REALISTIC_FOG): %v", err)
	}
	fogFields := fogResp.GetStructuredPayload().GetFields()
	if !fogResp.GetFogFiltered() || fogFields["polygenic_score_revealed"].GetBoolValue() {
		t.Fatalf("expected fog filtering on polygenic score, got fog=%v revealed=%v",
			fogResp.GetFogFiltered(), fogFields["polygenic_score_revealed"].GetBoolValue())
	}
	if _, leaked := fogFields["height_polygenic_score"]; leaked {
		t.Fatalf("height_polygenic_score leaked under REALISTIC_FOG")
	}
}

func TestGRPCValidationAndErrorMapping(t *testing.T) {
	t.Parallel()

	client, _ := startTestServer(t)
	validChar := &commonv1.Uuid{Value: uuid.MustNew().String()}
	otherChar := &commonv1.Uuid{Value: uuid.MustNew().String()}
	validTick := &commonv1.SimTick{SimTime: timestamppb.New(time.Date(2025, time.June, 1, 0, 0, 0, 0, time.UTC))}
	validSnap := &characterv1.CharacterStateSnapshot{
		Identity: &characterv1.CharacterIdentity{
			CharacterId:    validChar,
			Gender:         characterv1.Gender_GENDER_MALE,
			LifecycleState: characterv1.LifecycleState_LIFECYCLE_STATE_ALIVE,
			DateOfBirth:    &commonv1.SimDate{Year: 1995, Month: 6, Day: 1},
		},
	}

	invalidReqs := []struct {
		name string
		req  *attributev1.CalculateRequest
	}{
		{
			name: "missing character_id",
			req:  &attributev1.CalculateRequest{SimTick: validTick, ContextSnapshot: validSnap},
		},
		{
			name: "malformed character_id",
			req:  &attributev1.CalculateRequest{CharacterId: &commonv1.Uuid{Value: "bad"}, SimTick: validTick, ContextSnapshot: validSnap},
		},
		{
			name: "missing sim_tick",
			req:  &attributev1.CalculateRequest{CharacterId: validChar, ContextSnapshot: validSnap},
		},
		{
			name: "missing snapshot identity",
			req:  &attributev1.CalculateRequest{CharacterId: validChar, SimTick: validTick},
		},
		{
			name: "mismatched snapshot character_id",
			req: &attributev1.CalculateRequest{
				CharacterId: validChar,
				SimTick:     validTick,
				ContextSnapshot: &characterv1.CharacterStateSnapshot{
					Identity: &characterv1.CharacterIdentity{
						CharacterId:    otherChar,
						Gender:         characterv1.Gender_GENDER_MALE,
						LifecycleState: characterv1.LifecycleState_LIFECYCLE_STATE_ALIVE,
						DateOfBirth:    &commonv1.SimDate{Year: 1995, Month: 6, Day: 1},
					},
				},
			},
		},
		{
			name: "unspecified gender",
			req: &attributev1.CalculateRequest{
				CharacterId: validChar,
				SimTick:     validTick,
				ContextSnapshot: &characterv1.CharacterStateSnapshot{
					Identity: &characterv1.CharacterIdentity{
						CharacterId:    validChar,
						Gender:         characterv1.Gender_GENDER_UNSPECIFIED,
						LifecycleState: characterv1.LifecycleState_LIFECYCLE_STATE_ALIVE,
						DateOfBirth:    &commonv1.SimDate{Year: 1995, Month: 6, Day: 1},
					},
				},
			},
		},
		{
			name: "duplicate attr-biological-age dependency",
			req: &attributev1.CalculateRequest{
				CharacterId:     validChar,
				SimTick:         validTick,
				ContextSnapshot: validSnap,
				DependencyValues: []*attributev1.DependencyAttributeValue{
					{AttributeKey: "attr-biological-age"},
					{AttributeKey: "attr-biological-age"},
				},
			},
		},
		{
			name: "disagreeing stage string and enum in dependency",
			req: &attributev1.CalculateRequest{
				CharacterId:     validChar,
				SimTick:         validTick,
				ContextSnapshot: validSnap,
				DependencyValues: []*attributev1.DependencyAttributeValue{
					{
						AttributeKey: "attr-biological-age",
						StructuredData: mustStruct(t, map[string]any{
							"developmental_stage":      "ADULT",
							"developmental_stage_enum": float64(attributev1.DevelopmentalStage_DEVELOPMENTAL_STAGE_ELDER),
						}),
					},
				},
			},
		},
		{
			name: "wrong type in dependency is_born",
			req: &attributev1.CalculateRequest{
				CharacterId:     validChar,
				SimTick:         validTick,
				ContextSnapshot: validSnap,
				DependencyValues: []*attributev1.DependencyAttributeValue{
					{
						AttributeKey:   "attr-biological-age",
						StructuredData: mustStruct(t, map[string]any{"is_born": "yes"}),
					},
				},
			},
		},
		{
			name: "invalid optional viewer_user_id",
			req: &attributev1.CalculateRequest{
				CharacterId:     validChar,
				ViewerUserId:    &commonv1.Uuid{Value: "not-a-uuid"},
				SimTick:         validTick,
				ContextSnapshot: validSnap,
			},
		},
	}

	for _, tc := range invalidReqs {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			_, err := client.Calculate(t.Context(), tc.req)
			if status.Code(err) != codes.InvalidArgument {
				t.Fatalf("Calculate(%s) code = %v (err=%v), want InvalidArgument", tc.name, status.Code(err), err)
			}
		})
	}

	// Unit tests for helper error branches and NewGRPCServer nil calculator guard.
	if _, err := NewGRPCServer(svccfg.Config{}, sharedcfg.NewBuildInfo("0.1.0", "c", "d"), nil, nil, nil); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("NewGRPCServer(nil calc) err = %v, want ErrInvalidArgument", err)
	}
	if _, err := parseCalculateRequest(nil); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("parseCalculateRequest(nil) err = %v, want ErrInvalidArgument", err)
	}
	internalErr := mapDomainError(errors.New("unexpected failure"))
	if status.Code(internalErr) != codes.Internal || strings.Contains(internalErr.Error(), "unexpected failure") {
		t.Fatalf("mapDomainError(internal) = %v, want sanitized Internal", internalErr)
	}
	if mapDomainError(nil) != nil {
		t.Fatalf("mapDomainError(nil) != nil")
	}
}
