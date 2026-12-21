// SPDX-License-Identifier: BSD-3-Clause

package service_test

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/status"

	sharedcfg "github.com/ladrost/princesspink/libs/config"
	characterv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/character/v1"
	chatv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/chat/v1"
	websitev1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/website/v1"
	"github.com/ladrost/princesspink/libs/uuid"
	svccfg "github.com/ladrost/princesspink/services/user-admin/internal/config"
	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
	"github.com/ladrost/princesspink/services/user-admin/internal/service"
)

type fakeCharacterRegistryServer struct {
	characterv1.UnimplementedCharacterRegistryServiceServer

	verifyOwnedResp *characterv1.VerifyEraAliveOwnedCharacterResponse
	verifyOwnedErr  error
	verifyNPCResp   *characterv1.VerifyUnownedNpcEligibleResponse
	verifyNPCErr    error
	sealResp        *characterv1.SealGroupTransfersIrreversibleResponse
	sealErr         error
	exportResp      *characterv1.CollectUserDataExportResponse
	exportErr       error
}

func (s *fakeCharacterRegistryServer) VerifyEraAliveOwnedCharacter(
	context.Context,
	*characterv1.VerifyEraAliveOwnedCharacterRequest,
) (*characterv1.VerifyEraAliveOwnedCharacterResponse, error) {
	return s.verifyOwnedResp, s.verifyOwnedErr
}

func (s *fakeCharacterRegistryServer) VerifyUnownedNpcEligible(
	context.Context,
	*characterv1.VerifyUnownedNpcEligibleRequest,
) (*characterv1.VerifyUnownedNpcEligibleResponse, error) {
	return s.verifyNPCResp, s.verifyNPCErr
}

func (s *fakeCharacterRegistryServer) SealGroupTransfersIrreversible(
	context.Context,
	*characterv1.SealGroupTransfersIrreversibleRequest,
) (*characterv1.SealGroupTransfersIrreversibleResponse, error) {
	return s.sealResp, s.sealErr
}

func (s *fakeCharacterRegistryServer) CollectUserDataExport(
	context.Context,
	*characterv1.CollectUserDataExportRequest,
) (*characterv1.CollectUserDataExportResponse, error) {
	return s.exportResp, s.exportErr
}

type fakeChatServer struct {
	chatv1.UnimplementedChatServiceServer

	exportResp *chatv1.CollectUserDataExportResponse
	exportErr  error
}

func (s *fakeChatServer) CollectUserDataExport(
	context.Context,
	*chatv1.CollectUserDataExportRequest,
) (*chatv1.CollectUserDataExportResponse, error) {
	return s.exportResp, s.exportErr
}

type fakeWebsiteServer struct {
	websitev1.UnimplementedWebsiteServiceServer

	exportResp *websitev1.CollectUserDataExportResponse
	exportErr  error
}

func (s *fakeWebsiteServer) CollectUserDataExport(
	context.Context,
	*websitev1.CollectUserDataExportRequest,
) (*websitev1.CollectUserDataExportResponse, error) {
	return s.exportResp, s.exportErr
}

func generateTestMTLSFiles(t *testing.T) (caPath, srvCertPath, srvKeyPath, cliCertPath, cliKeyPath string) {
	t.Helper()
	dir := t.TempDir()

	caKey, err := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey(CA): %v", err)
	}
	now := time.Now().UTC()
	caTmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "princesspink-test-ca"},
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
	caPath = filepath.Join(dir, "ca.crt")
	if writeErr := os.WriteFile(caPath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER}), 0o600); writeErr != nil {
		t.Fatalf("WriteFile(CA): %v", writeErr)
	}

	writeLeaf := func(prefix, cn string, serial int64) (certOut, keyOut string) {
		k, genErr := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
		if genErr != nil {
			t.Fatalf("GenerateKey(%s): %v", prefix, genErr)
		}
		tmpl := &x509.Certificate{
			SerialNumber: big.NewInt(serial),
			Subject:      pkix.Name{CommonName: cn},
			NotBefore:    now.Add(-time.Hour),
			NotAfter:     now.Add(24 * time.Hour),
			KeyUsage:     x509.KeyUsageDigitalSignature,
			ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth},
			IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
			DNSNames:     []string{"localhost"},
		}
		der, createErr := x509.CreateCertificate(rand.Reader, tmpl, caCert, &k.PublicKey, caKey)
		if createErr != nil {
			t.Fatalf("CreateCertificate(%s): %v", prefix, createErr)
		}
		keyDER, marshalErr := x509.MarshalECPrivateKey(k)
		if marshalErr != nil {
			t.Fatalf("MarshalECPrivateKey(%s): %v", prefix, marshalErr)
		}
		certOut = filepath.Join(dir, prefix+".crt")
		keyOut = filepath.Join(dir, prefix+".key")
		if err := os.WriteFile(certOut, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600); err != nil {
			t.Fatalf("WriteFile(%s.crt): %v", prefix, err)
		}
		if err := os.WriteFile(keyOut, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}), 0o600); err != nil {
			t.Fatalf("WriteFile(%s.key): %v", prefix, err)
		}
		return certOut, keyOut
	}

	srvCertPath, srvKeyPath = writeLeaf("server", "127.0.0.1", 2)
	cliCertPath, cliKeyPath = writeLeaf("client", "user-admin", 3)
	return caPath, srvCertPath, srvKeyPath, cliCertPath, cliKeyPath
}

func startPQMTLSFakeUpstreams(
	t *testing.T,
	charSrv characterv1.CharacterRegistryServiceServer,
	chatSrv chatv1.ChatServiceServer,
	webSrv websitev1.WebsiteServiceServer,
) (addr string, clientCfg svccfg.UpstreamClientsConfig, serverCfg sharedcfg.ServerConfig, encCfg sharedcfg.EncryptionConfig) {
	t.Helper()

	caPath, srvCertPath, srvKeyPath, cliCertPath, cliKeyPath := generateTestMTLSFiles(t)
	caPEM, err := os.ReadFile(caPath) // #nosec G304 -- path generated by generateTestMTLSFiles inside t.TempDir()
	if err != nil {
		t.Fatalf("ReadFile(ca): %v", err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(caPEM) {
		t.Fatal("AppendCertsFromPEM failed")
	}
	srvPair, err := tls.LoadX509KeyPair(srvCertPath, srvKeyPath)
	if err != nil {
		t.Fatalf("LoadX509KeyPair(srv): %v", err)
	}
	srvTLS := &tls.Config{
		MinVersion:       tls.VersionTLS13,
		Certificates:     []tls.Certificate{srvPair},
		ClientAuth:       tls.RequireAndVerifyClientCert,
		ClientCAs:        pool,
		CurvePreferences: []tls.CurveID{tls.SecP384r1MLKEM1024, tls.X25519MLKEM768, tls.SecP256r1MLKEM768},
	}

	gs := grpc.NewServer(grpc.Creds(credentials.NewTLS(srvTLS)))
	if charSrv != nil {
		characterv1.RegisterCharacterRegistryServiceServer(gs, charSrv)
	}
	if chatSrv != nil {
		chatv1.RegisterChatServiceServer(gs, chatSrv)
	}
	if webSrv != nil {
		websitev1.RegisterWebsiteServiceServer(gs, webSrv)
	}

	var lc net.ListenConfig
	ln, err := lc.Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("Listen: %v", err)
	}
	serveErrCh := make(chan error, 1)
	go func() {
		serveErrCh <- gs.Serve(ln)
	}()
	t.Cleanup(func() {
		gs.GracefulStop()
		if srvErr := <-serveErrCh; srvErr != nil && !errors.Is(srvErr, grpc.ErrServerStopped) {
			t.Errorf("gs.Serve: %v", srvErr)
		}
	})

	tlsEnabled := true
	mtlsEnabled := true
	clientCfg = svccfg.UpstreamClientsConfig{
		CharacterRegistryTarget:      ln.Addr().String(),
		ChatServiceTarget:            ln.Addr().String(),
		WebsiteServiceTarget:         ln.Addr().String(),
		CharacterRegistryCallTimeout: 2 * time.Second,
		ExportCollectorCallTimeout:   2 * time.Second,
		ClientTLSEnabled:             &tlsEnabled,
		ClientMTLSEnabled:            &mtlsEnabled,
		ClientTLSMinVersion:          "1.3",
		ClientTLSCertFile:            cliCertPath,
		ClientTLSKeyFile:             cliKeyPath,
		ClientTLSCAFile:              caPath,
		ClientTLSServerName:          "127.0.0.1",
	}
	serverCfg = sharedcfg.ServerConfig{
		TLSEnabled:  true,
		MTLSEnabled: true,
	}
	encCfg = sharedcfg.EncryptionConfig{
		TLSRequirePQ: true,
	}
	return ln.Addr().String(), clientCfg, serverCfg, encCfg
}

func TestCharacterRegistryOwnershipVerifierAndExportCollectorsOverPQMTLS(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	gid, err := uuid.NewGroupID()
	if err != nil {
		t.Fatalf("NewGroupID: %v", err)
	}
	uid, err := uuid.NewUserID()
	if err != nil {
		t.Fatalf("NewUserID: %v", err)
	}
	cid, err := uuid.NewCharacterID()
	if err != nil {
		t.Fatalf("NewCharacterID: %v", err)
	}
	corrID, err := uuid.NewCorrelationID()
	if err != nil {
		t.Fatalf("NewCorrelationID: %v", err)
	}
	refDate := domain.SimDate{Year: 1925, Month: 6, Day: 15}
	now := time.Now().UTC()

	charSrv := &fakeCharacterRegistryServer{
		verifyOwnedResp: &characterv1.VerifyEraAliveOwnedCharacterResponse{
			Eligible:        true,
			ReplayImmutable: true,
		},
		verifyNPCResp: &characterv1.VerifyUnownedNpcEligibleResponse{
			Eligible:        false,
			DenialCode:      "ERA_NOT_ALIVE",
			ReplayImmutable: false,
		},
		sealResp: &characterv1.SealGroupTransfersIrreversibleResponse{
			SealedTransferCount:   2,
			CancelledPendingCount: 1,
		},
		exportResp: &characterv1.CollectUserDataExportResponse{
			ContextName: "character-registry",
			PayloadJson: []byte(`{"owned_characters":[{"name":"Clara"}]}`),
			HasData:     true,
		},
	}
	chatSrv := &fakeChatServer{
		exportResp: &chatv1.CollectUserDataExportResponse{
			ContextName: "chat-service",
			PayloadJson: []byte(`{"messages_count":3}`),
			HasData:     true,
		},
	}
	webSrv := &fakeWebsiteServer{
		exportResp: &websitev1.CollectUserDataExportResponse{
			ContextName: "website-service",
			HasData:     false,
		},
	}

	addr, clientCfg, serverCfg, encCfg := startPQMTLSFakeUpstreams(t, charSrv, chatSrv, webSrv)
	tlsCfg := service.BuildClientTLSConfig(clientCfg, serverCfg, encCfg)
	conn, err := service.DialGRPCClient(addr, sharedcfg.EnvironmentProd, "0.2.0-test", clientCfg.CharacterRegistryCallTimeout, tlsCfg, nil)
	if err != nil {
		t.Fatalf("DialGRPCClient(PQ mTLS): %v", err)
	}
	t.Cleanup(func() {
		if closeErr := conn.Close(); closeErr != nil {
			t.Errorf("conn.Close: %v", closeErr)
		}
	})

	charClient := characterv1.NewCharacterRegistryServiceClient(conn)
	chatClient := chatv1.NewChatServiceClient(conn)
	webClient := websitev1.NewWebsiteServiceClient(conn)

	verifier, err := service.NewCharacterRegistryOwnershipVerifier(charClient, clientCfg.CharacterRegistryCallTimeout)
	if err != nil {
		t.Fatalf("NewCharacterRegistryOwnershipVerifier: %v", err)
	}

	// Happy path owned character check over PQ Hybrid mTLS.
	res, err := verifier.VerifyEraAliveOwnedCharacter(ctx, service.EraAliveCharacterCheck{
		GroupID:          gid,
		OwnerUserID:      uid,
		CharacterID:      cid,
		ReferenceSimDate: &refDate,
		CorrelationID:    corrID,
	})
	if err != nil || !res.Eligible || !res.ReplayImmutable || res.DenialCode != "" {
		t.Fatalf("VerifyEraAliveOwnedCharacter = (%+v, %v)", res, err)
	}

	// Nil ReferenceSimDate fails closed locally before RPC.
	if _, nilRefErr := verifier.VerifyEraAliveOwnedCharacter(ctx, service.EraAliveCharacterCheck{
		GroupID: gid, OwnerUserID: uid, CharacterID: cid,
	}); !errors.Is(nilRefErr, domain.ErrFailedPrecondition) {
		t.Fatalf("VerifyEraAliveOwnedCharacter(nil refDate) err = %v, want ErrFailedPrecondition", nilRefErr)
	}

	// Unowned NPC ineligible denial response.
	npcRes, err := verifier.VerifyUnownedNpcEligible(ctx, service.UnownedNPCCheck{
		GroupID:             gid,
		CharacterID:         cid,
		ReferenceSimDate:    &refDate,
		AllowSameGroupGMNPC: true,
		ClaimantUserID:      &uid,
	})
	if err != nil || npcRes.Eligible || npcRes.DenialCode != "ERA_NOT_ALIVE" {
		t.Fatalf("VerifyUnownedNpcEligible = (%+v, %v)", npcRes, err)
	}

	// Nil ReferenceSimDate on NPC check fails closed locally.
	if _, nilNPCRef := verifier.VerifyUnownedNpcEligible(ctx, service.UnownedNPCCheck{
		GroupID: gid, CharacterID: cid,
	}); !errors.Is(nilNPCRef, domain.ErrFailedPrecondition) {
		t.Fatalf("VerifyUnownedNpcEligible(nil refDate) err = %v, want ErrFailedPrecondition", nilNPCRef)
	}

	// SealGroupTransfersIrreversible over PQ Hybrid mTLS.
	sealRes, err := verifier.SealGroupTransfersIrreversible(ctx, gid, now, corrID)
	if err != nil || sealRes.SealedTransferCount != 2 || sealRes.CanceledPendingCount != 1 {
		t.Fatalf("SealGroupTransfersIrreversible = (%+v, %v)", sealRes, err)
	}

	// Fail-closed error mapping: Aborted, Unavailable, DeadlineExceeded, InvalidArgument, PermissionDenied, NotFound, AlreadyExists, FailedPrecondition.
	charSrv.verifyOwnedErr = status.Error(codes.Aborted, "tx conflict")
	if _, abErr := verifier.VerifyEraAliveOwnedCharacter(ctx, service.EraAliveCharacterCheck{
		GroupID: gid, OwnerUserID: uid, CharacterID: cid, ReferenceSimDate: &refDate,
	}); !errors.Is(abErr, domain.ErrUpstreamAborted) {
		t.Fatalf("expected ErrUpstreamAborted, got %v", abErr)
	}
	charSrv.verifyOwnedErr = status.Error(codes.Unavailable, "db down")
	if _, unErr := verifier.VerifyEraAliveOwnedCharacter(ctx, service.EraAliveCharacterCheck{
		GroupID: gid, OwnerUserID: uid, CharacterID: cid, ReferenceSimDate: &refDate,
	}); !errors.Is(unErr, domain.ErrUpstreamUnavailable) {
		t.Fatalf("expected ErrUpstreamUnavailable, got %v", unErr)
	}
	charSrv.verifyOwnedErr = status.Error(codes.DeadlineExceeded, "slow")
	if _, dlErr := verifier.VerifyEraAliveOwnedCharacter(ctx, service.EraAliveCharacterCheck{
		GroupID: gid, OwnerUserID: uid, CharacterID: cid, ReferenceSimDate: &refDate,
	}); !errors.Is(dlErr, context.DeadlineExceeded) {
		t.Fatalf("expected DeadlineExceeded, got %v", dlErr)
	}
	charSrv.verifyNPCErr = status.Error(codes.PermissionDenied, "denied")
	if _, pdErr := verifier.VerifyUnownedNpcEligible(ctx, service.UnownedNPCCheck{
		GroupID: gid, CharacterID: cid, ReferenceSimDate: &refDate,
	}); !errors.Is(pdErr, domain.ErrPermissionDenied) {
		t.Fatalf("expected ErrPermissionDenied, got %v", pdErr)
	}
	charSrv.sealErr = status.Error(codes.NotFound, "missing")
	if _, nfErr := verifier.SealGroupTransfersIrreversible(ctx, gid, now, corrID); !errors.Is(nfErr, domain.ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", nfErr)
	}

	// FailClosedCharacterOwnershipVerifier fails closed on all three methods.
	var fc service.FailClosedCharacterOwnershipVerifier
	if _, fcErr := fc.VerifyEraAliveOwnedCharacter(ctx, service.EraAliveCharacterCheck{}); !errors.Is(fcErr, domain.ErrUpstreamUnavailable) {
		t.Fatalf("FailClosed VerifyEraAliveOwnedCharacter err = %v", fcErr)
	}
	if _, fcErr := fc.VerifyUnownedNpcEligible(ctx, service.UnownedNPCCheck{}); !errors.Is(fcErr, domain.ErrUpstreamUnavailable) {
		t.Fatalf("FailClosed VerifyUnownedNpcEligible err = %v", fcErr)
	}
	if _, fcErr := fc.SealGroupTransfersIrreversible(ctx, gid, now, corrID); !errors.Is(fcErr, domain.ErrUpstreamUnavailable) {
		t.Fatalf("FailClosed SealGroupTransfersIrreversible err = %v", fcErr)
	}

	// Export collectors across character-registry, chat-service, and website-service.
	charCol, err := service.NewCharacterRegistryExportCollector(charClient, 2*time.Second)
	if err != nil || charCol.ContextName() != "character-registry" {
		t.Fatalf("NewCharacterRegistryExportCollector = (%v, %v)", charCol, err)
	}
	chatCol, err := service.NewChatServiceExportCollector(chatClient, 2*time.Second)
	if err != nil || chatCol.ContextName() != "chat-service" {
		t.Fatalf("NewChatServiceExportCollector = (%v, %v)", chatCol, err)
	}
	webCol, err := service.NewWebsiteServiceExportCollector(webClient, 2*time.Second)
	if err != nil || webCol.ContextName() != "website-service" {
		t.Fatalf("NewWebsiteServiceExportCollector = (%v, %v)", webCol, err)
	}

	req := service.UserDataExportContextRequest{UserID: uid, Role: domain.RolePlayer, CorrelationID: corrID}
	charSec, err := charCol.CollectUserData(ctx, req)
	if err != nil || len(charSec.Payload) == 0 {
		t.Fatalf("charCol.CollectUserData = (%+v, %v)", charSec, err)
	}
	chatSec, err := chatCol.CollectUserData(ctx, req)
	if err != nil || len(chatSec.Payload) == 0 {
		t.Fatalf("chatCol.CollectUserData = (%+v, %v)", chatSec, err)
	}
	webSec, err := webCol.CollectUserData(ctx, req)
	if err != nil || len(webSec.Payload) != 0 {
		t.Fatalf("webCol.CollectUserData (hasData=false) = (%+v, %v)", webSec, err)
	}

	// Mismatched context or invalid JSON fails closed.
	webSrv.exportResp = &websitev1.CollectUserDataExportResponse{
		ContextName: "other-service",
		PayloadJson: []byte(`{}`),
		HasData:     true,
	}
	if _, misErr := webCol.CollectUserData(ctx, req); !errors.Is(misErr, domain.ErrFailedPrecondition) {
		t.Fatalf("expected ErrFailedPrecondition on mismatched context, got %v", misErr)
	}
	webSrv.exportResp = &websitev1.CollectUserDataExportResponse{
		ContextName: "website-service",
		PayloadJson: []byte(`{invalid-json`),
		HasData:     true,
	}
	if _, jsonErr := webCol.CollectUserData(ctx, req); !errors.Is(jsonErr, domain.ErrFailedPrecondition) {
		t.Fatalf("expected ErrFailedPrecondition on invalid JSON, got %v", jsonErr)
	}
	chatSrv.exportErr = status.Error(codes.Unavailable, "chat asleep")
	if _, chatErr := chatCol.CollectUserData(ctx, req); !errors.Is(chatErr, domain.ErrUpstreamUnavailable) {
		t.Fatalf("expected ErrUpstreamUnavailable on chat down, got %v", chatErr)
	}
}

func TestClientAdaptersNilAndInputGuards(t *testing.T) {
	t.Parallel()

	if _, err := service.NewCharacterRegistryOwnershipVerifier(nil, time.Second); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("NewCharacterRegistryOwnershipVerifier(nil) err = %v", err)
	}
	if _, err := service.NewCharacterRegistryExportCollector(nil, time.Second); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("NewCharacterRegistryExportCollector(nil) err = %v", err)
	}
	if _, err := service.NewChatServiceExportCollector(nil, time.Second); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("NewChatServiceExportCollector(nil) err = %v", err)
	}
	if _, err := service.NewWebsiteServiceExportCollector(nil, time.Second); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("NewWebsiteServiceExportCollector(nil) err = %v", err)
	}

	var verifierIface service.CharacterOwnershipVerifier = (*service.CharacterRegistryOwnershipVerifier)(nil)
	gid, err := uuid.NewGroupID()
	if err != nil {
		t.Fatalf("NewGroupID: %v", err)
	}
	corrID, err := uuid.NewCorrelationID()
	if err != nil {
		t.Fatalf("NewCorrelationID: %v", err)
	}
	if _, err := verifierIface.VerifyEraAliveOwnedCharacter(context.Background(), service.EraAliveCharacterCheck{}); !errors.Is(err, domain.ErrUpstreamUnavailable) {
		t.Fatalf("nilVerifier err = %v", err)
	}
	if _, err := verifierIface.VerifyUnownedNpcEligible(context.Background(), service.UnownedNPCCheck{}); !errors.Is(err, domain.ErrUpstreamUnavailable) {
		t.Fatalf("nilVerifier NPC err = %v", err)
	}
	if _, err := verifierIface.SealGroupTransfersIrreversible(context.Background(), gid, time.Now(), corrID); !errors.Is(err, domain.ErrUpstreamUnavailable) {
		t.Fatalf("nilVerifier seal err = %v", err)
	}

	nilCollectors := []service.UserDataExportCollector{
		(*service.CharacterRegistryExportCollector)(nil),
		(*service.ChatServiceExportCollector)(nil),
		(*service.WebsiteServiceExportCollector)(nil),
	}
	for _, col := range nilCollectors {
		if _, err := col.CollectUserData(context.Background(), service.UserDataExportContextRequest{}); !errors.Is(err, domain.ErrUpstreamUnavailable) {
			t.Fatalf("%T.CollectUserData err = %v", col, err)
		}
	}
}
