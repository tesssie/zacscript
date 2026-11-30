package main

import (
	"slices"
	"testing"
)

func TestValueArrayWrite(t *testing.T) {
	var array ValueArray
	if len(array.Values) != 0 {
		t.Fatal("a new value array must be empty")
	}

	want := []Value{NumberValue(1.25), NumberValue(-42), NumberValue(1.25)}
	for _, value := range want {
		array.Write(value)
	}

	if !slices.Equal(array.Values, want) {
		t.Fatalf("stored values = %v, want %v", array.Values, want)
	}
}
