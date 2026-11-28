package main

import "fmt"

func ExampleDisassembleChunk() {
	var chunk Chunk
	chunk.AddConstant(9.75)
	constant := chunk.AddConstant(1.2)
	chunk.Write(OpReturn, 7)
	chunk.Write(255, 7) // An unknown opcode should be visible, not silently skipped.
	chunk.Write(OpConstant, 21)
	chunk.Write(byte(constant), 21)
	chunk.Write(OpReturn, 34)

	DisassembleChunk(&chunk, "example")
	// Output:
	// == example ==
	// 0000    7 OP_RETURN
	// 0001    | Unknown opcode 255
	// 0002   21 OP_CONSTANT         1 '1.2'
	// 0004   34 OP_RETURN
}

func ExampleDisassembleChunk_empty() {
	var chunk Chunk
	DisassembleChunk(&chunk, "empty")
	// Output:
	// == empty ==
}

func ExampleDisassembleInstruction() {
	var chunk Chunk
	chunk.Write(255, 12)
	chunk.Write(OpReturn, 30)

	next := DisassembleInstruction(&chunk, 1)
	fmt.Printf("Next offset: %d\n", next)
	// Output:
	// 0001   30 OP_RETURN
	// Next offset: 2
}

func ExampleDisassembleInstruction_constant() {
	var chunk Chunk
	chunk.AddConstant(9.75)
	chunk.AddConstant(1.2)
	constant := chunk.AddConstant(-42.5)
	chunk.Write(OpReturn, 11)
	chunk.Write(OpConstant, 11)
	// Distinct operand metadata checks comparison with the previous byte,
	// not the previous instruction's opcode. Normal main uses one source line.
	chunk.Write(byte(constant), 12)
	chunk.Write(OpReturn, 12)

	next := DisassembleInstruction(&chunk, 1)
	fmt.Printf("Next offset: %d\n", next)
	DisassembleInstruction(&chunk, next)
	// Output:
	// 0001    | OP_CONSTANT         2 '-42.5'
	// Next offset: 3
	// 0003    | OP_RETURN
}
