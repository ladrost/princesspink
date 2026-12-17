// SPDX-License-Identifier: BSD-3-Clause

package dataset_test

import (
	"fmt"
	"strings"

	"github.com/ladrost/princesspink/tools/refdata/internal/dataset"
)

func ExampleReadOnlyImmutableDSN() {
	dsn, err := dataset.ReadOnlyImmutableDSN("/etc/princesspink/refdata/desire_reference_curves.sqlite")
	if err != nil {
		fmt.Println("error:", err)
		return
	}
	fmt.Println(strings.HasSuffix(dsn, "?mode=ro&immutable=1"))
	// Output:
	// true
}
