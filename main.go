package main

import (
	"bufio"
	"flag"
	"fmt"
	"io"
	"os"
)

func main() {
	flags := flag.NewFlagSet("zacscript", flag.ContinueOnError)
	trace := flags.Bool("trace", false, "show the stack and each instruction before execution")
	lint := flags.Bool("lint", false, "warn about undefined globals and ambiguous forwarding in script files")
	flags.Usage = func() {
		fmt.Fprintln(os.Stderr, "Usage: zacscript [-trace] [-lint] [path]")
	}
	if err := flags.Parse(os.Args[1:]); err != nil {
		if err == flag.ErrHelp {
			return
		}
		os.Exit(64)
	}

	vm := VM{TraceExecution: *trace}
	switch flags.NArg() {
	case 0:
		repl(&vm)
	case 1:
		runFile(&vm, flags.Arg(0), *lint)
	default:
		flags.Usage()
		os.Exit(64)
	}
}

func repl(vm *VM) {
	reader := bufio.NewReader(os.Stdin)
	for {
		fmt.Print("> ")
		line, err := reader.ReadString('\n')
		if err != nil && err != io.EOF {
			fmt.Fprintln(os.Stderr, "Could not read input:", err)
			os.Exit(74)
		}
		if len(line) > 0 && vm.Interpret(line) == InterpretRuntimeError {
			reportRuntimeError()
		}
		if err == io.EOF {
			fmt.Println()
			return
		}
	}
}

func runFile(vm *VM, path string, lintEnabled bool) {
	source, err := os.ReadFile(path)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Could not read file %q: %v\n", path, err)
		os.Exit(74)
	}
	var lint *globalLint
	if lintEnabled {
		lint = &globalLint{declarations: make(map[string]struct{})}
	}
	switch vm.interpretSource(string(source), lint) {
	case InterpretCompileError:
		os.Exit(65)
	case InterpretRuntimeError:
		reportRuntimeError()
		os.Exit(70)
	}
}

func reportRuntimeError() {
	fmt.Fprintln(os.Stderr, "It is what it is.")
	fmt.Fprintln(os.Stderr, "Runtime error while executing source.")
}
