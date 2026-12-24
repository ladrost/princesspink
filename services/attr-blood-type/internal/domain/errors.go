// SPDX-License-Identifier: BSD-3-Clause

package domain

import "errors"

// ErrInvalidArgument indicates that a blood-type calculation input failed
// identity, Mendelian consistency, temporal, or domain validation.
var ErrInvalidArgument = errors.New("invalid blood type argument")
