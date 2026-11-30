package main

import (
	"flag"
	"fmt"
	"os"
)

func main() {
	trace := flag.Bool("trace", false, "show the stack and each instruction before execution")
	flag.Parse()

	// Hand-authored bytecode for -((1.2 + 3.4) / 5.6).
	var chunk Chunk
	if err := chunk.WriteConstant(1.2, 123); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err := chunk.WriteConstant(3.4, 123); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	chunk.Write(OpAdd, 123)
	if err := chunk.WriteConstant(5.6, 123); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	chunk.Write(OpDivide, 123)
	chunk.Write(OpNegate, 123)
	chunk.Write(OpReturn, 123)

	vm := VM{TraceExecution: *trace}
	if result := vm.Interpret(&chunk); result != InterpretOK {
		fmt.Fprintln(os.Stderr, "It is what it is.")
		fmt.Fprintln(os.Stderr, "Runtime error while executing bytecode.")
		os.Exit(1)
	}
}
