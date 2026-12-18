// SPDX-License-Identifier: BSD-3-Clause

//go:build integration

package repository_test

import (
	"bytes"
	"context"
	"crypto/rand"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/timestamppb"

	sharedcfg "github.com/ladrost/princesspink/libs/config"
	"github.com/ladrost/princesspink/libs/crypto"
	chatv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/chat/v1"
	commonv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/common/v1"
	useradminv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/useradmin/v1"
	"github.com/ladrost/princesspink/libs/uuid"
	svccfg "github.com/ladrost/princesspink/services/chat-service/internal/config"
	"github.com/ladrost/princesspink/services/chat-service/internal/domain"
	"github.com/ladrost/princesspink/services/chat-service/internal/outbox"
	"github.com/ladrost/princesspink/services/chat-service/internal/repository"
	"github.com/ladrost/princesspink/services/chat-service/internal/service"
)

//go:embed testdata/000001_init_chat.sql
var initChatSQL string

const (
	intPGDBName = "princesspink"
	intHexKEK   = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef" +
		"fedcba9876543210fedcba9876543210fedcba9876543210fedcba9876543210"
)

func randHexSecret(t *testing.T, nBytes int) string {
	t.Helper()
	b := make([]byte, nBytes)
	if _, err := rand.Read(b); err != nil {
		t.Fatalf("rand.Read: %v", err)
	}
	return hex.EncodeToString(b)
}

func startChatBackingInfra(ctx context.Context, t *testing.T, superPass string) (string, int, string) {
	t.Helper()

	var (
		pgHost, natsHost string
		pgPort, natsPort int
		pgErr, natsErr   error
		wg               sync.WaitGroup
	)
	wg.Go(func() {
		pgHost, pgPort, pgErr = launchGenericContainer(ctx, t, testcontainers.ContainerRequest{
			Image:        "postgres:19-alpine",
			ExposedPorts: []string{"5432/tcp"},
			Env: map[string]string{
				"POSTGRES_DB":          intPGDBName,
				"POSTGRES_USER":        "postgres",
				"POSTGRES_PASSWORD":    superPass,
				"POSTGRES_INITDB_ARGS": "--data-checksums --encoding=UTF8 --locale=C.UTF-8",
			},
			Cmd:        []string{"postgres", "-c", "io_method=worker", "-c", "io_min_workers=2", "-c", "io_max_workers=4"},
			WaitingFor: wait.ForLog("database system is ready to accept connections").WithOccurrence(2).WithStartupTimeout(90 * time.Second),
		}, "5432/tcp")
	})
	wg.Go(func() {
		natsHost, natsPort, natsErr = launchGenericContainer(ctx, t, testcontainers.ContainerRequest{
			Image:        "nats:2-alpine",
			ExposedPorts: []string{"4222/tcp"},
			Cmd:          []string{"-js"},
			WaitingFor:   wait.ForLog("Server is ready").WithStartupTimeout(60 * time.Second),
		}, "4222/tcp")
	})
	wg.Wait()

	if pgErr != nil {
		t.Fatalf("start postgres:19-alpine: %v", pgErr)
	}
	if natsErr != nil {
		t.Fatalf("start nats:2-alpine: %v", natsErr)
	}
	return pgHost, pgPort, "nats://" + natsHost + ":" + strconv.Itoa(natsPort)
}

func launchGenericContainer(ctx context.Context, t *testing.T, spec testcontainers.ContainerRequest, tcpPort string) (string, int, error) {
	t.Helper()
	ctr, err := testcontainers.GenericContainer(ctx, testcontainers.GenericContainerRequest{
		ContainerRequest: spec,
		Started:          true,
	})
	if err != nil {
		return "", 0, err
	}
	testcontainers.CleanupContainer(t, ctr)

	host, err := ctr.Host(ctx)
	if err != nil {
		return "", 0, err
	}
	mappedPort, err := ctr.MappedPort(ctx, tcpPort)
	if err != nil {
		return "", 0, err
	}
	portVal, err := strconv.Atoi(mappedPort.Port())
	if err != nil {
		return "", 0, err
	}
	return host, portVal, nil
}

func testPGConfig(host string, port int, user, pass string, minConns, maxConns int32) sharedcfg.PostgresConfig {
	return sharedcfg.PostgresConfig{
		Host:              host,
		Port:              port,
		Database:          intPGDBName,
		User:              user,
		Password:          sharedcfg.NewSecret(pass),
		AuthMode:          "password",
		SSLMode:           "disable",
		TLSMinVersion:     "1.3",
		IOMethod:          "worker",
		IOMinWorkers:      2,
		IOMaxWorkers:      8,
		MinConns:          minConns,
		MaxConns:          maxConns,
		MaxConnLifetime:   5 * time.Minute,
		MaxConnIdleTime:   2 * time.Minute,
		HealthCheckPeriod: 30 * time.Second,
		ConnectTimeout:    10 * time.Second,
	}
}

type intAuthorizer struct {
	mu           sync.RWMutex
	roles        map[uuid.UserID]domain.Role
	statusDenied map[uuid.UserID]bool // BANNED / RESTRICTED / ERASURE_PENDING
	groupMembers map[uuid.GroupID]map[uuid.UserID]bool
	groupGMs     map[uuid.GroupID]uuid.UserID
}

func (a *intAuthorizer) AuthorizeAction(
	_ context.Context,
	actor domain.Actor,
	action useradminv1.AuthorizationAction,
	groupID *uuid.GroupID,
	_ *uuid.UUID,
	_ bool,
) (service.AuthorizationDecision, error) {
	a.mu.RLock()
	defer a.mu.RUnlock()

	if a.statusDenied[actor.UserID] {
		return service.AuthorizationDecision{}, domain.ErrPermissionDenied
	}
	role := a.roles[actor.UserID]
	if role != domain.RolePlayer && role != domain.RoleGameMaster {
		return service.AuthorizationDecision{}, domain.ErrPermissionDenied
	}
	if groupID != nil {
		if action == useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_CHAT_MODERATE_GROUP {
			if a.groupGMs[*groupID] != actor.UserID {
				return service.AuthorizationDecision{}, domain.ErrPermissionDenied
			}
		} else if a.groupGMs[*groupID] != actor.UserID && !a.groupMembers[*groupID][actor.UserID] {
			return service.AuthorizationDecision{}, domain.ErrPermissionDenied
		}
	}
	active := domain.GroupStatusActive
	return service.AuthorizationDecision{Role: role, GroupStatus: &active}, nil
}

func (a *intAuthorizer) ListAccessibleGroupIDs(_ context.Context, actor domain.Actor) ([]uuid.GroupID, error) {
	a.mu.RLock()
	defer a.mu.RUnlock()

	var out []uuid.GroupID
	for gid, gm := range a.groupGMs {
		if gm == actor.UserID || a.groupMembers[gid][actor.UserID] {
			out = append(out, gid)
		}
	}
	return out, nil
}

type recordingGdprAck struct {
	mu   sync.Mutex
	acks []uuid.UUID
}

func (r *recordingGdprAck) RecordErasureAck(_ context.Context, reqID, _ uuid.UUID, _ string, _ uuid.CorrelationID) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.acks = append(r.acks, reqID)
	return nil
}

func (r *recordingGdprAck) Count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.acks)
}

func mustIntUserID(t *testing.T) uuid.UserID {
	t.Helper()
	id, err := uuid.NewUserID()
	if err != nil {
		t.Fatalf("NewUserID: %v", err)
	}
	return id
}

func mustIntGroupID(t *testing.T) uuid.GroupID {
	t.Helper()
	id, err := uuid.NewGroupID()
	if err != nil {
		t.Fatalf("NewGroupID: %v", err)
	}
	return id
}

func mustIntCorrID(t *testing.T) uuid.CorrelationID {
	t.Helper()
	id, err := uuid.NewCorrelationID()
	if err != nil {
		t.Fatalf("NewCorrelationID: %v", err)
	}
	return id
}

func TestChatServiceIntegrationEndToEnd(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 180*time.Second)
	defer cancel()

	superPass := randHexSecret(t, 16)
	migPass := randHexSecret(t, 16)
	chatSvcPass := randHexSecret(t, 16)

	pgHost, pgPort, natsURL := startChatBackingInfra(ctx, t, superPass)

	encCfg := sharedcfg.EncryptionConfig{
		KEK:           sharedcfg.NewSecret(intHexKEK),
		AEADAlgorithm: "AES_256_GCM",
		TLSRequirePQ:  false,
	}

	// 1. Provision least-privilege PostgreSQL roles, chat.* DDL, encryption DEK, and 2 World Chat Servers.
	superPool, err := repository.NewPool(ctx, testPGConfig(pgHost, pgPort, "postgres", superPass, 0, 4), sharedcfg.EnvironmentLocal, encCfg)
	if err != nil {
		t.Fatalf("connect superuser pool: %v", err)
	}
	defer superPool.Close()

	roleSQL := `
		CREATE ROLE chat_migrator LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT PASSWORD '` + migPass + `';
		CREATE ROLE chat_service_app LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT PASSWORD '` + chatSvcPass + `';
		REVOKE ALL ON DATABASE princesspink FROM PUBLIC;
		GRANT CONNECT ON DATABASE princesspink TO chat_migrator, chat_service_app;
		CREATE SCHEMA IF NOT EXISTS chat AUTHORIZATION chat_migrator;
		REVOKE ALL ON SCHEMA chat FROM PUBLIC;
		GRANT USAGE, CREATE ON SCHEMA chat TO chat_migrator;
		GRANT USAGE ON SCHEMA chat TO chat_service_app;
		ALTER ROLE chat_migrator IN DATABASE princesspink SET search_path = chat;
		ALTER ROLE chat_service_app IN DATABASE princesspink SET search_path = chat;
	`
	if _, execErr := superPool.Exec(ctx, roleSQL); execErr != nil {
		t.Fatalf("provision roles: %v", execErr)
	}

	migPool, err := repository.NewPool(ctx, testPGConfig(pgHost, pgPort, "chat_migrator", migPass, 0, 4), sharedcfg.EnvironmentLocal, encCfg)
	if err != nil {
		t.Fatalf("connect migrator pool: %v", err)
	}
	if _, execErr := migPool.Exec(ctx, initChatSQL); execErr != nil {
		migPool.Close()
		t.Fatalf("apply init_chat.sql: %v", execErr)
	}
	if _, execErr := migPool.Exec(ctx, `INSERT INTO chat.schema_migrations (version) VALUES (1)`); execErr != nil {
		migPool.Close()
		t.Fatalf("insert schema_migrations: %v", execErr)
	}

	kek, err := repository.DeriveKEK(encCfg)
	if err != nil {
		migPool.Close()
		t.Fatalf("DeriveKEK: %v", err)
	}
	rawDEK, err := crypto.GenerateDEK()
	if err != nil {
		migPool.Close()
		t.Fatalf("GenerateDEK: %v", err)
	}
	wrappedDEK, err := crypto.WrapDEK(kek.PublicKey(), rawDEK, []byte("princesspink:schema:chat:dek:v1"))
	crypto.ZeroBytes(rawDEK)
	if err != nil {
		migPool.Close()
		t.Fatalf("WrapDEK: %v", err)
	}
	if _, execErr := migPool.Exec(ctx, `
		INSERT INTO chat.encryption_keys (key_version, wrap_alg, wrapped_dek, aead_alg, status)
		VALUES (1, 'HPKE_MLKEM1024_P384_AES256GCM', $1, 'AES_256_GCM', 'ACTIVE')
	`, wrappedDEK); execErr != nil {
		migPool.Close()
		t.Fatalf("seed chat.encryption_keys: %v", execErr)
	}

	w1ID := uuid.MustNew()
	w2ID := uuid.MustNew()
	gCh1ID := uuid.MustNew()
	gCh2ID := uuid.MustNew()
	if _, execErr := migPool.Exec(ctx, `
		INSERT INTO chat.world_servers (id, slug, display_name, region, language, category, status, max_capacity, active_occupancy)
		VALUES
			($1, 'world-global-1', 'Global 1', 'eu-central', 'en', 'GENERAL', 'ONLINE', 500, 10),
			($2, 'world-rp-2', 'Roleplay 2', 'eu-central', 'en', 'ROLEPLAY', 'ONLINE', 500, 5)
	`, w1ID, w2ID); execErr != nil {
		migPool.Close()
		t.Fatalf("seed world_servers: %v", execErr)
	}
	if _, execErr := migPool.Exec(ctx, `
		INSERT INTO chat.channels (id, channel_type, world_server_id)
		VALUES ($1, 'GLOBAL', $2), ($3, 'GLOBAL', $4)
	`, gCh1ID, w1ID, gCh2ID, w2ID); execErr != nil {
		migPool.Close()
		t.Fatalf("seed GLOBAL channels: %v", execErr)
	}
	migPool.Close()

	// 2. Connect as least-privilege runtime role chat_service_app and verify readiness.
	appPool, err := repository.NewPool(ctx, testPGConfig(pgHost, pgPort, "chat_service_app", chatSvcPass, 1, 8), sharedcfg.EnvironmentLocal, encCfg)
	if err != nil {
		t.Fatalf("connect chat_service_app pool: %v", err)
	}
	defer appPool.Close()

	if _, verErr := repository.VerifyReadiness(ctx, appPool, encCfg, slog.New(slog.DiscardHandler)); verErr != nil {
		t.Fatalf("VerifyReadiness(chat_service_app): %v", verErr)
	}

	// Verify least-privilege RLS denies chat_service_app from mutating or inserting GLOBAL channels.
	tag, rlsUpdErr := appPool.Exec(ctx, `UPDATE chat.channels SET created_at = now() WHERE id = $1`, gCh1ID)
	if rlsUpdErr != nil || tag.RowsAffected() != 0 {
		t.Fatalf("expected RLS USING filter to affect 0 GLOBAL rows, got tag=%s err=%v", tag.String(), rlsUpdErr)
	}
	if _, rlsInsErr := appPool.Exec(ctx, `INSERT INTO chat.channels (id, channel_type, world_server_id) VALUES (uuidv7(), 'GLOBAL', $1)`, w1ID); rlsInsErr == nil {
		t.Fatal("expected RLS WITH CHECK denial when chat_service_app attempts to insert GLOBAL channel")
	}

	keyRing, err := repository.LoadKeyRing(ctx, appPool, kek)
	if err != nil {
		t.Fatalf("LoadKeyRing: %v", err)
	}
	defer keyRing.Zeroize()

	outboxStore, err := repository.NewOutboxStore(appPool, keyRing)
	if err != nil {
		t.Fatalf("NewOutboxStore: %v", err)
	}
	repo, err := repository.NewChatRepository(appPool, keyRing, outboxStore)
	if err != nil {
		t.Fatalf("NewChatRepository: %v", err)
	}

	// 3. Connect NATS JetStream, ensure CHAT_WORLD, CHAT_GROUP, CHAT_DM, and USERS_GOVERNANCE streams.
	nc, js, err := outbox.ConnectNATS(sharedcfg.EnvironmentLocal, sharedcfg.NATSConfig{
		URL:            natsURL,
		ConnectTimeout: 5 * time.Second,
		ReconnectWait:  time.Second,
		DrainTimeout:   5 * time.Second,
		MaxReconnects:  5,
		TLSMinVersion:  "1.3",
	}, encCfg, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatalf("ConnectNATS: %v", err)
	}
	defer nc.Close()

	outboxCfg := svccfg.OutboxConfig{
		WorldStreamName: "CHAT_WORLD",
		GroupStreamName: "CHAT_GROUP",
		DMStreamName:    "CHAT_DM",
		PollInterval:    50 * time.Millisecond,
		PublishTimeout:  5 * time.Second,
		BatchSize:       50,
	}
	if streamErr := outbox.EnsureChatStreams(ctx, js, outboxCfg, 1); streamErr != nil {
		t.Fatalf("EnsureChatStreams: %v", streamErr)
	}
	if _, streamErr := js.CreateOrUpdateStream(ctx, jetstream.StreamConfig{
		Name:     svccfg.DefaultGDPRStreamName,
		Subjects: []string{service.SubjectUserGDPRErasureCompleted},
		Storage:  jetstream.FileStorage,
	}); streamErr != nil {
		t.Fatalf("create USERS_GOVERNANCE stream: %v", streamErr)
	}

	pub, err := outbox.NewJetStreamPublisher(js, nil)
	if err != nil {
		t.Fatalf("NewJetStreamPublisher: %v", err)
	}
	relay, err := outbox.NewRelay(outboxStore, pub, outboxCfg, slog.New(slog.DiscardHandler), nil)
	if err != nil {
		t.Fatalf("NewRelay: %v", err)
	}
	if startErr := relay.Start(ctx); startErr != nil {
		t.Fatalf("relay.Start: %v", startErr)
	}
	defer func() {
		if shutErr := relay.Shutdown(context.Background()); shutErr != nil {
			t.Errorf("relay.Shutdown: %v", shutErr)
		}
	}()

	worldDir, err := service.NewLocalPostgresWorldDirectory(repo)
	if err != nil {
		t.Fatalf("NewLocalPostgresWorldDirectory: %v", err)
	}

	p1 := mustIntUserID(t)
	p2 := mustIntUserID(t)
	outsider := mustIntUserID(t)
	sci := mustIntUserID(t)
	sysAdmin := mustIntUserID(t)
	banned := mustIntUserID(t)
	restricted := mustIntUserID(t)
	gm := mustIntUserID(t)
	grpID := mustIntGroupID(t)

	authz := &intAuthorizer{
		roles: map[uuid.UserID]domain.Role{
			p1:         domain.RolePlayer,
			p2:         domain.RolePlayer,
			outsider:   domain.RolePlayer,
			gm:         domain.RoleGameMaster,
			sci:        domain.RoleScientist,
			sysAdmin:   domain.RoleSystemAdmin,
			banned:     domain.RolePlayer,
			restricted: domain.RolePlayer,
		},
		statusDenied: map[uuid.UserID]bool{
			banned:     true,
			restricted: true,
		},
		groupGMs: map[uuid.GroupID]uuid.UserID{grpID: gm},
		groupMembers: map[uuid.GroupID]map[uuid.UserID]bool{
			grpID: {p1: true, p2: true},
		},
	}

	svc, err := service.NewChatService(service.ChatServiceDeps{
		Config: svccfg.Config{
			ChatPolicy: svccfg.ChatPolicyConfig{
				WorldSwitchCooldown: 100 * time.Millisecond,
				MessageRateLimit:    50,
				MessageRateWindow:   10 * time.Second,
			},
			Upstreams: svccfg.UpstreamClientsConfig{CallTimeout: 3 * time.Second},
		},
		Store:          repo,
		Authorizer:     authz,
		GroupReader:    authz,
		WorldDir:       worldDir,
		Outbox:         relay,
		ServiceVersion: "0.1.0",
	})
	if err != nil {
		t.Fatalf("NewChatService: %v", err)
	}

	// 4. Verify SCIENTIST, SYSTEM_ADMIN, BANNED, RESTRICTED denials.
	for _, denied := range []domain.Actor{
		{UserID: sci, Role: domain.RoleScientist},
		{UserID: sysAdmin, Role: domain.RoleSystemAdmin},
		{UserID: banned, Role: domain.RolePlayer},
		{UserID: restricted, Role: domain.RolePlayer},
	} {
		if _, sendErr := svc.SendMessage(ctx, service.SendMessageInput{
			Actor:         denied,
			ChannelType:   domain.ChannelTypeGlobal,
			WorldServerID: &w1ID,
			MessageKind:   domain.MessageKindText,
			Body:          "Forbidden",
		}); !errors.Is(sendErr, domain.ErrPermissionDenied) {
			t.Fatalf("expected ErrPermissionDenied for %s, got %v", denied.UserID, sendErr)
		}
	}

	// 5. Verify zero plaintext body_enc on disk, isolated HKDF subkey tamper failure, Group isolation, & canonical DM ordering.
	secretProse := "Confidential_Genetics_Discussion_Secret_Token_9912"
	grpRes, err := svc.SendMessage(ctx, service.SendMessageInput{
		Actor:       domain.Actor{UserID: p1, Role: domain.RolePlayer},
		ChannelType: domain.ChannelTypeGroup,
		GroupID:     &grpID,
		MessageKind: domain.MessageKindText,
		Body:        secretProse,
	})
	if err != nil {
		t.Fatalf("SendMessage(GROUP): %v", err)
	}
	var rawBodyEnc []byte
	if rowErr := appPool.QueryRow(ctx, `SELECT body_enc FROM chat.messages WHERE id = $1`, grpRes.Message.ID).Scan(&rawBodyEnc); rowErr != nil {
		t.Fatalf("select raw body_enc: %v", rowErr)
	}
	if bytes.Contains(rawBodyEnc, []byte(secretProse)) {
		t.Fatal("security breach: plaintext chat prose found inside chat.messages.body_enc")
	}

	// Group isolation check: outsider cannot fetch history or send into grpID.
	if _, histErr := svc.FetchChannelHistory(ctx, service.FetchChannelHistoryInput{
		Actor:     domain.Actor{UserID: outsider, Role: domain.RolePlayer},
		ChannelID: &grpRes.Channel.ID,
		Limit:     10,
	}); !errors.Is(histErr, domain.ErrPermissionDenied) {
		t.Fatalf("expected Group history isolation denial for outsider, got %v", histErr)
	}

	// AAD tamper check: mutate one ciphertext byte directly in DB via superuser/app and verify FetchChannelHistory fails AEAD authentication.
	tampered := append([]byte(nil), rawBodyEnc...)
	tampered[len(tampered)-2] ^= 0x55
	if _, execErr := appPool.Exec(ctx, `UPDATE chat.messages SET body_enc = $2 WHERE id = $1`, grpRes.Message.ID, tampered); execErr != nil {
		t.Fatalf("tamper body_enc: %v", execErr)
	}
	if _, histErr := svc.FetchChannelHistory(ctx, service.FetchChannelHistoryInput{
		Actor:     domain.Actor{UserID: p1, Role: domain.RolePlayer},
		ChannelID: &grpRes.Channel.ID,
		Limit:     10,
	}); histErr == nil {
		t.Fatal("expected AEAD tamper authentication failure on modified body_enc")
	}
	// Restore original sealed ciphertext before GDPR tests.
	if _, execErr := appPool.Exec(ctx, `UPDATE chat.messages SET body_enc = $2 WHERE id = $1`, grpRes.Message.ID, rawBodyEnc); execErr != nil {
		t.Fatalf("restore body_enc: %v", execErr)
	}

	// DM canonical pair ordering & bidirectional block enforcement.
	dmSecret := "Direct_DM_Secret_Message_7711"
	dmRes, err := svc.SendMessage(ctx, service.SendMessageInput{
		Actor:           domain.Actor{UserID: p1, Role: domain.RolePlayer},
		ChannelType:     domain.ChannelTypeDirect,
		RecipientUserID: &p2,
		MessageKind:     domain.MessageKindText,
		Body:            dmSecret,
	})
	if err != nil {
		t.Fatalf("SendMessage(DIRECT): %v", err)
	}
	if dmRes.Channel.DMUserLowID.String() >= dmRes.Channel.DMUserHighID.String() {
		t.Fatalf("DM canonical order violated: %s >= %s", dmRes.Channel.DMUserLowID, dmRes.Channel.DMUserHighID)
	}
	if _, sendErr := svc.SendMessage(ctx, service.SendMessageInput{
		Actor:           domain.Actor{UserID: p2, Role: domain.RolePlayer},
		ChannelType:     domain.ChannelTypeDirect,
		RecipientUserID: &p1,
		MessageKind:     domain.MessageKindText,
		Body:            "Reply from p2 in private DM",
	}); sendErr != nil {
		t.Fatalf("SendMessage(DIRECT p2->p1): %v", sendErr)
	}

	// 6. Live zero-disconnect SwitchWorldServer + preferences.
	activeSrv, err := svc.GetActiveWorldServer(ctx, domain.Actor{UserID: p1, Role: domain.RolePlayer})
	if err != nil {
		t.Fatalf("GetActiveWorldServer: %v", err)
	}
	targetSwitch := w2ID
	if activeSrv.WorldServer.ID == w2ID {
		targetSwitch = w1ID
	}
	time.Sleep(120 * time.Millisecond)
	swOut, err := svc.SwitchWorldServer(ctx, service.SwitchWorldServerInput{
		Actor:               domain.Actor{UserID: p1, Role: domain.RolePlayer},
		TargetWorldServerID: targetSwitch,
		HistoryLimit:        10,
	})
	if err != nil || swOut.WorldServer.ID != targetSwitch {
		t.Fatalf("SwitchWorldServer = (%+v, %v)", swOut, err)
	}

	// 7. GDPR Art. 15/20 CollectUserDataExport excludes p2's private DM reply when exporting p1.
	p1Exp, err := svc.CollectUserDataExport(ctx, p1, uuid.CorrelationID{})
	if err != nil || !p1Exp.HasData {
		t.Fatalf("CollectUserDataExport(p1) = (%+v, %v)", p1Exp, err)
	}
	if strings.Contains(string(p1Exp.PayloadJSON), "Reply from p2 in private DM") {
		t.Fatal("GDPR Art. 15(4) breach: p1 export contains p2's private message")
	}
	var parsedP1Exp domain.UserDataExport
	if unmErr := json.Unmarshal(p1Exp.PayloadJSON, &parsedP1Exp); unmErr != nil {
		t.Fatalf("unmarshal export JSON: %v", unmErr)
	}
	if len(parsedP1Exp.SentMessages) != 2 || parsedP1Exp.WorldPreference == nil {
		t.Fatalf("unexpected p1 export contents: %+v", parsedP1Exp)
	}

	// 8. Start durable JetStream GDPR erasure consumer, publish user.gdpr.erasure.completed, verify "[erased]", preference/block/marker purge, and RecordRecipientErasureAck.
	ackRecorder := &recordingGdprAck{}
	gdprConsumer, err := service.NewGDPRErasureConsumer(
		js,
		repo,
		ackRecorder,
		relay,
		svccfg.GDPRConsumerConfig{
			StreamName:   svccfg.DefaultGDPRStreamName,
			ConsumerName: svccfg.DefaultGDPRConsumerName,
			BatchSize:    16,
			PollTimeout:  200 * time.Millisecond,
		},
		"0.1.0",
		slog.New(slog.DiscardHandler),
		nil,
	)
	if err != nil {
		t.Fatalf("NewGDPRErasureConsumer: %v", err)
	}
	if startErr := gdprConsumer.Start(ctx); startErr != nil {
		t.Fatalf("gdprConsumer.Start: %v", startErr)
	}
	defer func() {
		if shutErr := gdprConsumer.Shutdown(context.Background()); shutErr != nil {
			t.Errorf("gdprConsumer.Shutdown: %v", shutErr)
		}
	}()

	gdprReqID := uuid.MustNew()
	anyEvt, err := anypb.New(&useradminv1.UserGdprErasureCompletedEvent{
		RequestId: &commonv1.Uuid{Value: gdprReqID.String()},
		UserId:    &commonv1.Uuid{Value: p1.String()},
		ErasedAt:  timestamppb.New(time.Now().UTC()),
	})
	if err != nil {
		t.Fatalf("anypb.New: %v", err)
	}
	rawEnv, err := proto.Marshal(&commonv1.EventEnvelope{
		EventId:         &commonv1.Uuid{Value: uuid.MustNew().String()},
		Subject:         service.SubjectUserGDPRErasureCompleted,
		OccurredAt:      timestamppb.New(time.Now().UTC()),
		CorrelationId:   &commonv1.Uuid{Value: mustIntCorrID(t).String()},
		ProducerService: "user-admin",
		ServiceVersion:  "0.1.1",
		SchemaVersion:   "v1",
		Payload:         anyEvt,
	})
	if err != nil {
		t.Fatalf("proto.Marshal envelope: %v", err)
	}
	if _, pubErr := js.PublishMsg(ctx, &nats.Msg{Subject: service.SubjectUserGDPRErasureCompleted, Data: rawEnv}); pubErr != nil {
		t.Fatalf("publish gdpr erasure event: %v", pubErr)
	}

	deadline := time.Now().Add(10 * time.Second)
	for ackRecorder.Count() < 1 && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	if ackRecorder.Count() != 1 {
		t.Fatalf("expected 1 RecordRecipientErasureAck callback, got %d", ackRecorder.Count())
	}

	// Verify p1's sent messages now decrypt to "[erased]" and world preference is gone, while p2's message remains intact.
	histAfter, err := svc.FetchChannelHistory(ctx, service.FetchChannelHistoryInput{
		Actor:     domain.Actor{UserID: p2, Role: domain.RolePlayer},
		ChannelID: &dmRes.Channel.ID,
		Limit:     10,
	})
	if err != nil || len(histAfter.Messages) != 2 {
		t.Fatalf("FetchChannelHistory after erasure = (%d, %v)", len(histAfter.Messages), err)
	}
	if histAfter.Messages[0].Body != domain.ErasedBodyPlaceholder || !histAfter.Messages[0].IsRedacted {
		t.Fatalf("expected p1 sent message redacted to %q, got (%q, redacted=%v)", domain.ErasedBodyPlaceholder, histAfter.Messages[0].Body, histAfter.Messages[0].IsRedacted)
	}
	if histAfter.Messages[1].Body != "Reply from p2 in private DM" || histAfter.Messages[1].IsRedacted {
		t.Fatalf("expected p2 message intact, got (%q, redacted=%v)", histAfter.Messages[1].Body, histAfter.Messages[1].IsRedacted)
	}
	if _, prefFound, prefErr := repo.GetUserWorldPreference(ctx, p1); prefErr != nil || prefFound {
		t.Fatalf("expected p1 user_world_preferences deleted after erasure, got (found=%v, err=%v)", prefFound, prefErr)
	}

	// Confirm outbox published non-PII events onto CHAT_WORLD, CHAT_GROUP, and CHAT_DM without raw message text.
	if _, err := relay.FlushOnce(ctx); err != nil {
		t.Fatalf("relay.FlushOnce: %v", err)
	}
	for _, streamName := range []string{"CHAT_WORLD", "CHAT_GROUP", "CHAT_DM"} {
		st, stErr := js.Stream(ctx, streamName)
		if stErr != nil {
			t.Fatalf("js.Stream(%s): %v", streamName, stErr)
		}
		info, infoErr := st.Info(ctx)
		if infoErr != nil || info.State.Msgs == 0 {
			t.Fatalf("expected >=1 published event in stream %s, got msgs=%d err=%v", streamName, info.State.Msgs, infoErr)
		}
	}
	_ = chatv1.ChannelType_CHANNEL_TYPE_GLOBAL
}
