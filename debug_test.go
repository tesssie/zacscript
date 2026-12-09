package main

import "fmt"

func ExampleDisassembleChunk_delegates() {
	chunk := Chunk{delegates: []delegateSpec{{field: "engine", typeName: "Engine", methods: []string{"start"}}}}
	chunk.Write(OpDelegate, 1)
	chunk.Write(0, 1)
	chunk.writeLongInstruction(OpDelegateLong, 0, 2)
	chunk.Write(OpEndClass, 3)
	DisassembleChunk(&chunk, "delegates")
	// Output:
	// == delegates ==
	// 0000    1 OP_DELEGATE      0 engine: Engine [start]
	// 0002    2 OP_DELEGATE_LONG 0 engine: Engine [start]
	// 0006    3 OP_END_CLASS
}

func ExampleDisassembleChunk_methods() {
	var chunk Chunk
	chunk.AddConstant(StringValue("greet"))
	chunk.Write(OpMethod, 1)
	chunk.Write(0, 1)
	chunk.writeLongInstruction(OpMethodLong, 0, 1)
	chunk.Write(OpInvoke, 2)
	chunk.Write(0, 2)
	chunk.Write(2, 2)
	chunk.writeLongInstruction(OpInvokeLong, 0, 2)
	chunk.Write(1, 2)
	chunk.Write(OpInvokeIndex, 3)
	chunk.Write(3, 3)
	chunk.Write(OpInvoke, 4)
	chunk.Write(1, 4)
	chunk.Write(0, 4)
	chunk.Write(OpInvokeLong, 5)
	chunk.Write(0, 5)
	chunk.Write(0, 5)
	chunk.Write(0, 5) // Missing argument count must not read beyond the chunk.
	DisassembleChunk(&chunk, "methods")
	// Output:
	// == methods ==
	// 0000    1 OP_METHOD           0 "greet"
	// 0002    | OP_METHOD_LONG      0 "greet"
	// 0006    2 OP_INVOKE        (2 args)    0 greet
	// 0009    | OP_INVOKE_LONG   (1 args)    0 greet
	// 0014    3 OP_INVOKE_INDEX     3
	// 0016    4 OP_INVOKE        (0 args)    1 <invalid constant index>
	// 0019    5 OP_INVOKE_LONG   <missing operand>
}

func ExampleDisassembleChunk_localSlots() {
	var chunk Chunk
	chunk.Write(OpGetLocal, 1)
	chunk.Write(255, 1)
	chunk.writeLongInstruction(OpSetLocalLong, 256, 1)
	chunk.writeLongInstruction(OpGetLocalLong, 256, 2)
	chunk.Write(OpHalt, 2)
	DisassembleChunk(&chunk, "local slots")
	// Output:
	// == local slots ==
	// 0000    1 OP_GET_LOCAL      255
	// 0002    | OP_SET_LOCAL_LONG  256
	// 0006    2 OP_GET_LOCAL_LONG  256
	// 0010    | OP_HALT
}

func ExampleDisassembleChunk() {
	var chunk Chunk
	chunk.AddConstant(NumberValue(9.75))
	constant := chunk.AddConstant(NumberValue(1.2))
	chunk.Write(OpReturn, 7)
	chunk.Write(255, 7) // An unknown opcode should be visible, not silently skipped.
	chunk.Write(OpConstant, 21)
	chunk.Write(byte(constant), 21)
	chunk.Write(OpReturn, 34)
	chunk.Write(OpNegate, 34)
	chunk.Write(OpAdd, 34)
	chunk.Write(OpSubtract, 34)
	chunk.Write(OpMultiply, 34)
	chunk.Write(OpDivide, 34)

	DisassembleChunk(&chunk, "example")
	// Output:
	// == example ==
	// 0000    7 OP_RETURN
	// 0001    | Unknown opcode 255
	// 0002   21 OP_CONSTANT         1 '1.2'
	// 0004   34 OP_RETURN
	// 0005    | OP_NEGATE
	// 0006    | OP_ADD
	// 0007    | OP_SUBTRACT
	// 0008    | OP_MULTIPLY
	// 0009    | OP_DIVIDE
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
	chunk.AddConstant(NumberValue(9.75))
	chunk.AddConstant(NumberValue(1.2))
	constant := chunk.AddConstant(NumberValue(-42.5))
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

func ExampleDisassembleChunk_constantBoundary() {
	var chunk Chunk
	chunk.Constants.Values = make([]Value, 255)
	if err := chunk.WriteConstant(NumberValue(1.25), 7); err != nil {
		panic(err)
	}
	if err := chunk.WriteConstant(NumberValue(-42.5), 19); err != nil {
		panic(err)
	}
	chunk.Write(OpReturn, 19)

	DisassembleChunk(&chunk, "constant boundary")
	// Output:
	// == constant boundary ==
	// 0000    7 OP_CONSTANT       255 '1.25'
	// 0002   19 OP_CONSTANT_LONG  256 '-42.5'
	// 0006    | OP_RETURN
}

func ExampleDisassembleInstruction_constantLong() {
	var chunk Chunk
	chunk.Constants.Values = make([]Value, 0x010203)
	chunk.Write(OpReturn, 7)
	if err := chunk.WriteConstant(NumberValue(-42.5), 19); err != nil {
		panic(err)
	}
	chunk.Write(OpReturn, 19)

	next := DisassembleInstruction(&chunk, 1)
	fmt.Printf("Next offset: %d\n", next)
	DisassembleInstruction(&chunk, next)
	// Output:
	// 0001   19 OP_CONSTANT_LONG 66051 '-42.5'
	// Next offset: 5
	// 0005    | OP_RETURN
}
