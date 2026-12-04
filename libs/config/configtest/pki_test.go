// SPDX-License-Identifier: BSD-3-Clause

package configtest_test

import (
	"crypto/tls"
	"errors"
	"os"
	"path/filepath"
	"testing"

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
}
