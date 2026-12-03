package main

import (
	"strconv"
	"testing"
)

func TestTableProbingAndGrowth(t *testing.T) {
	var table Table
	// Force a collision in the final bucket so probing wraps to index zero.
	first := &ObjString{text: "first", hash: 7}
	second := &ObjString{text: "second", hash: 7}
	third := &ObjString{text: "third", hash: 7}
	if _, ok := table.Get(first); ok || table.Delete(first) {
		t.Fatal("zero-value table contains a key")
	}
	if !table.Set(first, NumberValue(1)) || !table.Set(second, NumberValue(2)) {
		t.Fatal("insertion did not report new keys")
	}
	if !table.Delete(first) || table.Delete(first) {
		t.Fatal("deletion did not report whether the key existed")
	}
	if table.Set(second, NumberValue(3)) {
		t.Fatal("update inserted a duplicate before finding the existing key")
	}
	if got, ok := table.Get(second); !ok || got != NumberValue(3) {
		t.Fatalf("lookup across tombstone = %v, %v", got, ok)
	}
	if !table.Set(third, NumberValue(4)) || table.entries[7].key != third || table.count != 2 {
		t.Fatal("insertion did not reuse the tombstone")
	}
	table.Delete(third)
	for i := 0; i < 64; i++ {
		text := strconv.Itoa(i)
		table.Set(&ObjString{text: text, hash: hashString(text)}, NumberValue(float64(i)))
	}
	if len(table.entries) <= 8 || table.count != 65 {
		t.Fatalf("after growth: capacity %d, used slots %d", len(table.entries), table.count)
	}
	var copy Table
	copy.AddAll(&table)
	for i := 0; i < 64; i++ {
		text := strconv.Itoa(i)
		if got, ok := copy.Get(&ObjString{text: text, hash: hashString(text)}); !ok || got != NumberValue(float64(i)) {
			t.Fatalf("copied lookup %q = %v, %v", text, got, ok)
		}
	}
	if got, ok := copy.Get(second); !ok || got != NumberValue(3) {
		t.Fatalf("rehash lost a colliding key: %v, %v", got, ok)
	}
	if _, ok := copy.Get(third); ok {
		t.Fatal("copy resurrected a deleted key")
	}
}

func TestVMInternsStrings(t *testing.T) {
	var vm VM
	if vm.Interpret(`"1" + "2"`) != InterpretOK {
		t.Fatal("concatenation failed")
	}
	joined := vm.strings.lookup(ObjString{text: "12", hash: hashString("12")})
	if joined == nil {
		t.Fatal("concatenation result was not interned")
	}
	object := joined.key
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
