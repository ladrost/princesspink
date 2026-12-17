// SPDX-License-Identifier: BSD-3-Clause

package grpcutil_test

import (
	"context"
	"math"
	"strings"
	"testing"
	"time"

	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/ladrost/princesspink/libs/config"
	attributev1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/attribute/v1"
	characterv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/character/v1"
	chatv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/chat/v1"
	commonv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/common/v1"
	gamificationv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/gamification/v1"
	useradminv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/useradmin/v1"
	websitev1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/website/v1"
	"github.com/ladrost/princesspink/libs/proto/grpcutil"
	"github.com/ladrost/princesspink/libs/uuid"
)

type testWebsiteService struct {
	websitev1.UnimplementedWebsiteServiceServer
}

func (s *testWebsiteService) GetPublicSystemPage(_ context.Context, req *websitev1.GetPublicSystemPageRequest) (*websitev1.GetPublicSystemPageResponse, error) {
	now := timestamppb.New(time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC))
	pageID := &commonv1.Uuid{Value: uuid.MustNew().String()}
	revID := &commonv1.Uuid{Value: uuid.MustNew().String()}
	adminID := &commonv1.Uuid{Value: uuid.MustNew().String()}
	digest := strings.Repeat("a", 96)

	pageType := websitev1.PageType_PAGE_TYPE_LANDING_PAGE
	slug := "landing"
	switch req.GetPageType() {
	case websitev1.PublicSystemPageType_PUBLIC_SYSTEM_PAGE_TYPE_IMPRINT:
		pageType = websitev1.PageType_PAGE_TYPE_IMPRINT
		slug = "imprint"
	case websitev1.PublicSystemPageType_PUBLIC_SYSTEM_PAGE_TYPE_PRIVACY_POLICY:
		pageType = websitev1.PageType_PAGE_TYPE_PRIVACY_POLICY
		slug = "privacy"
	case websitev1.PublicSystemPageType_PUBLIC_SYSTEM_PAGE_TYPE_LANDING_PAGE,
		websitev1.PublicSystemPageType_PUBLIC_SYSTEM_PAGE_TYPE_UNSPECIFIED:
	}

	return &websitev1.GetPublicSystemPageResponse{
		NotModified: false,
		PageView: &websitev1.PageView{
			Page: &websitev1.StaticPage{
				PageId:              pageID,
				Slug:                slug,
				PageType:            pageType,
				Locale:              req.GetLocale(),
				IsSystemPage:        true,
				AccessScope:         websitev1.PageAccessScope_PAGE_ACCESS_SCOPE_PUBLIC,
				Version:             1,
				PublishedRevisionId: revID,
				CreatedAt:           now,
				UpdatedAt:           now,
			},
			Revision: &websitev1.PageRevision{
				RevisionId:     revID,
				PageId:         pageID,
				RevisionNumber: 1,
				Title:          "PrincessPink",
				RenderedHtml:   "<p>Scientific generational RPG.</p>",
				ContentSha384:  digest,
				Status:         websitev1.PageRevisionStatus_PAGE_REVISION_STATUS_PUBLISHED,
				AuthorUserId:   adminID,
				ServiceVersion: "0.1.0",
				CreatedAt:      now,
			},
			Etag:              `"sha384-` + digest[:32] + `"`,
			ContentSha384:     digest,
			PublishedAt:       now,
			PublishedByUserId: adminID,
		},
		ServiceVersion: "0.1.0",
	}, nil
}

func (s *testWebsiteService) CollectUserDataExport(_ context.Context, _ *websitev1.CollectUserDataExportRequest) (*websitev1.CollectUserDataExportResponse, error) {
	return &websitev1.CollectUserDataExportResponse{
		ContextName:    "website-service",
		PayloadJson:    []byte(`{"authored_revisions":0}`),
		HasData:        false,
		ServiceVersion: "0.1.0",
	}, nil
}

type testChatWorldRegistryService struct {
	chatv1.UnimplementedChatWorldRegistryServiceServer
}

func (s *testChatWorldRegistryService) RecommendWorldServer(_ context.Context, _ *chatv1.RecommendWorldServerRequest) (*chatv1.RecommendWorldServerResponse, error) {
	now := timestamppb.New(time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC))
	return &chatv1.RecommendWorldServerResponse{
		Server: &chatv1.WorldServer{
			WorldServerId:   &commonv1.Uuid{Value: uuid.MustNew().String()},
			Slug:            "world-global-1",
			DisplayName:     "World Global 1",
			Region:          "eu-central",
			Language:        "en",
			Category:        chatv1.WorldServerCategory_WORLD_SERVER_CATEGORY_GENERAL,
			Status:          chatv1.WorldServerStatus_WORLD_SERVER_STATUS_ONLINE,
			MaxCapacity:     500,
			ActiveOccupancy: 120,
			PopulationBand:  chatv1.PopulationBand_POPULATION_BAND_LOW,
			GlobalChannelId: &commonv1.Uuid{Value: uuid.MustNew().String()},
			CreatedAt:       now,
			UpdatedAt:       now,
		},
		SelectionReason: "preferred_language_balanced",
		ServiceVersion:  "0.1.0",
	}, nil
}

type testChatService struct {
	chatv1.UnimplementedChatServiceServer
}

func (s *testChatService) SendMessage(_ context.Context, req *chatv1.SendMessageRequest) (*chatv1.SendMessageResponse, error) {
	now := timestamppb.New(time.Date(2026, 12, 17, 10, 5, 0, 0, time.UTC))
	channelID := &commonv1.Uuid{Value: uuid.MustNew().String()}
	var bodyCharLen int32
	if n := len(req.GetBody()); n > 0 && n <= math.MaxInt32 {
		bodyCharLen = int32(n)
	}
	return &chatv1.SendMessageResponse{
		Message: &chatv1.ChatMessage{
			MessageId:    &commonv1.Uuid{Value: uuid.MustNew().String()},
			ChannelId:    channelID,
			ChannelType:  req.GetChannelType(),
			SenderUserId: req.GetActor().GetUserId(),
			MessageKind:  req.GetMessageKind(),
			Body:         req.GetBody(),
			BodyCharLen:  bodyCharLen,
			SentAt:       now,
		},
		Channel: &chatv1.ChatChannel{
			ChannelId:   channelID,
			ChannelType: req.GetChannelType(),
			CreatedAt:   now,
		},
		ServiceVersion: "0.1.0",
	}, nil
}

func (s *testChatService) CheckUsersBlocked(_ context.Context, _ *chatv1.CheckUsersBlockedRequest) (*chatv1.CheckUsersBlockedResponse, error) {
	return &chatv1.CheckUsersBlockedResponse{
		Blocked:        false,
		ServiceVersion: "0.1.0",
	}, nil
}

type testCharacterRegistryService struct {
	characterv1.UnimplementedCharacterRegistryServiceServer
}

func (s *testCharacterRegistryService) ValidateSimulationPairAndTimelines(_ context.Context, req *characterv1.ValidateSimulationPairAndTimelinesRequest) (*characterv1.ValidateSimulationPairAndTimelinesResponse, error) {
	return &characterv1.ValidateSimulationPairAndTimelinesResponse{
		Valid: true,
		MaleDesire: &characterv1.DesirePointsSnapshot{
			CharacterId:               req.GetMaleCharacterId(),
			CurrentDp:                 24,
			MaxDp:                     32,
			DesireState:               characterv1.DesireState_DESIRE_STATE_HIGH_DESIRE,
			WillingToStartIntercourse: true,
			ErectionAchievable:        true,
			EffectiveErectionQuality:  84,
			RecoveryRatePerSimHour:    1.8,
			IsGroupCheckpointOverlay:  false,
			CurveVersion:              "1.0.0",
		},
		FemaleDesire: &characterv1.DesirePointsSnapshot{
			CharacterId:               req.GetFemaleCharacterId(),
			CurrentDp:                 20,
			MaxDp:                     28,
			DesireState:               characterv1.DesireState_DESIRE_STATE_HIGH_DESIRE,
			WillingToStartIntercourse: true,
			ErectionAchievable:        false,
			EffectiveErectionQuality:  0,
			RecoveryRatePerSimHour:    1.4,
			CurveVersion:              "1.0.0",
		},
		FemaleBiologicalWindowEligible: true,
		ServiceVersion:                 "0.1.0",
	}, nil
}

func (s *testCharacterRegistryService) EvaluateDesireState(_ context.Context, req *characterv1.EvaluateDesireStateRequest) (*characterv1.EvaluateDesireStateResponse, error) {
	return &characterv1.EvaluateDesireStateResponse{
		DesireSnapshot: &characterv1.DesirePointsSnapshot{
			CharacterId:               req.GetCharacterId(),
			CurrentDp:                 0,
			MaxDp:                     30,
			DesireState:               characterv1.DesireState_DESIRE_STATE_SATISFIED,
			WillingToStartIntercourse: false,
			ErectionAchievable:        false,
			EffectiveErectionQuality:  0,
			CurveVersion:              "1.0.0",
		},
		ServiceVersion: "0.1.0",
	}, nil
}

type testLineageService struct {
	characterv1.UnimplementedLineageServiceServer
}

func (s *testLineageService) GetCharacterLineageTree(_ context.Context, req *characterv1.GetCharacterLineageTreeRequest) (*characterv1.GetCharacterLineageTreeResponse, error) {
	motherID := &commonv1.Uuid{Value: uuid.MustNew().String()}
	focalNode := &characterv1.LineageNode{
		Node: &characterv1.LineageNode_Owned{
			Owned: &characterv1.OwnedLineageNode{
				Uuid:                 req.GetFocalCharacterId(),
				Name:                 "Clara Vance",
				DateOfBirth:          &commonv1.SimDate{Year: 1922, Month: 4, Day: 12},
				Gender:               characterv1.Gender_GENDER_FEMALE,
				BloodType:            characterv1.BloodType_BLOOD_TYPE_A_POS,
				LifecycleState:       characterv1.LifecycleState_LIFECYCLE_STATE_ALIVE,
				LifeSimulationStatus: characterv1.LifeSimulationStatus_LIFE_SIMULATION_STATUS_LIVE_SIMULATING,
				GenerationDepth:      1,
				DirectChildrenCount:  0,
				SheetPath:            "/sheets/" + req.GetFocalCharacterId().GetValue(),
				LineagePath:          "/sheets/" + req.GetFocalCharacterId().GetValue() + "/lineage",
				PortraitPath:         "/portraits/" + req.GetFocalCharacterId().GetValue(),
			},
		},
	}
	redactedMother := &characterv1.LineageNode{
		Node: &characterv1.LineageNode_Redacted{
			Redacted: &characterv1.RedactedLineageNode{
				Uuid:        motherID,
				Name:        "Helena Vance",
				DateOfBirth: &commonv1.SimDate{Year: 1898, Month: 7, Day: 3},
			},
		},
	}

	return &characterv1.GetCharacterLineageTreeResponse{
		FocalNode: focalNode,
		Nodes:     []*characterv1.LineageNode{focalNode, redactedMother},
		Edges: []*characterv1.LineageEdge{
			{
				ParentUuid: motherID,
				ChildUuid:  req.GetFocalCharacterId(),
				ParentRole: characterv1.ParentRole_PARENT_ROLE_MOTHER,
			},
		},
		GenerationDepth: 1,
		ServiceVersion:  "0.1.0",
	}, nil
}

type testCharacterTransferService struct {
	characterv1.UnimplementedCharacterTransferServiceServer
}

func (s *testCharacterTransferService) InitiateTransfer(_ context.Context, req *characterv1.InitiateTransferRequest) (*characterv1.InitiateTransferResponse, error) {
	now := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	return &characterv1.InitiateTransferResponse{
		Transfer: &characterv1.CharacterTransfer{
			TransferId:         &commonv1.Uuid{Value: uuid.MustNew().String()},
			CharacterId:        req.GetCharacterId(),
			CharacterName:      "Clara Vance",
			TransferType:       req.GetTransferType(),
			TransferScope:      characterv1.TransferScope_TRANSFER_SCOPE_OUTSIDE_GROUP,
			FromUserId:         req.GetActor().GetUserId(),
			ToUserId:           req.GetCounterpartyUserId(),
			InitiatorUserId:    req.GetActor().GetUserId(),
			Status:             characterv1.TransferStatus_TRANSFER_STATUS_PENDING,
			FromUserAcceptedAt: timestamppb.New(now),
			ProlongationCount:  0,
			ExpiresAt:          timestamppb.New(now.Add(7 * 24 * time.Hour)),
			IsReversible:       false,
			Note:               req.GetNote(),
			ServiceVersion:     "0.1.0",
			CreatedAt:          timestamppb.New(now),
		},
		ServiceVersion: "0.1.0",
	}, nil
}

type testSheetAggregatorService struct {
	characterv1.UnimplementedSheetAggregatorServiceServer
}

func (s *testSheetAggregatorService) GetCharacterSheet(_ context.Context, req *characterv1.GetCharacterSheetRequest) (*characterv1.GetCharacterSheetResponse, error) {
	now := timestamppb.New(time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC))
	return &characterv1.GetCharacterSheetResponse{
		Sheet: &characterv1.CharacterSheetView{
			CharacterId:   req.GetCharacterId(),
			ViewerUserId:  req.GetActor().GetUserId(),
			AtSim:         req.GetAtSim(),
			DiscoveryMode: characterv1.DiscoveryMode_DISCOVERY_MODE_REALISTIC_FOG,
			Identity: &characterv1.CharacterIdentity{
				CharacterId:          req.GetCharacterId(),
				OwnerUserId:          req.GetActor().GetUserId(),
				CreationSource:       characterv1.CreationSource_CREATION_SOURCE_PLAYER_NEW_FAMILY,
				Name:                 "Clara Vance",
				Gender:               characterv1.Gender_GENDER_FEMALE,
				BloodType:            characterv1.BloodType_BLOOD_TYPE_A_POS,
				LifecycleState:       characterv1.LifecycleState_LIFECYCLE_STATE_ALIVE,
				LifeSimulationStatus: characterv1.LifeSimulationStatus_LIFE_SIMULATION_STATUS_LIVE_SIMULATING,
			},
			PortraitPath:   "/portraits/" + req.GetCharacterId().GetValue(),
			GeneratedAtUtc: now,
			ServiceVersion: "0.1.0",
		},
		CacheHit:       false,
		ServiceVersion: "0.1.0",
	}, nil
}

type testPortraitRendererService struct {
	characterv1.UnimplementedPortraitRendererServiceServer
}

func (s *testPortraitRendererService) RenderPortrait(_ context.Context, _ *characterv1.RenderPortraitRequest) (*characterv1.RenderPortraitResponse, error) {
	digest := strings.Repeat("b", 96)
	return &characterv1.RenderPortraitResponse{
		NotModified:    false,
		ImageBytes:     []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 120 120"></svg>`),
		ContentType:    "image/svg+xml; charset=utf-8",
		Etag:           `"sha384-` + digest[:32] + `"`,
		ContentSha384:  digest,
		ServiceVersion: "0.1.0",
	}, nil
}

type testAttributeCalculatorService struct {
	attributev1.UnimplementedAttributeCalculatorServiceServer
}

func (s *testAttributeCalculatorService) Calculate(_ context.Context, req *attributev1.CalculateRequest) (*attributev1.CalculateResponse, error) {
	return &attributev1.CalculateResponse{
		AttributeKey:      "attr-desire-points",
		DisplayName:       "Desire Points",
		Value:             "24 / 32",
		Unit:              "DP",
		ConfidenceOrRange: "High Desire",
		SummaryLine:       "Willing to start intercourse.",
		Applicable:        true,
		DesirePoints: &characterv1.DesirePointsSnapshot{
			CharacterId:               req.GetCharacterId(),
			CurrentDp:                 24,
			MaxDp:                     32,
			DesireState:               characterv1.DesireState_DESIRE_STATE_HIGH_DESIRE,
			WillingToStartIntercourse: true,
			CurveVersion:              "1.0.0",
		},
		ComputedAtTick: req.GetSimTick(),
		SchemaVersion:  "v1",
		ServiceVersion: "0.1.0",
	}, nil
}

type testGamificationReaderService struct {
	gamificationv1.UnimplementedGamificationReaderServiceServer
}

func (s *testGamificationReaderService) GetCharacterChronicleSummary(_ context.Context, req *gamificationv1.GetCharacterChronicleSummaryRequest) (*gamificationv1.GetCharacterChronicleSummaryResponse, error) {
	return &gamificationv1.GetCharacterChronicleSummaryResponse{
		CharacterXpContribution: &gamificationv1.CharacterXpContribution{
			CharacterId:        req.GetCharacterId(),
			TotalXpContributed: 1500,
			RecentEventCount:   2,
			TopClassCode:       gamificationv1.PlayerClassCode_PLAYER_CLASS_CODE_DYNASTY_KEEPER,
		},
		ServiceVersion: "0.1.0",
	}, nil
}

func TestPhase2AuthorizationActionsWireValues(t *testing.T) {
	t.Parallel()

	if got := int32(useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_STATS_CHANGE_REQUEST_SUBMIT); got != 26 {
		t.Errorf("AUTHORIZATION_ACTION_STATS_CHANGE_REQUEST_SUBMIT = %d, want 26", got)
	}
	if got := int32(useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_STATS_CHANGE_REQUEST_REVIEW); got != 27 {
		t.Errorf("AUTHORIZATION_ACTION_STATS_CHANGE_REQUEST_REVIEW = %d, want 27", got)
	}
}

func TestPhase2StructuralInvariants(t *testing.T) {
	t.Parallel()

	// 1. ValidateSimulationPairAndTimelinesRequest enforces strictly 2 scalar UUIDs (zero repeated participant arrays).
	pairDesc := (&characterv1.ValidateSimulationPairAndTimelinesRequest{}).ProtoReflect().Descriptor()
	var scalarCharFields []string
	for i := range pairDesc.Fields().Len() {
		fd := pairDesc.Fields().Get(i)
		if fd.IsList() || fd.IsMap() {
			t.Errorf("ValidateSimulationPairAndTimelinesRequest must not contain repeated/map field %q (Concept §2.10 Rule 4)", fd.Name())
		}
		if fd.Name() == "male_character_id" || fd.Name() == "female_character_id" {
			scalarCharFields = append(scalarCharFields, string(fd.Name()))
		}
	}
	if len(scalarCharFields) != 2 {
		t.Fatalf("expected strictly 2 scalar character UUID fields (male_character_id, female_character_id), got %v", scalarCharFields)
	}

	// 2. RedactedLineageNode enforces strictly 3 fields (uuid, name, date_of_birth) and LineageNode uses oneof node.
	redactedDesc := (&characterv1.RedactedLineageNode{}).ProtoReflect().Descriptor()
	if redactedDesc.Fields().Len() != 3 {
		t.Fatalf("RedactedLineageNode field count = %d, want strictly 3 (uuid, name, date_of_birth)", redactedDesc.Fields().Len())
	}
	wantRedactedFields := map[string]bool{"uuid": true, "name": true, "date_of_birth": true}
	for i := range redactedDesc.Fields().Len() {
		name := string(redactedDesc.Fields().Get(i).Name())
		if !wantRedactedFields[name] {
			t.Errorf("RedactedLineageNode exposes forbidden field %q", name)
		}
	}
	lineageNodeDesc := (&characterv1.LineageNode{}).ProtoReflect().Descriptor()
	nodeOneof := lineageNodeDesc.Oneofs().ByName("node")
	if nodeOneof == nil || nodeOneof.Fields().Len() != 2 {
		t.Fatalf("LineageNode must define oneof node with strictly 2 variants (owned, redacted)")
	}

	// 3. Portrait contracts structurally exclude breast-attribute and below-shoulder anatomy (ADR-0021).
	forbiddenTerms := []string{"breast", "mammary", "mastalgia", "chest", "cup"}
	checkMessageClean := func(md protoreflect.MessageDescriptor) {
		for i := range md.Fields().Len() {
			fname := strings.ToLower(string(md.Fields().Get(i).Name()))
			for _, term := range forbiddenTerms {
				if strings.Contains(fname, term) {
					t.Errorf("portrait message %s exposes forbidden term %q in field %q", md.FullName(), term, fname)
				}
			}
		}
	}
	checkMessageClean((&characterv1.PortraitFacialTraits{}).ProtoReflect().Descriptor())
	checkMessageClean((&characterv1.RenderPortraitRequest{}).ProtoReflect().Descriptor())
	checkMessageClean((&characterv1.RenderPortraitResponse{}).ProtoReflect().Descriptor())
	checkMessageClean((&attributev1.PortraitTraitVector{}).ProtoReflect().Descriptor())

	// 4. PublicSystemPageType strictly limits public static pages to LANDING_PAGE, IMPRINT, PRIVACY_POLICY (plus UNSPECIFIED).
	pubEnumDesc := websitev1.PublicSystemPageType_PUBLIC_SYSTEM_PAGE_TYPE_UNSPECIFIED.Descriptor()
	if pubEnumDesc.Values().Len() != 4 {
		t.Errorf("PublicSystemPageType value count = %d, want 4 (UNSPECIFIED + 3 protected public system pages)", pubEnumDesc.Values().Len())
	}
}

func TestPhase2ServicesOverGrpcutil(t *testing.T) {
	srv, err := grpcutil.NewServer(grpcutil.ServerConfig{
		Service: config.ServiceInfo{
			Name:        "phase2-contract-test",
			Namespace:   "character-sheet",
			Environment: config.EnvironmentLocal,
		},
		Build: config.NewBuildInfo("0.2.0", "p2proto1", "2026-12-17T10:00:00Z"),
	})
	if err != nil {
		t.Fatalf("NewServer() error: %v", err)
	}

	websitev1.RegisterWebsiteServiceServer(srv, &testWebsiteService{})
	chatv1.RegisterChatWorldRegistryServiceServer(srv, &testChatWorldRegistryService{})
	chatv1.RegisterChatServiceServer(srv, &testChatService{})
	characterv1.RegisterCharacterRegistryServiceServer(srv, &testCharacterRegistryService{})
	characterv1.RegisterLineageServiceServer(srv, &testLineageService{})
	characterv1.RegisterCharacterTransferServiceServer(srv, &testCharacterTransferService{})
	characterv1.RegisterSheetAggregatorServiceServer(srv, &testSheetAggregatorService{})
	characterv1.RegisterPortraitRendererServiceServer(srv, &testPortraitRendererService{})
	attributev1.RegisterAttributeCalculatorServiceServer(srv, &testAttributeCalculatorService{})
	gamificationv1.RegisterGamificationReaderServiceServer(srv, &testGamificationReaderService{})

	addr := startServerLoopback(t, srv)
	conn, err := grpcutil.NewClient(grpcutil.ClientConfig{
		Target:         addr,
		Environment:    config.EnvironmentLocal,
		ServiceVersion: "0.2.0",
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
		websitev1.WebsiteService_ServiceDesc.ServiceName,
		chatv1.ChatWorldRegistryService_ServiceDesc.ServiceName,
		chatv1.ChatService_ServiceDesc.ServiceName,
		characterv1.CharacterRegistryService_ServiceDesc.ServiceName,
		characterv1.LineageService_ServiceDesc.ServiceName,
		characterv1.CharacterTransferService_ServiceDesc.ServiceName,
		characterv1.SheetAggregatorService_ServiceDesc.ServiceName,
		characterv1.PortraitRendererService_ServiceDesc.ServiceName,
		attributev1.AttributeCalculatorService_ServiceDesc.ServiceName,
		gamificationv1.GamificationReaderService_ServiceDesc.ServiceName,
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
	peerID := &commonv1.Uuid{Value: uuid.MustNew().String()}
	maleID := &commonv1.Uuid{Value: uuid.MustNew().String()}
	femaleID := &commonv1.Uuid{Value: uuid.MustNew().String()}
	corrID := &commonv1.Uuid{Value: uuid.MustNew().String()}
	now := timestamppb.New(time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC))

	actor := &commonv1.ActorContext{
		UserId:        userID,
		Role:          commonv1.Role_ROLE_PLAYER,
		SessionId:     &commonv1.Uuid{Value: uuid.MustNew().String()},
		CorrelationId: corrID,
	}

	webResp, err := websitev1.NewWebsiteServiceClient(conn).GetPublicSystemPage(t.Context(), &websitev1.GetPublicSystemPageRequest{
		PageType:      websitev1.PublicSystemPageType_PUBLIC_SYSTEM_PAGE_TYPE_PRIVACY_POLICY,
		Locale:        "en",
		CorrelationId: corrID,
	})
	if err != nil {
		t.Fatalf("WebsiteService.GetPublicSystemPage() error: %v", err)
	}
	if len(webResp.GetPageView().GetContentSha384()) != 96 {
		t.Errorf("GetPublicSystemPage() content_sha384 length = %d, want 96", len(webResp.GetPageView().GetContentSha384()))
	}

	worldResp, err := chatv1.NewChatWorldRegistryServiceClient(conn).RecommendWorldServer(t.Context(), &chatv1.RecommendWorldServerRequest{
		UserId:        userID,
		CorrelationId: corrID,
	})
	if err != nil {
		t.Fatalf("ChatWorldRegistryService.RecommendWorldServer() error: %v", err)
	}
	if worldResp.GetServer().GetSlug() != "world-global-1" {
		t.Errorf("RecommendWorldServer() slug = %q, want world-global-1", worldResp.GetServer().GetSlug())
	}

	msgResp, err := chatv1.NewChatServiceClient(conn).SendMessage(t.Context(), &chatv1.SendMessageRequest{
		Actor:         actor,
		ClientMsgId:   &commonv1.Uuid{Value: uuid.MustNew().String()},
		ChannelType:   chatv1.ChannelType_CHANNEL_TYPE_GLOBAL,
		WorldServerId: worldResp.GetServer().GetWorldServerId(),
		MessageKind:   chatv1.MessageKind_MESSAGE_KIND_USER_TEXT,
		Body:          "Greetings from Alpine chronicle!",
	})
	if err != nil {
		t.Fatalf("ChatService.SendMessage() error: %v", err)
	}
	if msgResp.GetMessage().GetBodyCharLen() == 0 {
		t.Error("SendMessage() body_char_len = 0, want > 0")
	}

	pairResp, err := characterv1.NewCharacterRegistryServiceClient(conn).ValidateSimulationPairAndTimelines(t.Context(), &characterv1.ValidateSimulationPairAndTimelinesRequest{
		Actor:             actor,
		Scope:             commonv1.SimulationScope_SIMULATION_SCOPE_PLAYER_STANDALONE,
		MaleCharacterId:   maleID,
		FemaleCharacterId: femaleID,
		SimulatedAtSim:    now,
		Protection:        characterv1.EncounterProtection_ENCOUNTER_PROTECTION_NONE,
	})
	if err != nil {
		t.Fatalf("CharacterRegistryService.ValidateSimulationPairAndTimelines() error: %v", err)
	}
	if !pairResp.GetValid() || !pairResp.GetMaleDesire().GetErectionAchievable() {
		t.Errorf("ValidateSimulationPairAndTimelines() valid=%v erection=%v, want true/true", pairResp.GetValid(), pairResp.GetMaleDesire().GetErectionAchievable())
	}

	lineageResp, err := characterv1.NewLineageServiceClient(conn).GetCharacterLineageTree(t.Context(), &characterv1.GetCharacterLineageTreeRequest{
		Actor:            actor,
		FocalCharacterId: femaleID,
		AncestorDepth:    4,
		DescendantDepth:  4,
		MaxNodes:         250,
		DiscoveryMode:    characterv1.DiscoveryMode_DISCOVERY_MODE_REALISTIC_FOG,
	})
	if err != nil {
		t.Fatalf("LineageService.GetCharacterLineageTree() error: %v", err)
	}
	if len(lineageResp.GetNodes()) != 2 {
		t.Fatalf("GetCharacterLineageTree() node count = %d, want 2", len(lineageResp.GetNodes()))
	}
	if redacted := lineageResp.GetNodes()[1].GetRedacted(); redacted == nil || redacted.GetName() != "Helena Vance" {
		t.Errorf("expected second lineage node to be RedactedLineageNode(Helena Vance), got %+v", redacted)
	}

	transferResp, err := characterv1.NewCharacterTransferServiceClient(conn).InitiateTransfer(t.Context(), &characterv1.InitiateTransferRequest{
		Actor:              actor,
		CharacterId:        femaleID,
		TransferType:       characterv1.TransferType_TRANSFER_TYPE_GIFT,
		CounterpartyUserId: peerID,
		Note:               "Passing branch stewardship.",
	})
	if err != nil {
		t.Fatalf("CharacterTransferService.InitiateTransfer() error: %v", err)
	}
	if transferResp.GetTransfer().GetIsReversible() {
		t.Error("OUTSIDE_GROUP transfer unexpectedly marked reversible")
	}

	sheetResp, err := characterv1.NewSheetAggregatorServiceClient(conn).GetCharacterSheet(t.Context(), &characterv1.GetCharacterSheetRequest{
		Actor:       actor,
		CharacterId: femaleID,
		AtSim:       now,
	})
	if err != nil {
		t.Fatalf("SheetAggregatorService.GetCharacterSheet() error: %v", err)
	}
	if sheetResp.GetSheet().GetIdentity().GetName() != "Clara Vance" {
		t.Errorf("GetCharacterSheet() name = %q, want Clara Vance", sheetResp.GetSheet().GetIdentity().GetName())
	}

	portraitResp, err := characterv1.NewPortraitRendererServiceClient(conn).RenderPortrait(t.Context(), &characterv1.RenderPortraitRequest{
		Actor:       actor,
		CharacterId: femaleID,
		AtSim:       now,
		Format:      characterv1.PortraitFormat_PORTRAIT_FORMAT_SVG,
	})
	if err != nil {
		t.Fatalf("PortraitRendererService.RenderPortrait() error: %v", err)
	}
	if portraitResp.GetContentType() != "image/svg+xml; charset=utf-8" {
		t.Errorf("RenderPortrait() content_type = %q, want svg", portraitResp.GetContentType())
	}

	attrResp, err := attributev1.NewAttributeCalculatorServiceClient(conn).Calculate(t.Context(), &attributev1.CalculateRequest{
		CharacterId:   maleID,
		SimTick:       &commonv1.SimTick{TickNumber: 100, SimTime: now},
		DiscoveryMode: characterv1.DiscoveryMode_DISCOVERY_MODE_REALISTIC_FOG,
		CorrelationId: corrID,
	})
	if err != nil {
		t.Fatalf("AttributeCalculatorService.Calculate() error: %v", err)
	}
	if attrResp.GetAttributeKey() != "attr-desire-points" || !attrResp.GetDesirePoints().GetWillingToStartIntercourse() {
		t.Errorf("Calculate() unexpected desire response: %+v", attrResp)
	}

	gamResp, err := gamificationv1.NewGamificationReaderServiceClient(conn).GetCharacterChronicleSummary(t.Context(), &gamificationv1.GetCharacterChronicleSummaryRequest{
		Actor:         actor,
		CharacterId:   femaleID,
		DiscoveryMode: characterv1.DiscoveryMode_DISCOVERY_MODE_REALISTIC_FOG,
		AtSim:         now,
	})
	if err != nil {
		t.Fatalf("GamificationReaderService.GetCharacterChronicleSummary() error: %v", err)
	}
	if gamResp.GetCharacterXpContribution().GetTotalXpContributed() != 1500 {
		t.Errorf("GetCharacterChronicleSummary() xp = %d, want 1500", gamResp.GetCharacterXpContribution().GetTotalXpContributed())
	}
}

func TestPhase2DomainEventsNonPIIAndEnvelopePacking(t *testing.T) {
	t.Parallel()

	now := timestamppb.New(time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC))
	id1 := &commonv1.Uuid{Value: uuid.MustNew().String()}
	id2 := &commonv1.Uuid{Value: uuid.MustNew().String()}
	id3 := &commonv1.Uuid{Value: uuid.MustNew().String()}
	digest := strings.Repeat("c", 96)

	events := []struct {
		producer string
		subject  string
		msg      proto.Message
	}{
		{
			producer: "website-service",
			subject:  "website.page.published",
			msg: &websitev1.WebsitePagePublishedEvent{
				PageId:            id1,
				Slug:              "privacy",
				PageType:          websitev1.PageType_PAGE_TYPE_PRIVACY_POLICY,
				Locale:            "en",
				AccessScope:       websitev1.PageAccessScope_PAGE_ACCESS_SCOPE_PUBLIC,
				RevisionId:        id2,
				RevisionNumber:    2,
				Etag:              `"sha384-abc"`,
				ContentSha384:     digest,
				PublishedByUserId: id3,
				PublishedAt:       now,
			},
		},
		{
			producer: "website-service",
			subject:  "website.page.rolled_back",
			msg: &websitev1.WebsitePageRolledBackEvent{
				PageId:                 id1,
				Slug:                   "imprint",
				PageType:               websitev1.PageType_PAGE_TYPE_IMPRINT,
				Locale:                 "en",
				PreviousRevisionId:     id2,
				RestoredRevisionId:     id3,
				RestoredRevisionNumber: 1,
				Etag:                   `"sha384-def"`,
				ContentSha384:          digest,
				RolledBackByUserId:     id3,
				RolledBackAt:           now,
			},
		},
		{
			producer: "chat-service",
			subject:  "chat.message.created",
			msg: &chatv1.ChatMessageCreatedEvent{
				MessageId:     id1,
				ChannelId:     id2,
				ChannelType:   chatv1.ChannelType_CHANNEL_TYPE_GLOBAL,
				WorldServerId: id3,
				SenderUserId:  id3,
				MessageKind:   chatv1.MessageKind_MESSAGE_KIND_USER_TEXT,
				BodyCharLen:   42,
				IsRedacted:    false,
				SentAt:        now,
			},
		},
		{
			producer: "chat-service",
			subject:  "chat.user.erasure_redacted",
			msg: &chatv1.ChatUserErasureRedactedEvent{
				GdprRequestId:        id1,
				ErasedUserId:         id2,
				RedactedMessageCount: 12,
				RedactedAt:           now,
			},
		},
		{
			producer: "character-registry",
			subject:  "character.desire.updated",
			msg: &characterv1.CharacterDesireUpdatedEvent{
				CharacterId:              id1,
				GroupId:                  id2,
				CurrentDp:                18,
				MaxDp:                    32,
				DesireState:              characterv1.DesireState_DESIRE_STATE_RECEPTIVE,
				IsGroupCheckpointOverlay: true,
				AtSim:                    now,
			},
		},
		{
			producer: "character-registry",
			subject:  "character.breast.updated",
			msg: &characterv1.CharacterBreastUpdatedEvent{
				CharacterId:                  id1,
				GroupId:                      id2,
				PregnancyId:                  id3,
				BreastSizeBand:               characterv1.BreastSizeBand_BREAST_SIZE_BAND_MEDIUM_LARGE,
				BreastAgeAppearanceStage:     characterv1.BreastAgeAppearanceStage_BREAST_AGE_APPEARANCE_STAGE_YOUTHFUL_FIRM,
				BreastAcheSeverity:           characterv1.BreastAcheSeverity_BREAST_ACHE_SEVERITY_MODERATE,
				IsReappearancePregnancyWrite: true,
				AtSim:                        now,
			},
		},
		{
			producer: "character-registry",
			subject:  "character.transfer.completed",
			msg: &characterv1.CharacterTransferCompletedEvent{
				TransferId:    id1,
				CharacterId:   id2,
				TransferScope: characterv1.TransferScope_TRANSFER_SCOPE_IN_GROUP,
				GroupId:       id3,
				FromUserId:    id1,
				ToUserId:      id2,
				IsReversible:  true,
				CompletedAt:   now,
			},
		},
	}

	forbiddenFields := map[string]bool{
		"email":            true,
		"display_name":     true,
		"body":             true,
		"content_markdown": true,
		"rendered_html":    true,
		"note":             true,
		"reason":           true,
		"reversion_reason": true,
		"ip_prefix":        true,
		"password":         true,
	}

	for _, tc := range events {
		md := tc.msg.ProtoReflect().Descriptor()
		for i := range md.Fields().Len() {
			name := string(md.Fields().Get(i).Name())
			if forbiddenFields[name] {
				t.Errorf("%s (%s) exposes forbidden PII/text field %q", tc.subject, protodesc.ToDescriptorProto(md).GetName(), name)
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
			ProducerService: tc.producer,
			ServiceVersion:  "0.2.0",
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
		unpacked, err := roundTripped.GetPayload().UnmarshalNew()
		if err != nil {
			t.Fatalf("UnmarshalNew(%s) error: %v", tc.subject, err)
		}
		if !proto.Equal(unpacked, tc.msg) {
			t.Errorf("round-tripped payload for %s did not match original message", tc.subject)
		}
	}
}
