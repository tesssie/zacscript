package main

import "fmt"

func DisassembleChunk(chunk *Chunk, name string) {
	fmt.Printf("== %s ==\n", name)
	for offset := 0; offset < len(chunk.Code); {
		offset = DisassembleInstruction(chunk, offset)
	}
}

func DisassembleInstruction(chunk *Chunk, offset int) int {
	fmt.Printf("%04d ", offset)
	if offset > 0 && chunk.Lines[offset] == chunk.Lines[offset-1] {
		fmt.Print("   | ")
	} else {
		fmt.Printf("%4d ", chunk.Lines[offset])
	}
	instruction := chunk.Code[offset]
	switch instruction {
	case OpConstant:
		return constantInstruction("OP_CONSTANT", chunk, offset)
	case OpReturn:
		fmt.Println("OP_RETURN")
	default:
		fmt.Printf("Unknown opcode %d\n", instruction)
	}
	return offset + 1
}

func constantInstruction(name string, chunk *Chunk, offset int) int {
	constant := chunk.Code[offset+1]
	fmt.Printf("%-16s %4d '", name, constant)
	PrintValue(chunk.Constants.Values[constant])
	fmt.Println("'")
	return offset + 2
}
