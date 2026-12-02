// SPDX-License-Identifier: BSD-3-Clause

package logging

import "errors"

var (
	// ErrInvalidConfig indicates that logger configuration or constructor
	// options failed validation (for example, missing SERVICE_NAME, invalid
	// ENVIRONMENT, invalid LOG_LEVEL, or a nil writer/LevelVar option).
	ErrInvalidConfig = errors.New("invalid logging configuration")

	// ErrInvalidFormat indicates that LOG_FORMAT is neither "json" nor "text".
	ErrInvalidFormat = errors.New("invalid log format")

	// ErrCloudTextFormatForbidden indicates that LOG_FORMAT=text was requested
	// in a cloud environment (dev, staging, or prod), where JSON structured
	// logging to stdout is mandatory (ADR-0003).
	ErrCloudTextFormatForbidden = errors.New("text log format is forbidden in cloud environments")

	// ErrNilHandler indicates that a nil [slog.Handler] was supplied to
	// [NewContextHandler] or invoked on a zero-value [ContextHandler].
	ErrNilHandler = errors.New("nil slog handler")
)
