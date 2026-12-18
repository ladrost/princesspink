// SPDX-License-Identifier: BSD-3-Clause

//go:build integration

package repository_test

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"

	sharedcfg "github.com/ladrost/princesspink/libs/config"
	chatv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/chat/v1"
	commonv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/common/v1"
	useradminv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/useradmin/v1"
	"github.com/ladrost/princesspink/libs/uuid"
	svccfg "github.com/ladrost/princesspink/services/chat-world-registry/internal/config"
	"github.com/ladrost/princesspink/services/chat-world-registry/internal/domain"
	"github.com/ladrost/princesspink/services/chat-world-registry/internal/outbox"
	"github.com/ladrost/princesspink/services/chat-world-registry/internal/repository"
	"github.com/ladrost/princesspink/services/chat-world-registry/internal/service"
)

const (
	intPGDBName = "princesspink"
	intHexKEK   = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef" +
		"fedcba9876543210fedcba9876543210fedcba9876543210fedcba9876543210"
)

var expectedChatTables = []string{
	"channel_read_markers",
	"channels",
	"encryption_keys",
	"messages",
	"moderation_logs",
	"outbox_events",
	"schema_migrations",
	"user_blocks",
	"user_world_preferences",
	"world_servers",
}

type allowSysAdminAuthz struct{}

func (allowSysAdminAuthz) AuthorizeAction(
	_ context.Context,
	actor domain.Actor,
	action useradminv1.AuthorizationAction,
	_ *uuid.UUID,
	requireMFA bool,
) (domain.Role, error) {
	if action == useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_SYSADMIN_EXECUTE_ACTION {
		if actor.Role != domain.RoleSystemAdmin || (requireMFA && !actor.MFAVerified) {
			return "", domain.ErrPermissionDenied
		}
		return domain.RoleSystemAdmin, nil
	}
	return actor.Role, nil
}

func randHexSecret(t *testing.T, nBytes int) string {
	t.Helper()
	b := make([]byte, nBytes)
	if _, err := rand.Read(b); err != nil {
		t.Fatalf("rand.Read: %v", err)
	}
	return hex.EncodeToString(b)
}

func runTestContainer(ctx context.Context, t *testing.T, image, port string, opts ...testcontainers.ContainerCustomizer) (string, int) {
	t.Helper()
	allOpts := append([]testcontainers.ContainerCustomizer{testcontainers.WithExposedPorts(port)}, opts...)
	ctr, err := testcontainers.Run(ctx, image, allOpts...)
	if err != nil {
		t.Fatalf("start container %s: %v", image, err)
	}
	testcontainers.CleanupContainer(t, ctr)

	host, err := ctr.Host(ctx)
	if err != nil {
		t.Fatalf("resolve container %s host: %v", image, err)
	}
	mapped, err := ctr.MappedPort(ctx, port)
	if err != nil {
		t.Fatalf("resolve container %s port %s: %v", image, port, err)
	}
	portNum, err := strconv.Atoi(mapped.Port())
	if err != nil {
		t.Fatalf("parse container %s port %q: %v", image, mapped.Port(), err)
	}
	return host, portNum
}

func startPostgres19(ctx context.Context, t *testing.T, superPass string) (string, int) {
	t.Helper()
	envVars := map[string]string{
		"POSTGRES_DB":          intPGDBName,
		"POSTGRES_USER":        "postgres",
		"POSTGRES_PASSWORD":    superPass,
		"POSTGRES_INITDB_ARGS": "--data-checksums --encoding=UTF8 --locale=C.UTF-8",
	}
	pgCmd := []string{"postgres", "-c", "io_method=worker", "-c", "io_min_workers=2", "-c", "io_max_workers=4"}
	readyWait := wait.ForLog("database system is ready to accept connections").WithOccurrence(2).WithStartupTimeout(90 * time.Second)
	return runTestContainer(
		ctx,
		t,
		"postgres:19-alpine",
		"5432/tcp",
		testcontainers.WithEnv(envVars),
		testcontainers.WithCmd(pgCmd...),
		testcontainers.WithWaitStrategy(readyWait),
	)
}

func startNATSJetStream(ctx context.Context, t *testing.T) string {
	t.Helper()
	host, port := runTestContainer(
		ctx,
		t,
		"nats:2-alpine",
		"4222/tcp",
		testcontainers.WithCmd("-js"),
		testcontainers.WithWaitStrategy(wait.ForLog("Server is ready").WithStartupTimeout(60*time.Second)),
	)
	return fmt.Sprintf("nats://%s:%d", host, port)
}

func provisionChatRoles(ctx context.Context, t *testing.T, superPool *pgxpool.Pool, migPass, worldAppPass, chatSvcPass string) {
	t.Helper()

	sql := fmt.Sprintf(`
		CREATE ROLE chat_migrator           LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT PASSWORD '%s';
		CREATE ROLE chat_world_registry_app LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT PASSWORD '%s';
		CREATE ROLE chat_service_app        LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT PASSWORD '%s';
		REVOKE ALL ON DATABASE princesspink FROM PUBLIC;
		GRANT CONNECT ON DATABASE princesspink TO chat_migrator, chat_world_registry_app, chat_service_app;
		CREATE SCHEMA IF NOT EXISTS chat AUTHORIZATION chat_migrator;
		REVOKE ALL ON SCHEMA chat FROM PUBLIC;
		GRANT USAGE, CREATE ON SCHEMA chat TO chat_migrator;
		GRANT USAGE ON SCHEMA chat TO chat_world_registry_app, chat_service_app;
		ALTER ROLE chat_migrator           IN DATABASE princesspink SET search_path = chat;
		ALTER ROLE chat_world_registry_app IN DATABASE princesspink SET search_path = chat;
		ALTER ROLE chat_service_app        IN DATABASE princesspink SET search_path = chat;
	`, migPass, worldAppPass, chatSvcPass)
	if _, err := superPool.Exec(ctx, sql); err != nil {
		t.Fatalf("provision chat roles: %v", err)
	}
}

func openEncryptedWorldStores(
	ctx context.Context,
	t *testing.T,
	worldPool *pgxpool.Pool,
	encCfg sharedcfg.EncryptionConfig,
) (*repository.OutboxStore, *repository.WorldServerRepository, func()) {
	t.Helper()
	kek, err := repository.DeriveKEK(encCfg)
	if err != nil {
		t.Fatalf("DeriveKEK: %v", err)
	}
	keyRing, err := repository.LoadKeyRing(ctx, worldPool, kek)
	if err != nil {
		t.Fatalf("LoadKeyRing: %v", err)
	}
	outboxStore, err := repository.NewOutboxStore(worldPool, keyRing)
	if err != nil {
		keyRing.Zeroize()
		t.Fatalf("NewOutboxStore: %v", err)
	}
	worldRepo, err := repository.NewWorldServerRepository(worldPool, outboxStore)
	if err != nil {
		keyRing.Zeroize()
		t.Fatalf("NewWorldServerRepository: %v", err)
	}
	return outboxStore, worldRepo, keyRing.Zeroize
}

func assertPGDenied(t *testing.T, err error, action string) {
	t.Helper()
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "42501" {
		t.Fatalf("%s expected PostgreSQL SQLSTATE 42501 permission denied, got: %v", action, err)
	}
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

func TestChatSchemaRolesBootstrapOccupancyAndOutboxE2E(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()

	superPass := randHexSecret(t, 16)
	migPass := randHexSecret(t, 16)
	worldAppPass := randHexSecret(t, 16)
	chatSvcPass := randHexSecret(t, 16)

	pgHost, pgPort := startPostgres19(ctx, t, superPass)
	natsURL := startNATSJetStream(ctx, t)

	encCfg := sharedcfg.EncryptionConfig{
		KEK:           sharedcfg.NewSecret(intHexKEK),
		AEADAlgorithm: sharedcfg.AEADAlgorithmAES256GCM,
		TLSRequirePQ:  false,
	}

	superPool, err := repository.NewPool(ctx, testPGConfig(pgHost, pgPort, "postgres", superPass, 1, 5), sharedcfg.EnvironmentLocal, encCfg)
	if err != nil {
		t.Fatalf("connect superuser pool: %v", err)
	}
	defer superPool.Close()

	provisionChatRoles(ctx, t, superPool, migPass, worldAppPass, chatSvcPass)

	// 1. Migrate twice as chat_migrator -> idempotent creation of all 10 tables & DEK.
	migPool, err := repository.NewPool(ctx, testPGConfig(pgHost, pgPort, "chat_migrator", migPass, 1, 4), sharedcfg.EnvironmentLocal, encCfg)
	if err != nil {
		t.Fatalf("connect chat_migrator pool: %v", err)
	}
	defer migPool.Close()

	rep1, err := repository.Migrate(ctx, migPool, encCfg, nil)
	if err != nil {
		t.Fatalf("Migrate(1): %v", err)
	}
	if !slices.Equal(rep1.AppliedVersions, []int64{1}) {
		t.Fatalf("AppliedVersions(1) = %v, want [1]", rep1.AppliedVersions)
	}
	rep2, err := repository.Migrate(ctx, migPool, encCfg, nil)
	if err != nil {
		t.Fatalf("Migrate(2): %v", err)
	}
	if len(rep2.AppliedVersions) != 0 {
		t.Fatalf("AppliedVersions(2) = %v, want []", rep2.AppliedVersions)
	}

	// Verify all 10 tables exist in chat schema.
	rows, err := superPool.Query(ctx, `SELECT tablename FROM pg_tables WHERE schemaname = 'chat' ORDER BY tablename`)
	if err != nil {
		t.Fatalf("list chat tables: %v", err)
	}
	var gotTables []string
	for rows.Next() {
		var name string
		if scanErr := rows.Scan(&name); scanErr != nil {
			t.Fatalf("scan table name: %v", scanErr)
		}
		gotTables = append(gotTables, name)
	}
	rows.Close()
	if !slices.Equal(gotTables, expectedChatTables) {
		t.Fatalf("chat tables = %v, want %v", gotTables, expectedChatTables)
	}

	// 2. Connect runtime app pools & bootstrap 5 starter realms as chat_world_registry_app.
	worldPool, err := repository.NewPool(ctx, testPGConfig(pgHost, pgPort, "chat_world_registry_app", worldAppPass, 0, 5), sharedcfg.EnvironmentLocal, encCfg)
	if err != nil {
		t.Fatalf("connect chat_world_registry_app pool: %v", err)
	}
	defer worldPool.Close()

	chatSvcPool, err := repository.NewPool(ctx, testPGConfig(pgHost, pgPort, "chat_service_app", chatSvcPass, 0, 4), sharedcfg.EnvironmentLocal, encCfg)
	if err != nil {
		t.Fatalf("connect chat_service_app pool: %v", err)
	}
	defer chatSvcPool.Close()

	outboxStore, worldRepo, cleanupRing := openEncryptedWorldStores(ctx, t, worldPool, encCfg)
	defer cleanupRing()

	boot1, err := service.Bootstrap(ctx, worldRepo, nil)
	if err != nil {
		t.Fatalf("Bootstrap(1): %v", err)
	}
	if len(boot1.Servers) != 5 {
		t.Fatalf("Bootstrap(1) servers = %d, want 5", len(boot1.Servers))
	}
	for _, s := range boot1.Servers {
		if !s.Created || s.GlobalChannelID == nil || s.GlobalChannelID.IsNil() {
			t.Fatalf("expected created=true with valid GLOBAL channel for %+v", s)
		}
	}
	boot2, err := service.Bootstrap(ctx, worldRepo, nil)
	if err != nil {
		t.Fatalf("Bootstrap(2): %v", err)
	}
	for _, s := range boot2.Servers {
		if s.Created {
			t.Fatalf("Bootstrap(2) unexpectedly created %s", s.Slug)
		}
	}

	// 3. Enforce strict least-privilege DB isolation (Acceptance Criterion 1).
	globalChanID := *boot1.Servers[0].GlobalChannelID
	_, err = worldPool.Exec(ctx, `
		INSERT INTO chat.messages (channel_id, sender_user_id, body_enc, body_char_len)
		VALUES ($1, uuidv7(), $2, 5)
	`, globalChanID, []byte("secret"))
	assertPGDenied(t, err, "chat_world_registry_app INSERT into chat.messages")

	var msgCount int
	err = worldPool.QueryRow(ctx, `SELECT count(*) FROM chat.messages`).Scan(&msgCount)
	assertPGDenied(t, err, "chat_world_registry_app SELECT from chat.messages")

	_, err = worldPool.Exec(ctx, `INSERT INTO chat.channels (channel_type, group_id) VALUES ('GROUP', uuidv7())`)
	assertPGDenied(t, err, "chat_world_registry_app INSERT GROUP channel RLS")

	_, err = worldPool.Exec(ctx, `DELETE FROM chat.encryption_keys`)
	assertPGDenied(t, err, "chat_world_registry_app DELETE chat.encryption_keys")

	// Conversely, chat_service_app writes chat.messages cleanly while denied world_servers mutations.
	var msgID uuid.UUID
	err = chatSvcPool.QueryRow(ctx, `
		INSERT INTO chat.messages (channel_id, sender_user_id, body_enc, body_char_len)
		VALUES ($1, uuidv7(), $2, 5)
		RETURNING id
	`, globalChanID, []byte("hello")).Scan(&msgID)
	if err != nil {
		t.Fatalf("chat_service_app INSERT chat.messages failed: %v", err)
	}

	_, err = chatSvcPool.Exec(ctx, `UPDATE chat.world_servers SET max_capacity = 999`)
	assertPGDenied(t, err, "chat_service_app UPDATE chat.world_servers")

	// 4. NATS JetStream CHAT_WORLD + RegistryService occupancy & RecommendWorldServer E2E.
	nc, js, err := outbox.ConnectNATS(sharedcfg.EnvironmentLocal, sharedcfg.NATSConfig{
		URL:            natsURL,
		TLSMinVersion:  "1.3",
		ConnectTimeout: 5 * time.Second,
		ReconnectWait:  time.Second,
		DrainTimeout:   5 * time.Second,
		MaxReconnects:  3,
	}, encCfg, nil)
	if err != nil {
		t.Fatalf("ConnectNATS: %v", err)
	}
	defer nc.Close()

	stream, err := outbox.EnsureChatWorldStream(ctx, js, svccfg.DefaultOutboxStreamName, 1)
	if err != nil {
		t.Fatalf("EnsureChatWorldStream: %v", err)
	}
	cons, err := stream.CreateOrUpdateConsumer(ctx, jetstream.ConsumerConfig{
		FilterSubject: service.SubjectWorldServerStatusChanged,
	})
	if err != nil {
		t.Fatalf("CreateOrUpdateConsumer: %v", err)
	}

	pub, err := outbox.NewJetStreamPublisher(js, nil)
	if err != nil {
		t.Fatalf("NewJetStreamPublisher: %v", err)
	}
	relay, err := outbox.NewRelay(outboxStore, pub, svccfg.OutboxConfig{
		PollInterval:   50 * time.Millisecond,
		BatchSize:      50,
		PublishTimeout: 5 * time.Second,
		StreamName:     svccfg.DefaultOutboxStreamName,
	}, nil, nil)
	if err != nil {
		t.Fatalf("NewRelay: %v", err)
	}
	if startErr := relay.Start(ctx); startErr != nil {
		t.Fatalf("relay.Start: %v", startErr)
	}
	defer func() { _ = relay.Shutdown(ctx) }()

	regSvc, err := service.NewRegistryService(worldRepo, allowSysAdminAuthz{}, "0.1.0", nil, nil, service.WithOutboxNotifier(relay.Notify))
	if err != nil {
		t.Fatalf("NewRegistryService: %v", err)
	}

	worldGlobal, err := regSvc.GetWorldServer(ctx, service.GetWorldServerInput{Slug: "world-global-1"})
	if err != nil {
		t.Fatalf("GetWorldServer(world-global-1): %v", err)
	}

	// Drive occupancy to FULL (500/500) -> status_changed emitted on CHAT_WORLD.
	abs500 := int32(500)
	occRes, err := regSvc.UpdateWorldServerOccupancy(ctx, service.UpdateOccupancyInput{
		WorldServerID:     worldGlobal.ID,
		AbsoluteOccupancy: &abs500,
	})
	if err != nil || !occRes.StatusChanged || occRes.Server.PopulationBand != domain.PopulationBandFull || occRes.Server.Status != domain.WorldServerStatusFull {
		t.Fatalf("UpdateWorldServerOccupancy(500) = (%+v, %v)", occRes, err)
	}

	// Verify NATS JetStream received the decrypted EventEnvelope with ChatWorldServerStatusChangedEvent.
	msgs, err := cons.Fetch(1, jetstream.FetchMaxWait(5*time.Second))
	if err != nil {
		t.Fatalf("jetstream consumer Fetch: %v", err)
	}
	var received bool
	for msg := range msgs.Messages() {
		var env commonv1.EventEnvelope
		if uErr := proto.Unmarshal(msg.Data(), &env); uErr != nil {
			t.Fatalf("unmarshal EventEnvelope: %v", uErr)
		}
		var ev chatv1.ChatWorldServerStatusChangedEvent
		if uErr := anypb.UnmarshalTo(env.GetPayload(), &ev, proto.UnmarshalOptions{}); uErr != nil {
			t.Fatalf("unmarshal ChatWorldServerStatusChangedEvent: %v", uErr)
		}
		if ev.GetSlug() == "world-global-1" && ev.GetNewStatus() == chatv1.WorldServerStatus_WORLD_SERVER_STATUS_FULL {
			received = true
		}
		_ = msg.Ack()
	}
	if !received {
		t.Fatal("did not receive chat.world_server.status_changed event on NATS CHAT_WORLD")
	}

	// RecommendWorldServer for English must skip FULL world-global-1 and pick an open EN realm.
	uid, _ := uuid.NewUserID()
	recOut, err := regSvc.RecommendWorldServer(ctx, service.RecommendWorldServerInput{
		UserID:            uid,
		PreferredLanguage: "en",
	})
	if err != nil {
		t.Fatalf("RecommendWorldServer: %v", err)
	}
	if recOut.Server.Slug == "world-global-1" {
		t.Fatal("RecommendWorldServer unexpectedly recommended FULL world-global-1")
	}

	// SYSTEM_ADMIN transitions world-newcomer-1 to DRAINING; occupancy update preserves DRAINING and RecommendWorldServer skips it.
	newcomer, err := regSvc.GetWorldServer(ctx, service.GetWorldServerInput{Slug: "world-newcomer-1"})
	if err != nil {
		t.Fatalf("GetWorldServer(world-newcomer-1): %v", err)
	}
	adminID, _ := uuid.NewUserID()
	drained, err := regSvc.SetWorldServerStatus(ctx, service.SetWorldServerStatusInput{
		Actor:         domain.Actor{UserID: adminID, Role: domain.RoleSystemAdmin, MFAVerified: true},
		WorldServerID: newcomer.ID,
		TargetStatus:  domain.WorldServerStatusDraining,
		Rationale:     "Integration drain test",
	})
	if err != nil || drained.Status != domain.WorldServerStatusDraining {
		t.Fatalf("SetWorldServerStatus(DRAINING) = (%+v, %v)", drained, err)
	}
	abs10 := int32(10)
	afterOcc, err := regSvc.UpdateWorldServerOccupancy(ctx, service.UpdateOccupancyInput{
		WorldServerID:     newcomer.ID,
		AbsoluteOccupancy: &abs10,
	})
	if err != nil || afterOcc.Server.Status != domain.WorldServerStatusDraining {
		t.Fatalf("expected DRAINING to persist across occupancy update, got (%+v, %v)", afterOcc, err)
	}

	recOut2, err := regSvc.RecommendWorldServer(ctx, service.RecommendWorldServerInput{
		UserID:            uid,
		PreferredLanguage: "en",
	})
	if err != nil {
		t.Fatalf("RecommendWorldServer(2): %v", err)
	}
	if recOut2.Server.Slug == "world-global-1" || recOut2.Server.Slug == "world-newcomer-1" {
		t.Fatalf("RecommendWorldServer recommended unavailable server %s", recOut2.Server.Slug)
	}
}
