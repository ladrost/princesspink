// SPDX-License-Identifier: BSD-3-Clause

package repository

import "embed"

//go:embed migrations/*.sql
var migrationFS embed.FS
