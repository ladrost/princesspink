// SPDX-License-Identifier: BSD-3-Clause

//go:build integration

package repository_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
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

	sharedcfg "github.com/ladrost/princesspink/libs/config"
	commonv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/common/v1"
	websitev1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/website/v1"
	"github.com/ladrost/princesspink/libs/uuid"
	svccfg "github.com/ladrost/princesspink/services/website-service/internal/config"
	"github.com/ladrost/princesspink/services/website-service/internal/domain"
	"github.com/ladrost/princesspink/services/website-service/internal/outbox"
	"github.com/ladrost/princesspink/services/website-service/internal/repository"
	"github.com/ladrost/princesspink/services/website-service/internal/service"
)

const (
	intPGDBName = "princesspink"
	intHexKEK   = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef" +
		"fedcba9876543210fedcba9876543210fedcba9876543210fedcba9876543210"
)

var expectedWebsiteTables = []string{
	"encryption_keys",
	"outbox_events",
	"page_allowed_roles",
	"page_publications",
	"page_revisions",
	"pages",
	"schema_migrations",
	"service_result_snapshots",
	"snapshot_required_roles",
}

func randHexSecret(t *testing.T, nBytes int) string {
	t.Helper()
	b := make([]byte, nBytes)
	if _, err := rand.Read(b); err != nil {
		t.Fatalf("rand.Read: %v", err)
	}
	return hex.EncodeToString(b)
}

func startPostgres19(ctx context.Context, t *testing.T, superPass string) (string, int, func()) {
	t.Helper()

	ctr, err := testcontainers.Run(
		ctx,
		"postgres:19-alpine",
		testcontainers.WithExposedPorts("5432/tcp"),
		testcontainers.WithEnv(map[string]string{
			"POSTGRES_DB":          intPGDBName,
			"POSTGRES_USER":        "postgres",
			"POSTGRES_PASSWORD":    superPass,
			"POSTGRES_INITDB_ARGS": "--data-checksums --encoding=UTF8 --locale=C.UTF-8",
		}),
		testcontainers.WithCmd(
			"postgres",
			"-c", "io_method=worker",
			"-c", "io_min_workers=2",
			"-c", "io_max_workers=4",
		),
		testcontainers.WithWaitStrategy(
			wait.ForLog("database system is ready to accept connections").
				WithOccurrence(2).
				WithStartupTimeout(90*time.Second),
		),
	)
	if err != nil {
		t.Fatalf("start postgres:19-alpine container: %v", err)
	}

	h, err := ctr.Host(ctx)
	if err != nil {
		_ = testcontainers.TerminateContainer(ctr)
		t.Fatalf("postgres host: %v", err)
	}
	mp, err := ctr.MappedPort(ctx, "5432/tcp")
	if err != nil {
		_ = testcontainers.TerminateContainer(ctr)
		t.Fatalf("postgres port: %v", err)
	}
	port, err := strconv.Atoi(mp.Port())
	if err != nil {
		_ = testcontainers.TerminateContainer(ctr)
		t.Fatalf("parse postgres port: %v", err)
	}
	return h, port, func() {
		if termErr := testcontainers.TerminateContainer(ctr); termErr != nil {
			t.Logf("terminate postgres container: %v", termErr)
		}
	}
}

func startNATSJetStream(ctx context.Context, t *testing.T) (string, func()) {
	t.Helper()

	ctr, err := testcontainers.Run(
		ctx,
		"nats:2-alpine",
		testcontainers.WithExposedPorts("4222/tcp"),
		testcontainers.WithCmd("-js", "-sd", "/tmp/jetstream"),
		testcontainers.WithWaitStrategy(wait.ForLog("Server is ready").WithStartupTimeout(60*time.Second)),
	)
	if err != nil {
		t.Fatalf("start nats:2-alpine container: %v", err)
	}

	h, err := ctr.Host(ctx)
	if err != nil {
		_ = testcontainers.TerminateContainer(ctr)
		t.Fatalf("nats host: %v", err)
	}
	mp, err := ctr.MappedPort(ctx, "4222/tcp")
	if err != nil {
		_ = testcontainers.TerminateContainer(ctr)
		t.Fatalf("nats port: %v", err)
	}
	return fmt.Sprintf("nats://%s:%s", h, mp.Port()), func() {
		if termErr := testcontainers.TerminateContainer(ctr); termErr != nil {
			t.Logf("terminate nats container: %v", termErr)
		}
	}
}

func poolForRole(ctx context.Context, t *testing.T, host string, port int, user, pass string) *pgxpool.Pool {
	t.Helper()
	pool, err := repository.NewPool(ctx, sharedcfg.PostgresConfig{
		Host:              host,
		Port:              port,
		Database:          intPGDBName,
		User:              user,
		Password:          sharedcfg.NewSecret(pass),
		SSLMode:           "disable",
		AuthMode:          "password",
		IOMethod:          "worker",
		IOMinWorkers:      2,
		IOMaxWorkers:      4,
		MinConns:          0,
		MaxConns:          4,
		MaxConnLifetime:   5 * time.Minute,
		MaxConnIdleTime:   time.Minute,
		HealthCheckPeriod: 30 * time.Second,
		ConnectTimeout:    10 * time.Second,
		TLSMinVersion:     "1.3",
	}, sharedcfg.EnvironmentLocal, sharedcfg.EncryptionConfig{
		AEADAlgorithm: sharedcfg.AEADAlgorithmAES256GCM,
		TLSRequirePQ:  true,
	})
	if err != nil {
		t.Fatalf("NewPool(%s): %v", user, err)
	}
	return pool
}

func provisionWebsiteRoles(ctx context.Context, t *testing.T, superPool *pgxpool.Pool, migPass, appPass string) {
	t.Helper()
	sql := fmt.Sprintf(`
		CREATE ROLE website_migrator LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT PASSWORD '%s';
		CREATE ROLE website_app      LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT PASSWORD '%s';

		REVOKE ALL ON DATABASE %s FROM PUBLIC;
		GRANT CONNECT ON DATABASE %s TO website_migrator, website_app;

		CREATE SCHEMA IF NOT EXISTS website AUTHORIZATION website_migrator;
		REVOKE ALL ON SCHEMA website FROM PUBLIC;
		GRANT USAGE, CREATE ON SCHEMA website TO website_migrator;
		GRANT USAGE ON SCHEMA website TO website_app;

		ALTER ROLE website_migrator IN DATABASE %s SET search_path = website;
		ALTER ROLE website_app      IN DATABASE %s SET search_path = website;

		ALTER DEFAULT PRIVILEGES FOR ROLE website_migrator IN SCHEMA website
			REVOKE ALL ON TABLES FROM PUBLIC;
		ALTER DEFAULT PRIVILEGES FOR ROLE website_migrator IN SCHEMA website
			GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO website_app;
		ALTER DEFAULT PRIVILEGES FOR ROLE website_migrator IN SCHEMA website
			GRANT USAGE, SELECT ON SEQUENCES TO website_app;
		ALTER DEFAULT PRIVILEGES FOR ROLE website_migrator IN SCHEMA website
			GRANT EXECUTE ON FUNCTIONS TO website_app;
	`, migPass, appPass, intPGDBName, intPGDBName, intPGDBName, intPGDBName)
	if _, err := superPool.Exec(ctx, sql); err != nil {
		t.Fatalf("provision website roles: %v", err)
	}
}

func TestWebsiteMigrationsConstraintsBootstrapEncryptionAndOutbox(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()

	superPass := randHexSecret(t, 16)
	migPass := randHexSecret(t, 16)
	appPass := randHexSecret(t, 16)

	pgHost, pgPort, pgCleanup := startPostgres19(ctx, t, superPass)
	defer pgCleanup()

	natsURL, natsCleanup := startNATSJetStream(ctx, t)
	defer natsCleanup()

	superPool := poolForRole(ctx, t, pgHost, pgPort, "postgres", superPass)
	defer superPool.Close()

	provisionWebsiteRoles(ctx, t, superPool, migPass, appPass)

	migPool := poolForRole(ctx, t, pgHost, pgPort, "website_migrator", migPass)
	defer migPool.Close()

	encCfg := sharedcfg.EncryptionConfig{
		KEK:           sharedcfg.NewSecret(intHexKEK),
		AEADAlgorithm: sharedcfg.AEADAlgorithmAES256GCM,
		TLSRequirePQ:  true,
	}

	// 1. Run Migrate twice to verify strict idempotency and PG 19+ baseline.
	rep1, err := repository.Migrate(ctx, migPool, encCfg, nil)
	if err != nil {
		t.Fatalf("Migrate(1): %v", err)
	}
	if len(rep1.AppliedVersions) != 1 || rep1.Baseline.ServerVersionNum < 190000 || rep1.ActiveSchemaKey.KeyVersion != 1 {
		t.Fatalf("unexpected Migrate(1) report: %+v", rep1)
	}
	rep2, err := repository.Migrate(ctx, migPool, encCfg, nil)
	if err != nil {
		t.Fatalf("Migrate(2): %v", err)
	}
	if len(rep2.AppliedVersions) != 0 {
		t.Fatalf("expected 0 newly applied migrations on second Migrate run, got %v", rep2.AppliedVersions)
	}

	// Verify all 9 expected website.* tables exist.
	rows, err := superPool.Query(ctx, `SELECT tablename FROM pg_tables WHERE schemaname = 'website' ORDER BY tablename`)
	if err != nil {
		t.Fatalf("list website tables: %v", err)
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
	if !slices.Equal(gotTables, expectedWebsiteTables) {
		t.Fatalf("website tables = %v, want %v", gotTables, expectedWebsiteTables)
	}

	// 2. Connect as least-privilege website_app and verify privilege hardening.
	appPool := poolForRole(ctx, t, pgHost, pgPort, "website_app", appPass)
	defer appPool.Close()

	for _, forbiddenSQL := range []string{
		`INSERT INTO website.schema_migrations (version) VALUES (999)`,
		`DELETE FROM website.encryption_keys WHERE key_version = 1`,
		`DELETE FROM website.page_revisions`,
	} {
		if _, execErr := appPool.Exec(ctx, forbiddenSQL); execErr == nil {
			t.Fatalf("expected website_app privilege denial for %q", forbiddenSQL)
		}
	}

	kek, err := repository.DeriveKEK(encCfg)
	if err != nil {
		t.Fatalf("DeriveKEK: %v", err)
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
	pageRepo, err := repository.NewPageRepository(appPool, keyRing, outboxStore)
	if err != nil {
		t.Fatalf("NewPageRepository: %v", err)
	}
	snapRepo, err := repository.NewSnapshotRepository(appPool, keyRing, outboxStore)
	if err != nil {
		t.Fatalf("NewSnapshotRepository: %v", err)
	}

	// 3. Verify idempotent Bootstrap twice.
	boot1, err := service.Bootstrap(ctx, pageRepo, domain.NewMarkdownCompiler(), "0.1.0", nil)
	if err != nil {
		t.Fatalf("Bootstrap(1): %v", err)
	}
	if len(boot1.Pages) != 4 {
		t.Fatalf("Bootstrap(1) seeded %d pages, want 4", len(boot1.Pages))
	}
	boot2, err := service.Bootstrap(ctx, pageRepo, domain.NewMarkdownCompiler(), "0.1.0", nil)
	if err != nil {
		t.Fatalf("Bootstrap(2): %v", err)
	}
	for _, p := range boot2.Pages {
		if p.Created {
			t.Fatalf("expected second Bootstrap run to report Created=false for %s", p.Slug)
		}
	}

	// Verify stored revision payloads in PostgreSQL are actually ppenc1 AEAD ciphertext (never plaintext).
	landingView, err := pageRepo.GetPublishedPublicSystemPage(ctx, domain.PublicSystemPageLandingPage, "en")
	if err != nil {
		t.Fatalf("GetPublishedPublicSystemPage(landing): %v", err)
	}
	var rawMD, rawHTML []byte
	if err := appPool.QueryRow(ctx, `SELECT content_markdown_enc, rendered_html_enc FROM website.page_revisions WHERE id = $1`, landingView.Revision.ID).Scan(&rawMD, &rawHTML); err != nil {
		t.Fatalf("query raw ciphertext: %v", err)
	}
	if !bytes.HasPrefix(rawMD, []byte("PP\x01")) || !bytes.HasPrefix(rawHTML, []byte("PP\x01")) || bytes.Contains(rawMD, []byte("PrincessPink")) {
		t.Fatalf("expected binary PPv1 AEAD ciphertext in DB columns, got prefixes %q / %q", rawMD[:min(8, len(rawMD))], rawHTML[:min(8, len(rawHTML))])
	}

	// 4. Prove DB constraints and triggers block PUBLIC-lock bypass, showcase on PUBLIC,
	//    deletion/unpublishing of system pages, and mutation of PUBLISHED revisions.
	assertPGCheckViolation := func(desc, sql string, args ...any) {
		t.Helper()
		_, execErr := superPool.Exec(ctx, sql, args...)
		var pgErr *pgconn.PgError
		if !errors.As(execErr, &pgErr) || pgErr.Code != "23514" {
			t.Fatalf("%s: expected SQLSTATE 23514 check_violation, got %v", desc, execErr)
		}
	}

	assertPGCheckViolation(
		"CUSTOM_STATIC page claiming system slug privacy",
		`INSERT INTO website.pages (slug, page_type, locale) VALUES ('privacy', 'CUSTOM_STATIC', 'fr')`,
	)
	assertPGCheckViolation(
		"PUBLIC page accepting page_allowed_roles",
		`INSERT INTO website.page_allowed_roles (page_id, role_code) VALUES ($1, 'PLAYER')`,
		landingView.Page.ID,
	)
	assertPGCheckViolation(
		"PUBLIC page accepting non-empty showcase_config",
		`INSERT INTO website.page_revisions (page_id, revision_number, title, meta_description, content_markdown_enc, rendered_html_enc, content_sha384, showcase_config, status, change_summary_enc, author_user_id, service_version)
		 VALUES ($1, 99, 'Bad', '', $2, $3, $4, '{"widget":"population_stats"}'::jsonb, 'DRAFT', $5, $6, '0.1.0')`,
		landingView.Page.ID, rawMD, rawHTML, landingView.ContentSHA384, rawMD, domain.BootstrapSystemAuthorID.UUID(),
	)
	assertPGCheckViolation(
		"deleting protected system page",
		`DELETE FROM website.pages WHERE id = $1`,
		landingView.Page.ID,
	)
	assertPGCheckViolation(
		"unpublishing protected system page",
		`DELETE FROM website.page_publications WHERE page_id = $1`,
		landingView.Page.ID,
	)
	assertPGCheckViolation(
		"mutating sealed PUBLISHED revision",
		`UPDATE website.page_revisions SET title = 'Tampered' WHERE id = $1`,
		landingView.Revision.ID,
	)
	assertPGCheckViolation(
		"deleting sealed page_revision row",
		`DELETE FROM website.page_revisions WHERE id = $1`,
		landingView.Revision.ID,
	)

	// Confirm CUSTOM_STATIC page generated columns force AUTHENTICATED_RBAC and reject PUBLIC updates.
	customID, _ := uuid.NewV7()
	if _, err := superPool.Exec(ctx, `INSERT INTO website.pages (id, slug, page_type, locale) VALUES ($1, 'custom-check', 'CUSTOM_STATIC', 'en')`, customID); err != nil {
		t.Fatalf("insert custom-check page: %v", err)
	}
	var gotScope string
	var gotSys bool
	if err := superPool.QueryRow(ctx, `SELECT access_scope, is_system_page FROM website.pages WHERE id = $1`, customID).Scan(&gotScope, &gotSys); err != nil {
		t.Fatalf("query custom-check scope: %v", err)
	}
	if gotScope != "AUTHENTICATED_RBAC" || gotSys {
		t.Fatalf("custom page generated (access_scope, is_system_page) = (%q, %t), want (AUTHENTICATED_RBAC, false)", gotScope, gotSys)
	}
	if _, err := superPool.Exec(ctx, `UPDATE website.pages SET page_type = 'LANDING_PAGE' WHERE id = $1`, customID); err == nil {
		t.Fatal("expected immutable page_type trigger violation")
	}

	// 5. Verify Tier 3 _ppenc JSONB encryption on showcase_config, Publish -> Outbox -> NATS JetStream delivery.
	adminID, _ := uuid.NewUserID()
	customPage, draftRev, err := pageRepo.CreateCustomPage(ctx, repository.CreateCustomPageParams{
		Slug:            "genetics-lab",
		Locale:          "en",
		Title:           "Genetics Lab Notes",
		MetaDescription: "Diploid modeling details",
		ContentMarkdown: "# Genetics Lab\n\nHardy-Weinberg verification.",
		RenderedHTML:    "<h1>Genetics Lab</h1>\n<p>Hardy-Weinberg verification.</p>",
		ContentSHA384:   domain.ComputeContentSHA384("Genetics Lab Notes", "Diploid modeling details", "# Genetics Lab\n\nHardy-Weinberg verification.", "<h1>Genetics Lab</h1>\n<p>Hardy-Weinberg verification.</p>", []byte(`{"editorial_notes":"Internal curator note","layout":"grid"}`)),
		ShowcaseConfig:  map[string]any{"layout": "grid", "editorial_notes": "Internal curator note"},
		AllowedRoles:    []domain.Role{domain.RoleScientist},
		ChangeSummary:   "Initial draft",
		AuthorUserID:    adminID,
		ServiceVersion:  "0.1.0",
	})
	if err != nil {
		t.Fatalf("CreateCustomPage: %v", err)
	}

	var storedShowcase json.RawMessage
	if err := appPool.QueryRow(ctx, `SELECT showcase_config FROM website.page_revisions WHERE id = $1`, draftRev.ID).Scan(&storedShowcase); err != nil {
		t.Fatalf("query stored showcase_config: %v", err)
	}
	if !bytes.Contains(storedShowcase, []byte(`"_ppenc"`)) || bytes.Contains(storedShowcase, []byte("Internal curator note")) {
		t.Fatalf("expected Tier 3 _ppenc JSONB encryption in showcase_config, got %s", string(storedShowcase))
	}

	_, revLoaded, err := pageRepo.GetPageRevision(ctx, customPage.ID, draftRev.ID)
	if err != nil {
		t.Fatalf("GetPageRevision: %v", err)
	}
	if revLoaded.ShowcaseConfig["editorial_notes"] != "Internal curator note" {
		t.Fatalf("decrypted showcase_config[editorial_notes] = %v, want 'Internal curator note'", revLoaded.ShowcaseConfig["editorial_notes"])
	}

	// Publish & relay to real NATS JetStream stream WEBSITE_EVENTS.
	corrID, _ := uuid.NewCorrelationID()
	nc, js, err := outbox.ConnectNATS(sharedcfg.EnvironmentLocal, sharedcfg.NATSConfig{
		URL:            natsURL,
		ConnectTimeout: 5 * time.Second,
		ReconnectWait:  time.Second,
		MaxReconnects:  3,
		DrainTimeout:   5 * time.Second,
		TLSMinVersion:  "1.3",
	}, encCfg, nil)
	if err != nil {
		t.Fatalf("ConnectNATS: %v", err)
	}
	defer nc.Close()

	stream, err := outbox.EnsureWebsiteStream(ctx, js, "WEBSITE_EVENTS", 1)
	if err != nil {
		t.Fatalf("EnsureWebsiteStream: %v", err)
	}
	jsPub, err := outbox.NewJetStreamPublisher(js, nil)
	if err != nil {
		t.Fatalf("NewJetStreamPublisher: %v", err)
	}

	pubView, err := pageRepo.PublishPageRevision(ctx, repository.PublishPageRevisionParams{
		PageID:            customPage.ID,
		RevisionID:        draftRev.ID,
		PublishedByUserID: adminID,
		ExpectedVersion:   customPage.Version,
		BuildOutbox: func(page domain.StaticPage, rev domain.PageRevision, _ *uuid.UUID, publishedAt time.Time) (domain.OutboxEvent, error) {
			evID, _ := uuid.NewV7()
			env := &commonv1.EventEnvelope{
				EventId:         &commonv1.Uuid{Value: evID.String()},
				Subject:         service.SubjectPagePublished,
				CorrelationId:   &commonv1.Uuid{Value: corrID.String()},
				ProducerService: "website-service",
				ServiceVersion:  "0.1.0",
			}
			bytesPayload, marshalErr := proto.Marshal(env)
			if marshalErr != nil {
				return domain.OutboxEvent{}, marshalErr
			}
			return domain.OutboxEvent{
				ID:        evID,
				Subject:   service.SubjectPagePublished,
				Payload:   bytesPayload,
				Headers:   map[string]string{"x-correlation-id": corrID.String()},
				CreatedAt: publishedAt,
			}, nil
		},
	})
	if err != nil || pubView.Revision.Status != domain.PageRevisionStatusPublished {
		t.Fatalf("PublishPageRevision = (%+v, %v)", pubView, err)
	}

	relay, err := outbox.NewRelay(outboxStore, jsPub, sharedcfgOutboxTest(), nil, nil)
	if err != nil {
		t.Fatalf("NewRelay: %v", err)
	}
	relayed, err := relay.FlushOnce(ctx)
	if err != nil || relayed != 1 {
		t.Fatalf("FlushOnce = (%d, %v), want (1, nil)", relayed, err)
	}

	cons, err := stream.CreateOrUpdateConsumer(ctx, jetstream.ConsumerConfig{
		Durable:       "test-verifier",
		AckPolicy:     jetstream.AckExplicitPolicy,
		DeliverPolicy: jetstream.DeliverAllPolicy,
	})
	if err != nil {
		t.Fatalf("CreateOrUpdateConsumer: %v", err)
	}
	msgBatch, err := cons.Fetch(1, jetstream.FetchMaxWait(3*time.Second))
	if err != nil {
		t.Fatalf("cons.Fetch: %v", err)
	}
	var gotSubjects []string
	for m := range msgBatch.Messages() {
		gotSubjects = append(gotSubjects, m.Subject())
		var gotEnv commonv1.EventEnvelope
		if unmarshalErr := proto.Unmarshal(m.Data(), &gotEnv); unmarshalErr != nil {
			t.Fatalf("unmarshal EventEnvelope from NATS: %v", unmarshalErr)
		}
		if gotEnv.GetSubject() != service.SubjectPagePublished {
			t.Fatalf("envelope subject = %q, want %q", gotEnv.GetSubject(), service.SubjectPagePublished)
		}
		if ackErr := m.Ack(); ackErr != nil {
			t.Fatalf("ack NATS message: %v", ackErr)
		}
	}
	if len(gotSubjects) != 1 || gotSubjects[0] != service.SubjectPagePublished {
		t.Fatalf("received NATS subjects = %v, want [%s]", gotSubjects, service.SubjectPagePublished)
	}
	_ = websitev1.PageType_PAGE_TYPE_CUSTOM_STATIC

	// 6. Verify encrypted /portal/* snapshot round-trip.
	payloadBytes := []byte(`{"total_characters":250}`)
	upSnap, err := snapRepo.Upsert(ctx, repository.UpsertSnapshotParams{
		WidgetKey:      domain.PortalWidgetPopulationStats,
		SourceService:  "stats-aggregator",
		PayloadJSON:    payloadBytes,
		ContentSHA384:  domain.ComputeBytesSHA384(payloadBytes),
		RequiredRoles:  domain.PortalWidgetPopulationStats.AllowedRolePolicy(),
		RefreshedAt:    time.Now().UTC(),
		ExpiresAt:      time.Now().UTC().Add(time.Minute),
		ServiceVersion: "0.1.0",
	})
	if err != nil {
		t.Fatalf("SnapshotRepository.Upsert: %v", err)
	}
	gotSnap, err := snapRepo.GetByWidgetKey(ctx, domain.PortalWidgetPopulationStats, time.Now().UTC())
	if err != nil || gotSnap.ID != upSnap.ID || gotSnap.IsStale {
		t.Fatalf("GetByWidgetKey = (%+v, %v)", gotSnap, err)
	}
}

func sharedcfgOutboxTest() svccfg.OutboxConfig {
	return svccfg.OutboxConfig{
		PollInterval:   50 * time.Millisecond,
		BatchSize:      10,
		PublishTimeout: 5 * time.Second,
		StreamName:     "WEBSITE_EVENTS",
	}
}
