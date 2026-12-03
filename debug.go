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
		return constantInstruction("OP_CONSTANT", chunk, offset, 1)
	case OpConstantLong:
		return constantInstruction("OP_CONSTANT_LONG", chunk, offset, 3)
	case OpGetGlobal:
		return constantInstruction("OP_GET_GLOBAL", chunk, offset, 3)
	case OpSetGlobal:
		return constantInstruction("OP_SET_GLOBAL", chunk, offset, 3)
	case OpDefineGlobal:
		return constantInstruction("OP_DEFINE_GLOBAL", chunk, offset, 3)
	case OpNegate:
		fmt.Println("OP_NEGATE")
	case OpAdd:
		fmt.Println("OP_ADD")
	case OpSubtract:
		fmt.Println("OP_SUBTRACT")
	case OpMultiply:
		fmt.Println("OP_MULTIPLY")
	case OpDivide:
		fmt.Println("OP_DIVIDE")
	case OpNil:
		fmt.Println("OP_NIL")
	case OpTrue:
		fmt.Println("OP_TRUE")
	case OpFalse:
		fmt.Println("OP_FALSE")
	case OpNot:
		fmt.Println("OP_NOT")
	case OpEqual:
		fmt.Println("OP_EQUAL")
	case OpNotEqual:
		fmt.Println("OP_NOT_EQUAL")
	case OpLess:
		fmt.Println("OP_LESS")
	case OpGreater:
		fmt.Println("OP_GREATER")
	case OpLessEqual:
		fmt.Println("OP_LESS_EQUAL")
	case OpGreaterEqual:
		fmt.Println("OP_GREATER_EQUAL")
	case OpReturn:
		fmt.Println("OP_RETURN")
	case OpPrint:
		fmt.Println("OP_PRINT")
	case OpPop:
		fmt.Println("OP_POP")
	case OpHalt:
		fmt.Println("OP_HALT")
	default:
		fmt.Printf("Unknown opcode %d\n", instruction)
	}
	return offset + 1
}

func constantInstruction(name string, chunk *Chunk, offset int, operandBytes int) int {
	if len(chunk.Code)-offset-1 < operandBytes {
		fmt.Printf("%-16s <missing operand>\n", name)
		return len(chunk.Code)
	}
	constant := 0
	for i := 1; i <= operandBytes; i++ {
		constant = constant<<8 | int(chunk.Code[offset+i])
	}
	if constant >= len(chunk.Constants.Values) {
		fmt.Printf("%-16s %4d <invalid constant index>\n", name, constant)
		return offset + 1 + operandBytes
	}
	value := chunk.Constants.Values[constant]
	fmt.Printf("%-16s %4d ", name, constant)
	if value.kind == stringKind {
		fmt.Printf("%q\n", value.object.text)
	} else {
		fmt.Print("'")
		PrintValue(value)
		fmt.Println("'")
	}
	return offset + 1 + operandBytes
}
