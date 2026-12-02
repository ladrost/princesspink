// SPDX-License-Identifier: BSD-3-Clause

package logging_test

import (
	"log/slog"
	"strings"
	"testing"

	"github.com/ladrost/princesspink/libs/config"
	"github.com/ladrost/princesspink/libs/logging"
)

func TestReplaceAttrRedactsAllMandatorySensitiveKeyPatterns(t *testing.T) {
	t.Parallel()

	// Every mandatory ADR-0003 / ADR-0016 sensitive key pattern plus realistic
	// case, separator, prefix/suffix, and camelCase variants.
	sensitiveCases := []struct {
		key   string
		value string
	}{
		// Exact mandatory keys (all 11)
		{key: "password", value: "p@ssw0rd-secret"},
		{key: "secret", value: "top-secret-val"},
		{key: "token", value: "opaque-bearer-tok"},
		{key: "authorization", value: "Bearer eyJhbGciOiJFZERTQSJ9.payload.sig"},
		{key: "cookie", value: "pp_refresh=very-secret-cookie"},
		{key: "mfa_secret", value: "JBSWY3DPEHPK3PXP"},
		{key: "dsn", value: "host=pg.internal port=5432 dbname=pp sslmode=verify-full"},
		{key: "email", value: "alice@example.org"},
		{key: "client_assertion", value: "eyJhbGciOiJSUzI1NiJ9.aks-oidc.sig"},
		{key: "access_token", value: "eyJhbGciOiJFZERTQSJ9.access.sig"},
		{key: "private_key", value: "-----BEGIN PRIVATE KEY-----"},

		// Case, separator, camelCase, and compound variants
		{key: "Password", value: "p1"},
		{key: "DB_PASSWORD", value: "p2"},
		{key: "userPassword", value: "p3"},
		{key: "api_secret", value: "s1"},
		{key: "clientSecret", value: "s2"},
		{key: "X-Auth-Token", value: "t1"},
		{key: "refreshToken", value: "t2"},
		{key: "Authorization", value: "Bearer raw"},
		{key: "Proxy-Authorization", value: "Basic raw"},
		{key: "Set-Cookie", value: "sid=abc"},
		{key: "session_cookie", value: "sid=def"},
		{key: "MFASecret", value: "mfa1"},
		{key: "mfa-secret", value: "mfa2"},
		{key: "mfasecret", value: "mfa3"},
		{key: "DB_DSN", value: "postgres://raw"},
		{key: "postgresDSN", value: "postgres://raw2"},
		{key: "db.dsn", value: "postgres://raw3"},
		{key: "user_email", value: "bob@example.org"},
		{key: "contactEmail", value: "carol@example.org"},
		{key: "client-assertion", value: "oidc-raw"},
		{key: "clientAssertion", value: "oidc-raw2"},
		{key: "oidc_client_assertion_jwt", value: "oidc-raw3"},
		{key: "access-token", value: "at-raw"},
		{key: "accessToken", value: "at-raw2"},
		{key: "private-key", value: "pk-raw"},
		{key: "privateKey", value: "pk-raw2"},
		{key: "ed25519_private_key", value: "pk-raw3"},
	}

	logger, recorder := logging.NewTestLogger(t)

	for _, tc := range sensitiveCases {
		t.Run(tc.key, func(t *testing.T) {
			if !logging.IsSensitiveKey(tc.key) {
				t.Errorf("IsSensitiveKey(%q) = false, want true", tc.key)
			}

			recorder.Reset()
			logger.InfoContext(t.Context(), "redaction check", slog.String(tc.key, tc.value))

			rawLine := recorder.String()
			if strings.Contains(rawLine, tc.value) {
				t.Fatalf("log output leaked raw value for key %q: %s", tc.key, rawLine)
			}

			entries := recorder.MustEntries(t)
			if len(entries) != 1 {
				t.Fatalf("expected 1 entry, got %d", len(entries))
			}
			if got := entries[0].String(tc.key); got != logging.RedactedValue {
				t.Errorf("field %q = %q, want %q", tc.key, got, logging.RedactedValue)
			}
		})
	}
}

func TestReplaceAttrPreservesNonSensitiveFields(t *testing.T) {
	t.Parallel()

	nonSensitive := []string{
		logging.FieldServiceName,
		logging.FieldServiceVersion,
		logging.FieldGitCommit,
		logging.FieldEnvironment,
		logging.FieldTraceID,
		logging.FieldSpanID,
		logging.FieldCorrelationID,
		logging.FieldUserUUID,
		logging.FieldGroupID,
		logging.FieldCharacterUUID,
		logging.FieldWorldServerID,
		"http_route",
		"grpc_method",
		"duration_ms",
		"sim_tick",
		"mdns",
	}

	for _, key := range nonSensitive {
		if logging.IsSensitiveKey(key) {
			t.Errorf("IsSensitiveKey(%q) = true, want false", key)
		}
	}
}

func TestReplaceAttrNestedGroupsAndConfigSecret(t *testing.T) {
	t.Parallel()

	logger, recorder := logging.NewTestLogger(t)

	logger.InfoContext(t.Context(), "nested check",
		slog.Group("auth",
			slog.String("user_uuid", "0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5c"),
			slog.String("password", "raw-password"),
			slog.String("email", "hidden@example.org"),
		),
		slog.Group("secret",
			slog.String("payload", "should-be-redacted-by-group"),
		),
		slog.Any("opaque_credential", config.NewSecret("wrapped-config-secret")),
	)

	raw := recorder.String()
	for _, leaked := range []string{"raw-password", "hidden@example.org", "should-be-redacted-by-group", "wrapped-config-secret"} {
		if strings.Contains(raw, leaked) {
			t.Fatalf("log output leaked %q: %s", leaked, raw)
		}
	}

	entries := recorder.MustEntries(t)
	if len(entries) != 1 {
		t.Fatalf("expected 1 entry, got %d", len(entries))
	}

	authGroup, ok := entries[0].Raw["auth"].(map[string]any)
	if !ok {
		t.Fatalf("expected auth group object, got %T", entries[0].Raw["auth"])
	}
	if authGroup["user_uuid"] != "0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5c" {
		t.Errorf("auth.user_uuid = %v, want preserved UUID", authGroup["user_uuid"])
	}
	if authGroup["password"] != logging.RedactedValue {
		t.Errorf("auth.password = %v, want %q", authGroup["password"], logging.RedactedValue)
	}
	if authGroup["email"] != logging.RedactedValue {
		t.Errorf("auth.email = %v, want %q", authGroup["email"], logging.RedactedValue)
	}

	secretGroup, ok := entries[0].Raw["secret"].(map[string]any)
	if !ok {
		t.Fatalf("expected secret group object, got %T", entries[0].Raw["secret"])
	}
	if secretGroup["payload"] != logging.RedactedValue {
		t.Errorf("secret.payload = %v, want %q", secretGroup["payload"], logging.RedactedValue)
	}

	if entries[0].String("opaque_credential") != logging.RedactedValue {
		t.Errorf("opaque_credential = %q, want %q", entries[0].String("opaque_credential"), logging.RedactedValue)
	}
}

func TestReplaceAttrDirectGroupAndEmptyAttr(t *testing.T) {
	t.Parallel()

	if got := logging.ReplaceAttr(nil, slog.Attr{}); !got.Equal(slog.Attr{}) {
		t.Errorf("empty attr should stay empty, got %v", got)
	}

	redactedGroup := logging.ReplaceAttr(nil, slog.Group("secret", slog.String("val", "abc")))
	if redactedGroup.Value.Kind() != slog.KindString || redactedGroup.Value.String() != logging.RedactedValue {
		t.Errorf("sensitive group attr = %v, want string %q", redactedGroup, logging.RedactedValue)
	}

	mixedGroup := logging.ReplaceAttr(nil, slog.Group("meta",
		slog.String("safe", "ok"),
		slog.String("private_key", "raw-key"),
	))
	if mixedGroup.Value.Kind() != slog.KindGroup {
		t.Fatalf("non-sensitive group should remain KindGroup, got %v", mixedGroup.Value.Kind())
	}
	children := mixedGroup.Value.Group()
	if len(children) != 2 {
		t.Fatalf("expected 2 children, got %d", len(children))
	}
	if children[0].Value.String() != "ok" {
		t.Errorf("safe child = %q, want ok", children[0].Value.String())
	}
	if children[1].Value.String() != logging.RedactedValue {
		t.Errorf("private_key child = %q, want %q", children[1].Value.String(), logging.RedactedValue)
	}
}

func TestExtraReplaceAttrCannotBypassMandatoryRedactionAndCustomSensitiveKeys(t *testing.T) {
	t.Parallel()

	logger, recorder := logging.NewTestLogger(
		t,
		logging.WithSensitiveKeys("session_key", "pin"),
		logging.WithExtraReplaceAttr(func(_ []string, a slog.Attr) slog.Attr {
			if a.Key == "password" {
				// Even if a caller hook attempts to rewrite a sensitive attr,
				// mandatory ReplaceAttr runs last and redacts it.
				return slog.String("password", "attempted-unredact")
			}
			return a
		}),
	)

	logger.InfoContext(t.Context(), "extra redaction check",
		slog.String("password", "raw"),
		slog.String("session_key", "raw-session"),
		slog.String("pin", "1234"),
		slog.String("spinning", "not-pin"),
	)

	entries := recorder.MustEntries(t)
	if len(entries) != 1 {
		t.Fatalf("expected 1 entry, got %d", len(entries))
	}

	if entries[0].String("password") != logging.RedactedValue {
		t.Errorf("password = %q, want %q", entries[0].String("password"), logging.RedactedValue)
	}
	if entries[0].String("session_key") != logging.RedactedValue {
		t.Errorf("session_key = %q, want %q", entries[0].String("session_key"), logging.RedactedValue)
	}
	if entries[0].String("pin") != logging.RedactedValue {
		t.Errorf("pin = %q, want %q", entries[0].String("pin"), logging.RedactedValue)
	}
	if entries[0].String("spinning") != "not-pin" {
		t.Errorf("spinning = %q, want not-pin (short 3-char custom pattern must match whole tokens)", entries[0].String("spinning"))
	}
}

func TestSensitiveKeysReturnsDefensiveCopy(t *testing.T) {
	t.Parallel()

	keys := logging.SensitiveKeys()
	if len(keys) != 11 {
		t.Fatalf("expected 11 mandatory sensitive keys, got %d", len(keys))
	}
	keys[0] = "mutated"

	fresh := logging.SensitiveKeys()
	if fresh[0] == "mutated" {
		t.Fatal("mutating SensitiveKeys slice affected subsequent calls")
	}
	if !logging.IsSensitiveKey("password") {
		t.Fatal("mutating SensitiveKeys slice broke password redaction")
	}
}
