// SPDX-License-Identifier: BSD-3-Clause

package uuid_test

import (
	"encoding/json"
	"errors"
	"fmt"

	"github.com/ladrost/princesspink/libs/uuid"
)

func ExampleParseNonNil() {
	id, err := uuid.ParseNonNil("0193A8B2-C4D5-7E6F-8A9B-0C1D2E3F4A5B")
	if err != nil {
		panic(err)
	}
	fmt.Println(id.String())

	_, nilErr := uuid.ParseNonNil("00000000-0000-0000-0000-000000000000")
	fmt.Println(errors.Is(nilErr, uuid.ErrNilUUID))

	_, badErr := uuid.ParseNonNil("not-a-uuid")
	fmt.Println(errors.Is(badErr, uuid.ErrInvalidUUID))
	// Output:
	// 0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5b
	// true
	// true
}

func ExampleCharacterID() {
	charID := uuid.MustParseCharacterID("0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5b")

	encoded, err := json.Marshal(charID)
	if err != nil {
		panic(err)
	}

	var decoded uuid.CharacterID
	if err = json.Unmarshal(encoded, &decoded); err != nil {
		panic(err)
	}

	fmt.Println(string(encoded))
	fmt.Println(decoded == charID)
	// Output:
	// "0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5b"
	// true
}

func ExampleEggReserveFilename() {
	charID := uuid.MustParseCharacterID("0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5b")

	name, err := uuid.EggReserveFilename(charID)
	if err != nil {
		panic(err)
	}
	fmt.Println(name)

	_, traversalErr := uuid.EggReserveFilename("../../etc/passwd")
	fmt.Println(errors.Is(traversalErr, uuid.ErrInvalidUUID))
	// Output:
	// egg_reserve_0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5b.sqlite
	// true
}

func ExampleEjaculationFilename() {
	eventID := uuid.MustParseNonNil("0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5b")

	name, err := uuid.EjaculationFilename(eventID)
	if err != nil {
		panic(err)
	}
	fmt.Println(name)

	_, nilErr := uuid.EjaculationFilename(uuid.Nil)
	fmt.Println(errors.Is(nilErr, uuid.ErrNilUUID))
	// Output:
	// ejaculation_0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5b.sqlite
	// true
}

func ExampleDeterministic() {
	first := uuid.Deterministic("cohort-1:founder-alice")
	second := uuid.Deterministic("cohort-1:founder-alice")

	fmt.Println(first == second, first.IsV7(), first.Version())
	// Output:
	// true true 7
}

func ExampleNewDeterministicGenerator() {
	genA := uuid.NewDeterministicGenerator("simulation-run-42")
	genB := uuid.NewDeterministicGenerator("simulation-run-42")

	a1, a2 := genA.Next(), genA.Next()
	b1, b2 := genB.Next(), genB.Next()

	fmt.Println(a1 == b1, a2 == b2, a1.Compare(a2) < 0)
	// Output:
	// true true true
}

func ExampleNullUUID() {
	var founderMother uuid.NullUUID
	rawNull, err := json.Marshal(founderMother)
	if err != nil {
		panic(err)
	}

	childID, err := uuid.NullUUIDFrom(uuid.MustParseNonNil("0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5b"))
	if err != nil {
		panic(err)
	}
	rawValid, err := json.Marshal(childID)
	if err != nil {
		panic(err)
	}

	fmt.Println(string(rawNull))
	fmt.Println(string(rawValid))
	// Output:
	// null
	// "0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5b"
}
