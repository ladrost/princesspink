// SPDX-License-Identifier: BSD-3-Clause

package config_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"github.com/ladrost/princesspink/libs/config"
)

func TestSecretRedactionAcrossFmtJSONTextAndSlog(t *testing.T) {
	const raw = "super-sensitive-db-password-9f8e7d6c"
	secret := config.NewSecret(raw)

	if secret.IsEmpty() {
		t.Fatal("expected non-empty secret")
	}
	if got := secret.Expose(); got != raw {
		t.Fatalf("Expose() = %q, want %q", got, raw)
	}

	empty := config.Secret{}
	if !empty.IsEmpty() {
		t.Fatal("expected zero-value secret to be empty")
	}
	if empty.String() != config.RedactedValue {
		t.Fatalf("empty Secret.String() = %q, want %q", empty.String(), config.RedactedValue)
	}

	t.Run("fmt verbs never leak raw secret", func(t *testing.T) {
		type holder struct {
			Password config.Secret
		}
		h := holder{Password: secret}

		outputs := []string{
			secret.String(),
			fmt.Sprintf("pw=%s", secret),
			fmt.Sprintf("%v", secret),
			fmt.Sprintf("%+v", secret),
			fmt.Sprintf("%#v", secret),
			fmt.Sprintf("%q", secret),
			fmt.Sprintf("%v", h),
			fmt.Sprintf("%+v", h),
			fmt.Sprintf("%#v", h),
		}
		for i, out := range outputs {
			if strings.Contains(out, raw) {
				t.Errorf("fmt output[%d] leaked raw secret: %q", i, out)
			}
			if !strings.Contains(out, config.RedactedValue) {
				t.Errorf("fmt output[%d] = %q, expected %q", i, out, config.RedactedValue)
			}
		}
	})

	t.Run("MarshalJSON and MarshalText always emit [REDACTED]", func(t *testing.T) {
		textBytes, textErr := secret.MarshalText()
		if textErr != nil {
			t.Fatalf("MarshalText() unexpected error: %v", textErr)
		}
		if string(textBytes) != config.RedactedValue {
			t.Fatalf("MarshalText() = %q, want %q", string(textBytes), config.RedactedValue)
		}

		payload := struct {
			Password config.Secret `json:"password"`
			Empty    config.Secret `json:"empty"`
		}{
			Password: secret,
			Empty:    config.Secret{},
		}
		jsonBytes, jsonErr := json.Marshal(payload)
		if jsonErr != nil {
			t.Fatalf("json.Marshal() unexpected error: %v", jsonErr)
		}
		jsonStr := string(jsonBytes)
		if strings.Contains(jsonStr, raw) {
			t.Fatalf("json.Marshal() leaked raw secret: %s", jsonStr)
		}
		wantJSON := `{"password":"[REDACTED]","empty":"[REDACTED]"}`
		if jsonStr != wantJSON {
			t.Fatalf("json.Marshal() = %s, want %s", jsonStr, wantJSON)
		}

		var roundTripped config.Secret
		if unmarshalErr := roundTripped.UnmarshalText([]byte("decoded-secret")); unmarshalErr != nil {
			t.Fatalf("UnmarshalText() unexpected error: %v", unmarshalErr)
		}
		if roundTripped.Expose() != "decoded-secret" {
			t.Fatalf("UnmarshalText() Expose() = %q, want %q", roundTripped.Expose(), "decoded-secret")
		}
	})

	t.Run("slog JSON and text handlers always emit [REDACTED]", func(t *testing.T) {
		ctx := context.Background()

		var jsonBuf bytes.Buffer
		jsonLogger := slog.New(slog.NewJSONHandler(&jsonBuf, nil))
		jsonLogger.InfoContext(ctx, "startup", slog.Any("db_password", secret), slog.Any("empty_secret", empty))

		jsonOut := jsonBuf.String()
		if strings.Contains(jsonOut, raw) {
			t.Fatalf("slog JSON output leaked raw secret: %s", jsonOut)
		}
		if !strings.Contains(jsonOut, `"db_password":"[REDACTED]"`) {
			t.Fatalf("slog JSON output missing redacted db_password: %s", jsonOut)
		}
		if !strings.Contains(jsonOut, `"empty_secret":"[REDACTED]"`) {
			t.Fatalf("slog JSON output missing redacted empty_secret: %s", jsonOut)
		}

		var textBuf bytes.Buffer
		textLogger := slog.New(slog.NewTextHandler(&textBuf, nil))
		textLogger.InfoContext(ctx, "startup", slog.Any("db_password", secret))

		textOut := textBuf.String()
		if strings.Contains(textOut, raw) {
			t.Fatalf("slog text output leaked raw secret: %s", textOut)
		}
		if !strings.Contains(textOut, "db_password=[REDACTED]") {
			t.Fatalf("slog text output missing redacted db_password: %s", textOut)
		}
	})
}

func TestBuildInfo(t *testing.T) {
	defaultInfo := config.NewBuildInfo("", "  ", "")
	if defaultInfo.Version != config.DefaultBuildVersion ||
		defaultInfo.Commit != config.DefaultBuildUnknown ||
		defaultInfo.BuildDate != config.DefaultBuildUnknown {
		t.Fatalf("NewBuildInfo(empty) = %+v", defaultInfo)
	}

	cur := config.CurrentBuildInfo()
	if cur.Version != config.Version || cur.Commit != config.Commit || cur.BuildDate != config.BuildDate {
		t.Fatalf("CurrentBuildInfo() = %+v, want %q/%q/%q", cur, config.Version, config.Commit, config.BuildDate)
	}

	info := config.NewBuildInfo(" 1.2.3 ", " abc1234 ", " 2026-12-02T18:00:00Z ")
	if info.Version != "1.2.3" || info.Commit != "abc1234" || info.BuildDate != "2026-12-02T18:00:00Z" {
		t.Fatalf("NewBuildInfo() = %+v", info)
	}
	if !strings.Contains(info.String(), "1.2.3") || !strings.Contains(info.String(), "abc1234") {
		t.Fatalf("BuildInfo.String() = %q", info.String())
	}

	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, nil))
	logger.InfoContext(context.Background(), "boot", slog.Any("build", info))
	out := buf.String()
	for _, want := range []string{`"service_version":"1.2.3"`, `"git_commit":"abc1234"`, `"build_date":"2026-12-02T18:00:00Z"`} {
		if !strings.Contains(out, want) {
			t.Errorf("slog BuildInfo output missing %s: %s", want, out)
		}
	}
}

func TestEnvironmentHelpers(t *testing.T) {
	cases := []struct {
		raw     string
		want    config.Environment
		wantErr bool
		isCloud bool
		isLocal bool
		isProd  bool
	}{
		{raw: "local", want: config.EnvironmentLocal, isLocal: true},
		{raw: " LOCAL ", want: config.EnvironmentLocal, isLocal: true},
		{raw: "dev", want: config.EnvironmentDev, isCloud: true},
		{raw: "Staging", want: config.EnvironmentStaging, isCloud: true},
		{raw: "PROD", want: config.EnvironmentProd, isCloud: true, isProd: true},
		{raw: "production", wantErr: true},
		{raw: "", wantErr: true},
	}

	for _, tc := range cases {
		env, err := config.ParseEnvironment(tc.raw)
		if tc.wantErr {
			if err == nil {
				t.Errorf("ParseEnvironment(%q) succeeded (%q), want error", tc.raw, env)
			}
			continue
		}
		if err != nil {
			t.Fatalf("ParseEnvironment(%q) unexpected error: %v", tc.raw, err)
		}
		if env != tc.want {
			t.Errorf("ParseEnvironment(%q) = %q, want %q", tc.raw, env, tc.want)
		}
		if env.String() != string(tc.want) || !env.IsValid() {
			t.Errorf("Environment(%q) String/IsValid mismatch", env)
		}
		if env.IsCloud() != tc.isCloud || env.IsLocal() != tc.isLocal || env.IsProduction() != tc.isProd {
			t.Errorf("Environment(%q) flags cloud=%v local=%v prod=%v", env, env.IsCloud(), env.IsLocal(), env.IsProduction())
		}
		text, marshalErr := env.MarshalText()
		if marshalErr != nil || string(text) != string(tc.want) {
			t.Errorf("MarshalText(%q) = (%q, %v)", env, string(text), marshalErr)
		}
	}

	if _, err := config.Environment("invalid").MarshalText(); err == nil {
		t.Fatal("expected error marshaling invalid Environment")
	}
}
