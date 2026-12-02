// SPDX-License-Identifier: BSD-3-Clause

package uuid_test

import (
	"sync"
	"testing"

	"github.com/ladrost/princesspink/libs/uuid"
)

func TestDeterministicReproducible(t *testing.T) {
	tests := []struct {
		name  string
		seedA string
		seedB string
		same  bool
	}{
		{name: "identical seed produces identical uuid", seedA: "group-1:tick-42:conception", seedB: "group-1:tick-42:conception", same: true},
		{name: "empty seed is valid and reproducible", seedA: "", seedB: "", same: true},
		{name: "distinct seeds produce distinct uuids", seedA: "founder-alice", seedB: "founder-bob", same: false},
		{name: "prefix ambiguity avoided", seedA: "ab:c", seedB: "a:bc", same: false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			a := uuid.Deterministic(tc.seedA)
			b := uuid.Deterministic(tc.seedB)

			if a.IsNil() || !a.IsV7() {
				t.Fatalf("Deterministic(%q) = %s, want valid non-nil UUIDv7", tc.seedA, a)
			}
			if b.IsNil() || !b.IsV7() {
				t.Fatalf("Deterministic(%q) = %s, want valid non-nil UUIDv7", tc.seedB, b)
			}
			if tc.same && a != b {
				t.Fatalf("expected identical UUIDs for same seed: %s != %s", a, b)
			}
			if !tc.same && a == b {
				t.Fatalf("expected distinct UUIDs for different seeds: %s == %s", a, b)
			}
		})
	}
}

func TestDeterministicGeneratorMonotonicAndReproducible(t *testing.T) {
	const count = 5000

	g1 := uuid.NewDeterministicGenerator("cohort-seed-2026")
	g2 := uuid.NewDeterministicGenerator("cohort-seed-2026")
	other := uuid.NewDeterministicGenerator("cohort-seed-2027")

	var prev uuid.UUID
	for i := range count {
		id1 := g1.Next()
		id2 := g2.Next()
		idOther := other.Next()

		if !id1.IsV7() || id1.IsNil() {
			t.Fatalf("step %d: expected non-nil UUIDv7, got %s", i, id1)
		}
		if id1 != id2 {
			t.Fatalf("step %d: generators with identical seed diverged: %s != %s", i, id1, id2)
		}
		if id1 == idOther {
			t.Fatalf("step %d: generators with distinct seeds collided: %s", i, id1)
		}
		if i > 0 {
			if prev.Compare(id1) >= 0 {
				t.Fatalf("step %d: byte order not strictly monotonic: prev=%s curr=%s", i, prev, id1)
			}
			if prev.String() >= id1.String() {
				t.Fatalf("step %d: string order not strictly monotonic: prev=%s curr=%s", i, prev, id1)
			}
		}
		prev = id1
	}
}

func TestDeterministicGeneratorConcurrentSafe(t *testing.T) {
	const (
		goroutines = 8
		perWorker  = 200
	)

	gen := uuid.NewDeterministicGenerator("concurrent-sim")
	batches := make([][]uuid.UUID, goroutines)

	var wg sync.WaitGroup
	wg.Add(goroutines)
	for g := range goroutines {
		go func(idx int) {
			defer wg.Done()
			local := make([]uuid.UUID, perWorker)
			for i := range perWorker {
				local[i] = gen.Next()
			}
			batches[idx] = local
		}(g)
	}
	wg.Wait()

	seen := make(map[uuid.UUID]struct{}, goroutines*perWorker)
	for _, batch := range batches {
		for _, id := range batch {
			if !id.IsV7() {
				t.Fatalf("expected valid UUIDv7, got %s", id)
			}
			if _, dup := seen[id]; dup {
				t.Fatalf("duplicate deterministic UUID under concurrency: %s", id)
			}
			seen[id] = struct{}{}
		}
	}
}
