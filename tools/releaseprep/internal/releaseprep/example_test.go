// SPDX-License-Identifier: BSD-3-Clause

package releaseprep_test

import (
	"fmt"

	"github.com/ladrost/princesspink/tools/releaseprep/internal/releaseprep"
)

func ExampleSemVer_Bump() {
	v, err := releaseprep.ParseSemVer("0.1.4")
	if err != nil {
		fmt.Println("error:", err)
		return
	}
	bump, err := releaseprep.ParseBumpLevel("minor")
	if err != nil {
		fmt.Println("error:", err)
		return
	}
	fmt.Println(v.Bump(releaseprep.BumpPatch).Tag())
	fmt.Println(v.Bump(bump).Tag())
	fmt.Println(v.Bump(releaseprep.BumpMajor).Tag())
	// Output:
	// v0.1.5
	// v0.2.0
	// v1.0.0
}

func ExampleParseGoVersion() {
	v1, err := releaseprep.ParseGoVersion("1.28")
	if err != nil {
		fmt.Println("error:", err)
		return
	}
	v2, err := releaseprep.ParseGoVersion("go1.27.5")
	if err != nil {
		fmt.Println("error:", err)
		return
	}
	fmt.Println(v1.String(), v2.String(), v1.Compare(v2) > 0)
	// Output:
	// 1.28.0 1.27.5 true
}
