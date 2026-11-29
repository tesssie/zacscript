package main

import (
	"fmt"
	"os"
)

func main() {
	var chunk Chunk
	if err := chunk.WriteConstant(1.2, 123); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	chunk.Write(OpReturn, 123)
	DisassembleChunk(&chunk, "test chunk")
}
