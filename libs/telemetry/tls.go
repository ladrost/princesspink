// SPDX-License-Identifier: BSD-3-Clause

package telemetry

import (
	"crypto/tls"
	"errors"
	"fmt"

	"github.com/ladrost/princesspink/libs/config"
)

const tlsVersion13 = "1.3"

type tlsSettings struct {
	enabled            bool
	mtlsEnabled        bool
	minVersion         string
	certFile           string
	keyFile            string
	caFile             string
	insecureSkipVerify bool
	requirePQ          *bool
	allowPureMLKEM1024 bool
}

func (s tlsSettings) toFileOptions() config.TLSFileOptions {
	return config.TLSFileOptions{
		MTLSEnabled:        s.mtlsEnabled,
		MinVersion:         s.minVersion,
		CertFile:           s.certFile,
		KeyFile:            s.keyFile,
		CAFile:             s.caFile,
		InsecureSkipVerify: s.insecureSkipVerify,
	}
}

func verifyTelemetryPQHandshake(cs tls.ConnectionState) error {
	if cs.Version < tls.VersionTLS13 {
		return fmt.Errorf("%w: negotiated telemetry TLS version 0x%04x is below required TLS 1.3", ErrTLSConfig, cs.Version)
	}
	switch cs.CurveID {
	case tls.SecP384r1MLKEM1024, tls.X25519MLKEM768, tls.SecP256r1MLKEM768, tls.MLKEM1024:
		return nil
	default:
		return fmt.Errorf("%w: negotiated telemetry TLS key exchange %s is not a post-quantum hybrid or ML-KEM group (ADR-0024)", ErrTLSConfig, cs.CurveID)
	}
}

func (s tlsSettings) buildTLSConfig(
	env config.Environment,
	peerRole string,
	build func(config.Environment, config.TLSFileOptions) (*tls.Config, error),
) (*tls.Config, error) {
	requirePQ := s.requirePQ == nil || *s.requirePQ
	if env.IsCloud() && !requirePQ {
		return nil, fmt.Errorf("%w: %w: %s TLS_PQ_REQUIRED must be true in cloud environment %q (ADR-0024)", ErrInsecureCloudConfig, config.ErrInsecureCloudConfig, peerRole, env)
	}
	tlsCfg, err := build(env, s.toFileOptions())
	if err != nil {
		return nil, mapTelemetryTLSError(err)
	}
	if tlsCfg == nil {
		return nil, fmt.Errorf("%w: TLS config builder returned nil config", ErrTLSConfig)
	}

	// Ensure explicit PQ Hybrid TLS 1.3 CurvePreferences and handshake
	// verification are set identically under both workspace and GOWORK=off builds.
	curves := []tls.CurveID{
		tls.SecP384r1MLKEM1024,
		tls.X25519MLKEM768,
		tls.SecP256r1MLKEM768,
	}
	if s.allowPureMLKEM1024 {
		curves = append(curves, tls.MLKEM1024)
	}
	if !requirePQ && !env.IsCloud() {
		tlsCfg.CurvePreferences = append(curves, tls.X25519, tls.CurveP384, tls.CurveP256)
		tlsCfg.VerifyConnection = nil
		return tlsCfg, nil
	}
	tlsCfg.CurvePreferences = curves
	if tlsCfg.VerifyConnection == nil {
		tlsCfg.VerifyConnection = verifyTelemetryPQHandshake
	}
	return tlsCfg, nil
}

func buildClientTLSConfig(env config.Environment, s tlsSettings) (*tls.Config, error) {
	return s.buildTLSConfig(env, "telemetry client", config.BuildClientTLSConfig)
}

func buildServerTLSConfig(env config.Environment, s tlsSettings) (*tls.Config, error) {
	return s.buildTLSConfig(env, "telemetry admin server", config.BuildServerTLSConfig)
}

func mapTelemetryTLSError(err error) error {
	switch {
	case errors.Is(err, config.ErrInsecureCloudConfig):
		return fmt.Errorf("%w: %w", ErrInsecureCloudConfig, err)
	case errors.Is(err, config.ErrInvalidValue):
		return fmt.Errorf("%w: %w", ErrInvalidConfig, err)
	default:
		return fmt.Errorf("%w: %w", ErrTLSConfig, err)
	}
}
