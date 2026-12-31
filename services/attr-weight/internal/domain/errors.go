// SPDX-License-Identifier: BSD-3-Clause

package domain

import "errors"

// ErrInvalidArgument indicates that a weight calculation input failed
// identity, calendar, anthropometric, obstetric, provenance, or dependency
// validation.
var ErrInvalidArgument = errors.New("invalid weight argument")
