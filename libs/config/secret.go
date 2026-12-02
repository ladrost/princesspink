// SPDX-License-Identifier: BSD-3-Clause

package config

import (
	"encoding/json"
	"log/slog"
)

// RedactedValue is the constant placeholder emitted by [Secret] across fmt,
// JSON, text, and log/slog formatting to prevent accidental credential leakage.
const RedactedValue = "[REDACTED]"

// Secret wraps a sensitive configuration string (such as a database password,
// DSN, JWT signing key, NATS token, HMAC pepper, bootstrap password, or client
// certificate) so formatting, JSON/text marshaling, and structured logging
// always emit [RedactedValue] ("[REDACTED]").
//
// Secret is safe for concurrent read access after construction. Call
// [Secret.Expose] strictly at the boundary where the raw secret is consumed.
type Secret struct {
	raw string
}

// NewSecret wraps raw in a [Secret] container.
func NewSecret(raw string) Secret {
	return Secret{raw: raw}
}

// Expose returns the underlying raw secret value. Avoid passing the returned
// string to logs, errors, metrics, or external API responses.
func (s Secret) Expose() string {
	return s.raw
}

// IsEmpty reports whether the secret contains no data.
func (s Secret) IsEmpty() bool {
	return s.raw == ""
}

// String implements [fmt.Stringer] and unconditionally returns [RedactedValue].
func (s Secret) String() string {
	return RedactedValue
}

// GoString implements [fmt.GoStringer] so %#v formatting unconditionally emits
// [RedactedValue] instead of revealing the unexported raw field.
func (s Secret) GoString() string {
	return RedactedValue
}

// MarshalText implements [encoding.TextMarshaler] and unconditionally emits
// [RedactedValue].
func (s Secret) MarshalText() ([]byte, error) {
	return []byte(RedactedValue), nil
}

// UnmarshalText implements [encoding.TextUnmarshaler] so [Load] and text
// decoders can populate a [Secret] value directly from bytes.
func (s *Secret) UnmarshalText(text []byte) error {
	s.raw = string(text)
	return nil
}

// MarshalJSON implements [json.Marshaler] and unconditionally encodes
// [RedactedValue] as a JSON string.
func (s Secret) MarshalJSON() ([]byte, error) {
	return json.Marshal(RedactedValue)
}

// LogValue implements [slog.LogValuer] and unconditionally emits
// [RedactedValue] in structured log records.
func (s Secret) LogValue() slog.Value {
	return slog.StringValue(RedactedValue)
}
