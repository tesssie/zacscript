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
	wantRuns := slices.Repeat([]LineRun{{Line: 7, Count: 2}, {Line: 19, Count: 1}}, 400)
	if !slices.Equal(chunk.Lines, wantRuns) {
		t.Fatalf("stored runs = %v, want %v", chunk.Lines, wantRuns)
	}
	for offset, wantLine := range wantLines {
		if line, ok := chunk.GetLine(offset); !ok || line != wantLine {
			t.Fatalf("GetLine(%d) = (%d, %t), want (%d, true)", offset, line, ok, wantLine)
		}
	}
}

func TestChunkLineRuns(t *testing.T) {
	var chunk Chunk
	if line, ok := chunk.GetLine(0); ok || line != 0 {
		t.Fatalf("empty GetLine(0) = (%d, %t), want (0, false)", line, ok)
	}

	wantLines := []int{7, 7, 7, 19, 7, 7, 0}
	for _, line := range wantLines {
		chunk.Write(OpReturn, line)
	}
	wantRuns := []LineRun{
		{Line: 7, Count: 3},
		{Line: 19, Count: 1},
		{Line: 7, Count: 2},
		{Line: 0, Count: 1},
	}
	if !slices.Equal(chunk.Lines, wantRuns) {
		t.Fatalf("stored runs = %v, want %v", chunk.Lines, wantRuns)
	}
	for offset, wantLine := range wantLines {
		if line, ok := chunk.GetLine(offset); !ok || line != wantLine {
			t.Fatalf("GetLine(%d) = (%d, %t), want (%d, true)", offset, line, ok, wantLine)
		}
	}
	for _, offset := range []int{-1, len(wantLines), len(wantLines) + 1} {
		if line, ok := chunk.GetLine(offset); ok || line != 0 {
			t.Fatalf("GetLine(%d) = (%d, %t), want (0, false)", offset, line, ok)
		}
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
	wantRuns := []LineRun{{Line: 100, Count: 1}, {Line: 101, Count: 1}, {Line: 102, Count: 1}}
	if !slices.Equal(chunk.Lines, wantRuns) {
		t.Fatalf("stored runs = %v, want %v", chunk.Lines, wantRuns)
	}
}
