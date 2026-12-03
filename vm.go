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
	strings        Table
	globals        Table
}

// Interpret compiles and executes a script or a standalone expression.
func (vm *VM) Interpret(source string) InterpretResult {
	var chunk Chunk
	if !compile(source, &chunk, &vm.strings) {
		return InterpretCompileError
	}
	return vm.interpretChunk(&chunk, true)
}

// InterpretChunk executes a non-nil chunk, starting at its first byte.
// Each call starts with an empty stack. OpHalt ends a script quietly, and
// OpReturn prints and pops the result of a standalone expression before stopping.
// Invalid bytecode, stack underflow/overflow, or a missing terminator produce
// InterpretRuntimeError.
func (vm *VM) InterpretChunk(chunk *Chunk) InterpretResult {
	return vm.interpretChunk(chunk, false)
}

func (vm *VM) interpretChunk(chunk *Chunk, constantsInterned bool) InterpretResult {
	vm.Chunk = chunk
	vm.IP = 0
	clear(vm.Stack[:vm.StackTop])
	vm.StackTop = 0
	return vm.run(constantsInterned)
}

// Callers check that there is room before pushing and a value before popping.
func (vm *VM) push(value Value) {
	vm.Stack[vm.StackTop] = value
	vm.StackTop++
}

func (vm *VM) pop() Value {
	vm.StackTop--
	value := vm.Stack[vm.StackTop]
	vm.Stack[vm.StackTop] = Value{}
	return value
}

func (vm *VM) run(constantsInterned bool) InterpretResult {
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
		case OpConstant, OpConstantLong, OpGetGlobal, OpSetGlobal, OpDefineGlobal:
			operandBytes := 1
			if instruction != OpConstant {
				operandBytes = 3
			}
			if len(vm.Chunk.Code)-vm.IP < operandBytes {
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
			switch instruction {
			case OpGetGlobal, OpSetGlobal, OpDefineGlobal:
				if constant.kind != stringKind || constant.object == nil {
					return InterpretRuntimeError
				}
				if instruction == OpDefineGlobal {
					if vm.StackTop == 0 {
						return InterpretRuntimeError
					}
					vm.globals.set(constant, vm.pop(), constant.object.hash)
					continue
				}
				entry := vm.globals.lookup(constant, constant.object.hash)
				if entry == nil {
					return vm.runtimeError(fmt.Sprintf("Undefined variable '%s'.", constant.object.text))
				}
				if instruction == OpSetGlobal {
					if vm.StackTop == 0 {
						return InterpretRuntimeError
					}
					entry.value = vm.Stack[vm.StackTop-1]
					continue
				}
				constant = entry.value
			}
			if vm.StackTop == StackMax {
				return InterpretRuntimeError
			}
			if !constantsInterned && constant.kind == stringKind {
				constant = vm.strings.intern(constant.object.text, false)
			}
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
					return vm.runtimeError("Operand must be a number.")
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
			if instruction == OpAdd && left.kind == stringKind && right.kind == stringKind {
				vm.push(vm.strings.intern(left.object.text+right.object.text, false))
				continue
			}
			if left.kind != numberKind || right.kind != numberKind {
				if instruction == OpAdd {
					return vm.runtimeError("Operands must be two numbers or two strings.")
				}
				return vm.runtimeError("Operands must be numbers.")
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
		case OpPop, OpPrint, OpReturn:
			if vm.StackTop < 1 {
				return InterpretRuntimeError
			}
			value := vm.pop()
			if instruction != OpPop {
				PrintValue(value)
				fmt.Println()
			}
			if instruction == OpReturn {
				return InterpretOK
			}
		case OpHalt:
			return InterpretOK
		default:
			return InterpretRuntimeError
		}
	}
	return InterpretRuntimeError
}

func (vm *VM) runtimeError(message string) InterpretResult {
	line, _ := vm.Chunk.GetLine(vm.IP - 1)
	fmt.Fprintf(os.Stderr, "[line %d] Runtime error: %s\n", line, message)
	return InterpretRuntimeError
}
