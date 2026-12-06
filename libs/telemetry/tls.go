// SPDX-License-Identifier: BSD-3-Clause

package telemetry

import (
	"crypto/tls"
	"errors"
	"fmt"
	"slices"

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

func isPostQuantumCurve(id tls.CurveID) bool {
	switch id {
	case tls.SecP384r1MLKEM1024, tls.X25519MLKEM768, tls.SecP256r1MLKEM768, tls.MLKEM1024:
		return true
	default:
		return false
	}
}

func defaultPQHybridCurves(includePureMLKEM1024 bool) []tls.CurveID {
	curves := []tls.CurveID{
		tls.SecP384r1MLKEM1024,
		tls.X25519MLKEM768,
		tls.SecP256r1MLKEM768,
	}
	if includePureMLKEM1024 {
		curves = append(curves, tls.MLKEM1024)
	}
	return curves
}

func verifyPQConnection(cs tls.ConnectionState) error {
	if cs.Version < tls.VersionTLS13 {
		return fmt.Errorf("%w: negotiated telemetry TLS version 0x%04x is below required TLS 1.3", ErrTLSConfig, cs.Version)
	}
	if !isPostQuantumCurve(cs.CurveID) {
		return fmt.Errorf("%w: negotiated telemetry TLS key exchange %s is not a post-quantum hybrid or ML-KEM group (ADR-0024)", ErrTLSConfig, cs.CurveID)
	}
	return nil
}

// applyPostQuantumPolicy preserves CurvePreferences and VerifyConnection
// populated by libs/config while guaranteeing identical PQ Hybrid TLS 1.3
// enforcement even when compiled standalone with GOWORK=off.
func applyPostQuantumPolicy(env config.Environment, tlsCfg *tls.Config, requirePQ, allowPureMLKEM1024 bool) {
	if tlsCfg == nil {
		return
	}
	if !requirePQ && !env.IsCloud() {
		curves := defaultPQHybridCurves(allowPureMLKEM1024)
		curves = append(curves, tls.X25519, tls.CurveP384, tls.CurveP256)
		tlsCfg.CurvePreferences = curves
		tlsCfg.VerifyConnection = nil
		return
	}
	if len(tlsCfg.CurvePreferences) == 0 {
		tlsCfg.CurvePreferences = defaultPQHybridCurves(allowPureMLKEM1024)
	} else if allowPureMLKEM1024 && !slices.Contains(tlsCfg.CurvePreferences, tls.MLKEM1024) {
		tlsCfg.CurvePreferences = append(slices.Clone(tlsCfg.CurvePreferences), tls.MLKEM1024)
	}
	if tlsCfg.VerifyConnection == nil {
		tlsCfg.VerifyConnection = verifyPQConnection
	}
}

func buildClientTLSConfig(env config.Environment, s tlsSettings) (*tls.Config, error) {
	requirePQ := s.requirePQ == nil || *s.requirePQ
	if env.IsCloud() && !requirePQ {
		return nil, fmt.Errorf("%w: %w: telemetry client TLS_PQ_REQUIRED must be true in cloud environment %q (ADR-0024)", ErrInsecureCloudConfig, config.ErrInsecureCloudConfig, env)
	}
	tlsCfg, err := config.BuildClientTLSConfig(env, s.toFileOptions())
	if err != nil {
		return nil, mapTelemetryTLSError(err)
	}
	applyPostQuantumPolicy(env, tlsCfg, requirePQ, s.allowPureMLKEM1024)
	return tlsCfg, nil
}

func buildServerTLSConfig(env config.Environment, s tlsSettings) (*tls.Config, error) {
	requirePQ := s.requirePQ == nil || *s.requirePQ
	if env.IsCloud() && !requirePQ {
		return nil, fmt.Errorf("%w: %w: telemetry admin server TLS_PQ_REQUIRED must be true in cloud environment %q (ADR-0024)", ErrInsecureCloudConfig, config.ErrInsecureCloudConfig, env)
	}
	tlsCfg, err := config.BuildServerTLSConfig(env, s.toFileOptions())
	if err != nil {
		return nil, mapTelemetryTLSError(err)
	}
	applyPostQuantumPolicy(env, tlsCfg, requirePQ, s.allowPureMLKEM1024)
	return tlsCfg, nil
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
