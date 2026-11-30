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
	var wantEntries []LineEntry
	for base := 0; base < len(want); base += 3 {
		wantEntries = append(wantEntries,
			LineEntry{Offset: base, Line: 7},
			LineEntry{Offset: base + 2, Line: 19})
	}
	if !slices.Equal(chunk.Lines, wantEntries) {
		t.Fatalf("stored entries = %v, want %v", chunk.Lines, wantEntries)
	}
	for offset, wantLine := range wantLines {
		if line, ok := chunk.GetLine(offset); !ok || line != wantLine {
			t.Fatalf("GetLine(%d) = (%d, %t), want (%d, true)", offset, line, ok, wantLine)
		}
	}
}

func TestChunkLineRanges(t *testing.T) {
	var chunk Chunk
	for _, offset := range []int{-1, 0, 1} {
		if line, ok := chunk.GetLine(offset); ok || line != 0 {
			t.Fatalf("empty GetLine(%d) = (%d, %t), want (0, false)", offset, line, ok)
		}
	}

	wantLines := []int{7, 7, 7, 19, 7, 7, 0}
	for _, line := range wantLines {
		chunk.Write(OpReturn, line)
	}
	wantEntries := []LineEntry{
		{Offset: 0, Line: 7},
		{Offset: 3, Line: 19},
		{Offset: 4, Line: 7},
		{Offset: 6, Line: 0},
	}
	if !slices.Equal(chunk.Lines, wantEntries) {
		t.Fatalf("stored entries = %v, want %v", chunk.Lines, wantEntries)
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

	want := []Value{NumberValue(1.25), NumberValue(-42), NumberValue(1.25)}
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
	wantEntries := []LineEntry{{Offset: 0, Line: 100}, {Offset: 1, Line: 101}, {Offset: 2, Line: 102}}
	if !slices.Equal(chunk.Lines, wantEntries) {
		t.Fatalf("stored entries = %v, want %v", chunk.Lines, wantEntries)
	}
}

func TestChunkWriteConstant(t *testing.T) {
	for _, test := range []struct {
		name  string
		index int
		code  []byte
	}{
		{"first", 0, []byte{OpConstant, 0}},
		{"last short", 255, []byte{OpConstant, 255}},
		{"first long", 256, []byte{OpConstantLong, 0, 1, 0}},
		{"all operand bytes", 0x010203, []byte{OpConstantLong, 1, 2, 3}},
	} {
		t.Run(test.name, func(t *testing.T) {
			var chunk Chunk
			chunk.Constants.Values = make([]Value, test.index)
			if test.index > 0 {
				chunk.Constants.Values[test.index-1] = NumberValue(9.75)
			}
			chunk.Write(OpReturn, 7)
			if err := chunk.WriteConstant(NumberValue(-42.5), 19); err != nil {
				t.Fatal(err)
			}
			chunk.Write(OpReturn, 19)

			wantCode := append([]byte{OpReturn}, test.code...)
			wantCode = append(wantCode, OpReturn)
			if !bytes.Equal(chunk.Code, wantCode) {
				t.Fatalf("stored bytes = %v, want %v", chunk.Code, wantCode)
			}
			if len(chunk.Constants.Values) != test.index+1 || chunk.Constants.Values[test.index] != NumberValue(-42.5) {
				t.Fatalf("constant not appended at index %d", test.index)
			}
			if test.index > 0 && chunk.Constants.Values[test.index-1] != NumberValue(9.75) {
				t.Fatal("an existing constant was overwritten")
			}
			for offset := range chunk.Code {
				wantLine := 19
				if offset == 0 {
					wantLine = 7
				}
				if line, ok := chunk.GetLine(offset); !ok || line != wantLine {
					t.Fatalf("GetLine(%d) = (%d, %t), want (%d, true)", offset, line, ok, wantLine)
				}
			}
		})
	}
}
