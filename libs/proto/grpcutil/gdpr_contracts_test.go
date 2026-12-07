// SPDX-License-Identifier: BSD-3-Clause

package grpcutil_test

import (
	"context"
	"strings"
	"testing"
	"time"

	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/ladrost/princesspink/libs/config"
	commonv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/common/v1"
	useradminv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/useradmin/v1"
	"github.com/ladrost/princesspink/libs/proto/grpcutil"
	"github.com/ladrost/princesspink/libs/uuid"
)

type testGdprService struct {
	useradminv1.UnimplementedGdprServiceServer
}

func (s *testGdprService) ListConsents(_ context.Context, req *useradminv1.ListConsentsRequest) (*useradminv1.ListConsentsResponse, error) {
	now := timestamppb.New(time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC))
	rec := &useradminv1.ConsentRecord{
		ConsentId:           &commonv1.Uuid{Value: uuid.MustNew().String()},
		UserId:              req.GetActor().GetUserId(),
		Purpose:             useradminv1.ConsentPurpose_CONSENT_PURPOSE_PRIVACY_NOTICE_ACKNOWLEDGED,
		Granted:             true,
		PolicyVersion:       "v1.0.0",
		PolicyContentSha384: strings.Repeat("a", 96),
		Source:              useradminv1.ConsentSource_CONSENT_SOURCE_SIGN_UP,
		RecordedAt:          now,
	}
	return &useradminv1.ListConsentsResponse{
		EffectiveConsents: []*useradminv1.ConsentRecord{rec},
		History:           []*useradminv1.ConsentRecord{rec},
		ServiceVersion:    "0.1.0",
	}, nil
}

type testUserService struct {
	useradminv1.UnimplementedUserServiceServer
}

func (s *testUserService) RequestEmailChange(_ context.Context, _ *useradminv1.RequestEmailChangeRequest) (*useradminv1.RequestEmailChangeResponse, error) {
	return &useradminv1.RequestEmailChangeResponse{
		Accepted:       true,
		ExpiresAt:      timestamppb.New(time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)),
		ServiceVersion: "0.1.0",
	}, nil
}

func (s *testUserService) ConfirmEmailChange(_ context.Context, req *useradminv1.ConfirmEmailChangeRequest) (*useradminv1.ConfirmEmailChangeResponse, error) {
	now := timestamppb.New(time.Date(2026, 12, 7, 12, 5, 0, 0, time.UTC))
	return &useradminv1.ConfirmEmailChangeResponse{
		User: &useradminv1.UserProfile{
			UserId:          req.GetActor().GetUserId(),
			Email:           "rectified@example.invalid",
			DisplayName:     "Chronicler Clara",
			Role:            commonv1.Role_ROLE_PLAYER,
			Status:          commonv1.AccountStatus_ACCOUNT_STATUS_RESTRICTED,
			EmailVerifiedAt: now,
			CreatedAt:       now,
			UpdatedAt:       now,
		},
		ServiceVersion: "0.1.0",
	}, nil
}

func TestGdprAdditiveEnumWireValues(t *testing.T) {
	t.Parallel()

	checks := []struct {
		name string
		got  int32
		want int32
	}{
		{"ACCOUNT_STATUS_RESTRICTED", int32(commonv1.AccountStatus_ACCOUNT_STATUS_RESTRICTED), 7},
		{"ACCOUNT_STATUS_ERASURE_PENDING", int32(commonv1.AccountStatus_ACCOUNT_STATUS_ERASURE_PENDING), 8},
		{"SESSION_SCOPE_PRIVACY_ONLY", int32(useradminv1.SessionScope_SESSION_SCOPE_PRIVACY_ONLY), 3},
		{"AUTHORIZATION_ACTION_GDPR_SELF_SERVICE", int32(useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_GDPR_SELF_SERVICE), 24},
		{"AUTHORIZATION_ACTION_GDPR_ADMIN_MANAGE", int32(useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_GDPR_ADMIN_MANAGE), 25},
		{"SESSION_END_REASON_GDPR_ERASURE", int32(useradminv1.SessionEndReason_SESSION_END_REASON_GDPR_ERASURE), 8},
		{"SESSION_END_REASON_GDPR_RESTRICTED", int32(useradminv1.SessionEndReason_SESSION_END_REASON_GDPR_RESTRICTED), 9},
		{"SESSION_REVOCATION_REASON_GDPR_ERASURE", int32(useradminv1.SessionRevocationReason_SESSION_REVOCATION_REASON_GDPR_ERASURE), 6},
		{"SESSION_REVOCATION_REASON_GDPR_RESTRICTED", int32(useradminv1.SessionRevocationReason_SESSION_REVOCATION_REASON_GDPR_RESTRICTED), 7},
	}

	for _, tc := range checks {
		if tc.got != tc.want {
			t.Errorf("%s wire value = %d, want %d", tc.name, tc.got, tc.want)
		}
	}
}

func TestRegisterRequestOptionalGdprFieldsRoundTrip(t *testing.T) {
	t.Parallel()

	policyVersion := "v1.0.0"
	policyDigest := strings.Repeat("0", 96)
	ageAttested := true

	req := &useradminv1.RegisterRequest{
		Email:                      "player@example.invalid",
		Password:                   "synthetic-not-a-real-password-1234",
		DisplayName:                "Chronicler Clara",
		RegistrationRole:           useradminv1.RegistrationRole_REGISTRATION_ROLE_PLAYER,
		CorrelationId:              &commonv1.Uuid{Value: uuid.MustNew().String()},
		PrivacyPolicyVersion:       &policyVersion,
		PrivacyPolicyContentSha384: &policyDigest,
		AgeThresholdAttested:       &ageAttested,
		OptionalConsents: []*useradminv1.OptionalConsentSelection{
			{
				Purpose: useradminv1.ConsentPurpose_CONSENT_PURPOSE_OPTIONAL_COMMUNITY_DISPLAY,
				Granted: false,
			},
		},
	}

	raw, err := proto.Marshal(req)
	if err != nil {
		t.Fatalf("proto.Marshal(RegisterRequest) error: %v", err)
	}

	var decoded useradminv1.RegisterRequest
	if unmarshalErr := proto.Unmarshal(raw, &decoded); unmarshalErr != nil {
		t.Fatalf("proto.Unmarshal(RegisterRequest) error: %v", unmarshalErr)
	}

	if decoded.GetPrivacyPolicyVersion() != policyVersion {
		t.Errorf("PrivacyPolicyVersion = %q, want %q", decoded.GetPrivacyPolicyVersion(), policyVersion)
	}
	if decoded.GetPrivacyPolicyContentSha384() != policyDigest {
		t.Errorf("PrivacyPolicyContentSha384 = %q, want %q", decoded.GetPrivacyPolicyContentSha384(), policyDigest)
	}
	if !decoded.GetAgeThresholdAttested() {
		t.Error("AgeThresholdAttested = false, want true")
	}
	if len(decoded.GetOptionalConsents()) != 1 {
		t.Fatalf("len(OptionalConsents) = %d, want 1", len(decoded.GetOptionalConsents()))
	}
	sel := decoded.GetOptionalConsents()[0]
	if sel.GetPurpose() != useradminv1.ConsentPurpose_CONSENT_PURPOSE_OPTIONAL_COMMUNITY_DISPLAY || sel.GetGranted() {
		t.Errorf("OptionalConsents[0] = (%v, %v), want (OPTIONAL_COMMUNITY_DISPLAY, false)", sel.GetPurpose(), sel.GetGranted())
	}
}

func TestGdprAndEmailRectificationRPCsOverGrpcutil(t *testing.T) {
	srv, err := grpcutil.NewServer(grpcutil.ServerConfig{
		Service: config.ServiceInfo{
			Name:        "user-admin",
			Namespace:   "user-admin",
			Environment: config.EnvironmentLocal,
		},
		Build: config.NewBuildInfo("0.1.0", "gdpr123", "2026-12-07T12:00:00Z"),
	})
	if err != nil {
		t.Fatalf("NewServer() error: %v", err)
	}

	useradminv1.RegisterGdprServiceServer(srv, &testGdprService{})
	useradminv1.RegisterUserServiceServer(srv, &testUserService{})
	addr := startServerLoopback(t, srv)

	conn, err := grpcutil.NewClient(grpcutil.ClientConfig{
		Target:         addr,
		Environment:    config.EnvironmentLocal,
		ServiceVersion: "0.1.0",
		DefaultTimeout: 2 * time.Second,
	})
	if err != nil {
		t.Fatalf("NewClient() error: %v", err)
	}
	t.Cleanup(func() {
		if closeErr := conn.Close(); closeErr != nil {
			t.Errorf("conn.Close() error: %v", closeErr)
		}
	})

	healthClient := healthpb.NewHealthClient(conn)
	for _, svcName := range []string{
		useradminv1.GdprService_ServiceDesc.ServiceName,
		useradminv1.UserService_ServiceDesc.ServiceName,
	} {
		resp, healthErr := healthClient.Check(t.Context(), &healthpb.HealthCheckRequest{Service: svcName})
		if healthErr != nil {
			t.Fatalf("Health.Check(%q) error: %v", svcName, healthErr)
		}
		if resp.GetStatus() != healthpb.HealthCheckResponse_SERVING {
			t.Errorf("Health.Check(%q) = %v, want SERVING", svcName, resp.GetStatus())
		}
	}

	userID := &commonv1.Uuid{Value: uuid.MustNew().String()}
	actor := &commonv1.ActorContext{
		UserId:        userID,
		Role:          commonv1.Role_ROLE_PLAYER,
		SessionId:     &commonv1.Uuid{Value: uuid.MustNew().String()},
		CorrelationId: &commonv1.Uuid{Value: uuid.MustNew().String()},
	}

	gdprClient := useradminv1.NewGdprServiceClient(conn)
	consentsResp, err := gdprClient.ListConsents(t.Context(), &useradminv1.ListConsentsRequest{Actor: actor})
	if err != nil {
		t.Fatalf("GdprService.ListConsents() error: %v", err)
	}
	if len(consentsResp.GetEffectiveConsents()) != 1 {
		t.Fatalf("len(EffectiveConsents) = %d, want 1", len(consentsResp.GetEffectiveConsents()))
	}
	if consentsResp.GetEffectiveConsents()[0].GetUserId().GetValue() != userID.GetValue() {
		t.Errorf("consent user_id = %q, want %q", consentsResp.GetEffectiveConsents()[0].GetUserId().GetValue(), userID.GetValue())
	}

	userClient := useradminv1.NewUserServiceClient(conn)
	reqChangeResp, err := userClient.RequestEmailChange(t.Context(), &useradminv1.RequestEmailChangeRequest{
		Actor:           actor,
		NewEmail:        "rectified@example.invalid",
		CurrentPassword: "synthetic-not-a-real-password-1234",
	})
	if err != nil {
		t.Fatalf("UserService.RequestEmailChange() error: %v", err)
	}
	if !reqChangeResp.GetAccepted() || reqChangeResp.GetExpiresAt() == nil {
		t.Fatalf("RequestEmailChange() = (accepted=%v, expires_at=%v), want (true, non-nil)", reqChangeResp.GetAccepted(), reqChangeResp.GetExpiresAt())
	}

	confirmResp, err := userClient.ConfirmEmailChange(t.Context(), &useradminv1.ConfirmEmailChangeRequest{
		Actor:       actor,
		ChangeToken: strings.Repeat("b", 64),
	})
	if err != nil {
		t.Fatalf("UserService.ConfirmEmailChange() error: %v", err)
	}
	if confirmResp.GetUser().GetStatus() != commonv1.AccountStatus_ACCOUNT_STATUS_RESTRICTED {
		t.Errorf("ConfirmEmailChange() status = %v, want ACCOUNT_STATUS_RESTRICTED", confirmResp.GetUser().GetStatus())
	}
}

func TestGdprDomainEventsNonPIIAndEnvelopePacking(t *testing.T) {
	t.Parallel()

	now := timestamppb.New(time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC))
	reqID := &commonv1.Uuid{Value: uuid.MustNew().String()}
	userID := &commonv1.Uuid{Value: uuid.MustNew().String()}
	adminID := &commonv1.Uuid{Value: uuid.MustNew().String()}
	groupID := &commonv1.Uuid{Value: uuid.MustNew().String()}

	events := []struct {
		subject string
		msg     proto.Message
	}{
		{
			subject: "user.profile.rectified",
			msg: &useradminv1.UserProfileRectifiedEvent{
				UserId:             userID,
				EmailChanged:       true,
				DisplayNameChanged: false,
				RectifiedAt:        now,
			},
		},
		{
			subject: "user.consent.updated",
			msg: &useradminv1.UserConsentUpdatedEvent{
				ConsentId:     reqID,
				UserId:        userID,
				Purpose:       useradminv1.ConsentPurpose_CONSENT_PURPOSE_OPTIONAL_COMMUNITY_DISPLAY,
				Granted:       false,
				PolicyVersion: "v1.0.0",
				RecordedAt:    now,
			},
		},
		{
			subject: "user.gdpr.export.requested",
			msg: &useradminv1.UserGdprExportRequestedEvent{
				RequestId:   reqID,
				UserId:      userID,
				RequestedAt: now,
				DueAt:       now,
			},
		},
		{
			subject: "user.gdpr.processing_restricted",
			msg: &useradminv1.UserGdprProcessingRestrictedEvent{
				RequestId:      reqID,
				UserId:         userID,
				Ground:         useradminv1.ProcessingRestrictionGround_PROCESSING_RESTRICTION_GROUND_ACCURACY_CONTESTED,
				PausedGroupIds: []*commonv1.Uuid{groupID},
				RestrictedAt:   now,
			},
		},
		{
			subject: "user.gdpr.processing_restriction_lifted",
			msg: &useradminv1.UserGdprProcessingRestrictionLiftedEvent{
				UserId:          userID,
				RequestId:       reqID,
				LiftedByActorId: userID,
				LiftedAt:        now,
			},
		},
		{
			subject: "user.gdpr.erasure.requested",
			msg: &useradminv1.UserGdprErasureRequestedEvent{
				RequestId:      reqID,
				UserId:         userID,
				ExecuteAfter:   now,
				PausedGroupIds: []*commonv1.Uuid{groupID},
				RequestedAt:    now,
			},
		},
		{
			subject: "user.gdpr.erasure.cancelled",
			msg: &useradminv1.UserGdprErasureCancelledEvent{
				RequestId:   reqID,
				UserId:      userID,
				CancelledAt: now,
			},
		},
		{
			subject: "user.gdpr.erasure.completed",
			msg: &useradminv1.UserGdprErasureCompletedEvent{
				RequestId:      reqID,
				UserId:         userID,
				PriorRole:      commonv1.Role_ROLE_PLAYER,
				LegalHoldBasis: useradminv1.LegalHoldBasis_LEGAL_HOLD_BASIS_UNSPECIFIED,
				ErasedAt:       now,
			},
		},
		{
			subject: "user.gdpr.objection.submitted",
			msg: &useradminv1.UserGdprObjectionSubmittedEvent{
				RequestId:                 reqID,
				UserId:                    userID,
				ObjectionScope:            useradminv1.ObjectionScope_OBJECTION_SCOPE_SESSION_SECURITY_METADATA,
				InterimRestrictionApplied: true,
				DueAt:                     now,
			},
		},
		{
			subject: "user.gdpr.request.resolved",
			msg: &useradminv1.UserGdprRequestResolvedEvent{
				RequestId:         reqID,
				UserId:            userID,
				RequestType:       useradminv1.GdprRequestType_GDPR_REQUEST_TYPE_OBJECTION,
				Status:            useradminv1.GdprRequestStatus_GDPR_REQUEST_STATUS_COMPLETED,
				LegalHoldBasis:    useradminv1.LegalHoldBasis_LEGAL_HOLD_BASIS_UNSPECIFIED,
				ResolvedByAdminId: adminID,
				ResolvedAt:        now,
			},
		},
	}

	forbiddenPIIFields := map[string]bool{
		"email":          true,
		"new_email":      true,
		"display_name":   true,
		"ip_prefix":      true,
		"password":       true,
		"user_statement": true,
		"statement":      true,
		"token":          true,
		"secret":         true,
	}

	for _, tc := range events {
		fields := tc.msg.ProtoReflect().Descriptor().Fields()
		for i := range fields.Len() {
			fd := fields.Get(i)
			name := string(fd.Name())
			if forbiddenPIIFields[name] {
				t.Errorf("%s exposes forbidden raw PII field %q", tc.subject, name)
			}
			// Guard against accidental string fields carrying email/display_name values.
			if fd.Kind() == protoreflect.StringKind && name != "policy_version" {
				t.Errorf("%s exposes unexpected free-text string field %q (ADR-0025 requires strictly non-PII events)", tc.subject, name)
			}
		}

		packed, err := anypb.New(tc.msg)
		if err != nil {
			t.Fatalf("anypb.New(%s) error: %v", tc.subject, err)
		}
		env := &commonv1.EventEnvelope{
			EventId:         &commonv1.Uuid{Value: uuid.MustNew().String()},
			Subject:         tc.subject,
			OccurredAt:      now,
			CorrelationId:   &commonv1.Uuid{Value: uuid.MustNew().String()},
			ProducerService: "user-admin",
			ServiceVersion:  "0.1.0",
			SchemaVersion:   "v1",
			Payload:         packed,
		}

		wire, err := proto.Marshal(env)
		if err != nil {
			t.Fatalf("proto.Marshal(EventEnvelope[%s]) error: %v", tc.subject, err)
		}
		var roundTripped commonv1.EventEnvelope
		if unmarshalErr := proto.Unmarshal(wire, &roundTripped); unmarshalErr != nil {
			t.Fatalf("proto.Unmarshal(EventEnvelope[%s]) error: %v", tc.subject, unmarshalErr)
		}
		if roundTripped.GetSubject() != tc.subject {
			t.Errorf("EventEnvelope.Subject = %q, want %q", roundTripped.GetSubject(), tc.subject)
		}
		unpacked, err := roundTripped.GetPayload().UnmarshalNew()
		if err != nil {
			t.Fatalf("UnmarshalNew(%s) error: %v", tc.subject, err)
		}
		if !proto.Equal(unpacked, tc.msg) {
			t.Errorf("round-tripped payload for %s did not match original message", tc.subject)
		}
	}
}
