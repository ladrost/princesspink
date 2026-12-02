// SPDX-License-Identifier: BSD-3-Clause

package config

import (
	"context"
	"encoding"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// DefaultMaxSecretFileBytes limits how many bytes a single paired *_FILE
// secret file may contain (1 MiB) to prevent accidental memory exhaustion.
const DefaultMaxSecretFileBytes int64 = 1 << 20

const (
	envTagName          = "env"
	defaultTagName      = "default"
	requiredTagName     = "required"
	envPrefixTagName    = "envPrefix"
	envSeparatorTagName = "envSeparator"
	fileSuffix          = "_FILE"
	defaultSeparator    = ","
)

var (
	durationType        = reflect.TypeFor[time.Duration]()
	secretType          = reflect.TypeFor[Secret]()
	environmentType     = reflect.TypeFor[Environment]()
	serviceInfoType     = reflect.TypeFor[ServiceInfo]()
	textUnmarshalerType = reflect.TypeFor[encoding.TextUnmarshaler]()
)

// Validator is implemented by configuration structs that enforce
// environment-independent startup invariants (port ranges, positive timeouts,
// enum values, and URL syntax). [Load] automatically invokes Validate on every
// embedded or nested struct implementing Validator.
type Validator interface {
	Validate() error
}

// EnvironmentValidator is implemented by configuration structs whose validation
// rules depend on the deployment [Environment] (such as ADR-0012 mandatory
// cloud TLS 1.3 and mTLS guardrails in dev, staging, and prod). [Load] and
// [ValidateCloudTLS] automatically invoke ValidateForEnvironment across the
// configuration tree.
type EnvironmentValidator interface {
	ValidateForEnvironment(env Environment) error
}

// LookupEnvFunc resolves an environment variable by name, matching the
// signature of [os.LookupEnv].
type LookupEnvFunc func(key string) (string, bool)

type loadOptions struct {
	lookupEnv          LookupEnvFunc
	prefix             string
	maxSecretFileBytes int64
}

// Option customizes the behavior of [LoadWithOptions].
type Option func(*loadOptions)

// WithLookupEnv replaces [os.LookupEnv] with a custom environment lookup
// function. Passing nil falls back to [os.LookupEnv].
func WithLookupEnv(fn LookupEnvFunc) Option {
	return func(o *loadOptions) {
		if fn != nil {
			o.lookupEnv = fn
		}
	}
}

// WithPrefix prepends prefix to every env struct tag resolved during loading.
func WithPrefix(prefix string) Option {
	return func(o *loadOptions) {
		o.prefix = prefix
	}
}

// WithMaxSecretFileBytes overrides [DefaultMaxSecretFileBytes] for paired
// *_FILE reads. Non-positive values are ignored.
func WithMaxSecretFileBytes(limit int64) Option {
	return func(o *loadOptions) {
		if limit > 0 {
			o.maxSecretFileBytes = limit
		}
	}
}

// Load populates a strongly typed configuration struct T from process
// environment variables, paired *_FILE secret mounts (Azure Key Vault CSI or
// .local/secrets/), and struct-tag defaults, then runs all [Validator] and
// [EnvironmentValidator] checks before returning.
//
// Load never implicitly reads .env files and never stores global state.
// T must be a struct value type; passing a non-struct type fails with
// [ErrInvalidTarget].
func Load[T any](ctx context.Context) (T, error) {
	return LoadWithOptions[T](ctx)
}

// LoadWithOptions behaves identically to [Load] while applying functional
// [Option] overrides (such as a custom environment lookup or global prefix).
func LoadWithOptions[T any](ctx context.Context, opts ...Option) (T, error) {
	var cfg T
	if ctx == nil {
		return cfg, fmt.Errorf("%w: context must not be nil", ErrInvalidValue)
	}
	if err := ctx.Err(); err != nil {
		return cfg, fmt.Errorf("load config: %w", err)
	}

	rv := reflect.ValueOf(&cfg).Elem()
	if rv.Kind() != reflect.Struct {
		return cfg, fmt.Errorf("%w: target type %T must be a struct", ErrInvalidTarget, cfg)
	}

	cfgOpts := loadOptions{
		lookupEnv:          os.LookupEnv,
		maxSecretFileBytes: DefaultMaxSecretFileBytes,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(&cfgOpts)
		}
	}

	var loadErrs []error
	populateStruct(ctx, cfgOpts, rv, cfgOpts.prefix, &loadErrs)
	if len(loadErrs) > 0 {
		return cfg, errors.Join(loadErrs...)
	}

	env, envErr := detectEnvironment(cfgOpts, rv)
	if envErr != nil {
		return cfg, envErr
	}

	var valErrs []error
	validateStructTree(rv, env, true, true, &valErrs)
	if len(valErrs) > 0 {
		return cfg, errors.Join(valErrs...)
	}

	return cfg, nil
}

// ValidateCloudTLS validates all [EnvironmentValidator] components inside cfg
// (a struct value or non-nil pointer to struct) for the specified deployment
// [Environment], enforcing ADR-0012 cloud transport, TLS 1.3/mTLS, WebSocket,
// PostgreSQL, OTLP, and SysAdmin guardrails in dev, staging, and prod.
func ValidateCloudTLS(cfg any, env Environment) error {
	if !env.IsValid() {
		return fmt.Errorf("%w: ENVIRONMENT %q must be one of local, dev, staging, prod", ErrInvalidValue, string(env))
	}
	if cfg == nil {
		return fmt.Errorf("%w: config must not be nil", ErrInvalidTarget)
	}

	rv := reflect.ValueOf(cfg)
	switch rv.Kind() {
	case reflect.Pointer:
		if rv.IsNil() {
			return fmt.Errorf("%w: config pointer must not be nil", ErrInvalidTarget)
		}
		if rv.Elem().Kind() != reflect.Struct {
			return fmt.Errorf("%w: config pointer %T must point to a struct", ErrInvalidTarget, cfg)
		}
		rv = rv.Elem()
	case reflect.Struct:
		// Copy into an addressable struct value so pointer-receiver
		// EnvironmentValidator implementations can be inspected uniformly.
		copyVal := reflect.New(rv.Type()).Elem()
		copyVal.Set(rv)
		rv = copyVal
	default:
		return fmt.Errorf("%w: config %T must be a struct or pointer to struct", ErrInvalidTarget, cfg)
	}

	var valErrs []error
	validateStructTree(rv, env, false, true, &valErrs)
	if len(valErrs) > 0 {
		return errors.Join(valErrs...)
	}
	return nil
}

func populateStruct(ctx context.Context, opts loadOptions, rv reflect.Value, prefix string, errs *[]error) {
	rt := rv.Type()
	for i := range rt.NumField() {
		if ctxErr := ctx.Err(); ctxErr != nil {
			*errs = append(*errs, ctxErr)
			return
		}

		sf := rt.Field(i)
		fv := rv.Field(i)

		// Skip unexported non-embedded fields; exported fields inside an
		// embedded struct remain settable and are visited recursively below.
		if !isTraversableField(sf) {
			continue
		}

		envTag, hasEnv := sf.Tag.Lookup(envTagName)
		if envTag == "-" {
			continue
		}

		fieldPrefix := prefix + sf.Tag.Get(envPrefixTagName)
		required := strings.EqualFold(strings.TrimSpace(sf.Tag.Get(requiredTagName)), "true")

		if !hasEnv || envTag == "" {
			if shouldRecurseStruct(fv.Type()) {
				populateStruct(ctx, opts, fv, fieldPrefix, errs)
				continue
			}
			if fv.Kind() == reflect.Pointer && shouldRecurseStruct(fv.Type().Elem()) {
				if fv.IsNil() {
					if required || structHasAnyEnv(opts, fv.Type().Elem(), fieldPrefix) {
						fv.Set(reflect.New(fv.Type().Elem()))
						populateStruct(ctx, opts, fv.Elem(), fieldPrefix, errs)
					}
				} else {
					populateStruct(ctx, opts, fv.Elem(), fieldPrefix, errs)
				}
				continue
			}
			continue
		}

		if !fv.CanSet() {
			continue
		}

		fullEnvName := fieldPrefix + envTag
		defaultVal, hasDefault := sf.Tag.Lookup(defaultTagName)
		sep := sf.Tag.Get(envSeparatorTagName)
		if sep == "" {
			sep = defaultSeparator
		}

		rawVal, found, fileErr := resolveEnvOrFile(ctx, opts, fullEnvName, defaultVal, hasDefault)
		if fileErr != nil {
			*errs = append(*errs, fileErr)
			continue
		}

		if required && (!found || strings.TrimSpace(rawVal) == "") {
			if strings.HasSuffix(fullEnvName, fileSuffix) {
				*errs = append(*errs, fmt.Errorf("%w: %s", ErrMissingRequired, fullEnvName))
			} else {
				*errs = append(*errs, fmt.Errorf("%w: %s (or %s%s)", ErrMissingRequired, fullEnvName, fullEnvName, fileSuffix))
			}
			continue
		}

		if !found {
			continue
		}

		if assignErr := assignFieldValue(fv, rawVal, fullEnvName, sep); assignErr != nil {
			*errs = append(*errs, assignErr)
		}
	}
}

func shouldRecurseStruct(t reflect.Type) bool {
	if t.Kind() != reflect.Struct {
		return false
	}
	if t == secretType {
		return false
	}
	if reflect.PointerTo(t).Implements(textUnmarshalerType) {
		return false
	}
	return true
}

func structHasAnyEnv(opts loadOptions, rt reflect.Type, prefix string) bool {
	for i := range rt.NumField() {
		sf := rt.Field(i)
		if !isTraversableField(sf) {
			continue
		}
		envTag, hasEnv := sf.Tag.Lookup(envTagName)
		if envTag == "-" {
			continue
		}
		fieldPrefix := prefix + sf.Tag.Get(envPrefixTagName)
		if !hasEnv || envTag == "" {
			if shouldRecurseStruct(sf.Type) && structHasAnyEnv(opts, sf.Type, fieldPrefix) {
				return true
			}
			if sf.Type.Kind() == reflect.Pointer && shouldRecurseStruct(sf.Type.Elem()) && structHasAnyEnv(opts, sf.Type.Elem(), fieldPrefix) {
				return true
			}
			continue
		}
		fullEnvName := fieldPrefix + envTag
		if v, ok := opts.lookupEnv(fullEnvName); ok && v != "" {
			return true
		}
		if !strings.HasSuffix(fullEnvName, fileSuffix) {
			if v, ok := opts.lookupEnv(fullEnvName + fileSuffix); ok && strings.TrimSpace(v) != "" {
				return true
			}
		}
	}
	return false
}

func resolveEnvOrFile(ctx context.Context, opts loadOptions, fullEnvName, defaultVal string, hasDefault bool) (string, bool, error) {
	// Precedence: paired *_FILE mount > direct env var > struct-tag default.
	if !strings.HasSuffix(fullEnvName, fileSuffix) {
		fileEnvName := fullEnvName + fileSuffix
		if filePath, ok := opts.lookupEnv(fileEnvName); ok && strings.TrimSpace(filePath) != "" {
			content, readErr := readSecretFile(ctx, fileEnvName, filePath, opts.maxSecretFileBytes)
			if readErr != nil {
				return "", false, readErr
			}
			return content, true, nil
		}
	}

	if v, ok := opts.lookupEnv(fullEnvName); ok && v != "" {
		return v, true, nil
	}

	if hasDefault && defaultVal != "" {
		return defaultVal, true, nil
	}

	return "", false, nil
}

func readSecretFile(ctx context.Context, envName, rawPath string, maxBytes int64) (content string, err error) {
	if ctxErr := ctx.Err(); ctxErr != nil {
		return "", fmt.Errorf("%w: %s: %w", ErrSecretFile, envName, ctxErr)
	}

	trimmedPath := strings.TrimSpace(rawPath)
	if trimmedPath == "" {
		return "", fmt.Errorf("%w: %s path is empty", ErrSecretFile, envName)
	}
	if strings.ContainsRune(trimmedPath, 0) {
		return "", fmt.Errorf("%w: %s path contains NUL byte", ErrSecretFile, envName)
	}

	cleanPath := filepath.Clean(trimmedPath)
	f, openErr := os.Open(cleanPath)
	if openErr != nil {
		return "", fmt.Errorf("%w: %s: %w", ErrSecretFile, envName, openErr)
	}
	defer func() {
		if closeErr := f.Close(); closeErr != nil && err == nil {
			err = fmt.Errorf("%w: %s: close: %w", ErrSecretFile, envName, closeErr)
		}
	}()

	info, statErr := f.Stat()
	if statErr != nil {
		return "", fmt.Errorf("%w: %s: %w", ErrSecretFile, envName, statErr)
	}
	if info.IsDir() {
		return "", fmt.Errorf("%w: %s points to a directory", ErrSecretFile, envName)
	}

	limited := io.LimitReader(f, maxBytes+1)
	data, readErr := io.ReadAll(limited)
	if readErr != nil {
		return "", fmt.Errorf("%w: %s: %w", ErrSecretFile, envName, readErr)
	}
	if int64(len(data)) > maxBytes {
		return "", fmt.Errorf("%w: %s exceeds maximum allowed size (%d bytes)", ErrSecretFile, envName, maxBytes)
	}

	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" {
		return "", fmt.Errorf("%w: %s is empty after trimming whitespace", ErrSecretFile, envName)
	}

	return trimmed, nil
}

func assignFieldValue(fv reflect.Value, rawVal, envName, sep string) error {
	if fv.Kind() == reflect.Pointer {
		elem := reflect.New(fv.Type().Elem())
		if err := assignFieldValue(elem.Elem(), rawVal, envName, sep); err != nil {
			return err
		}
		fv.Set(elem)
		return nil
	}

	if fv.Type() == secretType {
		fv.Set(reflect.ValueOf(NewSecret(rawVal)))
		return nil
	}

	if fv.CanAddr() {
		if unmarshaler, ok := fv.Addr().Interface().(encoding.TextUnmarshaler); ok {
			if err := unmarshaler.UnmarshalText([]byte(rawVal)); err != nil {
				return fmt.Errorf("%w: %s: %w", ErrInvalidValue, envName, err)
			}
			return nil
		}
	}

	if fv.Type() == durationType {
		d, err := time.ParseDuration(strings.TrimSpace(rawVal))
		if err != nil {
			return fmt.Errorf("%w: %s: invalid duration: %w", ErrInvalidValue, envName, err)
		}
		fv.SetInt(int64(d))
		return nil
	}

	switch fv.Kind() {
	case reflect.String:
		fv.SetString(rawVal)
		return nil

	case reflect.Bool:
		b, err := strconv.ParseBool(strings.TrimSpace(rawVal))
		if err != nil {
			return fmt.Errorf("%w: %s: invalid boolean: %w", ErrInvalidValue, envName, err)
		}
		fv.SetBool(b)
		return nil

	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		n, err := strconv.ParseInt(strings.TrimSpace(rawVal), 10, fv.Type().Bits())
		if err != nil {
			return fmt.Errorf("%w: %s: invalid integer: %w", ErrInvalidValue, envName, err)
		}
		fv.SetInt(n)
		return nil

	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		u, err := strconv.ParseUint(strings.TrimSpace(rawVal), 10, fv.Type().Bits())
		if err != nil {
			return fmt.Errorf("%w: %s: invalid unsigned integer: %w", ErrInvalidValue, envName, err)
		}
		fv.SetUint(u)
		return nil

	case reflect.Float32, reflect.Float64:
		f, err := strconv.ParseFloat(strings.TrimSpace(rawVal), fv.Type().Bits())
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return fmt.Errorf("%w: %s: invalid finite float", ErrInvalidValue, envName)
		}
		fv.SetFloat(f)
		return nil

	case reflect.Slice:
		if fv.Type().Elem().Kind() != reflect.String {
			return fmt.Errorf("%w: %s: unsupported slice element type %s", ErrInvalidTarget, envName, fv.Type().Elem())
		}
		parts := strings.Split(rawVal, sep)
		out := reflect.MakeSlice(fv.Type(), 0, len(parts))
		for _, part := range parts {
			item := strings.TrimSpace(part)
			if item == "" {
				continue
			}
			elemVal := reflect.New(fv.Type().Elem()).Elem()
			elemVal.SetString(item)
			out = reflect.Append(out, elemVal)
		}
		fv.Set(out)
		return nil

	default:
		return fmt.Errorf("%w: %s: unsupported field type %s", ErrInvalidTarget, envName, fv.Type())
	}
}

func detectEnvironment(opts loadOptions, rv reflect.Value) (Environment, error) {
	if env, found := findEnvironmentInStruct(rv); found {
		return env, nil
	}

	if opts.prefix != "" {
		if raw, ok := opts.lookupEnv(opts.prefix + "ENVIRONMENT"); ok && strings.TrimSpace(raw) != "" {
			return ParseEnvironment(raw)
		}
	}
	if raw, ok := opts.lookupEnv("ENVIRONMENT"); ok && strings.TrimSpace(raw) != "" {
		return ParseEnvironment(raw)
	}

	return EnvironmentLocal, nil
}

func findEnvironmentInStruct(rv reflect.Value) (Environment, bool) {
	rt := rv.Type()
	if rt == serviceInfoType {
		if info, ok := rv.Interface().(ServiceInfo); ok && info.Environment != "" {
			return info.Environment, true
		}
		return "", false
	}
	if rt == environmentType {
		if env, ok := rv.Interface().(Environment); ok && env != "" {
			return env, true
		}
		return "", false
	}
	if rv.Kind() != reflect.Struct {
		return "", false
	}

	for i := range rt.NumField() {
		sf := rt.Field(i)
		fv := rv.Field(i)
		if !isTraversableField(sf) {
			continue
		}
		if fv.Kind() == reflect.Pointer {
			if fv.IsNil() {
				continue
			}
			fv = fv.Elem()
		}
		if env, found := findEnvironmentInStruct(fv); found {
			return env, true
		}
	}
	return "", false
}

func validateStructTree(rv reflect.Value, env Environment, runBase, runEnv bool, errs *[]error) {
	rt := rv.Type()
	for i := range rt.NumField() {
		sf := rt.Field(i)
		fv := rv.Field(i)
		if !isTraversableField(sf) {
			continue
		}

		if shouldRecurseStruct(fv.Type()) {
			validateStructTree(fv, env, runBase, runEnv, errs)
			continue
		}
		if fv.Kind() == reflect.Pointer && !fv.IsNil() && shouldRecurseStruct(fv.Type().Elem()) {
			validateStructTree(fv.Elem(), env, runBase, runEnv, errs)
		}
	}

	if !rv.CanAddr() {
		return
	}
	ptr := rv.Addr().Interface()

	if runBase {
		if validator, ok := ptr.(Validator); ok && !isPromotedMethod(rt, "Validate") {
			if err := validator.Validate(); err != nil {
				*errs = append(*errs, err)
			}
		}
	}

	if runEnv {
		if envValidator, ok := ptr.(EnvironmentValidator); ok && !isPromotedMethod(rt, "ValidateForEnvironment") {
			if err := envValidator.ValidateForEnvironment(env); err != nil {
				*errs = append(*errs, err)
			}
		}
		// When ValidateCloudTLS is invoked standalone (runBase == false),
		// still enforce Azure PostgreSQL Flexible Server's io_uring ban.
		if !runBase {
			if pg, ok := ptr.(*PostgresConfig); ok {
				if err := pg.validatePostgresIO(); err != nil {
					*errs = append(*errs, err)
				}
			}
		}
	}
}

func isPromotedMethod(structType reflect.Type, methodName string) bool {
	if structType.Kind() != reflect.Struct {
		return false
	}

	hasAnonymousProvider := false
	for i := range structType.NumField() {
		sf := structType.Field(i)
		if !sf.Anonymous {
			continue
		}
		ft := sf.Type
		if ft.Kind() == reflect.Pointer {
			ft = ft.Elem()
		}
		if _, ok := reflect.PointerTo(ft).MethodByName(methodName); ok {
			hasAnonymousProvider = true
			break
		}
	}
	if !hasAnonymousProvider {
		return false
	}

	// A method declared directly on T (value receiver) has a real source file on
	// structType, whereas a method declared on *T (pointer receiver) has a real
	// source file on *structType. Only promoted methods have "<autogenerated>"
	// wrappers on every method set where they appear.
	if m, ok := structType.MethodByName(methodName); ok {
		if fn := runtime.FuncForPC(m.Func.Pointer()); fn != nil {
			file, _ := fn.FileLine(fn.Entry())
			if file != "<autogenerated>" {
				return false
			}
		}
	}
	if m, ok := reflect.PointerTo(structType).MethodByName(methodName); ok {
		if fn := runtime.FuncForPC(m.Func.Pointer()); fn != nil {
			file, _ := fn.FileLine(fn.Entry())
			if file != "<autogenerated>" {
				return false
			}
		}
	}
	return true
}

func isTraversableField(sf reflect.StructField) bool {
	return sf.IsExported() || (sf.Anonymous && sf.Type.Kind() == reflect.Struct)
}
