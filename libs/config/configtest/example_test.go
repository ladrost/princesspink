// SPDX-License-Identifier: BSD-3-Clause

package configtest_test

import (
	"fmt"
	"os"

	"github.com/ladrost/princesspink/libs/config"
	"github.com/ladrost/princesspink/libs/config/configtest"
)

func ExampleGeneratePKI() {
	dir, err := os.MkdirTemp("", "princesspink-configtest-*")
	if err != nil {
		panic(err)
	}
	defer func() {
		if rmErr := os.RemoveAll(dir); rmErr != nil {
			panic(rmErr)
		}
	}()

	pki, err := configtest.GeneratePKI(dir, "frontend-gateway")
	if err != nil {
		panic(err)
	}

	pool, err := config.LoadCertPool(pki.CACertFile)
	if err != nil {
		panic(err)
	}
	pair, err := config.LoadKeyPair(pki.ServerCertFile, pki.ServerKeyFile)
	if err != nil {
		panic(err)
	}

	fmt.Printf("ca_loaded=%v server_certs=%d\n", pool != nil, len(pair.Certificate))
	// Output:
	// ca_loaded=true server_certs=1
}
