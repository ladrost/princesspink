// SPDX-License-Identifier: BSD-3-Clause

//go:build integration

package main

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/nats-io/nats.go/jetstream"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/status"

	sharedcfg "github.com/ladrost/princesspink/libs/config"
	sharedcrypto "github.com/ladrost/princesspink/libs/crypto"
	characterv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/character/v1"
	chatv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/chat/v1"
	commonv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/common/v1"
	useradminv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/useradmin/v1"
	websitev1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/website/v1"
	"github.com/ladrost/princesspink/libs/proto/grpcutil"
	"github.com/ladrost/princesspink/libs/uuid"
	uacrypto "github.com/ladrost/princesspink/services/user-admin/internal/crypto"
	"github.com/ladrost/princesspink/services/user-admin/internal/outbox"
	"github.com/ladrost/princesspink/services/user-admin/internal/repository"
	"github.com/ladrost/princesspink/services/user-admin/internal/service"
)

type crossServiceMTLS struct {
	caPath   string
	caCert   *x509.Certificate
	caKey    *ecdsa.PrivateKey
	dir      string
	nextSer  int64
	certPool *x509.CertPool
}

func newCrossServiceMTLS(t *testing.T) *crossServiceMTLS {
	t.Helper()

	dir := t.TempDir()
	caKey, err := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey(CA): %v", err)
	}
	now := time.Now().UTC()
	caTmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "princesspink-cross-e2e-ca"},
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.Add(24 * time.Hour),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, caTmpl, caTmpl, &caKey.PublicKey, caKey)
	if err != nil {
		t.Fatalf("CreateCertificate(CA): %v", err)
	}
	caCert, err := x509.ParseCertificate(caDER)
	if err != nil {
		t.Fatalf("ParseCertificate(CA): %v", err)
	}
	caPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER})
	caPath := e2eWriteSecretFile(t, dir, "ca.crt", string(caPEM))

	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(caPEM) {
		t.Fatal("AppendCertsFromPEM failed")
	}

	return &crossServiceMTLS{
		caPath:   caPath,
		caCert:   caCert,
		caKey:    caKey,
		dir:      dir,
		nextSer:  2,
		certPool: pool,
	}
}

func (m *crossServiceMTLS) issuePeerCert(t *testing.T, name string) (certPath, keyPath string) {
	t.Helper()

	k, err := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey(%s): %v", name, err)
	}
	now := time.Now().UTC()
	ser := m.nextSer
	m.nextSer++
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(ser),
		Subject:      pkix.Name{CommonName: name},
		NotBefore:    now.Add(-time.Hour),
		NotAfter:     now.Add(24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
		DNSNames:     []string{"localhost", name},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, m.caCert, &k.PublicKey, m.caKey)
	if err != nil {
		t.Fatalf("CreateCertificate(%s): %v", name, err)
	}
	keyDER, err := x509.MarshalECPrivateKey(k)
	if err != nil {
		t.Fatalf("MarshalECPrivateKey(%s): %v", name, err)
	}
	certPath = e2eWriteSecretFile(t, m.dir, name+".crt", string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})))
	keyPath = e2eWriteSecretFile(t, m.dir, name+".key", string(pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})))
	return certPath, keyPath
}

type crossServicePasswords struct {
	uaMigrator   string
	uaApp        string
	webMigrator  string
	webApp       string
	chatMigrator string
	chatWorldApp string
	chatApp      string
	charMigrator string
	charApp      string
}

func crossProvisionAllSchemasAndRoles(
	ctx context.Context,
	t *testing.T,
	superPool *pgxpool.Pool,
	pw crossServicePasswords,
) {
	t.Helper()

	e2eProvisionRoles(ctx, t, superPool, pw.uaMigrator, pw.uaApp)

	for _, r := range []struct {
		name string
		pass string
	}{
		{name: "website_migrator", pass: pw.webMigrator},
		{name: "website_app", pass: pw.webApp},
		{name: "chat_migrator", pass: pw.chatMigrator},
		{name: "chat_world_registry_app", pass: pw.chatWorldApp},
		{name: "chat_service_app", pass: pw.chatApp},
		{name: "character_registry_migrator", pass: pw.charMigrator},
		{name: "character_registry_app", pass: pw.charApp},
	} {
		stmt := fmt.Sprintf("CREATE ROLE %s WITH LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT NOREPLICATION NOBYPASSRLS PASSWORD '%s'", r.name, r.pass)
		if _, err := superPool.Exec(ctx, stmt); err != nil {
			t.Fatalf("create phase2 role %s: %v", r.name, err)
		}
	}

	statements := []string{
		`GRANT CONNECT ON DATABASE princesspink TO website_migrator, website_app, chat_migrator, chat_world_registry_app, chat_service_app, character_registry_migrator, character_registry_app`,
		`REVOKE ALL ON SCHEMA public FROM PUBLIC, website_migrator, website_app, chat_migrator, chat_world_registry_app, chat_service_app, character_registry_migrator, character_registry_app`,
		`CREATE SCHEMA IF NOT EXISTS website AUTHORIZATION website_migrator`,
		`REVOKE ALL ON SCHEMA website FROM PUBLIC, user_admin_migrator, user_admin_app`,
		`GRANT USAGE, CREATE ON SCHEMA website TO website_migrator`,
		`GRANT USAGE ON SCHEMA website TO website_app`,
		`ALTER ROLE website_migrator IN DATABASE princesspink SET search_path = website`,
		`ALTER ROLE website_app IN DATABASE princesspink SET search_path = website`,
		`ALTER DEFAULT PRIVILEGES FOR ROLE website_migrator IN SCHEMA website GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO website_app`,
		`ALTER DEFAULT PRIVILEGES FOR ROLE website_migrator IN SCHEMA website GRANT USAGE, SELECT ON SEQUENCES TO website_app`,
		`ALTER DEFAULT PRIVILEGES FOR ROLE website_migrator IN SCHEMA website GRANT EXECUTE ON FUNCTIONS TO website_app`,

		`CREATE SCHEMA IF NOT EXISTS chat AUTHORIZATION chat_migrator`,
		`REVOKE ALL ON SCHEMA chat FROM PUBLIC, user_admin_migrator, user_admin_app, website_migrator, website_app`,
		`GRANT USAGE, CREATE ON SCHEMA chat TO chat_migrator`,
		`GRANT USAGE ON SCHEMA chat TO chat_world_registry_app, chat_service_app`,
		`ALTER ROLE chat_migrator IN DATABASE princesspink SET search_path = chat`,
		`ALTER ROLE chat_world_registry_app IN DATABASE princesspink SET search_path = chat`,
		`ALTER ROLE chat_service_app IN DATABASE princesspink SET search_path = chat`,
		`ALTER DEFAULT PRIVILEGES FOR ROLE chat_migrator IN SCHEMA chat GRANT USAGE, SELECT ON SEQUENCES TO chat_world_registry_app, chat_service_app`,
		`ALTER DEFAULT PRIVILEGES FOR ROLE chat_migrator IN SCHEMA chat GRANT EXECUTE ON FUNCTIONS TO chat_world_registry_app, chat_service_app`,

		`CREATE SCHEMA IF NOT EXISTS character_registry AUTHORIZATION character_registry_migrator`,
		`REVOKE ALL ON SCHEMA character_registry FROM PUBLIC, user_admin_migrator, user_admin_app, website_migrator, website_app, chat_migrator, chat_world_registry_app, chat_service_app`,
		`GRANT USAGE, CREATE ON SCHEMA character_registry TO character_registry_migrator`,
		`GRANT USAGE ON SCHEMA character_registry TO character_registry_app`,
		`ALTER ROLE character_registry_migrator IN DATABASE princesspink SET search_path = character_registry`,
		`ALTER ROLE character_registry_app IN DATABASE princesspink SET search_path = character_registry`,
		`CREATE EXTENSION IF NOT EXISTS btree_gist SCHEMA character_registry`,
		`ALTER DEFAULT PRIVILEGES FOR ROLE character_registry_migrator IN SCHEMA character_registry GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO character_registry_app`,
		`ALTER DEFAULT PRIVILEGES FOR ROLE character_registry_migrator IN SCHEMA character_registry GRANT USAGE, SELECT ON SEQUENCES TO character_registry_app`,
		`ALTER DEFAULT PRIVILEGES FOR ROLE character_registry_migrator IN SCHEMA character_registry GRANT EXECUTE ON FUNCTIONS TO character_registry_app`,
	}
	for _, stmt := range statements {
		if _, err := superPool.Exec(ctx, stmt); err != nil {
			t.Fatalf("exec schema provisioning %q: %v", stmt, err)
		}
	}
}

func crossEnsureJetStreamStreams(ctx context.Context, t *testing.T, natsURL string) {
	t.Helper()

	nc, js, err := outbox.ConnectNATS(
		sharedcfg.EnvironmentLocal,
		sharedcfg.NATSConfig{
			URL:            natsURL,
			ConnectTimeout: 5 * time.Second,
			ReconnectWait:  time.Second,
			DrainTimeout:   10 * time.Second,
			MaxReconnects:  5,
			TLSMinVersion:  "1.3",
		},
		sharedcfg.EncryptionConfig{AEADAlgorithm: sharedcfg.AEADAlgorithmAES256GCM, TLSRequirePQ: true},
		nil,
	)
	if err != nil {
		t.Fatalf("ConnectNATS(crossEnsureJetStreamStreams): %v", err)
	}
	defer nc.Close()

	streams := []jetstream.StreamConfig{
		{Name: "USERS_GOVERNANCE", Subjects: []string{"system.>", "user.>", "group.>", "eco.>"}, Storage: jetstream.FileStorage},
		{Name: "WEBSITE_EVENTS", Subjects: []string{"website.>"}, Storage: jetstream.FileStorage},
		{Name: "CHAT_WORLD", Subjects: []string{"chat.world.*", "chat.world_server.*", "chat.user.*", "chat.message.*"}, Storage: jetstream.FileStorage},
		{Name: "CHAT_GROUP", Subjects: []string{"chat.group.*"}, Storage: jetstream.FileStorage},
		{Name: "CHAT_DM", Subjects: []string{"chat.dm.*", "chat.dm.*.*"}, Storage: jetstream.FileStorage},
		{Name: "SIMULATION_LIFECYCLE", Subjects: []string{"sim.>", "character.>", "roleplay.>", "gamification.>"}, Storage: jetstream.FileStorage},
	}
	for _, sc := range streams {
		if _, err := js.CreateOrUpdateStream(ctx, sc); err != nil {
			t.Fatalf("CreateOrUpdateStream(%s): %v", sc.Name, err)
		}
	}
}

func crossBuildPhase2Binaries(ctx context.Context, t *testing.T, repoRoot, binDir string) map[string]string {
	t.Helper()

	targets := map[string]struct {
		modDir string
		pkg    string
	}{
		"website-service":     {modDir: filepath.Join(repoRoot, "services", "website-service"), pkg: "./cmd/website-service"},
		"chat-world-registry": {modDir: filepath.Join(repoRoot, "services", "chat-world-registry"), pkg: "./cmd/chat-world-registry"},
		"chat-service":        {modDir: filepath.Join(repoRoot, "services", "chat-service"), pkg: "./cmd/chat-service"},
		"character-registry":  {modDir: filepath.Join(repoRoot, "services", "character-registry"), pkg: "./cmd/character-registry"},
	}
	bins := make(map[string]string, len(targets))
	for name, spec := range targets {
		outBin := filepath.Join(binDir, name)
		cmd := exec.CommandContext(ctx, "go", "build", "-o", outBin, spec.pkg) // #nosec G204 -- constant local service package paths inside integration test
		cmd.Dir = spec.modDir
		cmd.Env = append(os.Environ(), "GOWORK=off", "CGO_ENABLED=0", "GOOS=linux")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("go build %s failed: %v\n%s", name, err, string(out))
		}
		bins[name] = outBin
	}
	return bins
}

func crossRunCommand(ctx context.Context, t *testing.T, bin string, args []string, extraEnv map[string]string) {
	t.Helper()

	cmd := exec.CommandContext(ctx, bin, args...) // #nosec G204 -- binary path produced by crossBuildPhase2Binaries in t.TempDir()
	env := append([]string(nil), os.Environ()...)
	for k, v := range extraEnv {
		env = append(env, k+"="+v)
	}
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%s %v failed: %v\n%s", filepath.Base(bin), args, err, string(out))
	}
}

func crossStartDaemon(
	ctx context.Context,
	t *testing.T,
	name, bin string,
	args []string,
	extraEnv map[string]string,
	adminPort int,
	readyTLS *tls.Config,
) (stopFn func()) {
	t.Helper()

	cmd := exec.CommandContext(ctx, bin, args...) // #nosec G204 -- binary path produced by crossBuildPhase2Binaries in t.TempDir()
	env := append([]string(nil), os.Environ()...)
	for k, v := range extraEnv {
		env = append(env, k+"="+v)
	}
	cmd.Env = env
	var logBuf bytes.Buffer
	var logMu sync.Mutex
	cmd.Stdout = &lockedWriter{mu: &logMu, w: &logBuf}
	cmd.Stderr = &lockedWriter{mu: &logMu, w: &logBuf}

	if err := cmd.Start(); err != nil {
		t.Fatalf("start %s: %v", name, err)
	}

	waitDone := make(chan error, 1)
	go func() {
		waitDone <- cmd.Wait()
	}()

	httpClient := &http.Client{
		Timeout:   2 * time.Second,
		Transport: &http.Transport{TLSClientConfig: readyTLS},
	}
	defer httpClient.CloseIdleConnections()

	scheme := "http"
	if readyTLS != nil {
		scheme = "https"
	}
	readyURL := fmt.Sprintf("%s://127.0.0.1:%d/readyz", scheme, adminPort)
	deadline := time.Now().Add(45 * time.Second)
	ready := false
	for time.Now().Before(deadline) {
		select {
		case exitErr := <-waitDone:
			logMu.Lock()
			logs := logBuf.String()
			logMu.Unlock()
			t.Fatalf("%s exited prematurely before ready (%v):\n%s", name, exitErr, logs)
		default:
		}
		req, reqErr := http.NewRequestWithContext(ctx, http.MethodGet, readyURL, http.NoBody)
		if reqErr == nil {
			resp, doErr := httpClient.Do(req)
			if doErr == nil {
				_, _ = io.Copy(io.Discard, resp.Body)
				_ = resp.Body.Close()
				if resp.StatusCode == http.StatusOK {
					ready = true
					break
				}
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	if !ready {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		logMu.Lock()
		logs := logBuf.String()
		logMu.Unlock()
		t.Fatalf("%s did not become ready on %s within timeout:\n%s", name, readyURL, logs)
	}

	return func() {
		if cmd.Process != nil {
			_ = cmd.Process.Signal(syscall.SIGTERM)
		}
		select {
		case err := <-waitDone:
			if err != nil {
				t.Logf("%s exited on SIGTERM: %v", name, err)
			}
		case <-time.After(10 * time.Second):
			if cmd.Process != nil {
				_ = cmd.Process.Kill()
			}
			<-waitDone
		}
	}
}

type lockedWriter struct {
	mu *sync.Mutex
	w  io.Writer
}

func (lw *lockedWriter) Write(p []byte) (int, error) {
	lw.mu.Lock()
	defer lw.mu.Unlock()
	return lw.w.Write(p)
}

func crossSeedCharacterRow(
	ctx context.Context,
	t *testing.T,
	pool *pgxpool.Pool,
	ring *sharedcrypto.KeyRing,
	charID uuid.CharacterID,
	ownerID *uuid.UserID,
	name string,
	gender string,
	dob time.Time,
	dod *time.Time,
) {
	t.Helper()

	nameEnc, err := ring.Seal(ctx, sharedcrypto.ColumnAAD("character_registry", "characters", "name_enc", charID.String()), []byte(name))
	if err != nil {
		t.Fatalf("seal character name_enc(%s): %v", name, err)
	}
	lifecycle := "ALIVE"
	if dod != nil {
		lifecycle = "DECEASED"
	}
	_, err = pool.Exec(ctx, `
		INSERT INTO character_registry.characters (
			id, owner_user_id, creation_source, name_enc, gender, blood_type,
			lifecycle_state, life_simulation_status, simulated_until_sim,
			date_of_birth, date_of_death, height_cm, weight_kg
		) VALUES ($1, $2, 'SYSTEM_SEED', $3, $4, 'A+', $5, 'LIVE_SIMULATING', $6, $7, $8, 170.0, 65.0)
	`, charID, ownerID, nameEnc, gender, lifecycle, dob, dob, dod)
	if err != nil {
		t.Fatalf("insert character_registry.characters(%s): %v", name, err)
	}
}

func TestCrossServicePQMTLSIntegrationEndToEnd(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Minute)
	defer cancel()

	// Locate repository root and refdata directory.
	wd, err := os.Getwd()
	if err != nil {
		t.Fatalf("Getwd: %v", err)
	}
	repoRoot := ""
	for cur := wd; cur != filepath.Dir(cur); cur = filepath.Dir(cur) {
		if _, statErr := os.Stat(filepath.Join(cur, "data", "refdata", "manifest.json")); statErr == nil {
			repoRoot = cur
			break
		}
	}
	if repoRoot == "" {
		t.Fatalf("unable to locate repository root containing data/refdata/manifest.json from %s", wd)
	}
	refdataDir := filepath.Join(repoRoot, "data", "refdata")

	// 1. Start PostgreSQL 19+ and NATS JetStream containers.
	pgSuperSecret := e2eRandomHex(t, 24)
	pw := crossServicePasswords{
		uaMigrator:   e2eRandomHex(t, 24),
		uaApp:        e2eRandomHex(t, 24),
		webMigrator:  e2eRandomHex(t, 24),
		webApp:       e2eRandomHex(t, 24),
		chatMigrator: e2eRandomHex(t, 24),
		chatWorldApp: e2eRandomHex(t, 24),
		chatApp:      e2eRandomHex(t, 24),
		charMigrator: e2eRandomHex(t, 24),
		charApp:      e2eRandomHex(t, 24),
	}

	pgHost, pgPort, pgCleanup := e2eStartPostgres19(ctx, t, pgSuperSecret)
	defer pgCleanup()
	natsURL, natsCleanup := e2eStartNATSJetStream(ctx, t)
	defer natsCleanup()

	superPool := e2eConnectPool(ctx, t, pgHost, pgPort, "postgres", pgSuperSecret)
	crossProvisionAllSchemasAndRoles(ctx, t, superPool, pw)
	superPool.Close()
	crossEnsureJetStreamStreams(ctx, t, natsURL)

	// 2. Write synthetic secret files and issue PQ Hybrid mTLS peer certificates.
	secDir := t.TempDir()
	uaKEKPath := e2eWriteSecretFile(t, secDir, "kek-user-admin", e2eRandomHex(t, 32))
	uaBidxPath := e2eWriteSecretFile(t, secDir, "user-admin-bidx", e2eRandomHex(t, 64))
	uaMigPWPath := e2eWriteSecretFile(t, secDir, "ua-mig-pw", pw.uaMigrator)
	uaAppPWPath := e2eWriteSecretFile(t, secDir, "ua-app-pw", pw.uaApp)

	webKEKPath := e2eWriteSecretFile(t, secDir, "kek-website", e2eRandomHex(t, 32))
	webMigPWPath := e2eWriteSecretFile(t, secDir, "web-mig-pw", pw.webMigrator)
	webAppPWPath := e2eWriteSecretFile(t, secDir, "web-app-pw", pw.webApp)

	chatKEKHex := e2eRandomHex(t, 32)
	chatKEKPath := e2eWriteSecretFile(t, secDir, "kek-chat", chatKEKHex)
	chatBidxPath := e2eWriteSecretFile(t, secDir, "chat-bidx", e2eRandomHex(t, 64))
	chatMigPWPath := e2eWriteSecretFile(t, secDir, "chat-mig-pw", pw.chatMigrator)
	chatWorldPWPath := e2eWriteSecretFile(t, secDir, "chat-world-pw", pw.chatWorldApp)
	chatAppPWPath := e2eWriteSecretFile(t, secDir, "chat-app-pw", pw.chatApp)

	charKEKHex := e2eRandomHex(t, 32)
	charKEKPath := e2eWriteSecretFile(t, secDir, "kek-char", charKEKHex)
	gametesKEKPath := e2eWriteSecretFile(t, secDir, "kek-gametes", e2eRandomHex(t, 32))
	charMigPWPath := e2eWriteSecretFile(t, secDir, "char-mig-pw", pw.charMigrator)
	charAppPWPath := e2eWriteSecretFile(t, secDir, "char-app-pw", pw.charApp)

	jwtSigner, err := sharedcrypto.GenerateMLDSASigner(sharedcrypto.SigAlgMLDSA65, "cross-mldsa65-v1")
	if err != nil {
		t.Fatalf("GenerateMLDSASigner: %v", err)
	}
	jwtPEM, err := jwtSigner.MarshalPEM()
	if err != nil {
		t.Fatalf("MarshalPEM: %v", err)
	}
	jwtKeyPath := e2eWriteSecretFile(t, secDir, "jwt-key", string(jwtPEM))

	adminEmail := "cross.custodian@example.org"
	adminBootPass := "CrossCustodian!" + e2eRandomHex(t, 8)
	adminRotatedPass := "CrossRotated!" + e2eRandomHex(t, 8)
	adminEmailPath := e2eWriteSecretFile(t, secDir, "boot-email", adminEmail)
	adminPassPath := e2eWriteSecretFile(t, secDir, "boot-pass", adminBootPass)

	mtlsPKI := newCrossServiceMTLS(t)
	uaCert, uaKey := mtlsPKI.issuePeerCert(t, "user-admin")
	webCert, webKey := mtlsPKI.issuePeerCert(t, "website-service")
	chatCert, chatKey := mtlsPKI.issuePeerCert(t, "chat-service")
	charCert, charKey := mtlsPKI.issuePeerCert(t, "character-registry")
	cliCert, cliKey := mtlsPKI.issuePeerCert(t, "cross-test-client")

	cliTLSCfg := grpcutil.TLSConfig{
		Enabled:     true,
		MTLSEnabled: true,
		MinVersion:  "1.3",
		CertFile:    cliCert,
		KeyFile:     cliKey,
		CAFile:      mtlsPKI.caPath,
		ServerName:  "127.0.0.1",
	}
	rawTLS, err := grpcutil.NewClientTLSConfig(sharedcfg.EnvironmentProd, cliTLSCfg)
	if err != nil {
		t.Fatalf("NewClientTLSConfig: %v", err)
	}

	// 3. Reserve ports for all 4 Phase 1-2 services.
	uaGRPCPort := e2eReservePort(t)
	uaAdminPort := e2eReservePort(t)
	webGRPCPort := e2eReservePort(t)
	webAdminPort := e2eReservePort(t)
	chatGRPCPort := e2eReservePort(t)
	chatAdminPort := e2eReservePort(t)
	charGRPCPort := e2eReservePort(t)
	charAdminPort := e2eReservePort(t)

	uaAddr := fmt.Sprintf("127.0.0.1:%d", uaGRPCPort)
	webAddr := fmt.Sprintf("127.0.0.1:%d", webGRPCPort)
	chatAddr := fmt.Sprintf("127.0.0.1:%d", chatGRPCPort)
	charAddr := fmt.Sprintf("127.0.0.1:%d", charGRPCPort)

	// 4. Build Phase 2 binaries & execute all migrations + bootstraps.
	binDir := t.TempDir()
	bins := crossBuildPhase2Binaries(ctx, t, repoRoot, binDir)

	commonPgEnv := map[string]string{
		"ENVIRONMENT":     "local",
		"DB_HOST":         pgHost,
		"DB_PORT":         strconv.Itoa(pgPort),
		"DB_NAME":         "princesspink",
		"DB_SSLMODE":      "disable",
		"LOG_FORMAT":      "json",
		"LOG_LEVEL":       "warn",
		"TLS_PQ_REQUIRED": "true",
	}

	mergeEnv := func(parts ...map[string]string) map[string]string {
		out := make(map[string]string)
		for _, p := range parts {
			for k, v := range p {
				out[k] = v
			}
		}
		return out
	}

	crossRunCommand(ctx, t, bins["website-service"], []string{"migrate"}, mergeEnv(commonPgEnv, map[string]string{
		"SERVICE_NAME": "website-service", "SERVICE_NAMESPACE": "website",
		"DB_USER": "website_migrator", "DB_PASSWORD_FILE": webMigPWPath, "WEBSITE_KEK_FILE": webKEKPath,
	}))
	crossRunCommand(ctx, t, bins["website-service"], []string{"bootstrap"}, mergeEnv(commonPgEnv, map[string]string{
		"SERVICE_NAME": "website-service", "SERVICE_NAMESPACE": "website",
		"DB_USER": "website_app", "DB_PASSWORD_FILE": webAppPWPath, "WEBSITE_KEK_FILE": webKEKPath,
	}))

	crossRunCommand(ctx, t, bins["chat-world-registry"], []string{"migrate"}, mergeEnv(commonPgEnv, map[string]string{
		"SERVICE_NAME": "chat-world-registry", "SERVICE_NAMESPACE": "chat",
		"DB_USER": "chat_migrator", "DB_PASSWORD_FILE": chatMigPWPath, "CHAT_KEK_FILE": chatKEKPath,
	}))
	crossRunCommand(ctx, t, bins["chat-world-registry"], []string{"bootstrap"}, mergeEnv(commonPgEnv, map[string]string{
		"SERVICE_NAME": "chat-world-registry", "SERVICE_NAMESPACE": "chat",
		"DB_USER": "chat_world_registry_app", "DB_PASSWORD_FILE": chatWorldPWPath, "CHAT_KEK_FILE": chatKEKPath,
	}))
	crossRunCommand(ctx, t, bins["chat-service"], []string{"migrate"}, mergeEnv(commonPgEnv, map[string]string{
		"SERVICE_NAME": "chat-service", "SERVICE_NAMESPACE": "chat",
		"DB_USER": "chat_service_app", "DB_PASSWORD_FILE": chatAppPWPath, "CHAT_KEK_FILE": chatKEKPath,
	}))

	crossRunCommand(ctx, t, bins["character-registry"], []string{"migrate"}, mergeEnv(commonPgEnv, map[string]string{
		"SERVICE_NAME": "character-registry", "SERVICE_NAMESPACE": "character-sheet",
		"DB_USER": "character_registry_migrator", "DB_PASSWORD_FILE": charMigPWPath,
		"CHARACTER_REGISTRY_KEK_FILE": charKEKPath, "SQLITE_GAMETES_KEK_FILE": gametesKEKPath,
	}))

	// 5. Run user-admin migrate + bootstrap + start user-admin serve in-process with PQ Hybrid mTLS & wired upstreams!
	for k, v := range map[string]string{
		"SERVICE_NAME":             "user-admin",
		"SERVICE_NAMESPACE":        "user-admin",
		"ENVIRONMENT":              "local",
		"DB_HOST":                  pgHost,
		"DB_PORT":                  strconv.Itoa(pgPort),
		"DB_NAME":                  "princesspink",
		"DB_SSLMODE":               "disable",
		"USER_ADMIN_KEK_FILE":      uaKEKPath,
		"USER_ADMIN_BIDX_KEY_FILE": uaBidxPath,
		"LOG_FORMAT":               "json",
		"LOG_LEVEL":                "warn",
		"DB_USER":                  "user_admin_migrator",
		"DB_PASSWORD_FILE":         uaMigPWPath,
	} {
		t.Setenv(k, v)
	}

	var cliOut bytes.Buffer
	if runErr := run(ctx, []string{"migrate"}, &cliOut); runErr != nil {
		t.Fatalf("user-admin migrate: %v", runErr)
	}

	t.Setenv("DB_USER", "user_admin_app")
	t.Setenv("DB_PASSWORD_FILE", uaAppPWPath)
	t.Setenv("BOOTSTRAP_ADMIN_EMAIL_FILE", adminEmailPath)
	t.Setenv("BOOTSTRAP_ADMIN_PASSWORD_FILE", adminPassPath)
	t.Setenv("BOOTSTRAP_ADMIN_DISPLAY_NAME", "Cross Custodian")
	t.Setenv("BOOTSTRAP_FORCE_PASSWORD_ROTATION", "true")
	if runErr := run(ctx, []string{"bootstrap"}, &cliOut); runErr != nil {
		t.Fatalf("user-admin bootstrap: %v", runErr)
	}

	// Configure PQ Hybrid mTLS + real upstream targets on user-admin serve.
	t.Setenv("SERVER_HOST", "127.0.0.1")
	t.Setenv("SERVER_GRPC_PORT", strconv.Itoa(uaGRPCPort))
	t.Setenv("SERVER_ADMIN_PORT", strconv.Itoa(uaAdminPort))
	t.Setenv("TELEMETRY_ADMIN_PORT", strconv.Itoa(uaAdminPort))
	t.Setenv("SERVER_TLS_ENABLED", "true")
	t.Setenv("SERVER_MTLS_ENABLED", "true")
	t.Setenv("SERVER_TLS_MIN_VERSION", "1.3")
	t.Setenv("SERVER_TLS_CERT_FILE", uaCert)
	t.Setenv("SERVER_TLS_KEY_FILE", uaKey)
	t.Setenv("SERVER_TLS_CA_FILE", mtlsPKI.caPath)
	t.Setenv("GRPC_CLIENT_TLS_SERVER_NAME", "127.0.0.1")
	t.Setenv("TLS_PQ_REQUIRED", "true")
	t.Setenv("NATS_URL", natsURL)
	t.Setenv("JWT_SIGNING_KEY_FILE", jwtKeyPath)
	t.Setenv("REQUIRE_ADMIN_MFA", "true")
	t.Setenv("REQUIRE_GM_MFA", "false")
	t.Setenv("REQUIRE_SCIENTIST_MFA", "false")
	t.Setenv("REQUIRE_EMAIL_VERIFICATION", "false")
	t.Setenv("GDPR_ERASURE_GRACE_PERIOD", "1m")
	t.Setenv("GDPR_SWEEP_INTERVAL", "250ms")
	t.Setenv("GDPR_EXPORT_COOLDOWN", "0s")
	t.Setenv("OUTBOX_POLL_INTERVAL", "50ms")
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "")
	t.Setenv("CHARACTER_REGISTRY_GRPC_TARGET", charAddr)
	t.Setenv("CHAT_SERVICE_GRPC_TARGET", chatAddr)
	t.Setenv("WEBSITE_SERVICE_GRPC_TARGET", webAddr)

	var clockMu sync.Mutex
	curNow := time.Now().UTC().Truncate(time.Microsecond)
	clockFn := func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		return curNow
	}
	advanceClock := func(d time.Duration) {
		clockMu.Lock()
		curNow = curNow.Add(d)
		clockMu.Unlock()
	}

	sigCtx, stopSig := signal.NotifyContext(ctx, syscall.SIGTERM)
	defer stopSig()
	uaReadyCh := make(chan struct{}, 1)
	uaErrCh := make(chan error, 1)
	go func() {
		uaErrCh <- runServeWithHooks(sigCtx, sharedcfg.NewBuildInfo("0.2.0-cross", "cross01", "2026-12-21T00:00:00Z"), serveHooks{
			Clock: clockFn,
			OnReady: func(_, _ string) {
				uaReadyCh <- struct{}{}
			},
		})
	}()
	select {
	case <-uaReadyCh:
	case uaErr := <-uaErrCh:
		t.Fatalf("user-admin serve exited early: %v", uaErr)
	case <-time.After(30 * time.Second):
		t.Fatal("timed out waiting for user-admin serve")
	}
	defer func() {
		stopSig()
		select {
		case err := <-uaErrCh:
			if err != nil {
				t.Logf("user-admin shutdown returned: %v", err)
			}
		case <-time.After(10 * time.Second):
			t.Log("timed out waiting for user-admin shutdown")
		}
	}()

	// 6. Launch website-service, chat-service, and character-registry with PQ Hybrid mTLS.
	tlsSharedEnv := func(cert, key string, grpcPort, adminPort int) map[string]string {
		return map[string]string{
			"SERVER_HOST":                 "127.0.0.1",
			"SERVER_GRPC_PORT":            strconv.Itoa(grpcPort),
			"SERVER_ADMIN_PORT":           strconv.Itoa(adminPort),
			"TELEMETRY_ADMIN_PORT":        strconv.Itoa(adminPort),
			"SERVER_TLS_ENABLED":          "true",
			"SERVER_MTLS_ENABLED":         "true",
			"SERVER_TLS_MIN_VERSION":      "1.3",
			"SERVER_TLS_CERT_FILE":        cert,
			"SERVER_TLS_KEY_FILE":         key,
			"SERVER_TLS_CA_FILE":          mtlsPKI.caPath,
			"GRPC_CLIENT_TLS_ENABLED":     "true",
			"GRPC_CLIENT_MTLS_ENABLED":    "true",
			"GRPC_CLIENT_TLS_MIN_VERSION": "1.3",
			"GRPC_CLIENT_TLS_CERT_FILE":   cert,
			"GRPC_CLIENT_TLS_KEY_FILE":    key,
			"GRPC_CLIENT_TLS_CA_FILE":     mtlsPKI.caPath,
			"GRPC_CLIENT_TLS_SERVER_NAME": "127.0.0.1",
			"NATS_URL":                    natsURL,
			"OUTBOX_POLL_INTERVAL":        "50ms",
			"OTEL_EXPORTER_OTLP_ENDPOINT": "",
			"USER_ADMIN_GRPC_TARGET":      uaAddr,
		}
	}

	stopWeb := crossStartDaemon(ctx, t, "website-service", bins["website-service"], []string{"serve"}, mergeEnv(
		commonPgEnv,
		tlsSharedEnv(webCert, webKey, webGRPCPort, webAdminPort),
		map[string]string{
			"SERVICE_NAME": "website-service", "SERVICE_NAMESPACE": "website",
			"DB_USER": "website_app", "DB_PASSWORD_FILE": webAppPWPath, "WEBSITE_KEK_FILE": webKEKPath,
			"REQUIRE_ADMIN_MFA": "true",
		},
	), webAdminPort, rawTLS)
	defer stopWeb()

	stopChat := crossStartDaemon(ctx, t, "chat-service", bins["chat-service"], []string{"serve"}, mergeEnv(
		commonPgEnv,
		tlsSharedEnv(chatCert, chatKey, chatGRPCPort, chatAdminPort),
		map[string]string{
			"SERVICE_NAME": "chat-service", "SERVICE_NAMESPACE": "chat",
			"DB_USER": "chat_service_app", "DB_PASSWORD_FILE": chatAppPWPath,
			"CHAT_KEK_FILE": chatKEKPath, "CHAT_BIDX_KEY_FILE": chatBidxPath,
			"CHAT_WORLD_HOP_COOLDOWN": "0s",
		},
	), chatAdminPort, rawTLS)
	defer stopChat()

	stopChar := crossStartDaemon(ctx, t, "character-registry", bins["character-registry"], []string{"serve"}, mergeEnv(
		commonPgEnv,
		tlsSharedEnv(charCert, charKey, charGRPCPort, charAdminPort),
		map[string]string{
			"SERVICE_NAME": "character-registry", "SERVICE_NAMESPACE": "character-sheet",
			"DB_USER": "character_registry_app", "DB_PASSWORD_FILE": charAppPWPath,
			"CHARACTER_REGISTRY_KEK_FILE": charKEKPath, "SQLITE_GAMETES_KEK_FILE": gametesKEKPath,
			"REFDATA_DIR": refdataDir, "CHAT_SERVICE_GRPC_TARGET": chatAddr,
			"TRANSFER_EXPIRY_SWEEP_INTERVAL": "1h",
		},
	), charAdminPort, rawTLS)
	defer stopChar()

	// 7. Dial all 4 services using PQ Hybrid mTLS 1.3 and assert SERVING + PQ cipher negotiation.
	dialMTLS := func(target string) *grpc.ClientConn {
		c, dialErr := service.DialGRPCClient(target, sharedcfg.EnvironmentProd, "0.2.0-cross", 5*time.Second, cliTLSCfg, nil)
		if dialErr != nil {
			t.Fatalf("DialGRPCClient(%s): %v", target, dialErr)
		}
		t.Cleanup(func() { _ = c.Close() })
		return c
	}

	uaConn := dialMTLS(uaAddr)
	charConn := dialMTLS(charAddr)
	chatConn := dialMTLS(chatAddr)
	webConn := dialMTLS(webAddr)

	for name, conn := range map[string]*grpc.ClientConn{
		"user-admin": uaConn, "character-registry": charConn, "chat-service": chatConn, "website-service": webConn,
	} {
		hc, hcErr := healthpb.NewHealthClient(conn).Check(ctx, &healthpb.HealthCheckRequest{})
		if hcErr != nil || hc.GetStatus() != healthpb.HealthCheckResponse_SERVING {
			t.Fatalf("Health.Check(%s over PQ mTLS) = (%+v, %v)", name, hc, hcErr)
		}
	}

	// Also prove a raw PQ TLS handshake negotiates TLS 1.3 with a Post-Quantum hybrid group!
	pqConn, err := (&tls.Dialer{Config: rawTLS}).DialContext(ctx, "tcp", uaAddr)
	if err != nil {
		t.Fatalf("PQ TLS Dial(%s): %v", uaAddr, err)
	}
	cs := pqConn.(*tls.Conn).ConnectionState()
	_ = pqConn.Close()
	if cs.Version < tls.VersionTLS13 || (cs.CurveID != tls.SecP384r1MLKEM1024 && cs.CurveID != tls.X25519MLKEM768 && cs.CurveID != tls.SecP256r1MLKEM768) {
		t.Fatalf("expected TLS 1.3 + PQ hybrid group, got version=0x%04x curve=%s", cs.Version, cs.CurveID)
	}

	authClient := useradminv1.NewAuthServiceClient(uaConn)
	userClient := useradminv1.NewUserServiceClient(uaConn)
	govClient := useradminv1.NewRoleGovernanceServiceClient(uaConn)
	grpClient := useradminv1.NewGroupServiceClient(uaConn)
	gdprClient := useradminv1.NewGdprServiceClient(uaConn)
	authzClient := useradminv1.NewAuthorizationServiceClient(uaConn)
	charClient := characterv1.NewCharacterRegistryServiceClient(charConn)
	transferClient := characterv1.NewCharacterTransferServiceClient(charConn)
	chatClient := chatv1.NewChatServiceClient(chatConn)
	webClient := websitev1.NewWebsiteServiceClient(webConn)

	// 8. Onboard SYSTEM_ADMIN (password rotation + TOTP MFA) & register GM, 3 Players, and Scientist.
	uaAppPool := e2eConnectPool(ctx, t, pgHost, pgPort, "user_admin_app", pw.uaApp)
	defer uaAppPool.Close()
	uaKEKBytes, err := repository.DeriveKEK(sharedcfg.EncryptionConfig{
		KEK:           sharedcfg.NewSecret(e2eReadFile(t, uaKEKPath)),
		AEADAlgorithm: sharedcfg.AEADAlgorithmAES256GCM,
		TLSRequirePQ:  true,
	})
	if err != nil {
		t.Fatalf("DeriveKEK(user-admin): %v", err)
	}
	uaRing, err := repository.LoadKeyRing(ctx, uaAppPool, uaKEKBytes)
	if err != nil {
		t.Fatalf("LoadKeyRing(user-admin): %v", err)
	}
	defer uaRing.Zeroize()
	totpHelper, err := uacrypto.NewTOTPEngine("PrincessPink", uaRing)
	if err != nil {
		t.Fatalf("NewTOTPEngine: %v", err)
	}

	policyDigest := strings.Repeat("aa", 48)
	adminActor := crossOnboardAdminActor(ctx, t, authClient, userClient, totpHelper, clockFn, advanceClock, adminEmail, adminBootPass, adminRotatedPass)

	registerActor := func(email, display, pass string, regRole useradminv1.RegistrationRole, wantRole commonv1.Role) (*commonv1.ActorContext, uuid.UserID) {
		reg, rErr := authClient.Register(ctx, &useradminv1.RegisterRequest{
			Email: email, Password: pass, DisplayName: display, RegistrationRole: regRole,
			PrivacyPolicyVersion: new("2026.12-v1"), PrivacyPolicyContentSha384: new(policyDigest), AgeThresholdAttested: new(true),
		})
		if rErr != nil {
			t.Fatalf("Register(%s): %v", email, rErr)
		}
		logResp, lErr := authClient.Login(ctx, &useradminv1.LoginRequest{Email: email, Password: pass})
		if lErr != nil {
			t.Fatalf("Login(%s): %v", email, lErr)
		}
		uid, pErr := uuid.ParseUserID(reg.GetUser().GetUserId().GetValue())
		if pErr != nil {
			t.Fatalf("ParseUserID(%s): %v", email, pErr)
		}
		return &commonv1.ActorContext{
			UserId: reg.GetUser().GetUserId(), Role: wantRole, SessionId: logResp.GetTokens().GetSessionId(),
		}, uid
	}

	gmPlayerActor, gmID := registerActor("cross.gm@example.org", "Cross GM", "StrongGM!2026", useradminv1.RegistrationRole_REGISTRATION_ROLE_PLAYER, commonv1.Role_ROLE_PLAYER)
	if _, nomErr := govClient.NominateInitialGameMaster(ctx, &useradminv1.NominateInitialGameMasterRequest{
		Actor: adminActor, TargetPlayerUserId: gmPlayerActor.GetUserId(), Rationale: "Initial GM for cross-service integration",
	}); nomErr != nil {
		t.Fatalf("NominateInitialGameMaster: %v", nomErr)
	}
	gmLogin, err := authClient.Login(ctx, &useradminv1.LoginRequest{Email: "cross.gm@example.org", Password: "StrongGM!2026"})
	if err != nil {
		t.Fatalf("Login(gm promoted): %v", err)
	}
	gmActor := &commonv1.ActorContext{
		UserId: gmLogin.GetUser().GetUserId(), Role: commonv1.Role_ROLE_GAME_MASTER, SessionId: gmLogin.GetTokens().GetSessionId(),
	}

	p1Pass := "StrongPlayer1!2026"
	p2Pass := "StrongPlayer2!2026"
	p3Pass := "StrongPlayer3!2026"
	p1Actor, p1ID := registerActor("cross.p1@example.org", "Cross Player One", p1Pass, useradminv1.RegistrationRole_REGISTRATION_ROLE_PLAYER, commonv1.Role_ROLE_PLAYER)
	p2Actor, p2ID := registerActor("cross.p2@example.org", "Cross Player Two", p2Pass, useradminv1.RegistrationRole_REGISTRATION_ROLE_PLAYER, commonv1.Role_ROLE_PLAYER)
	p3Actor, _ := registerActor("cross.p3@example.org", "Cross Player Three", p3Pass, useradminv1.RegistrationRole_REGISTRATION_ROLE_PLAYER, commonv1.Role_ROLE_PLAYER)
	sciActor, _ := registerActor("cross.sci@example.org", "Cross Scientist", "StrongScientist!2026", useradminv1.RegistrationRole_REGISTRATION_ROLE_SCIENTIST, commonv1.Role_ROLE_SCIENTIST)

	// 9. Verify Authorization Matrix Expansion (STATS_CHANGE_REQUEST_SUBMIT & STATS_CHANGE_REQUEST_REVIEW).
	if res, aErr := authzClient.AuthorizeAction(ctx, &useradminv1.AuthorizeActionRequest{
		Actor: sciActor, Action: useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_STATS_CHANGE_REQUEST_SUBMIT,
	}); aErr != nil || !res.GetAllowed() {
		t.Fatalf("SCIENTIST STATS_CHANGE_REQUEST_SUBMIT = (%+v, %v), want allowed", res, aErr)
	}
	for name, deniedActor := range map[string]*commonv1.ActorContext{"player": p1Actor, "gm": gmActor, "admin": adminActor} {
		if res, aErr := authzClient.AuthorizeAction(ctx, &useradminv1.AuthorizeActionRequest{
			Actor: deniedActor, Action: useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_STATS_CHANGE_REQUEST_SUBMIT,
		}); aErr != nil || res.GetAllowed() {
			t.Fatalf("%s on STATS_CHANGE_REQUEST_SUBMIT = (%+v, %v), want denied", name, res, aErr)
		}
	}
	if res, aErr := authzClient.AuthorizeAction(ctx, &useradminv1.AuthorizeActionRequest{
		Actor: adminActor, Action: useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_STATS_CHANGE_REQUEST_REVIEW,
	}); aErr != nil || !res.GetAllowed() {
		t.Fatalf("SYSTEM_ADMIN STATS_CHANGE_REQUEST_REVIEW = (%+v, %v), want allowed", res, aErr)
	}
	for name, deniedActor := range map[string]*commonv1.ActorContext{"scientist": sciActor, "gm": gmActor, "player": p1Actor} {
		if res, aErr := authzClient.AuthorizeAction(ctx, &useradminv1.AuthorizeActionRequest{
			Actor: deniedActor, Action: useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_STATS_CHANGE_REQUEST_REVIEW,
		}); aErr != nil || res.GetAllowed() {
			t.Fatalf("%s on STATS_CHANGE_REQUEST_REVIEW = (%+v, %v), want denied", name, res, aErr)
		}
	}

	// 10. Seed encrypted characters in character_registry and verify era-ineligible selection fails closed,
	// era-alive seat selection + NPC activation succeed, and ArchiveGroup irreversibly seals Group transfers!
	charAppPool := e2eConnectPool(ctx, t, pgHost, pgPort, "character_registry_app", pw.charApp)
	defer charAppPool.Close()
	charKEK, err := repository.DeriveKEK(sharedcfg.EncryptionConfig{
		KEK:           sharedcfg.NewSecret(charKEKHex),
		AEADAlgorithm: sharedcfg.AEADAlgorithmAES256GCM,
		TLSRequirePQ:  true,
	})
	if err != nil {
		t.Fatalf("DeriveKEK(char): %v", err)
	}

	var (
		charWrapAlg string
		charWrapped []byte
		charAEAD    string
		charVersion int16
		charStatus  string
	)
	if qErr := charAppPool.QueryRow(ctx, `
		SELECT key_version, wrap_alg, wrapped_dek, aead_alg, status
		FROM character_registry.encryption_keys
		WHERE status = 'ACTIVE' LIMIT 1
	`).Scan(&charVersion, &charWrapAlg, &charWrapped, &charAEAD, &charStatus); qErr != nil {
		t.Fatalf("query character_registry.encryption_keys: %v", qErr)
	}
	charDEK, err := sharedcrypto.UnwrapDEK(charKEK, charWrapped, fmt.Appendf(nil, "princesspink:schema:character_registry:dek:v%d", charVersion))
	if err != nil {
		t.Fatalf("UnwrapDEK(char): %v", err)
	}
	charAEADAlg, err := sharedcrypto.ParseAlgorithm(charAEAD)
	if err != nil {
		t.Fatalf("ParseAlgorithm(char): %v", err)
	}
	charRing, err := sharedcrypto.NewKeyRing(sharedcrypto.KeyEntry{
		Version:   uint16(charVersion), // #nosec G115 -- DB key_version is validated positive int16
		Algorithm: charAEADAlg,
		Status:    sharedcrypto.KeyStatusActive,
		DEK:       charDEK,
	})
	sharedcrypto.ZeroBytes(charDEK)
	if err != nil {
		t.Fatalf("NewKeyRing(char): %v", err)
	}
	defer charRing.Zeroize()

	charUnbornID, _ := uuid.NewCharacterID()
	charDeceasedID, _ := uuid.NewCharacterID()
	charP1ID, _ := uuid.NewCharacterID()
	charP2ID, _ := uuid.NewCharacterID()
	npcUnownedID, _ := uuid.NewCharacterID()

	dod1920 := time.Date(1920, 4, 1, 0, 0, 0, 0, time.UTC)
	crossSeedCharacterRow(ctx, t, charAppPool, charRing, charUnbornID, &p1ID, "FutureChild", "FEMALE", time.Date(1935, 1, 1, 0, 0, 0, 0, time.UTC), nil)
	crossSeedCharacterRow(ctx, t, charAppPool, charRing, charDeceasedID, &p1ID, "EarlyAncestor", "MALE", time.Date(1860, 1, 1, 0, 0, 0, 0, time.UTC), &dod1920)
	crossSeedCharacterRow(ctx, t, charAppPool, charRing, charP1ID, &p1ID, "EleanorCross", "FEMALE", time.Date(1898, 5, 10, 0, 0, 0, 0, time.UTC), nil)
	crossSeedCharacterRow(ctx, t, charAppPool, charRing, charP2ID, &p2ID, "ArthurCross", "MALE", time.Date(1896, 8, 22, 0, 0, 0, 0, time.UTC), nil)
	crossSeedCharacterRow(ctx, t, charAppPool, charRing, npcUnownedID, nil, "MayorNPC", "MALE", time.Date(1885, 2, 14, 0, 0, 0, 0, time.UTC), nil)

	grpCreate, err := grpClient.CreateGroup(ctx, &useradminv1.CreateGroupRequest{
		Actor: gmActor, Name: "Cross Service Campaign", SimStartDate: &commonv1.SimDate{Year: 1925, Month: 1, Day: 1},
	})
	if err != nil {
		t.Fatalf("CreateGroup: %v", err)
	}
	grpID := grpCreate.GetGroup().GetGroupId()
	for _, invitee := range []*commonv1.ActorContext{p1Actor, p2Actor, p3Actor} {
		inv, invErr := grpClient.CreateInvitation(ctx, &useradminv1.CreateInvitationRequest{
			Actor: gmActor, GroupId: grpID, InviteeUserId: invitee.GetUserId(),
		})
		if invErr != nil {
			t.Fatalf("CreateInvitation: %v", invErr)
		}
		if _, accErr := grpClient.AcceptInvitation(ctx, &useradminv1.AcceptInvitationRequest{
			Actor: invitee, InviteToken: inv.GetInviteToken(),
		}); accErr != nil {
			t.Fatalf("AcceptInvitation: %v", accErr)
		}
	}

	// Era-ineligible character selection MUST fail closed across PQ mTLS!
	if _, err := grpClient.SelectGroupCharacter(ctx, &useradminv1.SelectGroupCharacterRequest{
		Actor: p1Actor, GroupId: grpID, CharacterId: &commonv1.Uuid{Value: charUnbornID.String()},
	}); status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("SelectGroupCharacter(not born yet in 1925) = %v, want FailedPrecondition", err)
	}
	if _, err := grpClient.SelectGroupCharacter(ctx, &useradminv1.SelectGroupCharacterRequest{
		Actor: p1Actor, GroupId: grpID, CharacterId: &commonv1.Uuid{Value: charDeceasedID.String()},
	}); status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("SelectGroupCharacter(deceased in 1920) = %v, want FailedPrecondition", err)
	}
	if _, err := grpClient.SelectGroupCharacter(ctx, &useradminv1.SelectGroupCharacterRequest{
		Actor: p1Actor, GroupId: grpID, CharacterId: &commonv1.Uuid{Value: charP2ID.String()},
	}); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("SelectGroupCharacter(owned by p2) = %v, want PermissionDenied", err)
	}

	// Era-alive PC selection + unowned NPC activation succeed!
	if _, err := grpClient.SelectGroupCharacter(ctx, &useradminv1.SelectGroupCharacterRequest{
		Actor: p1Actor, GroupId: grpID, CharacterId: &commonv1.Uuid{Value: charP1ID.String()},
	}); err != nil {
		t.Fatalf("SelectGroupCharacter(charP1): %v", err)
	}
	if _, err := grpClient.SelectGroupCharacter(ctx, &useradminv1.SelectGroupCharacterRequest{
		Actor: p2Actor, GroupId: grpID, CharacterId: &commonv1.Uuid{Value: charP2ID.String()},
	}); err != nil {
		t.Fatalf("SelectGroupCharacter(charP2): %v", err)
	}
	if _, err := grpClient.ActivateGroupNpc(ctx, &useradminv1.ActivateGroupNpcRequest{
		Actor: gmActor, GroupId: grpID, NpcCharacterId: &commonv1.Uuid{Value: npcUnownedID.String()},
	}); err != nil {
		t.Fatalf("ActivateGroupNpc(npcUnowned): %v", err)
	}

	// Register group_character_participations in character-registry so InitiateTransfer recognizes IN_GROUP scope.
	// Note: group_character_participations is created during group play; here we seed the ACTIVE participation
	// rows corresponding to the Group's selected PCs in 1925.
	grpUUID, err := uuid.ParseGroupID(grpID.GetValue())
	if err != nil {
		t.Fatalf("ParseGroupID: %v", err)
	}
	for _, row := range []struct {
		charID  uuid.CharacterID
		ownerID uuid.UserID
	}{
		{charID: charP1ID, ownerID: p1ID},
		{charID: charP2ID, ownerID: p2ID},
	} {
		partID, _ := uuid.NewV7()
		if _, pErr := charAppPool.Exec(ctx, `
			INSERT INTO character_registry.group_character_participations (
				id, group_id, character_id, participation_role, simulation_mode,
				activated_by_user_id, entry_sim_date, status
			) VALUES ($1, $2, $3, 'PLAYER_CHARACTER', 'LIVE_PRIMARY', $4, DATE '1925-01-01', 'ACTIVE')
		`, partID, grpUUID, row.charID, row.ownerID); pErr != nil {
			t.Fatalf("insert group participation: %v", pErr)
		}
	}

	// Complete IN_GROUP transfer charP1 (p1 -> p3) -> is_reversible=true, and open PENDING transfer charP2 (p2 -> p1).
	tDoneInit, err := transferClient.InitiateTransfer(ctx, &characterv1.InitiateTransferRequest{
		Actor: p1Actor, CharacterId: &commonv1.Uuid{Value: charP1ID.String()},
		TransferType: characterv1.TransferType_TRANSFER_TYPE_GIFT, CounterpartyUserId: p3Actor.GetUserId(),
	})
	if err != nil || tDoneInit.GetTransfer().GetTransferScope() != characterv1.TransferScope_TRANSFER_SCOPE_IN_GROUP {
		t.Fatalf("InitiateTransfer(IN_GROUP charP1) = (%+v, %v)", tDoneInit, err)
	}
	tDoneAcc, err := transferClient.AcceptTransfer(ctx, &characterv1.AcceptTransferRequest{
		Actor: p3Actor, TransferId: tDoneInit.GetTransfer().GetTransferId(),
	})
	if err != nil || !tDoneAcc.GetTransfer().GetIsReversible() {
		t.Fatalf("AcceptTransfer(charP1 p1->p3) = (%+v, %v), want reversible=true", tDoneAcc, err)
	}

	tPendInit, err := transferClient.InitiateTransfer(ctx, &characterv1.InitiateTransferRequest{
		Actor: p2Actor, CharacterId: &commonv1.Uuid{Value: charP2ID.String()},
		TransferType: characterv1.TransferType_TRANSFER_TYPE_GIFT, CounterpartyUserId: p1Actor.GetUserId(),
	})
	if err != nil || tPendInit.GetTransfer().GetStatus() != characterv1.TransferStatus_TRANSFER_STATUS_PENDING {
		t.Fatalf("InitiateTransfer(PENDING charP2) = (%+v, %v)", tPendInit, err)
	}

	// ArchiveGroup synchronously seals completed IN_GROUP transfers irreversible and cancels pending ones!
	if _, archErr := grpClient.ArchiveGroup(ctx, &useradminv1.ArchiveGroupRequest{
		Actor: gmActor, GroupId: grpID, Reason: "Campaign concluded cleanly",
	}); archErr != nil {
		t.Fatalf("ArchiveGroup: %v", archErr)
	}

	tDoneAfter, err := transferClient.GetTransfer(ctx, &characterv1.GetTransferRequest{
		Actor: p3Actor, TransferId: tDoneAcc.GetTransfer().GetTransferId(),
	})
	if err != nil || tDoneAfter.GetTransfer().GetIsReversible() || tDoneAfter.GetTransfer().GetIrreversibleAt() == nil {
		t.Fatalf("expected completed transfer irreversibly sealed after ArchiveGroup, got %+v err=%v", tDoneAfter, err)
	}
	if _, revErr := transferClient.RevertGroupTransfer(ctx, &characterv1.RevertGroupTransferRequest{
		Actor: gmActor, GroupId: grpID, TransferId: tDoneAcc.GetTransfer().GetTransferId(), ReversionReason: "Too late",
	}); status.Code(revErr) != codes.PermissionDenied || !strings.Contains(revErr.Error(), "GROUP_ARCHIVED") {
		t.Fatalf("RevertGroupTransfer after ArchiveGroup = %v, want PermissionDenied(GROUP_ARCHIVED)", revErr)
	}

	tPendAfter, err := transferClient.GetTransfer(ctx, &characterv1.GetTransferRequest{
		Actor: p2Actor, TransferId: tPendInit.GetTransfer().GetTransferId(),
	})
	if err != nil || tPendAfter.GetTransfer().GetStatus() != characterv1.TransferStatus_TRANSFER_STATUS_CANCELLED ||
		tPendAfter.GetTransfer().GetCancellationReason() != characterv1.TransferCancellationReason_TRANSFER_CANCELLATION_REASON_GROUP_ENDED {
		t.Fatalf("expected pending transfer cancelled with GROUP_ENDED after ArchiveGroup, got %+v err=%v", tPendAfter, err)
	}
	_ = gmID

	// 11. Populate real data in website-service (admin custom page) & chat-service (p3 world + DM + block + p2 private reply).
	if _, webPageErr := webClient.CreateCustomPage(ctx, &websitev1.CreateCustomPageRequest{
		Actor:           adminActor,
		Slug:            "cross-research-notes",
		Locale:          "en",
		AllowedRoles:    []commonv1.Role{commonv1.Role_ROLE_PLAYER, commonv1.Role_ROLE_SCIENTIST},
		Title:           "Cross-Service Research Overview",
		MetaDescription: "Authenticated methodology guide",
		ContentMarkdown: "# Cross-Service Methodology\n\nAll models preserve lineage consistency.",
		ChangeSummary:   "Initial cross-service test page",
	}); webPageErr != nil {
		t.Fatalf("website-service.CreateCustomPage: %v", webPageErr)
	}

	p3World, err := chatClient.GetActiveWorldServer(ctx, &chatv1.GetActiveWorldServerRequest{Actor: p3Actor})
	if err != nil || p3World.GetWorldServer() == nil {
		t.Fatalf("chat-service.GetActiveWorldServer(p3): (%+v, %v)", p3World, err)
	}
	if _, msgErr := chatClient.SendMessage(ctx, &chatv1.SendMessageRequest{
		Actor:         p3Actor,
		ClientMsgId:   mustCrossUUID(t),
		ChannelType:   chatv1.ChannelType_CHANNEL_TYPE_GLOBAL,
		WorldServerId: p3World.GetWorldServer().GetWorldServerId(),
		MessageKind:   chatv1.MessageKind_MESSAGE_KIND_USER_TEXT,
		Body:          "Greetings from cross-service Player 3!",
	}); msgErr != nil {
		t.Fatalf("chat-service.SendMessage(GLOBAL p3): %v", msgErr)
	}
	if _, dmErr := chatClient.SendMessage(ctx, &chatv1.SendMessageRequest{
		Actor:           p3Actor,
		ClientMsgId:     mustCrossUUID(t),
		ChannelType:     chatv1.ChannelType_CHANNEL_TYPE_DIRECT,
		RecipientUserId: p2Actor.GetUserId(),
		MessageKind:     chatv1.MessageKind_MESSAGE_KIND_USER_TEXT,
		Body:            "Hello Player 2 from Player 3",
	}); dmErr != nil {
		t.Fatalf("chat-service.SendMessage(DM p3->p2): %v", dmErr)
	}
	if _, dm2Err := chatClient.SendMessage(ctx, &chatv1.SendMessageRequest{
		Actor:           p2Actor,
		ClientMsgId:     mustCrossUUID(t),
		ChannelType:     chatv1.ChannelType_CHANNEL_TYPE_DIRECT,
		RecipientUserId: p3Actor.GetUserId(),
		MessageKind:     chatv1.MessageKind_MESSAGE_KIND_USER_TEXT,
		Body:            "PRIVATE_P2_REPLY_NEVER_EXPORT_TO_P3",
	}); dm2Err != nil {
		t.Fatalf("chat-service.SendMessage(DM p2->p3): %v", dm2Err)
	}
	if _, blkErr := chatClient.BlockUser(ctx, &chatv1.BlockUserRequest{
		Actor:         p3Actor,
		BlockedUserId: p1Actor.GetUserId(),
		Scope:         chatv1.BlockScope_BLOCK_SCOPE_MUTE,
	}); blkErr != nil {
		t.Fatalf("chat-service.BlockUser(p3->p1): %v", blkErr)
	}

	// 12. Verify federated GDPR Art. 15/20 RequestDataExport across ALL 4 Phase 1-2 services via errgroup!
	// Player 3 export aggregates character-registry + chat-service + user_admin (website-service empty -> omitted).
	p3ExportReq, err := gdprClient.RequestDataExport(ctx, &useradminv1.RequestDataExportRequest{
		Actor: p3Actor, CurrentPassword: p3Pass,
	})
	if err != nil {
		t.Fatalf("RequestDataExport(p3): %v", err)
	}
	p3ExportDL, err := gdprClient.DownloadDataExport(ctx, &useradminv1.DownloadDataExportRequest{
		Actor: p3Actor, RequestId: p3ExportReq.GetRequest().GetRequestId(),
	})
	if err != nil {
		t.Fatalf("DownloadDataExport(p3): %v", err)
	}
	p3Raw := string(p3ExportDL.GetPayloadJson())
	for _, forbidden := range []string{
		p2Pass, p3Pass, adminRotatedPass,
		"PRIVATE_P2_REPLY_NEVER_EXPORT_TO_P3",
		"cross.p2@example.org", "Cross Player Two",
		"cross.p1@example.org", "Cross Player One",
		"$argon2", "ppenc1:", "otpauth://",
	} {
		if strings.Contains(p3Raw, forbidden) {
			t.Fatalf("p3 GDPR export leaked forbidden third-party PII or secret %q", forbidden)
		}
	}
	var p3Doc struct {
		SchemaVersion    string   `json:"schema_version"`
		IncludedContexts []string `json:"included_contexts"`
	}
	if unmErr := json.Unmarshal(p3ExportDL.GetPayloadJson(), &p3Doc); unmErr != nil {
		t.Fatalf("unmarshal p3 GDPR export: %v", unmErr)
	}
	if p3Doc.SchemaVersion != "princesspink.gdpr.export.v1" ||
		len(p3Doc.IncludedContexts) != 3 ||
		p3Doc.IncludedContexts[0] != "character-registry" ||
		p3Doc.IncludedContexts[1] != "chat-service" ||
		p3Doc.IncludedContexts[2] != "user_admin" {
		t.Fatalf("unexpected p3 export header/contexts: %+v (raw=%s)", p3Doc, p3Raw)
	}

	// Admin export proves website-service CollectUserDataExport also aggregates cleanly!
	adminExportReq, err := gdprClient.RequestDataExport(ctx, &useradminv1.RequestDataExportRequest{
		Actor: adminActor,
	})
	if err != nil {
		t.Fatalf("RequestDataExport(admin): %v", err)
	}
	adminExportDL, err := gdprClient.DownloadDataExport(ctx, &useradminv1.DownloadDataExportRequest{
		Actor: adminActor, RequestId: adminExportReq.GetRequest().GetRequestId(),
	})
	if err != nil {
		t.Fatalf("DownloadDataExport(admin): %v", err)
	}
	var adminDoc struct {
		IncludedContexts []string `json:"included_contexts"`
	}
	if unmErr := json.Unmarshal(adminExportDL.GetPayloadJson(), &adminDoc); unmErr != nil {
		t.Fatalf("unmarshal admin GDPR export: %v", unmErr)
	}
	if len(adminDoc.IncludedContexts) != 2 ||
		adminDoc.IncludedContexts[0] != "user_admin" ||
		adminDoc.IncludedContexts[1] != "website-service" {
		t.Fatalf("unexpected admin export included_contexts: %v", adminDoc.IncludedContexts)
	}

	// 13. End-to-end Art. 17 erasure + Art. 19 RecordRecipientErasureAck across ALL 4 Phase 1-2 services!
	eraseResp, err := gdprClient.RequestAccountErasure(ctx, &useradminv1.RequestAccountErasureRequest{
		Actor: p3Actor, CurrentPassword: p3Pass, ConfirmIrreversible: true,
	})
	if err != nil {
		t.Fatalf("RequestAccountErasure(p3): %v", err)
	}
	eraseReqID := eraseResp.GetRequest().GetRequestId()
	advanceClock(2 * time.Minute)

	// Poll admin GetGdprRequest until GdprSweeper completes Phase B AND all 3 Phase 2 services
	// (character-registry, chat-service, website-service) report ACKNOWLEDGED via RecordRecipientErasureAck!
	ackDeadline := time.Now().Add(30 * time.Second)
	var (
		allAcknowledged bool
		lastStatus      *useradminv1.GetGdprRequestResponse
	)
	for time.Now().Before(ackDeadline) {
		stResp, stErr := gdprClient.GetGdprRequest(ctx, &useradminv1.GetGdprRequestRequest{
			Actor: adminActor, RequestId: eraseReqID,
		})
		if stErr == nil {
			lastStatus = stResp
			reqObj := stResp.GetRequest()
			ackMap := make(map[string]useradminv1.GdprRecipientAckStatus, len(reqObj.GetRecipientAcknowledgments()))
			for _, ack := range reqObj.GetRecipientAcknowledgments() {
				ackMap[ack.GetRecipientService()] = ack.GetStatus()
			}
			if reqObj.GetStatus() == useradminv1.GdprRequestStatus_GDPR_REQUEST_STATUS_COMPLETED &&
				ackMap["character-registry"] == useradminv1.GdprRecipientAckStatus_GDPR_RECIPIENT_ACK_STATUS_ACKNOWLEDGED &&
				ackMap["chat-service"] == useradminv1.GdprRecipientAckStatus_GDPR_RECIPIENT_ACK_STATUS_ACKNOWLEDGED &&
				ackMap["website-service"] == useradminv1.GdprRecipientAckStatus_GDPR_RECIPIENT_ACK_STATUS_ACKNOWLEDGED {
				allAcknowledged = true
				break
			}
		}
		time.Sleep(150 * time.Millisecond)
	}
	if !allAcknowledged {
		t.Fatalf("timed out waiting for COMPLETED erasure + ACKNOWLEDGED across all 3 Phase 2 services; last=%+v", lastStatus)
	}

	// Verify charP1 still exists in character-registry with owner_user_id detached to NULL (shared lineage preserved!).
	var detachedOwner *string
	if qErr := charAppPool.QueryRow(ctx, `SELECT owner_user_id::text FROM character_registry.characters WHERE id = $1`, charP1ID).Scan(&detachedOwner); qErr != nil || detachedOwner != nil {
		t.Fatalf("expected charP1 retained with owner_user_id = NULL after p3 erasure, got owner=%v err=%v", detachedOwner, qErr)
	}

	// Confirm charClient helper usage remains valid in test scope.
	if _, expErr := charClient.CollectUserDataExport(ctx, &characterv1.CollectUserDataExportRequest{
		UserId:        &commonv1.Uuid{Value: p2ID.String()},
		Role:          commonv1.Role_ROLE_PLAYER,
		CorrelationId: mustCrossUUID(t),
	}); expErr != nil {
		t.Fatalf("CollectUserDataExport(p2): %v", expErr)
	}
}

func mustCrossUUID(t *testing.T) *commonv1.Uuid {
	t.Helper()
	id, err := uuid.NewV7()
	if err != nil {
		t.Fatalf("NewV7: %v", err)
	}
	return &commonv1.Uuid{Value: id.String()}
}

func e2eCompleteAdminOnboardingStep(
	ctx context.Context,
	t *testing.T,
	authClient useradminv1.AuthServiceClient,
	userClient useradminv1.UserServiceClient,
	totpHelper *uacrypto.TOTPEngine,
	onboardActor *commonv1.ActorContext,
	curPass, newPass string,
	now time.Time,
) (confirmResp *useradminv1.ConfirmTotpResponse, secret []byte, code string) {
	t.Helper()

	if _, chErr := authClient.ChangePassword(ctx, &useradminv1.ChangePasswordRequest{
		Actor: onboardActor, CurrentPassword: curPass, NewPassword: newPass,
	}); chErr != nil {
		t.Fatalf("ChangePassword(admin): %v", chErr)
	}
	enroll, err := userClient.EnrollTotp(ctx, &useradminv1.EnrollTotpRequest{Actor: onboardActor})
	if err != nil {
		t.Fatalf("EnrollTotp(admin): %v", err)
	}
	secret = e2eExtractTOTPSecret(t, enroll.GetOtpauthUri())
	code, _, err = totpHelper.GenerateCode(secret, now)
	if err != nil {
		t.Fatalf("GenerateCode(admin): %v", err)
	}
	confirmResp, err = userClient.ConfirmTotp(ctx, &useradminv1.ConfirmTotpRequest{
		Actor: onboardActor, CredentialId: enroll.GetCredentialId(), TotpCode: code,
	})
	if err != nil || confirmResp.GetUpgradedTokens() == nil {
		t.Fatalf("ConfirmTotp(admin) = (%+v, %v)", confirmResp, err)
	}
	return confirmResp, secret, code
}

func crossOnboardAdminActor(
	ctx context.Context,
	t *testing.T,
	authClient useradminv1.AuthServiceClient,
	userClient useradminv1.UserServiceClient,
	totpHelper *uacrypto.TOTPEngine,
	clockFn func() time.Time,
	advanceClock func(time.Duration),
	adminEmail, bootPass, rotatedPass string,
) *commonv1.ActorContext {
	t.Helper()

	bootLogin, err := authClient.Login(ctx, &useradminv1.LoginRequest{Email: adminEmail, Password: bootPass})
	if err != nil {
		t.Fatalf("Login(bootstrap admin): %v", err)
	}
	onboardActor := &commonv1.ActorContext{
		UserId: bootLogin.GetUser().GetUserId(), Role: commonv1.Role_ROLE_SYSTEM_ADMIN,
		SessionId: bootLogin.GetTokens().GetSessionId(), BootstrapOnboardingOnly: true,
	}
	confResp, secret, _ := e2eCompleteAdminOnboardingStep(
		ctx, t, authClient, userClient, totpHelper, onboardActor, bootPass, rotatedPass, clockFn(),
	)
	advanceClock(time.Minute)
	code2, _, err := totpHelper.GenerateCode(secret, clockFn())
	if err != nil {
		t.Fatalf("GenerateCode(admin step 2): %v", err)
	}
	fullLogin, err := authClient.VerifyMfa(ctx, &useradminv1.VerifyMfaRequest{
		Actor: &commonv1.ActorContext{
			UserId:    bootLogin.GetUser().GetUserId(),
			Role:      commonv1.Role_ROLE_SYSTEM_ADMIN,
			SessionId: confResp.GetUpgradedTokens().GetSessionId(),
		},
		Method:   useradminv1.MfaMethod_MFA_METHOD_TOTP,
		TotpCode: code2,
	})
	if err != nil {
		t.Fatalf("VerifyMfa(admin): %v", err)
	}
	return &commonv1.ActorContext{
		UserId:        bootLogin.GetUser().GetUserId(),
		Role:          commonv1.Role_ROLE_SYSTEM_ADMIN,
		SessionId:     fullLogin.GetTokens().GetSessionId(),
		MfaVerified:   true,
		MfaVerifiedAt: fullLogin.GetMfaVerifiedAt(),
	}
}
