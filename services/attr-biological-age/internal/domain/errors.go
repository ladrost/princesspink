// SPDX-License-Identifier: BSD-3-Clause

package domain

import "errors"

// ErrInvalidArgument indicates that a biological age calculation input failed
// calendar, lifecycle, or domain validation.
var ErrInvalidArgument = errors.New("invalid biological age argument")
