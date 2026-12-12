package main

import (
	"bufio"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
)

func main() {
	flags := flag.NewFlagSet("zacscript", flag.ContinueOnError)
	trace := flags.Bool("trace", false, "show the stack and each instruction before execution")
	lint := flags.Bool("lint", false, "warn about risky rescues, undefined globals and ambiguous forwarding in script files")
	test := flags.Bool("test", false, "run the file's /// assert tests instead of the file")
	check := flags.Bool("check", false, "compile a script without running it")
	debug := flags.Bool("debug", false, "enable development checks")
	contracts := flags.Bool("contracts", false, "check require and ensure (default on with -debug or -test)")
	flags.Usage = func() {
		fmt.Fprintln(os.Stderr, "Usage: zacscript [-trace] [-lint] [-debug] [-contracts=true|false] [path]")
		fmt.Fprintln(os.Stderr, "       zacscript -test [-trace] [-contracts=true|false] path")
		fmt.Fprintln(os.Stderr, "       zacscript -check [-lint] [-contracts=true|false] path")
		flags.PrintDefaults()
	}
	if err := flags.Parse(os.Args[1:]); err != nil {
		if err == flag.ErrHelp {
			return
		}
		os.Exit(64)
	}

	vm := VM{TraceExecution: *trace, Contracts: *debug || *test}
	flags.Visit(func(f *flag.Flag) {
		if f.Name == "contracts" {
			vm.Contracts = *contracts
		}
	})
	switch {
	case *check && (*test || flags.NArg() != 1):
		flags.Usage()
		os.Exit(64)
	case *test && flags.NArg() == 1:
		os.Exit(runTests(flags.Arg(0), *trace, vm.Contracts))
	case *test:
		flags.Usage()
		os.Exit(64)
	}
	switch flags.NArg() {
	case 0:
		repl(&vm)
	case 1:
		runFile(&vm, flags.Arg(0), *lint, *check)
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

func runFile(vm *VM, path string, lintEnabled, check bool) {
	source, err := os.ReadFile(path)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Could not read file %q: %v\n", path, err)
		os.Exit(74)
	}
	var lint *globalLint
	if lintEnabled {
		lint = &globalLint{declarations: make(map[string]struct{})}
	}
	if check {
		if !compile(string(source), &Chunk{}, vm, lint) {
			os.Exit(65)
		}
		if lint != nil {
			lint.warn(os.Stderr, &vm.globals)
		}
		return
	}
	switch vm.interpretSource(string(source), lint) {
	case InterpretCompileError:
		os.Exit(65)
	case InterpretRuntimeError:
		reportRuntimeError()
		os.Exit(70)
	}
}

// runTests runs each "/// assert" comment line as a test, the way Rust runs
// doc tests. Before each test, a new VM defines only the file's top-level
// fun, class, exception and const declarations, so tests cannot affect each other.
// It returns the exit code: 0 all passed, 1 a test failed, 65 or 70 when the
// file itself fails to compile or to set up.
func runTests(path string, trace, contracts bool) int {
	source, err := os.ReadFile(path)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Could not read file %q: %v\n", path, err)
		return 74
	}
	setup := func() (*VM, InterpretResult) {
		vm := &VM{TraceExecution: trace, Contracts: contracts, declarationsOnly: true}
		result := vm.interpretSource(string(source), nil)
		vm.declarationsOnly = false
		return vm, result
	}
	switch _, result := setup(); result {
	case InterpretCompileError:
		return 65
	case InterpretRuntimeError:
		reportRuntimeError()
		return 70
	}

	// The file compiled, so scanning it again reaches EOF without errors.
	scanner := NewScanner(string(source))
	for scanner.ScanToken().Type != TokenEOF {
	}
	passed, failed := 0, 0
	for _, comment := range scanner.docComments {
		if !hasAssert(comment.text) {
			continue // Documentation, not a test.
		}
		vm, _ := setup()
		// Leading newlines make errors report the comment's line in the file.
		if vm.interpretSource(strings.Repeat("\n", comment.line-1)+comment.text, nil) == InterpretOK {
			passed++
		} else {
			failed++
			fmt.Fprintf(os.Stderr, "FAIL line %d: %s\n", comment.line, comment.text)
		}
	}
	if failed > 0 {
		fmt.Printf("%d passed, %d failed.\n", passed, failed)
		return 1
	}
	fmt.Printf("%d passed.\n", passed)
	return 0
}

// hasAssert reports whether text contains the assert keyword, which makes a
// "///" comment line a test. Words such as "assertion" do not count.
func hasAssert(text string) bool {
	scanner := NewScanner(text)
	for {
		switch scanner.ScanToken().Type {
		case TokenAssert:
			return true
		case TokenEOF:
			return false
		}
	}
}

func reportRuntimeError() {
	fmt.Fprintln(os.Stderr, "Runtime error while executing source.")
}
