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
	// Callers supply valid instruction offsets; at zero, the previous line is unused.
	line, _ := chunk.GetLine(offset)
	previousLine, _ := chunk.GetLine(offset - 1)
	if offset > 0 && line == previousLine {
		fmt.Print("   | ")
	} else {
		fmt.Printf("%4d ", line)
	}
	instruction := chunk.Code[offset]
	switch instruction {
	case OpConstant:
		return constantInstruction("OP_CONSTANT", chunk, offset)
	case OpConstantLong:
		return constantLongInstruction("OP_CONSTANT_LONG", chunk, offset)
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

func constantLongInstruction(name string, chunk *Chunk, offset int) int {
	constant := int(chunk.Code[offset+1])<<16 |
		int(chunk.Code[offset+2])<<8 |
		int(chunk.Code[offset+3])
	fmt.Printf("%-16s %4d '", name, constant)
	PrintValue(chunk.Constants.Values[constant])
	fmt.Println("'")
	return offset + 4
}
