package main

import (
	"fmt"
	"os"
)

// InterpretResult describes the outcome of interpreting a chunk, not an OS exit code.
type InterpretResult int

const InterpretOK InterpretResult = 0
const InterpretCompileError InterpretResult = 1
const InterpretRuntimeError InterpretResult = 2

const StackMax = 256

// VM holds the state needed to execute a chunk of bytecode.
type VM struct {
	Chunk          *Chunk
	IP             int // Byte offset of the next byte to read.
	Stack          [StackMax]Value
	StackTop       int // Index of the next unused stack slot.
	TraceExecution bool
}

// Interpret compiles and executes a single expression.
func (vm *VM) Interpret(source string) InterpretResult {
	var chunk Chunk
	if !compile(source, &chunk) {
		return InterpretCompileError
	}
	return vm.InterpretChunk(&chunk)
}

// InterpretChunk executes a non-nil chunk, starting at its first byte.
// Each call starts with an empty stack. For now, OpReturn prints and pops the
// top value before stopping. Invalid bytecode, stack underflow/overflow, or
// reaching the end without OpReturn produce InterpretRuntimeError.
func (vm *VM) InterpretChunk(chunk *Chunk) InterpretResult {
	vm.Chunk = chunk
	vm.IP = 0
	vm.StackTop = 0
	return vm.run()
}

// Callers check that there is room before pushing and a value before popping.
func (vm *VM) push(value Value) {
	vm.Stack[vm.StackTop] = value
	vm.StackTop++
}

func (vm *VM) pop() Value {
	vm.StackTop--
	return vm.Stack[vm.StackTop]
}

func (vm *VM) run() InterpretResult {
	for vm.IP < len(vm.Chunk.Code) {
		if vm.TraceExecution {
			fmt.Print("stack:")
			for i := 0; i < vm.StackTop; i++ {
				fmt.Print(" [ ")
				PrintValue(vm.Stack[i])
				fmt.Print(" ]")
			}
			fmt.Println()
			DisassembleInstruction(vm.Chunk, vm.IP)
		}

		instruction := vm.Chunk.Code[vm.IP]
		vm.IP++

		switch instruction {
		case OpConstant, OpConstantLong:
			operandBytes := 1
			if instruction == OpConstantLong {
				operandBytes = 3
			}
			if len(vm.Chunk.Code)-vm.IP < operandBytes || vm.StackTop == StackMax {
				return InterpretRuntimeError
			}
			index := 0
			for i := 0; i < operandBytes; i++ {
				index = index<<8 | int(vm.Chunk.Code[vm.IP])
				vm.IP++
			}
			if index >= len(vm.Chunk.Constants.Values) {
				return InterpretRuntimeError
			}
			constant := vm.Chunk.Constants.Values[index]
			vm.push(constant)
		case OpNil, OpTrue, OpFalse:
			if vm.StackTop == StackMax {
				return InterpretRuntimeError
			}
			if instruction == OpNil {
				vm.push(Value{})
			} else {
				vm.push(BoolValue(instruction == OpTrue))
			}
		case OpNegate, OpNot:
			if vm.StackTop < 1 {
				return InterpretRuntimeError
			}
			operand := vm.pop()
			if instruction == OpNot {
				vm.push(BoolValue(operand.isFalsey()))
			} else {
				if operand.kind != numberKind {
					return vm.typeError("Operand must be a number.")
				}
				vm.push(NumberValue(-operand.number))
			}
		case OpEqual, OpNotEqual:
			if vm.StackTop < 2 {
				return InterpretRuntimeError
			}
			right := vm.pop()
			left := vm.pop()
			equal := left == right
			if instruction == OpNotEqual {
				equal = !equal
			}
			vm.push(BoolValue(equal))
		case OpAdd, OpSubtract, OpMultiply, OpDivide, OpLess, OpGreater, OpLessEqual, OpGreaterEqual:
			if vm.StackTop < 2 {
				return InterpretRuntimeError
			}
			// The right operand was pushed last, so it is popped first.
			right := vm.pop()
			left := vm.pop()
			if left.kind != numberKind || right.kind != numberKind {
				return vm.typeError("Operands must be numbers.")
			}
			a, b := left.number, right.number
			switch instruction {
			case OpAdd:
				vm.push(NumberValue(a + b))
			case OpSubtract:
				vm.push(NumberValue(a - b))
			case OpMultiply:
				vm.push(NumberValue(a * b))
			case OpDivide:
				vm.push(NumberValue(a / b))
			case OpLess:
				vm.push(BoolValue(a < b))
			case OpGreater:
				vm.push(BoolValue(a > b))
			case OpLessEqual:
				vm.push(BoolValue(a <= b))
			case OpGreaterEqual:
				vm.push(BoolValue(a >= b))
			}
		case OpReturn:
			if vm.StackTop < 1 {
				return InterpretRuntimeError
			}
			PrintValue(vm.pop())
			fmt.Println()
			return InterpretOK
		default:
			return InterpretRuntimeError
		}
	}
	return InterpretRuntimeError
}

func (vm *VM) typeError(message string) InterpretResult {
	line, _ := vm.Chunk.GetLine(vm.IP - 1)
	fmt.Fprintf(os.Stderr, "[line %d] Runtime error: %s\n", line, message)
	return InterpretRuntimeError
}
