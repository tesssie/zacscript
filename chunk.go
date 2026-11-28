package main

const OpReturn byte = 0
const OpConstant byte = 1

type Chunk struct {
	Code      []byte
	Lines     []int
	Constants ValueArray
}

func (c *Chunk) Write(b byte, line int) {
	c.Code = append(c.Code, b)
	c.Lines = append(c.Lines, line)
}

func (c *Chunk) AddConstant(value Value) int {
	c.Constants.Write(value)
	return len(c.Constants.Values) - 1
}
