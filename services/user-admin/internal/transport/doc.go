// SPDX-License-Identifier: BSD-3-Clause

// Package transport constructs user-admin's hardened internal gRPC server via
// libs/proto/grpcutil, implements the princesspink.useradmin.v1 AuthService,
// UserService, and GroupService gRPC handlers, and translates domain errors and
// enumerations cleanly at the Protobuf/gRPC boundary without leaking internal
// secrets or SQL details (ADR-0005, ADR-0010, ADR-0012, ADR-0018, ADR-0024,
// ADR-0025).
package transport
