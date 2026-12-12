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
	case OpAssert:
		return constantInstruction("OP_ASSERT", chunk, offset, 3)
	case OpContract:
		return constantInstruction("OP_CONTRACT", chunk, offset, 3)
	case OpEndCapture:
		fmt.Println("OP_END_CAPTURE")
	case OpCheckContract:
		fmt.Println("OP_CHECK_CONTRACT")
	case OpCheckReturn:
		fmt.Println("OP_CHECK_RETURN")
	case OpFinishReturn:
		fmt.Println("OP_FINISH_RETURN")
	case OpList:
		count, ok := chunk.readOperand(offset+1, 1)
		index, typeOK := chunk.readOperand(offset+2, 3)
		if !ok || !typeOK || index >= len(chunk.typeChecks) {
			fmt.Printf("%-16s <invalid list>\n", "OP_LIST")
		} else {
			fmt.Printf("%-16s %d %s\n", "OP_LIST", count, chunk.typeChecks[index].typ)
		}
		return offset + 5
	case OpForEach:
		slot, ok := chunk.readOperand(offset+1, 3)
		distance, jumpOK := chunk.readOperand(offset+4, 2)
		if !ok || !jumpOK {
			fmt.Printf("%-16s <missing operand>\n", "OP_FOR_EACH")
			return len(chunk.Code)
		}
		fmt.Printf("%-16s %d -> %d\n", "OP_FOR_EACH", slot, offset+6+distance)
		return offset + 6
	case OpCheckType:
		index, ok := chunk.readOperand(offset+1, 3)
		if !ok || index >= len(chunk.typeChecks) {
			fmt.Printf("%-16s <invalid type check>\n", "OP_CHECK_TYPE")
		} else {
			fmt.Printf("%-16s %d %s: %s\n", "OP_CHECK_TYPE", index, chunk.typeChecks[index].name, chunk.typeChecks[index].typ)
		}
		return offset + 4
	case OpClass:
		return constantInstruction("OP_CLASS", chunk, offset, 1)
	case OpClassLong:
		return constantInstruction("OP_CLASS_LONG", chunk, offset, 3)
	case OpDelegate, OpDelegateLong:
		width, name := 1, "OP_DELEGATE"
		if instruction == OpDelegateLong {
			width, name = 3, "OP_DELEGATE_LONG"
		}
		index, ok := chunk.readOperand(offset+1, width)
		if !ok {
			fmt.Printf("%-16s <missing operand>\n", name)
			return len(chunk.Code)
		}
		if index >= len(chunk.delegates) {
			fmt.Printf("%-16s <invalid delegate index>\n", name)
		} else {
			d := chunk.delegates[index]
			fmt.Printf("%-16s %d %s: %s %v\n", name, index, d.field, d.typeName, d.methods)
		}
		return offset + 1 + width
	case OpEndClass:
		fmt.Println("OP_END_CLASS")
	case OpMethod:
		return constantInstruction("OP_METHOD", chunk, offset, 1)
	case OpMethodLong:
		return constantInstruction("OP_METHOD_LONG", chunk, offset, 3)
	case OpInvoke:
		return invokeInstruction("OP_INVOKE", chunk, offset, 1)
	case OpInvokeLong:
		return invokeInstruction("OP_INVOKE_LONG", chunk, offset, 3)
	case OpInvokeIndex:
		return localInstruction("OP_INVOKE_INDEX", chunk, offset, 1)
	case OpCall:
		return localInstruction("OP_CALL", chunk, offset, 1)
	case OpGetProperty:
		return constantInstruction("OP_GET_PROPERTY", chunk, offset, 1)
	case OpGetPropertyLong:
		return constantInstruction("OP_GET_PROPERTY_LONG", chunk, offset, 3)
	case OpSetProperty:
		return constantInstruction("OP_SET_PROPERTY", chunk, offset, 1)
	case OpSetPropertyLong:
		return constantInstruction("OP_SET_PROPERTY_LONG", chunk, offset, 3)
	case OpGetIndex:
		fmt.Println("OP_GET_INDEX")
	case OpSetIndex:
		fmt.Println("OP_SET_INDEX")
	case OpGetGlobal:
		return globalInstruction("OP_GET_GLOBAL", chunk, offset)
	case OpSetGlobal:
		return globalInstruction("OP_SET_GLOBAL", chunk, offset)
	case OpDefineGlobal:
		return globalInstruction("OP_DEFINE_GLOBAL", chunk, offset)
	case OpGetLocal:
		return localInstruction("OP_GET_LOCAL", chunk, offset, 1)
	case OpSetLocal:
		return localInstruction("OP_SET_LOCAL", chunk, offset, 1)
	case OpGetLocalLong:
		return localInstruction("OP_GET_LOCAL_LONG", chunk, offset, 3)
	case OpSetLocalLong:
		return localInstruction("OP_SET_LOCAL_LONG", chunk, offset, 3)
	case OpJump:
		return jumpInstruction("OP_JUMP", chunk, offset, 1)
	case OpJumpIfFalse:
		return jumpInstruction("OP_JUMP_IF_FALSE", chunk, offset, 1)
	case OpLoop:
		return jumpInstruction("OP_LOOP", chunk, offset, -1)
	case OpTry:
		return localInstruction("OP_TRY", chunk, offset, 3)
	case OpException:
		return localInstruction("OP_EXCEPTION", chunk, offset, 1)
	case OpRaise:
		fmt.Println("OP_RAISE")
	case OpRetry:
		return localInstruction("OP_RETRY", chunk, offset, 3)
	case OpCommitRetry:
		fmt.Println("OP_COMMIT_RETRY")
	case OpEnterUse:
		fmt.Println("OP_ENTER_USE")
	case OpRegisterUse:
		fmt.Println("OP_REGISTER_USE")
	case OpExitUse:
		fmt.Println("OP_EXIT_USE")
	case OpEndTry:
		fmt.Println("OP_END_TRY")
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
	case OpDup:
		fmt.Println("OP_DUP")
	case OpHalt:
		fmt.Println("OP_HALT")
	default:
		fmt.Printf("Unknown opcode %d\n", instruction)
	}
	return offset + 1
}

func jumpInstruction(name string, chunk *Chunk, offset, direction int) int {
	distance, ok := chunk.readOperand(offset+1, 2)
	if !ok {
		fmt.Printf("%-16s <missing operand>\n", name)
		return len(chunk.Code)
	}
	next := offset + 3
	fmt.Printf("%-16s %4d -> %d\n", name, offset, next+direction*distance)
	return next
}

func localInstruction(name string, chunk *Chunk, offset, operandBytes int) int {
	slot, ok := chunk.readOperand(offset+1, operandBytes)
	if !ok {
		fmt.Printf("%-16s <missing operand>\n", name)
		return len(chunk.Code)
	}
	fmt.Printf("%-16s %4d\n", name, slot)
	return offset + 1 + operandBytes
}

func constantInstruction(name string, chunk *Chunk, offset int, operandBytes int) int {
	constant, ok := chunk.readOperand(offset+1, operandBytes)
	if !ok {
		fmt.Printf("%-16s <missing operand>\n", name)
		return len(chunk.Code)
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

func invokeInstruction(name string, chunk *Chunk, offset, width int) int {
	index, ok := chunk.readOperand(offset+1, width)
	count, countOK := chunk.readOperand(offset+1+width, 1)
	if !ok || !countOK {
		fmt.Printf("%-16s <missing operand>\n", name)
		return len(chunk.Code)
	}
	fmt.Printf("%-16s (%d args) %4d ", name, count, index)
	if index >= len(chunk.Constants.Values) {
		fmt.Println("<invalid constant index>")
	} else {
		PrintValue(chunk.Constants.Values[index])
		fmt.Println()
	}
	return offset + width + 2
}

func globalInstruction(name string, chunk *Chunk, offset int) int {
	id, ok := chunk.readOperand(offset+1, 3)
	if !ok {
		fmt.Printf("%-16s <missing operand>\n", name)
		return len(chunk.Code)
	}
	if chunk.globals == nil || id >= len(chunk.globals.bindings) {
		fmt.Printf("%-16s %4d <invalid global ID>\n", name, id)
	} else {
		fmt.Printf("%-16s %4d %q\n", name, id, chunk.globals.bindings[id].name)
	}
	return offset + 4
}
