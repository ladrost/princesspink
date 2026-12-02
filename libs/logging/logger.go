// SPDX-License-Identifier: BSD-3-Clause

package logging

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"

	"github.com/ladrost/princesspink/libs/config"
)

const (
	formatJSON = "json"
	formatText = "text"
)

// Config bundles the operational logging settings, service identity, and
// link-time build metadata used by [New] to construct a PrincessPink logger
// (ADR-0003, ADR-0006, ADR-0008).
type Config struct {
	// Log controls minimum severity (LOG_LEVEL, default "INFO"), output format
	// (LOG_FORMAT, default "json"), and source location emission (LOG_ADD_SOURCE).
	Log config.LogConfig

	// Service supplies the immutable service_name and deployment environment.
	Service config.ServiceInfo

	// Build supplies the immutable service_version and git_commit fields
	// populated via Makefile -ldflags (normalized through config.NewBuildInfo).
	Build config.BuildInfo
}

type loggerOptions struct {
	output             io.Writer
	levelVar           *slog.LevelVar
	extraReplaceAttr   func(groups []string, a slog.Attr) slog.Attr
	extraSensitiveKeys []string
	validationErrs     []error
}

// Option customizes logger construction in [New] and [NewTestLogger].
type Option func(*loggerOptions)

// WithOutput directs log output to w instead of the default [os.Stdout].
// Passing a nil writer causes [New] to fail with [ErrInvalidConfig].
func WithOutput(w io.Writer) Option {
	return func(o *loggerOptions) {
		if w == nil {
			o.validationErrs = append(o.validationErrs, fmt.Errorf("%w: output writer must not be nil", ErrInvalidConfig))
			return
		}
		o.output = w
	}
}

// WithLevelVar binds the logger to an externally managed [slog.LevelVar] so
// callers can adjust log verbosity dynamically at runtime. [New] initializes
// lv to the level parsed from [Config.Log]. Passing nil causes [New] to fail
// with [ErrInvalidConfig].
func WithLevelVar(lv *slog.LevelVar) Option {
	return func(o *loggerOptions) {
		if lv == nil {
			o.validationErrs = append(o.validationErrs, fmt.Errorf("%w: level var must not be nil", ErrInvalidConfig))
			return
		}
		o.levelVar = lv
	}
}

// WithExtraReplaceAttr registers an optional [slog.HandlerOptions] ReplaceAttr
// transform that executes before mandatory PII/secret redaction. Because
// [ReplaceAttr] always runs last, caller hooks can customize non-sensitive
// fields (for example, omitting timestamps in deterministic tests) without ever
// bypassing redaction.
func WithExtraReplaceAttr(fn func(groups []string, a slog.Attr) slog.Attr) Option {
	return func(o *loggerOptions) {
		o.extraReplaceAttr = fn
	}
}

// WithSensitiveKeys registers additional key patterns to redact alongside the
// mandatory baseline patterns returned by [SensitiveKeys]. Mandatory patterns
// are always preserved.
func WithSensitiveKeys(keys ...string) Option {
	return func(o *loggerOptions) {
		o.extraSensitiveKeys = append(o.extraSensitiveKeys, keys...)
	}
}

// New constructs a PrincessPink structured [*slog.Logger] writing JSON to
// [os.Stdout] by default (or text strictly when Service.Environment is
// [config.EnvironmentLocal] and LOG_FORMAT=text), backed by a dynamic
// [*slog.LevelVar], mandatory [ReplaceAttr] PII/secret redaction, immutable
// base resource fields (service_name, service_version, git_commit,
// environment), and [ContextHandler] correlation enrichment (ADR-0003).
//
// New validates Service.Name, Service.Environment, Log.Level, and Log.Format
// fail-fast, returning wrapped [ErrInvalidConfig], [ErrInvalidFormat], or
// [ErrCloudTextFormatForbidden] when configuration is invalid.
func New(cfg Config, opts ...Option) (*slog.Logger, *slog.LevelVar, error) {
	options := loggerOptions{
		output: os.Stdout,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(&options)
		}
	}

	var errs []error
	errs = append(errs, options.validationErrs...)

	serviceName := strings.TrimSpace(cfg.Service.Name)
	if serviceName == "" {
		errs = append(errs, fmt.Errorf("%w: service_name must not be empty", ErrInvalidConfig))
	} else if strings.ContainsAny(serviceName, " \t\r\n") {
		errs = append(errs, fmt.Errorf("%w: service_name %q must not contain whitespace", ErrInvalidConfig, cfg.Service.Name))
	}

	if !cfg.Service.Environment.IsValid() {
		errs = append(errs, fmt.Errorf("%w: environment %q must be one of local, dev, staging, prod", ErrInvalidConfig, string(cfg.Service.Environment)))
	}

	normalizedLog := cfg.Log
	if strings.TrimSpace(normalizedLog.Level) == "" {
		normalizedLog.Level = "INFO"
	}
	level, levelErr := normalizedLog.SlogLevel()
	if levelErr != nil {
		errs = append(errs, fmt.Errorf("%w: %w", ErrInvalidConfig, levelErr))
	}

	format := strings.ToLower(strings.TrimSpace(normalizedLog.Format))
	if format == "" {
		format = formatJSON
	}
	switch format {
	case formatJSON:
	case formatText:
		if cfg.Service.Environment.IsCloud() {
			errs = append(errs, fmt.Errorf("%w: environment %q requires LOG_FORMAT=json", ErrCloudTextFormatForbidden, cfg.Service.Environment))
		}
	default:
		errs = append(errs, fmt.Errorf("%w: LOG_FORMAT %q must be \"json\" or \"text\"", ErrInvalidFormat, normalizedLog.Format))
	}

	if len(errs) > 0 {
		return nil, nil, errors.Join(errs...)
	}

	levelVar := options.levelVar
	if levelVar == nil {
		levelVar = new(slog.LevelVar)
	}
	levelVar.Set(level)

	redactFn := NewReplaceAttr(options.extraSensitiveKeys...)
	replaceAttr := redactFn
	if options.extraReplaceAttr != nil {
		extra := options.extraReplaceAttr
		replaceAttr = func(groups []string, a slog.Attr) slog.Attr {
			return redactFn(groups, extra(groups, a))
		}
	}

	handlerOpts := &slog.HandlerOptions{
		AddSource:   normalizedLog.AddSource,
		Level:       levelVar,
		ReplaceAttr: replaceAttr,
	}

	var baseHandler slog.Handler
	if format == formatText {
		baseHandler = slog.NewTextHandler(options.output, handlerOpts)
	} else {
		baseHandler = slog.NewJSONHandler(options.output, handlerOpts)
	}

	build := config.NewBuildInfo(cfg.Build.Version, cfg.Build.Commit, cfg.Build.BuildDate)
	baseWithResource := baseHandler.WithAttrs([]slog.Attr{
		slog.String(FieldServiceName, serviceName),
		slog.String(FieldServiceVersion, build.Version),
		slog.String(FieldGitCommit, build.Commit),
		slog.String(FieldEnvironment, cfg.Service.Environment.String()),
	})

	ctxHandler, err := NewContextHandler(baseWithResource)
	if err != nil {
		return nil, nil, err
	}

	return slog.New(ctxHandler), levelVar, nil
}
