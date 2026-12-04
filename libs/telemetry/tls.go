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

func buildClientTLSConfig(env config.Environment, s tlsSettings) (*tls.Config, error) {
	tlsCfg, err := config.BuildClientTLSConfig(env, s.toFileOptions())
	if err != nil {
		return nil, mapTelemetryTLSError(err)
	}
	return tlsCfg, nil
}

func buildServerTLSConfig(env config.Environment, s tlsSettings) (*tls.Config, error) {
	tlsCfg, err := config.BuildServerTLSConfig(env, s.toFileOptions())
	if err != nil {
		return nil, mapTelemetryTLSError(err)
	}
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
