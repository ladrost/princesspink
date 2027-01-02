// SPDX-License-Identifier: BSD-3-Clause

package domain

import "errors"

// ErrInvalidArgument indicates that a waking-heart-rate calculation input
// failed identity, calendar, health-profile, training-state, obstetric, or
// upstream dependency validation.
var ErrInvalidArgument = errors.New("invalid waking-heart-rate argument")
