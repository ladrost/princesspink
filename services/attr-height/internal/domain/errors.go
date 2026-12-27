// SPDX-License-Identifier: BSD-3-Clause

package domain

import "errors"

// ErrInvalidArgument indicates that a height calculation input failed
// identity, calendar, anthropometric, polygenic, or dependency validation.
var ErrInvalidArgument = errors.New("invalid height argument")
