// SPDX-License-Identifier: BSD-3-Clause

package domain

import "errors"

// ErrInvalidArgument indicates that a muscle-condition calculation input failed
// identity, calendar, health-profile, anthropometrics, training-state,
// obstetric, or upstream dependency validation.
var ErrInvalidArgument = errors.New("invalid muscle-condition argument")
