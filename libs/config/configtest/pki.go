// SPDX-License-Identifier: BSD-3-Clause

package configtest

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestPKI holds ephemeral PEM file paths and parsed TLS credentials for a
// trusted loopback server/client mTLS pair alongside an untrusted CA and client
// certificate for negative handshake verification.
type TestPKI struct {
	// CACertFile is the path to the trusted test root CA certificate PEM file.
	CACertFile string

	// ServerCertFile is the path to the loopback server leaf certificate PEM file.
	ServerCertFile string

	// ServerKeyFile is the path to the loopback server private key PEM file.
	ServerKeyFile string

	// ClientCertFile is the path to the trusted mTLS client certificate PEM file.
	ClientCertFile string

	// ClientKeyFile is the path to the trusted mTLS client private key PEM file.
	ClientKeyFile string

	// OtherCAFile is the path to a separate untrusted CA certificate PEM file.
	OtherCAFile string

	// OtherCertFile is the path to a client certificate signed by OtherCAFile.
	OtherCertFile string

	// OtherKeyFile is the path to the private key matching OtherCertFile.
	OtherKeyFile string

	// CAPool contains the parsed trusted test root CA certificate.
	CAPool *x509.CertPool

	// ServerCert is the parsed loopback server TLS key pair.
	ServerCert tls.Certificate

	// ClientCert is the parsed trusted client TLS key pair.
	ClientCert tls.Certificate
}

// NewTestPKI generates an ephemeral ECDSA P-256 mTLS certificate hierarchy in
// tb.TempDir() and fails tb immediately on any error. If clientCN is empty,
// "test-client" is used as the client certificate common name.
func NewTestPKI(tb testing.TB, clientCN string) TestPKI {
	tb.Helper()

	pki, err := GeneratePKI(tb.TempDir(), clientCN)
	if err != nil {
		tb.Fatalf("configtest: NewTestPKI: %v", err)
	}
	return pki
}

// GeneratePKI creates an ephemeral ECDSA P-256 trusted CA, loopback server
// certificate (DNS "localhost", IP 127.0.0.1), trusted client certificate with
// common name clientCN, and an untrusted CA/client pair written with mode 0600
// inside dir.
func GeneratePKI(dir, clientCN string) (TestPKI, error) {
	if strings.TrimSpace(dir) == "" {
		return TestPKI{}, fmt.Errorf("configtest: target directory must not be empty")
	}
	if strings.TrimSpace(clientCN) == "" {
		clientCN = "test-client"
	}

	caCert, caKey, caPEM, err := createTestCA("PrincessPink Test CA")
	if err != nil {
		return TestPKI{}, err
	}
	otherCACert, otherCAKey, otherCAPEM, err := createTestCA("Untrusted Test CA")
	if err != nil {
		return TestPKI{}, err
	}

	serverCertPEM, serverKeyPEM, err := createSignedCert(
		caCert, caKey, "localhost",
		[]string{"localhost"},
		[]net.IP{net.ParseIP("127.0.0.1")},
		x509.ExtKeyUsageServerAuth,
	)
	if err != nil {
		return TestPKI{}, err
	}
	clientCertPEM, clientKeyPEM, err := createSignedCert(
		caCert, caKey, clientCN,
		nil, nil,
		x509.ExtKeyUsageClientAuth,
	)
	if err != nil {
		return TestPKI{}, err
	}
	otherCertPEM, otherKeyPEM, err := createSignedCert(
		otherCACert, otherCAKey, "untrusted-client",
		nil, nil,
		x509.ExtKeyUsageClientAuth,
	)
	if err != nil {
		return TestPKI{}, err
	}

	writePEM := func(name string, data []byte) (string, error) {
		path := filepath.Join(dir, name)
		if writeErr := os.WriteFile(path, data, 0o600); writeErr != nil {
			return "", fmt.Errorf("configtest: write %s: %w", name, writeErr)
		}
		return path, nil
	}

	caPool := x509.NewCertPool()
	if !caPool.AppendCertsFromPEM(caPEM) {
		return TestPKI{}, fmt.Errorf("configtest: append CA cert to pool failed")
	}
	serverPair, err := tls.X509KeyPair(serverCertPEM, serverKeyPEM)
	if err != nil {
		return TestPKI{}, fmt.Errorf("configtest: load server keypair: %w", err)
	}
	clientPair, err := tls.X509KeyPair(clientCertPEM, clientKeyPEM)
	if err != nil {
		return TestPKI{}, fmt.Errorf("configtest: load client keypair: %w", err)
	}

	pki := TestPKI{
		CAPool:     caPool,
		ServerCert: serverPair,
		ClientCert: clientPair,
	}
	files := []struct {
		name string
		data []byte
		dst  *string
	}{
		{"ca.crt", caPEM, &pki.CACertFile},
		{"server.crt", serverCertPEM, &pki.ServerCertFile},
		{"server.key", serverKeyPEM, &pki.ServerKeyFile},
		{"client.crt", clientCertPEM, &pki.ClientCertFile},
		{"client.key", clientKeyPEM, &pki.ClientKeyFile},
		{"other-ca.crt", otherCAPEM, &pki.OtherCAFile},
		{"other-client.crt", otherCertPEM, &pki.OtherCertFile},
		{"other-client.key", otherKeyPEM, &pki.OtherKeyFile},
	}

	for _, f := range files {
		path, writeErr := writePEM(f.name, f.data)
		if writeErr != nil {
			return TestPKI{}, writeErr
		}
		*f.dst = path
	}

	return pki, nil
}

func generateECKeyAndSerial() (*ecdsa.PrivateKey, *big.Int, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, fmt.Errorf("configtest: generate ECDSA key: %w", err)
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 62))
	if err != nil {
		return nil, nil, fmt.Errorf("configtest: generate certificate serial: %w", err)
	}
	return key, serial, nil
}

func createTestCA(commonName string) (*x509.Certificate, *ecdsa.PrivateKey, []byte, error) {
	key, serial, err := generateECKeyAndSerial()
	if err != nil {
		return nil, nil, nil, err
	}

	now := time.Now()
	tmpl := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: commonName},
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.Add(24 * time.Hour),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
	}

	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("configtest: create CA cert: %w", err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("configtest: parse CA cert: %w", err)
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	return cert, key, certPEM, nil
}

func createSignedCert(
	caCert *x509.Certificate,
	caKey *ecdsa.PrivateKey,
	commonName string,
	dnsNames []string,
	ips []net.IP,
	extUsage x509.ExtKeyUsage,
) ([]byte, []byte, error) {
	key, serial, err := generateECKeyAndSerial()
	if err != nil {
		return nil, nil, err
	}

	now := time.Now()
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: commonName},
		NotBefore:    now.Add(-time.Hour),
		NotAfter:     now.Add(24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{extUsage},
		DNSNames:     dnsNames,
		IPAddresses:  ips,
	}

	der, err := x509.CreateCertificate(rand.Reader, tmpl, caCert, &key.PublicKey, caKey)
	if err != nil {
		return nil, nil, fmt.Errorf("configtest: create leaf cert: %w", err)
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return nil, nil, fmt.Errorf("configtest: marshal leaf key: %w", err)
	}

	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
	return certPEM, keyPEM, nil
}
