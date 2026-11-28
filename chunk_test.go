package main

import (
	"bytes"
	"slices"
	"testing"
)

func TestChunkWrite(t *testing.T) {
	var chunk Chunk
	if len(chunk.Code) != 0 || len(chunk.Lines) != 0 {
		t.Fatal("a new chunk must be empty")
	}

	// Raw bytes, not just opcodes: later instructions will have operand bytes.
	// Repeat enough writes to grow both slices, without assuming a growth policy.
	want := bytes.Repeat([]byte{17, 203, 0}, 400)
	wantLines := slices.Repeat([]int{7, 7, 19}, 400)
	for i, b := range want {
		chunk.Write(b, wantLines[i])
	}

	if !bytes.Equal(chunk.Code, want) {
		t.Fatalf("stored bytes = %v, want %v", chunk.Code, want)
	}
	if !slices.Equal(chunk.Lines, wantLines) {
		t.Fatalf("stored lines = %v, want %v", chunk.Lines, wantLines)
	}
}

func TestChunkAddConstant(t *testing.T) {
	var chunk Chunk
	if len(chunk.Constants.Values) != 0 {
		t.Fatal("a new chunk must have no constants")
	}

	want := []Value{1.25, -42, 1.25}
	for i, value := range want {
		chunk.Write(OpReturn, 100+i)
		index := chunk.AddConstant(value)
		if index != i {
			t.Fatalf("constant index = %d, want %d", index, i)
		}
		if got := chunk.Constants.Values[index]; got != value {
			t.Fatalf("constant at index %d = %v, want %v", index, got, value)
		}
	}

	if !slices.Equal(chunk.Constants.Values, want) {
		t.Fatalf("stored constants = %v, want %v", chunk.Constants.Values, want)
	}
	wantCode := []byte{OpReturn, OpReturn, OpReturn}
	if !bytes.Equal(chunk.Code, wantCode) {
		t.Fatalf("stored bytes = %v, want %v", chunk.Code, wantCode)
	}
	wantLines := []int{100, 101, 102}
	if !slices.Equal(chunk.Lines, wantLines) {
		t.Fatalf("stored lines = %v, want %v", chunk.Lines, wantLines)
	}
}
