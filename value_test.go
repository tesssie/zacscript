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

	want := []Value{1.25, -42, 1.25}
	for _, value := range want {
		array.Write(value)
	}

	if !slices.Equal(array.Values, want) {
		t.Fatalf("stored values = %v, want %v", array.Values, want)
	}
}
