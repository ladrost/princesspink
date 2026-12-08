// SPDX-License-Identifier: BSD-3-Clause

package repository

import "embed"

// migrationFS embeds all forward-only PostgreSQL 19+ SQL migrations under
// migrations/ so the static CGO_ENABLED=0 binary runs `user-admin migrate`
// without external file mounts (ADR-0017, ADR-0023).
//
//go:embed migrations/*.sql
var migrationFS embed.FS
