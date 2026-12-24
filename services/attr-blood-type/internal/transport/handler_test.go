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
	svccfg "github.com/ladrost/princesspink/services/attr-blood-type/internal/config"
	"github.com/ladrost/princesspink/services/attr-blood-type/internal/domain"
	"github.com/ladrost/princesspink/services/attr-blood-type/internal/service"
)

func startTestServer(t *testing.T) (attributev1.AttributeCalculatorServiceClient, healthpb.HealthClient) {
	t.Helper()

	calc, err := service.NewCalculator("0.1.0", nil, nil)
	if err != nil {
		t.Fatalf("NewCalculator: %v", err)
	}

	cfg := svccfg.Config{
		Service: sharedcfg.ServiceInfo{
			Name:        "attr-blood-type",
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

func TestGRPCBloodTypeAllEightPhenotypesAndDiscoveryModes(t *testing.T) {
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
	tick := &commonv1.SimTick{
		GroupId:    groupID,
		TickNumber: 88,
		SimTime:    timestamppb.New(time.Date(2025, time.July, 1, 0, 0, 0, 0, time.UTC)),
	}

	phenotypes := []struct {
		protoBT    characterv1.BloodType
		wantValue  string
		aboAlleles string
		rhdAlleles string
		wantDigest string
	}{
		{characterv1.BloodType_BLOOD_TYPE_A_POS, "A+", "AO", "Dd", "I^A / i ; D / d"},
		{characterv1.BloodType_BLOOD_TYPE_A_NEG, "A-", "AA", "dd", "I^A / I^A ; d / d"},
		{characterv1.BloodType_BLOOD_TYPE_B_POS, "B+", "BO", "DD", "I^B / i ; D / D"},
		{characterv1.BloodType_BLOOD_TYPE_B_NEG, "B-", "BB", "dd", "I^B / I^B ; d / d"},
		{characterv1.BloodType_BLOOD_TYPE_AB_POS, "AB+", "AB", "DD", "I^A / I^B ; D / D"},
		{characterv1.BloodType_BLOOD_TYPE_AB_NEG, "AB-", "AB", "dd", "I^A / I^B ; d / d"},
		{characterv1.BloodType_BLOOD_TYPE_O_POS, "O+", "OO", "Dd", "i / i ; D / d"},
		{characterv1.BloodType_BLOOD_TYPE_O_NEG, "O-", "OO", "dd", "i / i ; d / d"},
	}

	for _, tc := range phenotypes {
		t.Run("CLINICAL_TRANSPARENT_"+tc.wantValue, func(t *testing.T) {
			t.Parallel()

			resp, callErr := client.Calculate(t.Context(), &attributev1.CalculateRequest{
				CharacterId:   charID,
				SimTick:       tick,
				ViewerUserId:  viewerID,
				GroupId:       groupID,
				DiscoveryMode: characterv1.DiscoveryMode_DISCOVERY_MODE_CLINICAL_TRANSPARENT,
				CorrelationId: corrID,
				ContextSnapshot: &characterv1.CharacterStateSnapshot{
					Identity: &characterv1.CharacterIdentity{
						CharacterId:    charID,
						Gender:         characterv1.Gender_GENDER_FEMALE,
						BloodType:      tc.protoBT,
						LifecycleState: characterv1.LifecycleState_LIFECYCLE_STATE_ALIVE,
						DateOfBirth:    &commonv1.SimDate{Year: 1995, Month: 4, Day: 12},
					},
					GenomeDigest: &characterv1.GenomeSummaryDigest{
						GenomeSchemaVersion: "v1",
						AboAlleles:          tc.aboAlleles,
						RhdAlleles:          tc.rhdAlleles,
					},
					FemaleReproduction: &characterv1.FemaleReproductiveSnapshot{
						ClimacteriumState: characterv1.ClimacteriumState_CLIMACTERIUM_STATE_REPRODUCTIVE,
					},
				},
			})
			if callErr != nil {
				t.Fatalf("Calculate(%s): %v", tc.wantValue, callErr)
			}
			if resp.GetAttributeKey() != domain.AttributeKey || resp.GetDisplayName() != domain.DisplayName {
				t.Errorf("key/name = (%q, %q), want (%q, %q)", resp.GetAttributeKey(), resp.GetDisplayName(), domain.AttributeKey, domain.DisplayName)
			}
			if resp.GetValue() != tc.wantValue {
				t.Errorf("value = %q, want %q", resp.GetValue(), tc.wantValue)
			}
			if !resp.GetApplicable() || resp.GetFogFiltered() {
				t.Errorf("applicable=%v fog_filtered=%v, want (true, false)", resp.GetApplicable(), resp.GetFogFiltered())
			}
			if resp.GetSchemaVersion() != domain.SchemaVersion || resp.GetServiceVersion() != "0.1.0" {
				t.Errorf("versions = (%q, %q)", resp.GetSchemaVersion(), resp.GetServiceVersion())
			}

			fields := resp.GetStructuredPayload().AsMap()
			if fields["genotype_digest"] != tc.wantDigest {
				t.Errorf("genotype_digest = %v, want %q", fields["genotype_digest"], tc.wantDigest)
			}
			gotEnum, ok := fields["blood_type_enum"].(float64)
			if !ok || int32(gotEnum) != int32(tc.protoBT) {
				t.Errorf("blood_type_enum = %v (%T), want %d", fields["blood_type_enum"], fields["blood_type_enum"], int32(tc.protoBT))
			}
		})
	}
}

func TestGRPCFemaleRhSensitizedAndMaleSuppression(t *testing.T) {
	t.Parallel()

	client, _ := startTestServer(t)

	charID := &commonv1.Uuid{Value: uuid.MustNew().String()}
	tick := &commonv1.SimTick{
		TickNumber: 100,
		SimTime:    timestamppb.New(time.Date(2025, time.July, 1, 0, 0, 0, 0, time.UTC)),
	}

	t.Run("Rh- female unconfirmed under REALISTIC_FOG hides rh_sensitized and genotype", func(t *testing.T) {
		t.Parallel()

		resp, err := client.Calculate(t.Context(), &attributev1.CalculateRequest{
			CharacterId:   charID,
			SimTick:       tick,
			DiscoveryMode: characterv1.DiscoveryMode_DISCOVERY_MODE_REALISTIC_FOG,
			ContextSnapshot: &characterv1.CharacterStateSnapshot{
				Identity: &characterv1.CharacterIdentity{
					CharacterId:    charID,
					Gender:         characterv1.Gender_GENDER_FEMALE,
					BloodType:      characterv1.BloodType_BLOOD_TYPE_O_NEG,
					LifecycleState: characterv1.LifecycleState_LIFECYCLE_STATE_ALIVE,
					DateOfBirth:    &commonv1.SimDate{Year: 1994, Month: 5, Day: 1},
				},
				GenomeDigest: &characterv1.GenomeSummaryDigest{
					AboAlleles: "OO",
					RhdAlleles: "dd",
				},
				FemaleReproduction: &characterv1.FemaleReproductiveSnapshot{
					ClimacteriumState: characterv1.ClimacteriumState_CLIMACTERIUM_STATE_REPRODUCTIVE,
					RhSensitized:      true,
				},
			},
		})
		if err != nil {
			t.Fatalf("Calculate: %v", err)
		}
		if !resp.GetFogFiltered() {
			t.Fatalf("expected fog_filtered=true under REALISTIC_FOG")
		}
		fields := resp.GetStructuredPayload().AsMap()
		if _, leaked := fields["rh_sensitized"]; leaked {
			t.Fatalf("unconfirmed rh_sensitized leaked into structured_payload: %v", fields)
		}
		if _, leaked := fields["genotype_digest"]; leaked {
			t.Fatalf("genotype_digest leaked under REALISTIC_FOG: %v", fields)
		}
		if fields["rh_sensitization_status"] != string(domain.RhSensitizationUnconfirmed) {
			t.Errorf("rh_sensitization_status = %v, want UNCONFIRMED", fields["rh_sensitization_status"])
		}
	})

	t.Run("Rh- female confirmed by STANDARD active pregnancy reports rh_sensitized=true under REALISTIC_FOG", func(t *testing.T) {
		t.Parallel()

		resp, err := client.Calculate(t.Context(), &attributev1.CalculateRequest{
			CharacterId:   charID,
			SimTick:       tick,
			DiscoveryMode: characterv1.DiscoveryMode_DISCOVERY_MODE_REALISTIC_FOG,
			ContextSnapshot: &characterv1.CharacterStateSnapshot{
				Identity: &characterv1.CharacterIdentity{
					CharacterId:    charID,
					Gender:         characterv1.Gender_GENDER_FEMALE,
					BloodType:      characterv1.BloodType_BLOOD_TYPE_A_NEG,
					LifecycleState: characterv1.LifecycleState_LIFECYCLE_STATE_ALIVE,
					DateOfBirth:    &commonv1.SimDate{Year: 1994, Month: 5, Day: 1},
				},
				FemaleReproduction: &characterv1.FemaleReproductiveSnapshot{
					ClimacteriumState: characterv1.ClimacteriumState_CLIMACTERIUM_STATE_REPRODUCTIVE,
					RhSensitized:      true,
				},
				ActivePregnancy: &characterv1.PregnancyRecord{
					StartedAtSim:           timestamppb.New(time.Date(2025, time.March, 1, 0, 0, 0, 0, time.UTC)),
					PrenatalCareTier:       characterv1.PrenatalCareTier_PRENATAL_CARE_TIER_STANDARD,
					RiskBand:               characterv1.ClinicalRiskBand_CLINICAL_RISK_BAND_HIGH,
					IsClinicallyRecognized: true,
				},
			},
		})
		if err != nil {
			t.Fatalf("Calculate: %v", err)
		}
		fields := resp.GetStructuredPayload().AsMap()
		if fields["rh_sensitized"] != true || fields["rh_sensitization_status"] != string(domain.RhSensitizationSensitized) {
			t.Fatalf("expected confirmed rh_sensitized=true, got %v", fields)
		}
		compat, ok := fields["maternal_fetal_compatibility"].(map[string]any)
		if !ok || compat["role"] != "MATERNAL" || compat["rh_incompatibility_risk"] != string(domain.RhIncompatibilityHighSensitized) {
			t.Fatalf("unexpected maternal compatibility payload: %v", fields["maternal_fetal_compatibility"])
		}
	})

	t.Run("male strictly suppresses all maternal-only sensitization fields", func(t *testing.T) {
		t.Parallel()

		resp, err := client.Calculate(t.Context(), &attributev1.CalculateRequest{
			CharacterId:   charID,
			SimTick:       tick,
			DiscoveryMode: characterv1.DiscoveryMode_DISCOVERY_MODE_CLINICAL_TRANSPARENT,
			ContextSnapshot: &characterv1.CharacterStateSnapshot{
				Identity: &characterv1.CharacterIdentity{
					CharacterId:    charID,
					Gender:         characterv1.Gender_GENDER_MALE,
					BloodType:      characterv1.BloodType_BLOOD_TYPE_O_NEG,
					LifecycleState: characterv1.LifecycleState_LIFECYCLE_STATE_ALIVE,
					DateOfBirth:    &commonv1.SimDate{Year: 1990, Month: 2, Day: 14},
				},
				GenomeDigest: &characterv1.GenomeSummaryDigest{
					AboAlleles: "OO",
					RhdAlleles: "dd",
				},
				FemaleReproduction: &characterv1.FemaleReproductiveSnapshot{
					RhSensitized: true,
				},
			},
		})
		if err != nil {
			t.Fatalf("Calculate(male): %v", err)
		}
		fields := resp.GetStructuredPayload().AsMap()
		for _, forbidden := range []string{
			"rh_sensitized",
			"rh_sensitization_status",
			"rh_sensitization_confirmed",
			"maternal_rh_sensitization_applicable",
		} {
			if _, exists := fields[forbidden]; exists {
				t.Errorf("male response leaked forbidden maternal key %q: %v", forbidden, fields)
			}
		}
		compat, ok := fields["maternal_fetal_compatibility"].(map[string]any)
		if !ok || compat["role"] != "PATERNAL" || compat["can_conceive_rh_positive_fetus"] != false {
			t.Fatalf("unexpected paternal compatibility map: %v", fields["maternal_fetal_compatibility"])
		}
		for _, forbiddenNested := range []string{"rhig_prophylaxis_relevant", "rh_incompatibility_risk"} {
			if _, exists := compat[forbiddenNested]; exists {
				t.Errorf("male compatibility leaked maternal key %q: %v", forbiddenNested, compat)
			}
		}
		if strings.Contains(strings.ToLower(resp.GetSummaryLine()), "sensitiz") {
			t.Errorf("male summary leaked sensitization wording: %q", resp.GetSummaryLine())
		}
	})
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
			Gender:         characterv1.Gender_GENDER_MALE,
			BloodType:      characterv1.BloodType_BLOOD_TYPE_A_POS,
			LifecycleState: characterv1.LifecycleState_LIFECYCLE_STATE_ALIVE,
		},
	}

	badRequests := []struct {
		name string
		req  *attributev1.CalculateRequest
	}{
		{name: "missing character_id", req: &attributev1.CalculateRequest{SimTick: validTick, ContextSnapshot: validSnap}},
		{name: "invalid character_id", req: &attributev1.CalculateRequest{CharacterId: &commonv1.Uuid{Value: "bad"}, SimTick: validTick, ContextSnapshot: validSnap}},
		{name: "missing sim_tick", req: &attributev1.CalculateRequest{CharacterId: validID, ContextSnapshot: validSnap}},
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
					Gender:         characterv1.Gender_GENDER_MALE,
					BloodType:      characterv1.BloodType_BLOOD_TYPE_A_POS,
					LifecycleState: characterv1.LifecycleState_LIFECYCLE_STATE_ALIVE,
				},
			},
		}},
		{name: "unspecified blood_type", req: &attributev1.CalculateRequest{
			CharacterId: validID,
			SimTick:     validTick,
			ContextSnapshot: &characterv1.CharacterStateSnapshot{
				Identity: &characterv1.CharacterIdentity{
					CharacterId:    validID,
					Gender:         characterv1.Gender_GENDER_MALE,
					BloodType:      characterv1.BloodType_BLOOD_TYPE_UNSPECIFIED,
					LifecycleState: characterv1.LifecycleState_LIFECYCLE_STATE_ALIVE,
				},
			},
		}},
		{name: "unspecified gender", req: &attributev1.CalculateRequest{
			CharacterId: validID,
			SimTick:     validTick,
			ContextSnapshot: &characterv1.CharacterStateSnapshot{
				Identity: &characterv1.CharacterIdentity{
					CharacterId:    validID,
					Gender:         characterv1.Gender_GENDER_UNSPECIFIED,
					BloodType:      characterv1.BloodType_BLOOD_TYPE_A_POS,
					LifecycleState: characterv1.LifecycleState_LIFECYCLE_STATE_ALIVE,
				},
			},
		}},
		{name: "allele mismatch with blood_type", req: &attributev1.CalculateRequest{
			CharacterId: validID,
			SimTick:     validTick,
			ContextSnapshot: &characterv1.CharacterStateSnapshot{
				Identity: &characterv1.CharacterIdentity{
					CharacterId:    validID,
					Gender:         characterv1.Gender_GENDER_FEMALE,
					BloodType:      characterv1.BloodType_BLOOD_TYPE_O_NEG,
					LifecycleState: characterv1.LifecycleState_LIFECYCLE_STATE_ALIVE,
				},
				GenomeDigest: &characterv1.GenomeSummaryDigest{
					AboAlleles: "AB",
					RhdAlleles: "dd",
				},
			},
		}},
		{name: "Rh+ female with rh_sensitized=true", req: &attributev1.CalculateRequest{
			CharacterId: validID,
			SimTick:     validTick,
			ContextSnapshot: &characterv1.CharacterStateSnapshot{
				Identity: &characterv1.CharacterIdentity{
					CharacterId:    validID,
					Gender:         characterv1.Gender_GENDER_FEMALE,
					BloodType:      characterv1.BloodType_BLOOD_TYPE_A_POS,
					LifecycleState: characterv1.LifecycleState_LIFECYCLE_STATE_ALIVE,
				},
				FemaleReproduction: &characterv1.FemaleReproductiveSnapshot{
					RhSensitized: true,
				},
			},
		}},
		{name: "active pregnancy missing started_at_sim", req: &attributev1.CalculateRequest{
			CharacterId: validID,
			SimTick:     validTick,
			ContextSnapshot: &characterv1.CharacterStateSnapshot{
				Identity: &characterv1.CharacterIdentity{
					CharacterId:    validID,
					Gender:         characterv1.Gender_GENDER_FEMALE,
					BloodType:      characterv1.BloodType_BLOOD_TYPE_O_NEG,
					LifecycleState: characterv1.LifecycleState_LIFECYCLE_STATE_ALIVE,
				},
				ActivePregnancy: &characterv1.PregnancyRecord{
					IsClinicallyRecognized: true,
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
