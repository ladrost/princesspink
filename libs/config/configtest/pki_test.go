// SPDX-License-Identifier: BSD-3-Clause

package configtest_test

import (
	"context"
	"crypto/mldsa"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"io"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/ladrost/princesspink/libs/config"
	"github.com/ladrost/princesspink/libs/config/configtest"
)

func TestNewTestPKIAndConfigTLSHelpers(t *testing.T) {
	t.Parallel()

	pki := configtest.NewTestPKI(t, "user-admin")

	if pki.CAPool == nil {
		t.Fatal("CAPool = nil, want populated CertPool")
	}

	pool, err := config.LoadCertPool(pki.CACertFile)
	if err != nil {
		t.Fatalf("LoadCertPool(CACertFile) error: %v", err)
	}
	if pool == nil {
		t.Fatal("LoadCertPool returned nil pool")
	}

	serverPair, err := config.LoadKeyPair(pki.ServerCertFile, pki.ServerKeyFile)
	if err != nil {
		t.Fatalf("LoadKeyPair(server) error: %v", err)
	}
	if len(serverPair.Certificate) == 0 {
		t.Fatal("server key pair contains no certificates")
	}

	clientPair, err := config.LoadKeyPair(pki.ClientCertFile, pki.ClientKeyFile)
	if err != nil {
		t.Fatalf("LoadKeyPair(client) error: %v", err)
	}
	if len(clientPair.Certificate) == 0 {
		t.Fatal("client key pair contains no certificates")
	}

	// Negative cases for config TLS loaders and version parsing.
	if _, err := config.LoadCertPool(""); !errors.Is(err, config.ErrTLSConfig) {
		t.Fatalf("LoadCertPool(empty) = %v, want ErrTLSConfig", err)
	}
	if _, err := config.LoadCertPool(filepath.Join(t.TempDir(), "missing.crt")); !errors.Is(err, config.ErrTLSConfig) {
		t.Fatalf("LoadCertPool(missing) = %v, want ErrTLSConfig", err)
	}
	badCA := filepath.Join(t.TempDir(), "bad.crt")
	if err := os.WriteFile(badCA, []byte("not-a-pem-cert"), 0o600); err != nil {
		t.Fatalf("write bad CA: %v", err)
	}
	if _, err := config.LoadCertPool(badCA); !errors.Is(err, config.ErrTLSConfig) {
		t.Fatalf("LoadCertPool(corrupt) = %v, want ErrTLSConfig", err)
	}

	if _, err := config.LoadKeyPair("", pki.ServerKeyFile); !errors.Is(err, config.ErrTLSConfig) {
		t.Fatalf("LoadKeyPair(empty cert) = %v, want ErrTLSConfig", err)
	}
	if _, err := config.LoadKeyPair(pki.ServerCertFile, pki.ClientKeyFile); !errors.Is(err, config.ErrTLSConfig) {
		t.Fatalf("LoadKeyPair(mismatched) = %v, want ErrTLSConfig", err)
	}

	if _, err := config.BuildServerTLSConfig(config.EnvironmentProd, config.TLSFileOptions{
		MTLSEnabled: true,
		MinVersion:  "1.3",
		CertFile:    pki.ServerCertFile,
		KeyFile:     pki.ServerKeyFile,
		CAFile:      pki.CACertFile,
	}); err != nil {
		t.Fatalf("BuildServerTLSConfig(prod valid) error: %v", err)
	}
	if _, err := config.BuildClientTLSConfig(config.EnvironmentProd, config.TLSFileOptions{
		MTLSEnabled: true,
		MinVersion:  "1.3",
		CertFile:    pki.ClientCertFile,
		KeyFile:     pki.ClientKeyFile,
		CAFile:      pki.CACertFile,
		ServerName:  "localhost",
	}); err != nil {
		t.Fatalf("BuildClientTLSConfig(prod valid) error: %v", err)
	}
	if _, err := config.BuildClientTLSConfig(config.EnvironmentProd, config.TLSFileOptions{
		MinVersion:         "1.3",
		InsecureSkipVerify: true,
	}); !errors.Is(err, config.ErrInsecureCloudConfig) {
		t.Fatalf("BuildClientTLSConfig(prod skipVerify) = %v, want ErrInsecureCloudConfig", err)
	}

	if v, err := config.ParseTLSMinVersion(""); err != nil || v != tls.VersionTLS13 {
		t.Fatalf("ParseTLSMinVersion(empty) = (%x, %v), want (%x, nil)", v, err, tls.VersionTLS13)
	}
	if v, err := config.ParseTLSMinVersion("1.3"); err != nil || v != tls.VersionTLS13 {
		t.Fatalf("ParseTLSMinVersion(1.3) = (%x, %v), want (%x, nil)", v, err, tls.VersionTLS13)
	}
	if v, err := config.ParseTLSMinVersion("1.2"); err != nil || v != tls.VersionTLS12 {
		t.Fatalf("ParseTLSMinVersion(1.2) = (%x, %v), want (%x, nil)", v, err, tls.VersionTLS12)
	}
	if _, err := config.ParseTLSMinVersion("1.0"); !errors.Is(err, config.ErrInvalidValue) {
		t.Fatalf("ParseTLSMinVersion(1.0) = %v, want ErrInvalidValue", err)
	}

	if _, err := configtest.GeneratePKI("", ""); err == nil {
		t.Fatal("GeneratePKI(empty dir) = nil, want error")
	}
	if _, err := configtest.GenerateMLDSAPKI("", ""); err == nil {
		t.Fatal("GenerateMLDSAPKI(empty dir) = nil, want error")
	}
}

func runTLSHandshake(t *testing.T, serverCfg, clientCfg *tls.Config) (tls.ConnectionState, tls.ConnectionState, error) {
	t.Helper()

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	var lc net.ListenConfig
	ln, err := lc.Listen(ctx, "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen loopback: %v", err)
	}
	defer func() {
		if closeErr := ln.Close(); closeErr != nil && !errors.Is(closeErr, net.ErrClosed) {
			t.Errorf("close loopback listener: %v", closeErr)
		}
	}()

	type hsResult struct {
		state tls.ConnectionState
		err   error
	}
	srvCh := make(chan hsResult, 1)
	go func() {
		rawConn, acceptErr := ln.Accept()
		if acceptErr != nil {
			srvCh <- hsResult{err: acceptErr}
			return
		}
		srvConn := tls.Server(rawConn, serverCfg)
		defer func() {
			if closeErr := srvConn.Close(); closeErr != nil && !errors.Is(closeErr, net.ErrClosed) {
				t.Errorf("close server tls conn: %v", closeErr)
			}
		}()

		if hsErr := srvConn.HandshakeContext(ctx); hsErr != nil {
			srvCh <- hsResult{err: hsErr}
			return
		}
		// Echo one byte so TLS 1.3 post-handshake client-cert verification and
		// NewSessionTicket delivery complete deterministically on both sides.
		if _, writeErr := srvConn.Write([]byte("ok")); writeErr != nil {
			srvCh <- hsResult{state: srvConn.ConnectionState(), err: writeErr}
			return
		}
		srvCh <- hsResult{state: srvConn.ConnectionState()}
	}()

	dialer := tls.Dialer{Config: clientCfg}
	rawCli, cliErr := dialer.DialContext(ctx, "tcp", ln.Addr().String())
	if cliErr != nil {
		srvRes := <-srvCh
		return srvRes.state, tls.ConnectionState{}, cliErr
	}
	cliConn, ok := rawCli.(*tls.Conn)
	if !ok {
		t.Fatalf("unexpected dialer conn type %T", rawCli)
	}

	var buf [2]byte
	_, readErr := io.ReadFull(cliConn, buf[:])
	cliState := cliConn.ConnectionState()
	if closeErr := cliConn.Close(); closeErr != nil && !errors.Is(closeErr, net.ErrClosed) && readErr == nil {
		readErr = closeErr
	}

	srvRes := <-srvCh
	if readErr != nil {
		return srvRes.state, cliState, readErr
	}
	if srvRes.err != nil {
		return srvRes.state, cliState, srvRes.err
	}
	return srvRes.state, cliState, nil
}

func TestBuildTLSConfigPQHybridCurvesAndNegotiation(t *testing.T) {
	t.Parallel()

	pki := configtest.NewTestPKI(t, "sheet-aggregator")

	// Default cloud configs set explicit PQ Hybrid CurvePreferences prioritizing
	// SecP384r1MLKEM1024, X25519MLKEM768, and SecP256r1MLKEM768.
	wantDefaultCurves := []tls.CurveID{
		tls.SecP384r1MLKEM1024,
		tls.X25519MLKEM768,
		tls.SecP256r1MLKEM768,
	}

	srvCfg, err := config.BuildServerTLSConfig(config.EnvironmentProd, config.TLSFileOptions{
		MTLSEnabled: true,
		MinVersion:  "1.3",
		CertFile:    pki.ServerCertFile,
		KeyFile:     pki.ServerKeyFile,
		CAFile:      pki.CACertFile,
	})
	if err != nil {
		t.Fatalf("BuildServerTLSConfig(prod) error: %v", err)
	}
	if !slices.Equal(srvCfg.CurvePreferences, wantDefaultCurves) {
		t.Fatalf("server CurvePreferences = %v, want %v", srvCfg.CurvePreferences, wantDefaultCurves)
	}

	cliCfg, err := config.BuildClientTLSConfig(config.EnvironmentProd, config.TLSFileOptions{
		MTLSEnabled: true,
		MinVersion:  "1.3",
		CertFile:    pki.ClientCertFile,
		KeyFile:     pki.ClientKeyFile,
		CAFile:      pki.CACertFile,
		ServerName:  "localhost",
	})
	if err != nil {
		t.Fatalf("BuildClientTLSConfig(prod) error: %v", err)
	}
	if !slices.Equal(cliCfg.CurvePreferences, wantDefaultCurves) {
		t.Fatalf("client CurvePreferences = %v, want %v", cliCfg.CurvePreferences, wantDefaultCurves)
	}

	// 1. Default handshake negotiates X25519MLKEM768 (Go 1.27 hybrid PQ default).
	srvState, cliState, hsErr := runTLSHandshake(t, srvCfg, cliCfg)
	if hsErr != nil {
		t.Fatalf("default PQ hybrid mTLS handshake failed: %v", hsErr)
	}
	if srvState.Version != tls.VersionTLS13 || cliState.Version != tls.VersionTLS13 {
		t.Fatalf("TLS versions = (0x%04x, 0x%04x), want TLS 1.3", srvState.Version, cliState.Version)
	}
	if cliState.CurveID != tls.X25519MLKEM768 || srvState.CurveID != tls.X25519MLKEM768 {
		t.Fatalf("default PQ handshake CurveID = (srv=%s, cli=%s), want X25519MLKEM768", srvState.CurveID, cliState.CurveID)
	}

	// 2. CNSA 2.0 / SecP384r1MLKEM1024 explicit negotiation succeeds against default server.
	cnsaClient, err := config.BuildClientTLSConfig(config.EnvironmentProd, config.TLSFileOptions{
		MTLSEnabled:      true,
		MinVersion:       "1.3",
		CertFile:         pki.ClientCertFile,
		KeyFile:          pki.ClientKeyFile,
		CAFile:           pki.CACertFile,
		ServerName:       "localhost",
		CurvePreferences: []tls.CurveID{tls.SecP384r1MLKEM1024},
	})
	if err != nil {
		t.Fatalf("BuildClientTLSConfig(SecP384r1MLKEM1024) error: %v", err)
	}
	srvState, cliState, hsErr = runTLSHandshake(t, srvCfg, cnsaClient)
	if hsErr != nil {
		t.Fatalf("SecP384r1MLKEM1024 handshake failed: %v", hsErr)
	}
	if cliState.CurveID != tls.SecP384r1MLKEM1024 || srvState.CurveID != tls.SecP384r1MLKEM1024 {
		t.Fatalf("negotiated CurveID = (srv=%s, cli=%s), want SecP384r1MLKEM1024", srvState.CurveID, cliState.CurveID)
	}

	// 3. Optional pure MLKEM1024 succeeds when AllowPureMLKEM1024=true.
	pureSrv, err := config.BuildServerTLSConfig(config.EnvironmentProd, config.TLSFileOptions{
		MTLSEnabled:        true,
		MinVersion:         "1.3",
		CertFile:           pki.ServerCertFile,
		KeyFile:            pki.ServerKeyFile,
		CAFile:             pki.CACertFile,
		AllowPureMLKEM1024: true,
	})
	if err != nil {
		t.Fatalf("BuildServerTLSConfig(AllowPureMLKEM1024) error: %v", err)
	}
	if !slices.Contains(pureSrv.CurvePreferences, tls.MLKEM1024) {
		t.Fatalf("pureSrv.CurvePreferences = %v, want MLKEM1024 included", pureSrv.CurvePreferences)
	}
	pureCli, err := config.BuildClientTLSConfig(config.EnvironmentProd, config.TLSFileOptions{
		MTLSEnabled:      true,
		MinVersion:       "1.3",
		CertFile:         pki.ClientCertFile,
		KeyFile:          pki.ClientKeyFile,
		CAFile:           pki.CACertFile,
		ServerName:       "localhost",
		CurvePreferences: []tls.CurveID{tls.MLKEM1024},
	})
	if err != nil {
		t.Fatalf("BuildClientTLSConfig(MLKEM1024) error: %v", err)
	}
	srvState, cliState, hsErr = runTLSHandshake(t, pureSrv, pureCli)
	if hsErr != nil {
		t.Fatalf("MLKEM1024 handshake failed: %v", hsErr)
	}
	if cliState.CurveID != tls.MLKEM1024 || srvState.CurveID != tls.MLKEM1024 {
		t.Fatalf("negotiated CurveID = (srv=%s, cli=%s), want MLKEM1024", srvState.CurveID, cliState.CurveID)
	}

	// 4. Classical-only peer (X25519) is rejected by PQ-enforcing server and client.
	classicalClient := &tls.Config{
		MinVersion:       tls.VersionTLS13,
		CurvePreferences: []tls.CurveID{tls.X25519},
		RootCAs:          pki.CAPool,
		Certificates:     []tls.Certificate{pki.ClientCert},
		ServerName:       "localhost",
	}
	if _, _, classicErr := runTLSHandshake(t, srvCfg, classicalClient); classicErr == nil {
		t.Fatal("expected PQ server to reject classical-only X25519 client")
	}

	classicalServer := &tls.Config{
		MinVersion:       tls.VersionTLS13,
		CurvePreferences: []tls.CurveID{tls.X25519},
		Certificates:     []tls.Certificate{pki.ServerCert},
		ClientCAs:        pki.CAPool,
		ClientAuth:       tls.RequireAndVerifyClientCert,
	}
	if _, _, classicErr := runTLSHandshake(t, classicalServer, cliCfg); classicErr == nil {
		t.Fatal("expected PQ client to reject classical-only X25519 server")
	}

	// 5. TLS 1.3 session resumption continues satisfying PQ VerifyConnection.
	resumedClient := cliCfg.Clone()
	resumedClient.ClientSessionCache = tls.NewLRUClientSessionCache(4)
	if _, _, firstErr := runTLSHandshake(t, srvCfg, resumedClient); firstErr != nil {
		t.Fatalf("initial handshake for resumption failed: %v", firstErr)
	}
	_, resumedState, secondErr := runTLSHandshake(t, srvCfg, resumedClient)
	if secondErr != nil {
		t.Fatalf("resumed PQ TLS 1.3 handshake failed: %v", secondErr)
	}
	if !config.IsPostQuantumCurve(resumedState.CurveID) {
		t.Fatalf("resumed handshake CurveID = %s, want PQ curve", resumedState.CurveID)
	}
}

func TestBuildTLSConfigMLDSA65AndMLDSA87Certificates(t *testing.T) {
	t.Parallel()

	pki := configtest.NewMLDSATestPKI(t, "user-admin-mldsa")

	srvCfg, err := config.BuildServerTLSConfig(config.EnvironmentProd, config.TLSFileOptions{
		MTLSEnabled: true,
		MinVersion:  "1.3",
		CertFile:    pki.ServerCertFile,
		KeyFile:     pki.ServerKeyFile,
		CAFile:      pki.CACertFile,
	})
	if err != nil {
		t.Fatalf("BuildServerTLSConfig(ML-DSA) error: %v", err)
	}
	cliCfg, err := config.BuildClientTLSConfig(config.EnvironmentProd, config.TLSFileOptions{
		MTLSEnabled:      true,
		MinVersion:       "1.3",
		CertFile:         pki.ClientCertFile,
		KeyFile:          pki.ClientKeyFile,
		CAFile:           pki.CACertFile,
		ServerName:       "localhost",
		CurvePreferences: []tls.CurveID{tls.SecP384r1MLKEM1024},
	})
	if err != nil {
		t.Fatalf("BuildClientTLSConfig(ML-DSA) error: %v", err)
	}

	srvState, cliState, hsErr := runTLSHandshake(t, srvCfg, cliCfg)
	if hsErr != nil {
		t.Fatalf("ML-DSA-87/ML-DSA-65 + SecP384r1MLKEM1024 mTLS handshake failed: %v", hsErr)
	}
	if cliState.CurveID != tls.SecP384r1MLKEM1024 || srvState.CurveID != tls.SecP384r1MLKEM1024 {
		t.Fatalf("ML-DSA negotiated CurveID = (srv=%s, cli=%s), want SecP384r1MLKEM1024", srvState.CurveID, cliState.CurveID)
	}
	if len(srvState.PeerCertificates) == 0 || srvState.PeerCertificates[0].Subject.CommonName != "user-admin-mldsa" {
		t.Fatalf("unexpected ML-DSA client peer cert: %+v", srvState.PeerCertificates)
	}
	if srvState.PeerCertificates[0].SignatureAlgorithm != x509.MLDSA87 {
		t.Fatalf("client leaf SignatureAlgorithm = %v, want x509.MLDSA87", srvState.PeerCertificates[0].SignatureAlgorithm)
	}

	// Untrusted ML-DSA-87 CA client certificate must be rejected.
	untrustedCli, err := config.BuildClientTLSConfig(config.EnvironmentProd, config.TLSFileOptions{
		MTLSEnabled: true,
		MinVersion:  "1.3",
		CertFile:    pki.OtherCertFile,
		KeyFile:     pki.OtherKeyFile,
		CAFile:      pki.CACertFile,
		ServerName:  "localhost",
	})
	if err != nil {
		t.Fatalf("BuildClientTLSConfig(untrusted ML-DSA) error: %v", err)
	}
	if _, _, untrustedErr := runTLSHandshake(t, srvCfg, untrustedCli); untrustedErr == nil {
		t.Fatal("expected ML-DSA mTLS server to reject client signed by untrusted ML-DSA CA")
	}

	// ML-DSA-44 key pair below ADR-0024 NIST Category 3-5 floor must be rejected.
	dir := t.TempDir()
	mldsa44Key, err := mldsa.GenerateKey(mldsa.MLDSA44())
	if err != nil {
		t.Fatalf("generate ML-DSA-44 key: %v", err)
	}
	now := time.Now()
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(44),
		Subject:      pkix.Name{CommonName: "localhost"},
		NotBefore:    now.Add(-time.Hour),
		NotAfter:     now.Add(24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:     []string{"localhost"},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, mldsa44Key.PublicKey(), mldsa44Key)
	if err != nil {
		t.Fatalf("create ML-DSA-44 cert: %v", err)
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(mldsa44Key)
	if err != nil {
		t.Fatalf("marshal ML-DSA-44 key: %v", err)
	}
	certFile := filepath.Join(dir, "mldsa44.crt")
	keyFile := filepath.Join(dir, "mldsa44.key")
	if err := os.WriteFile(certFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600); err != nil {
		t.Fatalf("write ML-DSA-44 cert: %v", err)
	}
	if err := os.WriteFile(keyFile, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER}), 0o600); err != nil {
		t.Fatalf("write ML-DSA-44 key: %v", err)
	}
	if _, loadErr := config.LoadKeyPair(certFile, keyFile); !errors.Is(loadErr, config.ErrTLSConfig) {
		t.Fatalf("LoadKeyPair(ML-DSA-44) = %v, want ErrTLSConfig", loadErr)
	}
}

func TestBuildTLSConfigRequirePQFailFastAndLocalFallback(t *testing.T) {
	t.Parallel()

	pki := configtest.NewTestPKI(t, "local-client")
	requirePQFalse := false

	// Cloud environments reject RequirePQ=false and classical CurvePreferences fail-fast.
	for _, env := range []config.Environment{config.EnvironmentDev, config.EnvironmentStaging, config.EnvironmentProd} {
		if _, err := config.BuildServerTLSConfig(env, config.TLSFileOptions{
			MTLSEnabled: true,
			MinVersion:  "1.3",
			CertFile:    pki.ServerCertFile,
			KeyFile:     pki.ServerKeyFile,
			CAFile:      pki.CACertFile,
			RequirePQ:   &requirePQFalse,
		}); !errors.Is(err, config.ErrInsecureCloudConfig) {
			t.Fatalf("BuildServerTLSConfig(%s, RequirePQ=false) = %v, want ErrInsecureCloudConfig", env, err)
		}

		if _, err := config.BuildClientTLSConfig(env, config.TLSFileOptions{
			MTLSEnabled: true,
			MinVersion:  "1.3",
			CertFile:    pki.ClientCertFile,
			KeyFile:     pki.ClientKeyFile,
			CAFile:      pki.CACertFile,
			ServerName:  "localhost",
			RequirePQ:   &requirePQFalse,
		}); !errors.Is(err, config.ErrInsecureCloudConfig) {
			t.Fatalf("BuildClientTLSConfig(%s, RequirePQ=false) = %v, want ErrInsecureCloudConfig", env, err)
		}

		if _, err := config.BuildServerTLSConfig(env, config.TLSFileOptions{
			MTLSEnabled:      true,
			MinVersion:       "1.3",
			CertFile:         pki.ServerCertFile,
			KeyFile:          pki.ServerKeyFile,
			CAFile:           pki.CACertFile,
			CurvePreferences: []tls.CurveID{tls.X25519},
		}); !errors.Is(err, config.ErrInsecureCloudConfig) {
			t.Fatalf("BuildServerTLSConfig(%s, classical curve) = %v, want ErrInsecureCloudConfig", env, err)
		}
	}

	// Local mode allows classical fallback strictly when RequirePQ=false.
	localSrv, err := config.BuildServerTLSConfig(config.EnvironmentLocal, config.TLSFileOptions{
		MTLSEnabled: true,
		MinVersion:  "1.3",
		CertFile:    pki.ServerCertFile,
		KeyFile:     pki.ServerKeyFile,
		CAFile:      pki.CACertFile,
		RequirePQ:   &requirePQFalse,
	})
	if err != nil {
		t.Fatalf("BuildServerTLSConfig(local, RequirePQ=false) error: %v", err)
	}
	classicalClient := &tls.Config{
		MinVersion:       tls.VersionTLS13,
		CurvePreferences: []tls.CurveID{tls.X25519},
		RootCAs:          pki.CAPool,
		Certificates:     []tls.Certificate{pki.ClientCert},
		ServerName:       "localhost",
	}
	_, cliState, hsErr := runTLSHandshake(t, localSrv, classicalClient)
	if hsErr != nil {
		t.Fatalf("local RequirePQ=false classical fallback handshake failed: %v", hsErr)
	}
	if cliState.CurveID != tls.X25519 {
		t.Fatalf("local fallback CurveID = %s, want X25519", cliState.CurveID)
	}

	// Local mode rejects TLS 1.2 while RequirePQ defaults to true.
	if _, err := config.BuildServerTLSConfig(config.EnvironmentLocal, config.TLSFileOptions{
		MinVersion: "1.2",
		CertFile:   pki.ServerCertFile,
		KeyFile:    pki.ServerKeyFile,
	}); !errors.Is(err, config.ErrTLSConfig) {
		t.Fatalf("BuildServerTLSConfig(local, 1.2, RequirePQ=default) = %v, want ErrTLSConfig", err)
	}
}
