// SPDX-License-Identifier: BSD-3-Clause

//go:build integration

package repository_test

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/nats-io/nats.go/jetstream"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/timestamppb"

	sharedcfg "github.com/ladrost/princesspink/libs/config"
	"github.com/ladrost/princesspink/libs/crypto"
	characterv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/character/v1"
	commonv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/common/v1"
	useradminv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/useradmin/v1"
	"github.com/ladrost/princesspink/libs/uuid"
	svccfg "github.com/ladrost/princesspink/services/character-registry/internal/config"
	"github.com/ladrost/princesspink/services/character-registry/internal/domain"
	"github.com/ladrost/princesspink/services/character-registry/internal/outbox"
	"github.com/ladrost/princesspink/services/character-registry/internal/refdata"
	"github.com/ladrost/princesspink/services/character-registry/internal/repository"
	"github.com/ladrost/princesspink/services/character-registry/internal/service"
	"github.com/ladrost/princesspink/services/character-registry/internal/transport"
)

type adjustableClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *adjustableClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *adjustableClock) Advance(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	c.mu.Unlock()
}

type integrationAuthorizer struct {
	mu            sync.RWMutex
	groupStatuses map[uuid.UUID]string
	managingGMs   map[uuid.UUID]uuid.UUID
	deniedUsers   map[uuid.UUID]domain.Role
}

func (a *integrationAuthorizer) AuthorizeAction(
	_ context.Context,
	actor domain.Actor,
	action useradminv1.AuthorizationAction,
	groupID *uuid.UUID,
	_ *uuid.UUID,
	_ bool,
) (service.AuthorizationDecision, error) {
	a.mu.RLock()
	defer a.mu.RUnlock()

	if r, denied := a.deniedUsers[actor.UserID]; denied {
		return service.AuthorizationDecision{
			Allowed:      false,
			DenialCode:   "USER_INELIGIBLE",
			ResolvedRole: r,
		}, nil
	}
	var grpStatus string
	if groupID != nil {
		grpStatus = a.groupStatuses[*groupID]
		if action == useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_CHARACTER_TRANSFER_REVERT ||
			action == useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_LINEAGE_READ_GROUP {
			if a.managingGMs[*groupID] != actor.UserID {
				return service.AuthorizationDecision{
					Allowed:             false,
					DenialCode:          "NOT_GROUP_GM",
					ResolvedRole:        actor.Role,
					ResolvedGroupStatus: grpStatus,
				}, nil
			}
		}
	}
	return service.AuthorizationDecision{
		Allowed:             true,
		ResolvedRole:        actor.Role,
		ResolvedGroupStatus: grpStatus,
	}, nil
}

func (a *integrationAuthorizer) AuthorizeSimulationStart(
	_ context.Context,
	actor domain.Actor,
	_ domain.SimulationScope,
	_ *uuid.UUID,
	_, _ uuid.UUID,
) (service.AuthorizationDecision, error) {
	return service.AuthorizationDecision{Allowed: true, ResolvedRole: actor.Role}, nil
}

type integrationGroupSeat struct {
	mu    sync.Mutex
	seats []string
}

func (g *integrationGroupSeat) ResolveOwnerLobbyGroups(_ context.Context, _ domain.Actor, _ uuid.UUID) ([]uuid.UUID, error) {
	return nil, nil
}

func (g *integrationGroupSeat) TransferGroupCharacterSeat(
	_ context.Context,
	_ domain.Actor,
	groupID, charID, fromUserID, toUserID, transferID uuid.UUID,
	isReversal bool,
) ([]byte, error) {
	g.mu.Lock()
	g.seats = append(g.seats, fmt.Sprintf("%s:%s->%s:rev=%v", groupID, fromUserID, toUserID, isReversal))
	g.mu.Unlock()
	return repository.MarshalSeatSnapshotJSON(groupID, charID, fromUserID, toUserID, transferID, isReversal, time.Now().UTC())
}

type integrationBlockChecker struct {
	mu      sync.RWMutex
	blocked bool
}

func (b *integrationBlockChecker) CheckUsersBlocked(_ context.Context, _, _ uuid.UUID, _ uuid.CorrelationID) (bool, error) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.blocked, nil
}

func startLocalGRPCForIntegration(t *testing.T, svc *service.RegistryService) (characterv1.LineageServiceClient, characterv1.CharacterTransferServiceClient, characterv1.CharacterRegistryServiceClient) {
	t.Helper()
	cfg := svccfg.Config{
		Service: sharedcfg.ServiceInfo{Name: "character-registry", Namespace: "character-sheet", Environment: sharedcfg.EnvironmentLocal},
		Server:  sharedcfg.ServerConfig{Host: "127.0.0.1", HTTPPort: 0, GRPCPort: 0, AdminPort: 0, ReadTimeout: time.Second, WriteTimeout: time.Second, IdleTimeout: time.Second, ShutdownTimeout: 3 * time.Second},
	}
	srv, err := transport.NewGRPCServer(cfg, sharedcfg.NewBuildInfo("0.2.0", "int", "now"), svc, slog.New(slog.DiscardHandler), nil)
	if err != nil {
		t.Fatalf("NewGRPCServer: %v", err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("net.Listen: %v", err)
	}
	t.Cleanup(func() {
		shutCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutCtx)
	})
	go func() {
		_ = srv.Serve(ln)
	}()

	conn, err := grpc.NewClient(ln.Addr().String(), grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatalf("grpc.NewClient: %v", err)
	}
	t.Cleanup(func() {
		_ = conn.Close()
	})
	return characterv1.NewLineageServiceClient(conn),
		characterv1.NewCharacterTransferServiceClient(conn),
		characterv1.NewCharacterRegistryServiceClient(conn)
}

func setupP208IntegrationRepo(ctx context.Context, t *testing.T) (integrationEnv, *pgxpool.Pool, *crypto.KeyRing, *repository.RegistryRepo) {
	t.Helper()
	env := startIntegrationEnv(ctx, t)
	migPool := poolForRole(ctx, t, env.pgHost, env.pgPort, "character_registry_migrator", env.migPass)
	defer migPool.Close()
	if _, err := repository.Migrate(ctx, migPool, env.regEncCfg, env.gamEncCfg, nil); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	appPool, keyRing, _, repo := openVerifiedAppRepo(ctx, t, env)
	return env, appPool, keyRing, repo
}

func TestIntegrationLineagePedigreeRedactionFogAndCycle(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()

	_, appPool, _, repo := setupP208IntegrationRepo(ctx, t)

	datasets, err := refdata.LoadAndVerify(
		ctx,
		filepath.Join("..", "..", "..", "..", "data", "refdata", "manifest.json"),
		filepath.Join("..", "..", "..", "..", "data", "refdata", "desire_reference_curves.sqlite"),
		filepath.Join("..", "..", "..", "..", "data", "refdata", "mammary_reference_curves.sqlite"),
	)
	if err != nil {
		t.Fatalf("refdata.LoadAndVerify: %v", err)
	}

	userA := mustIntUUIDv7(t)
	userB := mustIntUUIDv7(t)
	gmID := mustIntUUIDv7(t)
	groupID := mustIntUUIDv7(t)

	authz := &integrationAuthorizer{
		groupStatuses: map[uuid.UUID]string{groupID: "GROUP_STATUS_ACTIVE"},
		managingGMs:   map[uuid.UUID]uuid.UUID{groupID: gmID},
		deniedUsers:   map[uuid.UUID]domain.Role{},
	}
	svc, err := service.NewRegistryService(repo, datasets, nil, "0.2.0", service.WithAuthorizer(authz))
	if err != nil {
		t.Fatalf("NewRegistryService: %v", err)
	}
	lineageClient, _, _ := startLocalGRPCForIntegration(t, svc)

	// Build a 12-generation chain above Focal (Gen12): Gen0 -> Gen1 -> ... -> Gen12(Focal).
	// Alternating owned/non-owned ancestors ensures mixed OwnedLineageNode + RedactedLineageNode.
	var prevID *uuid.UUID
	genIDs := make([]uuid.UUID, 13)
	for g := 0; g <= 12; g++ {
		cid := mustIntUUIDv7(t)
		genIDs[g] = cid
		owner := &userA
		if g%2 == 1 {
			owner = &userB // non-owned relative for redaction verification
		}
		source := domain.CreationSourceConception
		if g == 0 {
			source = domain.CreationSourceSystemSeed
		}
		dob := domain.SimDate{Year: 1700 + g*22, Month: 3, Day: 1}
		var dod *domain.SimDate
		lifecycle := domain.LifecycleAlive
		if g < 10 {
			d := domain.SimDate{Year: 1775 + g*22, Month: 1, Day: 1}
			dod = &d
			lifecycle = domain.LifecycleDeceased
		}
		var conceivedAt *time.Time
		if source == domain.CreationSourceConception {
			tCon := time.Date(dob.Year-1, 6, 1, 0, 0, 0, 0, time.UTC)
			conceivedAt = &tCon
		}
		if cErr := repo.CreateCharacter(ctx, repository.CreateCharacterParams{
			Identity: domain.CharacterIdentity{
				ID: cid, OwnerUserID: owner, CreationSource: source,
				Name: fmt.Sprintf("Ancestor-%02d", g), Gender: domain.GenderFemale,
				BloodType: domain.BloodTypeAPos, LifecycleState: lifecycle,
				LifeSimulationStatus: domain.LifeSimulationStatusLiveSimulating,
				ConceivedAtSim:       conceivedAt, DateOfBirth: &dob, DateOfDeath: dod,
				MotherID: prevID,
			},
		}); cErr != nil {
			t.Fatalf("CreateCharacter(gen=%d): %v", g, cErr)
		}
		prevID = &cid
	}
	focalID := genIDs[12]

	// Non-owned co-parent with an unrelated external branch that MUST NOT leak!
	coParentID := mustIntUUIDv7(t)
	extGrandID := mustIntUUIDv7(t)
	extOtherPartnerID := mustIntUUIDv7(t)
	extHalfSibID := mustIntUUIDv7(t)
	for _, item := range []struct {
		id     uuid.UUID
		name   string
		gender domain.Gender
		source domain.CreationSource
		dob    domain.SimDate
		mother *uuid.UUID
		father *uuid.UUID
	}{
		{extGrandID, "ExtCoGrandparent", domain.GenderFemale, domain.CreationSourceSystemSeed, domain.SimDate{Year: 1930, Month: 1, Day: 1}, nil, nil},
		{coParentID, "NonOwnedCoParent", domain.GenderMale, domain.CreationSourceConception, domain.SimDate{Year: 1962, Month: 8, Day: 19}, &extGrandID, nil},
		{extOtherPartnerID, "ExtOtherPartner", domain.GenderFemale, domain.CreationSourceSystemSeed, domain.SimDate{Year: 1963, Month: 2, Day: 1}, nil, nil},
		{extHalfSibID, "ExtHalfSibling", domain.GenderMale, domain.CreationSourceConception, domain.SimDate{Year: 1990, Month: 4, Day: 1}, &extOtherPartnerID, &coParentID},
	} {
		var conceivedAt *time.Time
		if item.source == domain.CreationSourceConception {
			tCon := time.Date(item.dob.Year-1, 11, 1, 0, 0, 0, 0, time.UTC)
			conceivedAt = &tCon
		}
		if cErr := repo.CreateCharacter(ctx, repository.CreateCharacterParams{
			Identity: domain.CharacterIdentity{
				ID: item.id, OwnerUserID: &userB, CreationSource: item.source,
				Name: item.name, Gender: item.gender, BloodType: domain.BloodTypeBPos,
				LifecycleState: domain.LifecycleAlive, LifeSimulationStatus: domain.LifeSimulationStatusLiveSimulating,
				ConceivedAtSim: conceivedAt, DateOfBirth: &item.dob,
				MotherID: item.mother, FatherID: item.father,
			},
		}); cErr != nil {
			t.Fatalf("CreateCharacter(%s): %v", item.name, cErr)
		}
	}

	// Recognized child + subclinical CONCEIVED child.
	childVisibleID := mustIntUUIDv7(t)
	childHiddenID := mustIntUUIDv7(t)
	childVisConceived := time.Date(1985, 8, 1, 0, 0, 0, 0, time.UTC)
	childHidConceived := time.Date(1987, 1, 15, 0, 0, 0, 0, time.UTC)
	if cErr := repo.CreateCharacter(ctx, repository.CreateCharacterParams{
		Identity: domain.CharacterIdentity{
			ID: childVisibleID, OwnerUserID: &userA, CreationSource: domain.CreationSourceConception,
			OriginGroupID: &groupID, Name: "VisibleChild", Gender: domain.GenderFemale,
			BloodType: domain.BloodTypeOPos, LifecycleState: domain.LifecycleAlive,
			LifeSimulationStatus: domain.LifeSimulationStatusLiveSimulating,
			ConceivedAtSim:       &childVisConceived,
			DateOfBirth:          &domain.SimDate{Year: 1986, Month: 5, Day: 2},
			MotherID:             &focalID, FatherID: &coParentID,
		},
	}); cErr != nil {
		t.Fatalf("CreateCharacter(childVisible): %v", cErr)
	}
	if cErr := repo.CreateCharacter(ctx, repository.CreateCharacterParams{
		Identity: domain.CharacterIdentity{
			ID: childHiddenID, OwnerUserID: &userA, CreationSource: domain.CreationSourceConception,
			OriginGroupID: &groupID, Name: "HiddenSubclinical", Gender: domain.GenderMale,
			BloodType: domain.BloodTypeAPos, LifecycleState: domain.LifecycleConceived,
			LifeSimulationStatus: domain.LifeSimulationStatusLiveSimulating,
			ConceivedAtSim:       &childHidConceived,
			MotherID:             &focalID, FatherID: &coParentID,
		},
	}); cErr != nil {
		t.Fatalf("CreateCharacter(childHidden): %v", cErr)
	}

	// Record focalID as Group G participant so Group lineage marks it Owned while keeping genIDs[11] redacted if external.
	if _, execErr := appPool.Exec(ctx, `
		INSERT INTO character_registry.group_character_participations (
			id, group_id, character_id, participation_role, simulation_mode,
			activated_by_user_id, entry_sim_date, status
		) VALUES ($1, $2, $3, 'PLAYER_CHARACTER', 'LIVE_PRIMARY', $4, DATE '1986-01-01', 'ACTIVE')
	`, mustIntUUIDv7(t), groupID, focalID, userA); execErr != nil {
		t.Fatalf("insert participation: %v", execErr)
	}

	userAActor := &commonv1.ActorContext{UserId: &commonv1.Uuid{Value: userA.String()}, Role: commonv1.Role_ROLE_PLAYER}

	// 1) Request depth 20 -> clamped to 10; Verify REALISTIC_FOG omits subclinical + external branches + strict 3-field wire redaction.
	treeResp, err := lineageClient.GetCharacterLineageTree(ctx, &characterv1.GetCharacterLineageTreeRequest{
		Actor:            userAActor,
		FocalCharacterId: &commonv1.Uuid{Value: focalID.String()},
		AncestorDepth:    20,
		DescendantDepth:  4,
		IncludeSiblings:  true,
		MaxNodes:         250,
		DiscoveryMode:    characterv1.DiscoveryMode_DISCOVERY_MODE_REALISTIC_FOG,
	})
	if err != nil {
		t.Fatalf("GetCharacterLineageTree(REALISTIC_FOG): %v", err)
	}
	if !treeResp.GetHasMoreAncestors() || treeResp.GetGenerationDepth() != 12 {
		t.Fatalf("expected has_more_ancestors=true and generation_depth=12, got has_more=%v depth=%d", treeResp.GetHasMoreAncestors(), treeResp.GetGenerationDepth())
	}

	nodeSet := make(map[string]*characterv1.LineageNode)
	for _, n := range treeResp.GetNodes() {
		var nid string
		if ow := n.GetOwned(); ow != nil {
			nid = ow.GetUuid().GetValue()
		} else if rd := n.GetRedacted(); rd != nil {
			nid = rd.GetUuid().GetValue()
			// Assert wire serialization of RedactedLineageNode contains STRICTLY field numbers 1, 2, 3!
			wire, mErr := proto.Marshal(rd)
			if mErr != nil {
				t.Fatalf("proto.Marshal redacted: %v", mErr)
			}
			for len(wire) > 0 {
				num, wt, nTag := protowire.ConsumeTag(wire)
				if nTag < 0 || num < 1 || num > 3 {
					t.Fatalf("RedactedLineageNode leaked prohibited wire tag %d (err=%v)", num, nTag)
				}
				wire = wire[nTag:]
				nVal := protowire.ConsumeFieldValue(num, wt, wire)
				if nVal < 0 {
					t.Fatalf("corrupt field %d", num)
				}
				wire = wire[nVal:]
			}
		}
		nodeSet[nid] = n
	}

	if _, seen := nodeSet[genIDs[0].String()]; seen {
		t.Fatal("Gen0 at depth 12 must NOT be returned when server clamps max_depth = 10")
	}
	if _, seen := nodeSet[genIDs[11].String()]; !seen || nodeSet[genIDs[11].String()].GetRedacted() == nil {
		t.Fatalf("expected non-owned parent Gen11 strictly RedactedLineageNode, got %+v", nodeSet[genIDs[11].String()])
	}
	if _, seen := nodeSet[childVisibleID.String()]; !seen || nodeSet[childVisibleID.String()].GetOwned() == nil {
		t.Fatal("expected VisibleChild returned as OwnedLineageNode")
	}
	if _, seen := nodeSet[childHiddenID.String()]; seen {
		t.Fatal("subclinical CONCEIVED child must NOT appear under REALISTIC_FOG")
	}
	for _, forbidden := range []uuid.UUID{extGrandID, extOtherPartnerID, extHalfSibID} {
		if _, seen := nodeSet[forbidden.String()]; seen {
			t.Fatalf("non-owned co-parent lateral relative %s leaked into lineage tree!", forbidden)
		}
	}

	// 2) CLINICAL_TRANSPARENT reveals subclinical CONCEIVED child.
	transResp, err := lineageClient.GetCharacterLineageTree(ctx, &characterv1.GetCharacterLineageTreeRequest{
		Actor:            userAActor,
		FocalCharacterId: &commonv1.Uuid{Value: focalID.String()},
		AncestorDepth:    2,
		DescendantDepth:  2,
		DiscoveryMode:    characterv1.DiscoveryMode_DISCOVERY_MODE_CLINICAL_TRANSPARENT,
	})
	if err != nil {
		t.Fatalf("GetCharacterLineageTree(CLINICAL_TRANSPARENT): %v", err)
	}
	foundSubclinical := false
	for _, n := range transResp.GetNodes() {
		if n.GetOwned() != nil && n.GetOwned().GetUuid().GetValue() == childHiddenID.String() {
			foundSubclinical = true
		}
	}
	if !foundSubclinical {
		t.Fatal("expected CLINICAL_TRANSPARENT to include subclinical CONCEIVED child")
	}

	// 3) ExpandLineageBranch from owned Gen10 (depth 2) expands upward respecting 10-hop total limit.
	expResp, err := lineageClient.ExpandLineageBranch(ctx, &characterv1.ExpandLineageBranchRequest{
		Actor:             userAActor,
		FocalCharacterId:  &commonv1.Uuid{Value: focalID.String()},
		AnchorCharacterId: &commonv1.Uuid{Value: genIDs[10].String()},
		Direction:         characterv1.LineageBranchDirection_LINEAGE_BRANCH_DIRECTION_ANCESTORS,
		AdditionalDepth:   10,
	})
	if err != nil {
		t.Fatalf("ExpandLineageBranch: %v", err)
	}
	if len(expResp.GetNodes()) != 8 { // Gen9..Gen2 (depth 3..10 from focal)
		t.Fatalf("expected 8 expanded ancestor nodes (capped at total depth 10), got %d", len(expResp.GetNodes()))
	}

	// 4) ListPlayerLineageRoots, ListCharacterChildren, and GetGroupLineageTree.
	rootsResp, err := lineageClient.ListPlayerLineageRoots(ctx, &characterv1.ListPlayerLineageRootsRequest{Actor: userAActor})
	if err != nil || len(rootsResp.GetRoots()) == 0 {
		t.Fatalf("ListPlayerLineageRoots failed: %+v err=%v", rootsResp, err)
	}
	childrenResp, err := lineageClient.ListCharacterChildren(ctx, &characterv1.ListCharacterChildrenRequest{
		Actor:             userAActor,
		ParentCharacterId: &commonv1.Uuid{Value: focalID.String()},
		DiscoveryMode:     characterv1.DiscoveryMode_DISCOVERY_MODE_REALISTIC_FOG,
	})
	if err != nil || len(childrenResp.GetChildren()) != 1 || childrenResp.GetChildren()[0].GetCoparent().GetRedacted() == nil {
		t.Fatalf("ListCharacterChildren unexpected: %+v err=%v", childrenResp, err)
	}
	gmResp, err := lineageClient.GetGroupLineageTree(ctx, &characterv1.GetGroupLineageTreeRequest{
		Actor:   &commonv1.ActorContext{UserId: &commonv1.Uuid{Value: gmID.String()}, Role: commonv1.Role_ROLE_GAME_MASTER},
		GroupId: &commonv1.Uuid{Value: groupID.String()},
	})
	if err != nil || len(gmResp.GetNodes()) < 3 {
		t.Fatalf("GetGroupLineageTree unexpected: %+v err=%v", gmResp, err)
	}
}

func TestIntegrationCharacterTransfersLifecycleExpiryProlongAndSeal(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()

	env, appPool, keyRing, repo := setupP208IntegrationRepo(ctx, t)

	// Connect real NATS JetStream + SIMULATION_LIFECYCLE + USERS_GOVERNANCE streams + OutboxRelay + GovernanceEventConsumer!
	natsCfg := sharedcfg.NATSConfig{
		URL:            env.natsURL,
		ConnectTimeout: 5 * time.Second,
		ReconnectWait:  time.Second,
		DrainTimeout:   5 * time.Second,
		TLSMinVersion:  "1.3",
	}
	nc, js, err := outbox.ConnectNATS(sharedcfg.EnvironmentLocal, natsCfg, env.regEncCfg, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatalf("ConnectNATS: %v", err)
	}
	defer nc.Close()

	if _, sErr := outbox.EnsureSimulationLifecycleStream(ctx, js, svccfg.DefaultOutboxStreamName, 1); sErr != nil {
		t.Fatalf("EnsureSimulationLifecycleStream: %v", sErr)
	}
	if _, sErr := js.CreateOrUpdateStream(ctx, jetstream.StreamConfig{
		Name:     "USERS_GOVERNANCE",
		Subjects: []string{"user.>", "group.>"},
	}); sErr != nil {
		t.Fatalf("CreateOrUpdateStream(USERS_GOVERNANCE): %v", sErr)
	}

	outboxStore, err := repository.NewOutboxStore(appPool, keyRing)
	if err != nil {
		t.Fatalf("NewOutboxStore: %v", err)
	}
	pub, err := outbox.NewJetStreamPublisher(js, nil)
	if err != nil {
		t.Fatalf("NewJetStreamPublisher: %v", err)
	}
	relay, err := outbox.NewRelay(outboxStore, pub, svccfg.OutboxConfig{
		StreamName:     "SIMULATION_LIFECYCLE",
		PollInterval:   50 * time.Millisecond,
		BatchSize:      50,
		PublishTimeout: 5 * time.Second,
	}, slog.New(slog.DiscardHandler), nil)
	if err != nil {
		t.Fatalf("NewRelay: %v", err)
	}
	if err := relay.Start(ctx); err != nil {
		t.Fatalf("relay.Start: %v", err)
	}
	defer func() { _ = relay.Shutdown(context.Background()) }()

	govCons, err := service.NewGovernanceEventConsumer(js, repo, relay, svccfg.GovernanceConsumerConfig{
		StreamName:   "USERS_GOVERNANCE",
		ConsumerName: "char-reg-int-gov",
		PollTimeout:  500 * time.Millisecond,
		BatchSize:    16,
	}, "0.2.0", slog.New(slog.DiscardHandler), nil)
	if err != nil {
		t.Fatalf("NewGovernanceEventConsumer: %v", err)
	}
	if err := govCons.Start(ctx); err != nil {
		t.Fatalf("govCons.Start: %v", err)
	}
	defer func() { _ = govCons.Shutdown(context.Background()) }()

	userA := mustIntUUIDv7(t)
	userB := mustIntUUIDv7(t)
	userC := mustIntUUIDv7(t)
	scientistID := mustIntUUIDv7(t)
	gmID := mustIntUUIDv7(t)
	groupID := mustIntUUIDv7(t)
	group2ID := mustIntUUIDv7(t)

	clk := &adjustableClock{now: time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)}
	authz := &integrationAuthorizer{
		groupStatuses: map[uuid.UUID]string{
			groupID:  "GROUP_STATUS_ACTIVE",
			group2ID: "GROUP_STATUS_ACTIVE",
		},
		managingGMs: map[uuid.UUID]uuid.UUID{
			groupID:  gmID,
			group2ID: gmID,
		},
		deniedUsers: map[uuid.UUID]domain.Role{
			scientistID: domain.RoleScientist,
		},
	}
	seatClient := &integrationGroupSeat{}
	blockChecker := &integrationBlockChecker{}

	svc, err := service.NewRegistryService(
		repo, nil, relay, "0.2.0",
		service.WithAuthorizer(authz),
		service.WithGroupSeatClient(seatClient),
		service.WithChatBlockChecker(blockChecker),
		service.WithClock(clk),
	)
	if err != nil {
		t.Fatalf("NewRegistryService: %v", err)
	}
	_, transferClient, regClient := startLocalGRPCForIntegration(t, svc)

	// Seed 4 characters: offGroupChar, inGroupChar1, inGroupChar2, govSealChar.
	offGroupChar := mustIntUUIDv7(t)
	inGroupChar1 := mustIntUUIDv7(t)
	inGroupChar2 := mustIntUUIDv7(t)
	govSealChar := mustIntUUIDv7(t)
	dob := domain.SimDate{Year: 1995, Month: 1, Day: 1}
	for _, item := range []struct {
		id    uuid.UUID
		name  string
		owner uuid.UUID
		group *uuid.UUID
	}{
		{offGroupChar, "OffGroupHero", userA, nil},
		{inGroupChar1, "InGroupHeroOne", userA, &groupID},
		{inGroupChar2, "InGroupHeroTwo", userA, &groupID},
		{govSealChar, "ArchiveSealHero", userA, &group2ID},
	} {
		if cErr := repo.CreateCharacter(ctx, repository.CreateCharacterParams{
			Identity: domain.CharacterIdentity{
				ID: item.id, OwnerUserID: &item.owner, CreationSource: domain.CreationSourceSystemSeed,
				Name: item.name, Gender: domain.GenderFemale, BloodType: domain.BloodTypeAPos,
				LifecycleState: domain.LifecycleAlive, LifeSimulationStatus: domain.LifeSimulationStatusLiveSimulating,
				DateOfBirth: &dob,
			},
		}); cErr != nil {
			t.Fatalf("CreateCharacter(%s): %v", item.name, cErr)
		}
		if item.group != nil {
			if _, pErr := appPool.Exec(ctx, `
				INSERT INTO character_registry.group_character_participations (
					id, group_id, character_id, participation_role, simulation_mode,
					activated_by_user_id, entry_sim_date, status
				) VALUES ($1, $2, $3, 'PLAYER_CHARACTER', 'LIVE_PRIMARY', $4, DATE '1996-01-01', 'ACTIVE')
			`, mustIntUUIDv7(t), *item.group, item.id, item.owner); pErr != nil {
				t.Fatalf("insert group participation(%s): %v", item.name, pErr)
			}
		}
	}

	actorA := &commonv1.ActorContext{UserId: &commonv1.Uuid{Value: userA.String()}, Role: commonv1.Role_ROLE_PLAYER}
	actorB := &commonv1.ActorContext{UserId: &commonv1.Uuid{Value: userB.String()}, Role: commonv1.Role_ROLE_PLAYER}
	actorC := &commonv1.ActorContext{UserId: &commonv1.Uuid{Value: userC.String()}, Role: commonv1.Role_ROLE_PLAYER}
	actorGM := &commonv1.ActorContext{UserId: &commonv1.Uuid{Value: gmID.String()}, Role: commonv1.Role_ROLE_GAME_MASTER, MfaVerified: true}

	// 1) OUTSIDE_GROUP GIFT: immediate irreversibility upon dual acceptance.
	giftResp, err := transferClient.InitiateTransfer(ctx, &characterv1.InitiateTransferRequest{
		Actor:              actorA,
		CharacterId:        &commonv1.Uuid{Value: offGroupChar.String()},
		TransferType:       characterv1.TransferType_TRANSFER_TYPE_GIFT,
		CounterpartyUserId: &commonv1.Uuid{Value: userB.String()},
		Note:               "Enjoy off-group lineage",
	})
	if err != nil || giftResp.GetTransfer().GetTransferScope() != characterv1.TransferScope_TRANSFER_SCOPE_OUTSIDE_GROUP {
		t.Fatalf("InitiateTransfer(OUTSIDE_GROUP) unexpected: %+v err=%v", giftResp, err)
	}
	giftDone, err := transferClient.AcceptTransfer(ctx, &characterv1.AcceptTransferRequest{
		Actor:      actorB,
		TransferId: giftResp.GetTransfer().GetTransferId(),
	})
	if err != nil || giftDone.GetTransfer().GetStatus() != characterv1.TransferStatus_TRANSFER_STATUS_COMPLETED ||
		giftDone.GetTransfer().GetIsReversible() || giftDone.GetTransfer().GetIrreversibleAt() == nil {
		t.Fatalf("expected immediate irreversibility on OUTSIDE_GROUP accept: %+v err=%v", giftDone, err)
	}

	// 2) SCIENTIST denied & chat.user_blocks blocks REQUEST.
	if _, sErr := transferClient.InitiateTransfer(ctx, &characterv1.InitiateTransferRequest{
		Actor: actorB, CharacterId: &commonv1.Uuid{Value: offGroupChar.String()},
		TransferType: characterv1.TransferType_TRANSFER_TYPE_GIFT, CounterpartyUserId: &commonv1.Uuid{Value: scientistID.String()},
	}); status.Code(sErr) != codes.PermissionDenied {
		t.Fatalf("expected SCIENTIST counterparty PermissionDenied, got %v", sErr)
	}

	blockChecker.mu.Lock()
	blockChecker.blocked = true
	blockChecker.mu.Unlock()
	if _, bErr := transferClient.InitiateTransfer(ctx, &characterv1.InitiateTransferRequest{
		Actor: actorC, CharacterId: &commonv1.Uuid{Value: inGroupChar1.String()},
		TransferType: characterv1.TransferType_TRANSFER_TYPE_REQUEST, CounterpartyUserId: &commonv1.Uuid{Value: userA.String()},
	}); status.Code(bErr) != codes.PermissionDenied {
		t.Fatalf("expected blocked REQUEST PermissionDenied, got %v", bErr)
	}
	blockChecker.mu.Lock()
	blockChecker.blocked = false
	blockChecker.mu.Unlock()

	// 3) Initiate PENDING REQUEST, test single-PENDING conflict, non-initiator prolongation denial,
	// 3x prolongation success, 4th prolongation rejection, and 7d lazy expiration!
	reqResp, err := transferClient.InitiateTransfer(ctx, &characterv1.InitiateTransferRequest{
		Actor:              actorB,
		CharacterId:        &commonv1.Uuid{Value: inGroupChar1.String()},
		TransferType:       characterv1.TransferType_TRANSFER_TYPE_REQUEST,
		CounterpartyUserId: &commonv1.Uuid{Value: userA.String()},
	})
	if err != nil || reqResp.GetTransfer().GetTransferScope() != characterv1.TransferScope_TRANSFER_SCOPE_IN_GROUP {
		t.Fatalf("InitiateTransfer(IN_GROUP REQUEST) failed: %+v err=%v", reqResp, err)
	}
	if _, confErr := transferClient.InitiateTransfer(ctx, &characterv1.InitiateTransferRequest{
		Actor: actorC, CharacterId: &commonv1.Uuid{Value: inGroupChar1.String()},
		TransferType: characterv1.TransferType_TRANSFER_TYPE_REQUEST, CounterpartyUserId: &commonv1.Uuid{Value: userA.String()},
	}); status.Code(confErr) != codes.AlreadyExists {
		t.Fatalf("expected partial unique single-PENDING AlreadyExists, got %v", confErr)
	}

	// Non-initiator (userA) cannot prolong initiator userB's REQUEST.
	if _, pErr := transferClient.ProlongTransfer(ctx, &characterv1.ProlongTransferRequest{
		Actor: actorA, TransferId: reqResp.GetTransfer().GetTransferId(),
	}); status.Code(pErr) != codes.PermissionDenied {
		t.Fatalf("expected non-initiator prolongation PermissionDenied, got %v", pErr)
	}

	// Initiator prolongs 1x, 2x, 3x -> 4th rejected!
	for i := int32(1); i <= 3; i++ {
		pr, pErr := transferClient.ProlongTransfer(ctx, &characterv1.ProlongTransferRequest{
			Actor: actorB, TransferId: reqResp.GetTransfer().GetTransferId(),
		})
		if pErr != nil || pr.GetTransfer().GetProlongationCount() != i {
			t.Fatalf("prolong #%d failed: %+v err=%v", i, pr, pErr)
		}
	}
	if _, p4Err := transferClient.ProlongTransfer(ctx, &characterv1.ProlongTransferRequest{
		Actor: actorB, TransferId: reqResp.GetTransfer().GetTransferId(),
	}); status.Code(p4Err) != codes.FailedPrecondition {
		t.Fatalf("expected 4th prolongation FailedPrecondition, got %v", p4Err)
	}

	// Advance clock past 28d -> AcceptTransfer lazily expires it & releases single-PENDING lock!
	clk.Advance(29 * 24 * time.Hour)
	if _, accExpErr := transferClient.AcceptTransfer(ctx, &characterv1.AcceptTransferRequest{
		Actor: actorA, TransferId: reqResp.GetTransfer().GetTransferId(),
	}); status.Code(accExpErr) != codes.FailedPrecondition {
		t.Fatalf("expected lazy expiry FailedPrecondition on late AcceptTransfer, got %v", accExpErr)
	}
	getExpired, err := transferClient.GetTransfer(ctx, &characterv1.GetTransferRequest{
		Actor: actorA, TransferId: reqResp.GetTransfer().GetTransferId(),
	})
	if err != nil || getExpired.GetTransfer().GetStatus() != characterv1.TransferStatus_TRANSFER_STATUS_EXPIRED {
		t.Fatalf("expected persisted EXPIRED status after lazy expiry, got %+v err=%v", getExpired, err)
	}

	// 4) Active-Group LIFO GM reversal vs. post-ArchiveGroup permanent lock!
	// Record an attribute history entry on inGroupChar1 to verify zero biological rollback on GM reversal.
	if _, histErr := svc.AppendAttributeHistory(ctx, service.AppendHistoryCommand{
		Actor:           &domain.Actor{UserID: gmID, Role: domain.RoleGameMaster, MFAVerified: true},
		CharacterID:     inGroupChar1,
		SourceGroupID:   &groupID,
		EffectiveAtSim:  time.Date(1997, 3, 1, 0, 0, 0, 0, time.UTC),
		AttributeDomain: domain.AttributeDomainAnthropometric,
		AttributeKey:    "weight_kg",
		NewValueJSON:    []byte(`62.0`),
		ChangeSource:    domain.HistorySourceGMAdjustment,
	}); histErr != nil {
		t.Fatalf("seed character_attribute_history: %v", histErr)
	}

	t1Init, err := transferClient.InitiateTransfer(ctx, &characterv1.InitiateTransferRequest{
		Actor: actorA, CharacterId: &commonv1.Uuid{Value: inGroupChar1.String()},
		TransferType: characterv1.TransferType_TRANSFER_TYPE_GIFT, CounterpartyUserId: &commonv1.Uuid{Value: userB.String()},
	})
	if err != nil {
		t.Fatalf("t1 init: %v", err)
	}
	t1Done, err := transferClient.AcceptTransfer(ctx, &characterv1.AcceptTransferRequest{
		Actor: actorB, TransferId: t1Init.GetTransfer().GetTransferId(),
	})
	if err != nil || !t1Done.GetTransfer().GetIsReversible() {
		t.Fatalf("t1 accept failed: %+v err=%v", t1Done, err)
	}

	clk.Advance(time.Minute)
	t2Init, err := transferClient.InitiateTransfer(ctx, &characterv1.InitiateTransferRequest{
		Actor: actorB, CharacterId: &commonv1.Uuid{Value: inGroupChar1.String()},
		TransferType: characterv1.TransferType_TRANSFER_TYPE_GIFT, CounterpartyUserId: &commonv1.Uuid{Value: userC.String()},
	})
	if err != nil {
		t.Fatalf("t2 init: %v", err)
	}
	t2Done, err := transferClient.AcceptTransfer(ctx, &characterv1.AcceptTransferRequest{
		Actor: actorC, TransferId: t2Init.GetTransfer().GetTransferId(),
	})
	if err != nil {
		t.Fatalf("t2 accept failed: %v", err)
	}

	// LIFO guard rejects reverting t1 while t2 is the latest completed transfer.
	if _, lifoErr := transferClient.RevertGroupTransfer(ctx, &characterv1.RevertGroupTransferRequest{
		Actor: actorGM, GroupId: &commonv1.Uuid{Value: groupID.String()},
		TransferId: t1Done.GetTransfer().GetTransferId(), ReversionReason: "Out of order",
	}); status.Code(lifoErr) != codes.FailedPrecondition {
		t.Fatalf("expected LIFO FailedPrecondition reverting t1 before t2, got %v", lifoErr)
	}

	// Revert t2 -> C back to B, then t1 -> B back to A.
	if _, r2Err := transferClient.RevertGroupTransfer(ctx, &characterv1.RevertGroupTransferRequest{
		Actor: actorGM, GroupId: &commonv1.Uuid{Value: groupID.String()},
		TransferId: t2Done.GetTransfer().GetTransferId(), ReversionReason: "Campaign rewind step 1",
	}); r2Err != nil {
		t.Fatalf("revert t2: %v", r2Err)
	}
	if _, r1Err := transferClient.RevertGroupTransfer(ctx, &characterv1.RevertGroupTransferRequest{
		Actor: actorGM, GroupId: &commonv1.Uuid{Value: groupID.String()},
		TransferId: t1Done.GetTransfer().GetTransferId(), ReversionReason: "Campaign rewind step 2",
	}); r1Err != nil {
		t.Fatalf("revert t1: %v", r1Err)
	}

	var histCount int
	if qErr := appPool.QueryRow(ctx, `SELECT COUNT(*)::int FROM character_registry.character_attribute_history WHERE character_id = $1`, inGroupChar1).Scan(&histCount); qErr != nil || histCount != 1 {
		t.Fatalf("expected biological history untouched after GM reversal, got count=%d err=%v", histCount, qErr)
	}

	// Complete t3 on inGroupChar1 + open pending t4 on inGroupChar2, then ArchiveGroup -> SealGroupTransfersIrreversible!
	t3Init, err := transferClient.InitiateTransfer(ctx, &characterv1.InitiateTransferRequest{
		Actor: actorA, CharacterId: &commonv1.Uuid{Value: inGroupChar1.String()},
		TransferType: characterv1.TransferType_TRANSFER_TYPE_GIFT, CounterpartyUserId: &commonv1.Uuid{Value: userB.String()},
	})
	if err != nil {
		t.Fatalf("t3 init: %v", err)
	}
	t3Done, err := transferClient.AcceptTransfer(ctx, &characterv1.AcceptTransferRequest{
		Actor: actorB, TransferId: t3Init.GetTransfer().GetTransferId(),
	})
	if err != nil {
		t.Fatalf("t3 accept: %v", err)
	}
	t4Init, err := transferClient.InitiateTransfer(ctx, &characterv1.InitiateTransferRequest{
		Actor: actorA, CharacterId: &commonv1.Uuid{Value: inGroupChar2.String()},
		TransferType: characterv1.TransferType_TRANSFER_TYPE_GIFT, CounterpartyUserId: &commonv1.Uuid{Value: userB.String()},
	})
	if err != nil {
		t.Fatalf("t4 init: %v", err)
	}

	authz.mu.Lock()
	authz.groupStatuses[groupID] = "GROUP_STATUS_ARCHIVED"
	authz.mu.Unlock()

	sealResp, err := regClient.SealGroupTransfersIrreversible(ctx, &characterv1.SealGroupTransfersIrreversibleRequest{
		GroupId:    &commonv1.Uuid{Value: groupID.String()},
		ArchivedAt: timestamppb.New(clk.Now()),
	})
	if err != nil || sealResp.GetSealedTransferCount() != 1 || sealResp.GetCancelledPendingCount() != 1 {
		t.Fatalf("expected sealed=1 cancelled=1 on SealGroupTransfersIrreversible, got %+v err=%v", sealResp, err)
	}

	// Attempting GM reversal after Group archival is permanently rejected!
	if _, postArchErr := transferClient.RevertGroupTransfer(ctx, &characterv1.RevertGroupTransferRequest{
		Actor: actorGM, GroupId: &commonv1.Uuid{Value: groupID.String()},
		TransferId: t3Done.GetTransfer().GetTransferId(), ReversionReason: "Too late",
	}); status.Code(postArchErr) != codes.FailedPrecondition {
		t.Fatalf("expected post-archival GM reversal rejected with FailedPrecondition, got %v", postArchErr)
	}
	t4State, err := transferClient.GetTransfer(ctx, &characterv1.GetTransferRequest{
		Actor: actorA, TransferId: t4Init.GetTransfer().GetTransferId(),
	})
	if err != nil || t4State.GetTransfer().GetStatus() != characterv1.TransferStatus_TRANSFER_STATUS_CANCELLED ||
		t4State.GetTransfer().GetCancellationReason() != characterv1.TransferCancellationReason_TRANSFER_CANCELLATION_REASON_GROUP_ENDED {
		t.Fatalf("expected t4 cancelled with GROUP_ENDED, got %+v err=%v", t4State, err)
	}

	// 5) Also verify GovernanceEventConsumer seals group2ID asynchronously via real NATS USERS_GOVERNANCE group.archived!
	g2Init, err := transferClient.InitiateTransfer(ctx, &characterv1.InitiateTransferRequest{
		Actor: actorA, CharacterId: &commonv1.Uuid{Value: govSealChar.String()},
		TransferType: characterv1.TransferType_TRANSFER_TYPE_GIFT, CounterpartyUserId: &commonv1.Uuid{Value: userB.String()},
	})
	if err != nil {
		t.Fatalf("g2Init: %v", err)
	}
	g2Done, err := transferClient.AcceptTransfer(ctx, &characterv1.AcceptTransferRequest{
		Actor: actorB, TransferId: g2Init.GetTransfer().GetTransferId(),
	})
	if err != nil || !g2Done.GetTransfer().GetIsReversible() {
		t.Fatalf("g2Done expected reversible before archive: %+v err=%v", g2Done, err)
	}

	archAny, _ := anypb.New(&useradminv1.GroupArchivedEvent{
		GroupId:    &commonv1.Uuid{Value: group2ID.String()},
		ArchivedAt: timestamppb.New(clk.Now()),
	})
	archEnv, _ := proto.Marshal(&commonv1.EventEnvelope{
		EventId:       &commonv1.Uuid{Value: mustIntUUIDv7(t).String()},
		Subject:       "group.archived",
		CorrelationId: &commonv1.Uuid{Value: mustIntUUIDv7(t).String()},
		Payload:       archAny,
	})
	if _, pubErr := js.Publish(ctx, "group.archived", archEnv); pubErr != nil {
		t.Fatalf("publish group.archived to USERS_GOVERNANCE: %v", pubErr)
	}

	deadline := time.Now().Add(10 * time.Second)
	var sealedViaNATS bool
	for time.Now().Before(deadline) {
		g2State, gErr := transferClient.GetTransfer(ctx, &characterv1.GetTransferRequest{
			Actor: actorA, TransferId: g2Done.GetTransfer().GetTransferId(),
		})
		if gErr == nil && !g2State.GetTransfer().GetIsReversible() && g2State.GetTransfer().GetIrreversibleAt() != nil {
			sealedViaNATS = true
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !sealedViaNATS {
		t.Fatal("expected GovernanceEventConsumer to seal group2ID transfer permanently non-reversible via group.archived")
	}

	// Verify SIMULATION_LIFECYCLE stream received transfer lifecycle events from OutboxRelay.
	if _, fErr := relay.FlushOnce(ctx); fErr != nil {
		t.Fatalf("relay.FlushOnce: %v", fErr)
	}
	si, err := js.Stream(ctx, "SIMULATION_LIFECYCLE")
	if err != nil {
		t.Fatalf("lookup SIMULATION_LIFECYCLE stream: %v", err)
	}
	info, err := si.Info(ctx)
	if err != nil || info.State.Msgs == 0 {
		t.Fatalf("expected outbox relay to publish transfer events onto SIMULATION_LIFECYCLE, got msgs=%d err=%v", info.State.Msgs, err)
	}
}
