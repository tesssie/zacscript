package main

func main() {
	var chunk Chunk
	constant := chunk.AddConstant(1.2)
	chunk.Write(OpConstant, 123)
	chunk.Write(byte(constant), 123)
	chunk.Write(OpReturn, 123)
	DisassembleChunk(&chunk, "test chunk")
}
