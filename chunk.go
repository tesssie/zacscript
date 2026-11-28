package main

import "sort"

const OpReturn byte = 0
const OpConstant byte = 1

type LineEntry struct {
	Offset int
	Line   int
}

type Chunk struct {
	Code      []byte
	Lines     []LineEntry
	Constants ValueArray
}

func (c *Chunk) Write(b byte, line int) {
	last := len(c.Lines) - 1
	if last < 0 || c.Lines[last].Line != line {
		c.Lines = append(c.Lines, LineEntry{Offset: len(c.Code), Line: line})
	}
	c.Code = append(c.Code, b)
}

// GetLine returns (0, false) when offset is outside the bytecode.
func (c *Chunk) GetLine(offset int) (int, bool) {
	if offset < 0 || offset >= len(c.Code) {
		return 0, false
	}
	// Find the first range starting after offset, then take its predecessor.
	index := sort.Search(len(c.Lines), func(i int) bool {
		return c.Lines[i].Offset > offset
	}) - 1
	if index < 0 {
		return 0, false
	}
	return c.Lines[index].Line, true
}

func (c *Chunk) AddConstant(value Value) int {
	c.Constants.Write(value)
	return len(c.Constants.Values) - 1
}
