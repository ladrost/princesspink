// SPDX-License-Identifier: BSD-3-Clause

package domain

import "errors"

// ErrInvalidArgument indicates that a heart-health calculation input failed
// identity, calendar, health-profile, training-state, obstetric, or upstream
// dependency validation.
var ErrInvalidArgument = errors.New("invalid heart-health argument")
