package main

import (
	"math"
	"math/rand"
	"strconv"
	"testing"
)

func TestTableProbingAndGrowth(t *testing.T) {
	var table Table
	// Force a collision in the final bucket so probing wraps to index zero.
	first := &ObjString{text: "first", hash: 7}
	second := &ObjString{text: "second", hash: 7}
	third := &ObjString{text: "third", hash: 7}
	if _, ok := table.Get(internedStringValue(first)); ok || table.Delete(internedStringValue(first)) {
		t.Fatal("zero-value table contains a key")
	}
	if !table.set(internedStringValue(first), NumberValue(1), first.hash) || !table.set(internedStringValue(second), NumberValue(2), second.hash) {
		t.Fatal("insertion did not report new keys")
	}
	if !table.Delete(internedStringValue(first)) || table.Delete(internedStringValue(first)) {
		t.Fatal("deletion did not report whether the key existed")
	}
	if table.set(internedStringValue(second), NumberValue(3), second.hash) {
		t.Fatal("update inserted a duplicate before finding the existing key")
	}
	if got, ok := table.Get(internedStringValue(second)); !ok || got != NumberValue(3) {
		t.Fatalf("lookup across tombstone = %v, %v", got, ok)
	}
	if !table.set(internedStringValue(third), NumberValue(4), third.hash) || table.entries[7].key.object != third || table.count != 2 {
		t.Fatal("insertion did not reuse the tombstone")
	}
	table.Delete(internedStringValue(third))
	for i := 0; i < 64; i++ {
		text := strconv.Itoa(i)
		table.Set(StringValue(text), NumberValue(float64(i)))
	}
	if len(table.entries) <= 8 || table.count != 65 {
		t.Fatalf("after growth: capacity %d, used slots %d", len(table.entries), table.count)
	}
	var copy Table
	copy.AddAll(&table)
	for i := 0; i < 64; i++ {
		text := strconv.Itoa(i)
		if got, ok := copy.Get(StringValue(text)); !ok || got != NumberValue(float64(i)) {
			t.Fatalf("copied lookup %q = %v, %v", text, got, ok)
		}
	}
	if got, ok := copy.Get(internedStringValue(second)); !ok || got != NumberValue(3) {
		t.Fatalf("rehash lost a colliding key: %v, %v", got, ok)
	}
	if _, ok := copy.Get(internedStringValue(third)); ok {
		t.Fatal("copy resurrected a deleted key")
	}
}

func TestVMInternsStrings(t *testing.T) {
	var vm VM
	if vm.Interpret(`"1" + "2"`) != InterpretOK {
		t.Fatal("concatenation failed")
	}
	key := StringValue("12")
	joined := vm.strings.lookup(key, hashKey(key))
	if joined == nil {
		t.Fatal("concatenation result was not interned")
	}
	object := joined.key.object
	if vm.Interpret(`"12"`) != InterpretOK || vm.Chunk.Constants.Values[0].object != object {
		t.Fatal("literal did not reuse the concatenation result")
	}

	var chunk Chunk
	for _, text := range []string{"", ""} {
		if err := chunk.WriteConstant(StringValue(text), 1); err != nil {
			t.Fatal(err)
		}
	}
	chunk.Write(OpEqual, 1)
	// Falling off the end leaves the equality result on the stack.
	if vm.InterpretChunk(&chunk) != InterpretRuntimeError || vm.StackTop != 1 || vm.Stack[0] != BoolValue(true) {
		t.Fatal("separately constructed string constants did not compare equal")
	}
}

// Compare mixed operations against Go's map, including a workload in which
// all keys share the same hash and the table must compare their text.
func TestTableMatchesGoMap(t *testing.T) {
	for _, workload := range []string{"normal hashes", "forced collisions"} {
		t.Run(workload, func(t *testing.T) {
			rng := rand.New(rand.NewSource(20))
			keys := make([]ObjString, 1000)
			for i := range keys {
				text := strconv.Itoa(i)
				if i == 0 {
					text = ""
				}
				hash := hashString(text)
				if workload == "forced collisions" {
					hash = 7
				}
				keys[i] = ObjString{text: text, hash: hash}
			}

			var table Table
			reference := make(map[string]Value)
			for step := 0; step < 50000; step++ {
				key := keys[rng.Intn(len(keys))]
				want, exists := reference[key.text]
				switch rng.Intn(3) {
				case 0:
					value := NumberValue(float64(step))
					if inserted, err := table.Set(internedStringValue(&key), value); err != nil || inserted != !exists {
						t.Fatalf("step %d: Set(%q) reported new key = %v, want %v", step, key.text, inserted, !exists)
					}
					reference[key.text] = value
				case 1:
					if deleted := table.Delete(internedStringValue(&key)); deleted != exists {
						t.Fatalf("step %d: Delete(%q) = %v, want %v", step, key.text, deleted, exists)
					}
					delete(reference, key.text)
				case 2:
					if got, ok := table.Get(internedStringValue(&key)); got != want || ok != exists {
						t.Fatalf("step %d: Get(%q) = (%v, %v), want (%v, %v)", step, key.text, got, ok, want, exists)
					}
				}
			}

			for i := range keys {
				key := &keys[i]
				want, exists := reference[key.text]
				if got, ok := table.Get(internedStringValue(key)); got != want || ok != exists {
					t.Fatalf("final Get(%q) = (%v, %v), want (%v, %v)", key.text, got, ok, want, exists)
				}
			}
		})
	}
}

func TestTablePrimitiveKeys(t *testing.T) {
	var table Table
	keys := []Value{
		Value{}, BoolValue(false), BoolValue(true), NumberValue(0), NumberValue(1),
		NumberValue(42), StringValue("42"), StringValue(""), NumberValue(math.Inf(1)),
		NumberValue(math.Inf(-1)), NumberValue(-1.25),
	}
	for index, key := range keys {
		if added, err := table.Set(key, NumberValue(float64(index))); err != nil || !added {
			t.Fatalf("key %d: Set = %v, %v", index, added, err)
		}
	}
	var copied Table
	copied.AddAll(&table)
	for index, key := range keys {
		if got, ok := copied.Get(key); !ok || got != NumberValue(float64(index)) {
			t.Fatalf("key %d: copied Get = %v, %v", index, got, ok)
		}
	}
	negativeZero := NumberValue(math.Copysign(0, -1))
	if added, err := table.Set(negativeZero, BoolValue(true)); err != nil || added {
		t.Fatalf("updating zero with negative zero = %v, %v", added, err)
	}
	if got, ok := table.Get(NumberValue(0)); !ok || got != BoolValue(true) {
		t.Fatal("positive zero did not find value written under negative zero")
	}
	if !table.Delete(Value{}) {
		t.Fatal("could not delete nil key")
	}
	if _, ok := table.Get(Value{}); ok {
		t.Fatal("deleted nil key is still present")
	}
	if got, ok := table.Get(StringValue("42")); !ok || got != NumberValue(6) {
		t.Fatal("lookup using equal text did not find its existing key")
	}
	nan := NumberValue(math.NaN())
	count := table.count
	if added, err := table.Set(nan, Value{}); added || err != errNaNKey || table.count != count {
		t.Fatalf("invalid NaN insertion: added=%v, error=%v", added, err)
	}
	if _, ok := table.Get(nan); ok || table.Delete(nan) {
		t.Fatal("NaN unexpectedly matched a key")
	}
}
