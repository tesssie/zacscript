package main

const OpReturn byte = 0
const OpConstant byte = 1

type LineRun struct {
	Line  int
	Count int
}

type Chunk struct {
	Code      []byte
	Lines     []LineRun
	Constants ValueArray
}

func (c *Chunk) Write(b byte, line int) {
	c.Code = append(c.Code, b)
	last := len(c.Lines) - 1
	if last >= 0 && c.Lines[last].Line == line {
		c.Lines[last].Count++
	} else {
		c.Lines = append(c.Lines, LineRun{Line: line, Count: 1})
	}
}

// GetLine returns (0, false) when offset is outside the bytecode.
func (c *Chunk) GetLine(offset int) (int, bool) {
	if offset < 0 || offset >= len(c.Code) {
		return 0, false
	}
	end := 0
	for _, run := range c.Lines {
		end += run.Count
		if offset < end {
			return run.Line, true
		}
	}
	return 0, false
}

func (c *Chunk) AddConstant(value Value) int {
	c.Constants.Write(value)
	return len(c.Constants.Values) - 1
}
