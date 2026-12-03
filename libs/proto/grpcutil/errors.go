// SPDX-License-Identifier: BSD-3-Clause

package grpcutil

import "errors"

var (
	// ErrInvalidConfig indicates that gRPC server, client, or TLS configuration
	// failed validation (for example, an unrecognized deployment environment,
	// empty client target, out-of-range TCP port, negative timeout, unsupported
	// TLS minimum version, or nil required option).
	ErrInvalidConfig = errors.New("invalid grpc configuration")

	// ErrInsecureCloudConfig indicates that a gRPC server or client
	// configuration violates mandatory cloud security invariants in dev,
	// staging, or prod (for example, insecure.NewCredentials(), disabled TLS or
	// mTLS, TLS version downgrade below 1.3, InsecureSkipVerify, missing
	// certificate/key/CA files, or enabling server reflection in staging or prod
	// per ADR-0005 and ADR-0012). Returned errors also wrap
	// [config.ErrInsecureCloudConfig].
	ErrInsecureCloudConfig = errors.New("insecure cloud grpc configuration")

	// ErrTLSConfig indicates that loading or parsing X.509 certificates, private
	// keys, or CA bundles from disk failed.
	ErrTLSConfig = errors.New("invalid grpc TLS configuration")
)
