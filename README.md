# Zacscript

The current interpreter supports user-defined functions, calls, recursion, return statements, class methods, `this`, initializers, bound-method values, method forwarding with `delegate`, conditional expressions with `?:`, constants with `const`, types the TypeScript way (inferred, with optional annotations), lists with `[1, 2, 3]` and `for (var x in list)`, assertions with `assert`, tests in `///` comments run with `-test`, and HashMaps. See [Calls and functions](docs/functions.md) for examples, limits, GC integration, the [HashMap API](docs/functions.md#hashmaps), and the remaining closure/inheritance boundaries. Run a script with `go run . path/to/script.zac`, or use `go run .` for the line-oriented REPL.

The [language guide](docs/language-specification.md) explains the current rules through small Zacscript examples and expected output. It also covers deliberate differences from Lox and unsupported features. Precise limits and test references appear at the end; rule identifiers support future test mapping, not a claim of complete coverage.

## Optional function contracts

Use `require` to check a caller's promise and `ensure` to check the result or a change in state. Contracts run with `-debug`, `-contracts` or `-test`. Normal runs omit them. An explicit `-contracts=false` overrides the defaults without disabling `assert` or runtime safety checks.

Try the [withdrawal and undo examples](testdata/contracts.zac) with `go run . -debug testdata/contracts.zac` or run their tests with `go run . -test testdata/contracts.zac`. See [function contracts](docs/language-specification.md#function-contracts) for `old`, `result` and when to use an ordinary `if`.

## Structured exceptions

Use `rescue KeyError (err)` to handle a missing key without hiding invalid arithmetic. `raise;` preserves the original trace, `retry(2);` allows two more attempts and `ignore;` explicitly accepts a named failure. Empty rescues are now compile errors. See the [migration rules and examples](docs/language-specification.md#handle-only-the-failures-you-understand).

Use `exception family LookupFailure { KeyError, IndexError }` to share a list of rescue filters across functions. `rescue LookupFailure (err)` receives the original exception. See [exception families](docs/language-specification.md#exception-families).

If recovery fails, `err.cause` keeps the previous exception. If cleanup fails during an error, `err.cleanupFailures` keeps each release failure on the original exception. Read `err.frames` for structured call sites. The CLI reports the exception class and `file:line:column`; use `-debug` to include source excerpts even when redirecting stderr. See [failure preservation](docs/adr/0019-preserve-failures-during-recovery-and-cleanup.md) and [source diagnostics](docs/adr/0020-source-aware-diagnostics-and-stack-traces.md).

```sh
go run . -check -lint testdata/exceptions.zac  # compile without running
go run . testdata/exceptions.zac               # run the receipt example
go run . -test testdata/exceptions.zac         # run its assertions
```

## Managed scopes with `use`

`use VerboseLogging(settings) as active { ... }` turns on detailed logging for one block. Zacscript calls `acquire()` on entry and `release(error)` on exit, even on an early return or an exception. `use` is now a reserved word. Run `go run . -test testdata/use.zac` or read the [managed scope example](docs/language-specification.md#managed-scopes-with-use).

## Testing the current language

Use Go 1.27 or newer and run these commands from the repository root:

```sh
go test ./... -count=1
go test -race ./... -count=1
go vet ./...
```

Run `go test -run '^$' -bench '^(BenchmarkExceptions|BenchmarkCompileSmoke)$' -benchmem` to measure exception handling and compilation separately. The runtime cases exclude compilation and construction of the existing cause chain.

`main_test.go` builds the real interpreter and runs source programs through its CLI, checking standard output, diagnostics and exit codes. It covers expressions, scope, control flow, functions, recursion, classes, methods, forwarding with `delegate`, HashMaps and error recovery, including invalid programs and implementation limits. Other tests cover scanner tokens, bytecode encoding and execution, linting, hash-table behaviour and garbage collection. The race run checks the Go implementation for data races; it does not make a VM safe for concurrent interpreting callers.

For a focused language check, run `go test -run '^TestCLI$' -v -count=1`. For statement coverage of the Go tests, run `go test ./... -count=1 -cover`; the CLI test builds a separate, uninstrumented interpreter, so that percentage does not include its subprocess execution. Benchmarks are separate from correctness tests; see [HashMap testing and benchmarks](docs/functions.md#testing-and-comparison-with-go).

Add a regression case whenever a language feature or bug fix changes what a program prints, which error it reports or whether it succeeds. Include a valid program, an invalid program and meaningful boundary cases. Most source cases currently live inside Go tests rather than a standalone `.zac` conformance corpus, and there are no Go fuzz targets yet. A useful next step is a small `testdata/` collection of `.zac` programs with expected output, diagnostics and exit status, run through the same CLI. Fuzzing the scanner and compiler can follow. Closures and inheritance are documented unsupported features, not working features that this suite certifies.

`.github/workflows/ci.yml` runs vet, the full test suite and the race checks on GitHub Actions for pushes and pull requests. It uses an Ubuntu runner and the Go version declared in `go.mod`. A failed check fails the job. No deployment, test-download or report-artifact behaviour is configured.

## End-to-end smoke test

Run the self-checking [Zacscript program](testdata/smoke.zac) through the actual CLI:

```sh
go run . testdata/smoke.zac
```

It checks values, arithmetic, scopes, control flow, functions, recursion, classes, initializers, saved methods, forwarding and replacement parts, dynamic fields, HashMaps, error recovery and retry, plus retained object graphs under string-allocation pressure. Success prints seven `PASS` sections, the check count, and `ALL CHECKS PASSED`. A failed assertion prints its label and raises an unhandled runtime error, making the process fail.

`go test ./...` also runs this file through a freshly built CLI and checks its exact output, empty stderr and successful exit status. This is a broad smoke test, not proof of every edge case: the Go tests separately cover compiler/bytecode limits, malformed inputs, CLI errors, REPL reuse, GC reclamation and the experimental concurrent collector. Closures and inheritance are not implemented or tested by this script.

## Historical notes: Chapter 14, step 1

The rest of this page preserves the original Chapter 14 learning checkpoint; its descriptions of unimplemented features refer to that checkpoint, not the current interpreter.

We now hand-build and disassemble short and long constant instructions, including their values and source lines, and index consecutive same-line ranges by their starting byte offsets. We do not execute instructions yet.
Follow [Crafting Interpreters, Chapter 14](https://craftinginterpreters.com/chunks-of-bytecode.html), through section 14.6.1 and challenges 1–2, alongside this small Go adaptation. No Part II implementation is required.

## Before running: make a prediction

Open `chunk.go`, `main.go`, and `debug.go`. Why does `OpReturn` appear at byte offset 2 even though it has the same source line as `OpConstant`?

## Only the Go we need

`package main` groups these files into a runnable program. Execution starts at `func main()`. Reaching the end of `main` returns normally, with a successful exit status; no explicit `return 0` is needed in Go.

In `chunk.go`:

```go
const OpReturn byte = 0
const OpConstant byte = 1
const OpConstantLong byte = 2
```

An **opcode** is a number identifying an operation. These are our spellings of the book's `OP_RETURN`, `OP_CONSTANT`, and challenge 2's `OP_CONSTANT_LONG`. A Go `byte` is an unsigned 8-bit integer, with values from 0 to 255. Each opcode has an explicit number; there is no `iota`. The byte stores the number, not the name or its letters.

```go
type LineEntry struct {
	Offset int
	Line   int
}

type Chunk struct {
	Code      []byte
	Lines     []LineEntry
	Constants ValueArray
}
```

A **chunk** holds bytecode. `struct` groups fields together. `[]byte` is a slice: a view onto an underlying array, with a length and capacity. The book keeps a byte pointer, count, and capacity separately; our slice provides those together. `len(chunk.Code)` gives the count and `cap(chunk.Code)` gives the capacity.

```go
func (c *Chunk) Write(b byte, line int) {
	last := len(c.Lines) - 1
	if last < 0 || c.Lines[last].Line != line {
		c.Lines = append(c.Lines, LineEntry{Offset: len(c.Code), Line: line})
	}
	c.Code = append(c.Code, b)
}
```

This is a method: call it with `chunk.Write(...)`. `b byte` is the byte argument; `line int` is its source line. `c *Chunk` lets it update the original chunk, rather than a copy. `append` adds an element, growing the underlying storage when necessary. Every call appends bytecode. Before that append, a changed source line records the current `len(Code)` as its range start; a same-line write needs no metadata update.

`var chunk Chunk` creates an empty, usable chunk. Its slice starts as `nil`, with length and capacity zero; appending to it works. We therefore do not need the book's `initChunk()` or manual allocation/free functions for this adaptation. Go's GC handles memory initially. A custom managed heap and mark-and-sweep collector remain possible later; Go does not prevent building them. We do not assume Go uses the book's exact capacity-growth policy.

## Section 14.4: disassemble the stored bytes

`main` now calls `DisassembleChunk(&chunk, "test chunk")` after writing `OpReturn`. `&chunk` passes the address of the chunk to the function.

`DisassembleChunk` prints the heading and loops through the whole chunk. `DisassembleInstruction` reads and prints just one instruction, then returns the byte offset of the next instruction. The loop uses that returned offset rather than incrementing it itself.

An **offset** is a zero-based byte index into `chunk.Code`, not a source line number or the value of the opcode. `%04d` prints it as a decimal number padded with leading zeros to at least four digits. `OP_RETURN` occupies one byte, so its next offset is `offset + 1`. `OP_CONSTANT` now occupies two bytes, as described below.

The `switch` maps `OpReturn` to the text `OP_RETURN`. Like the book, an unrecognized byte prints `Unknown opcode` with its numeric value, then advances one byte. This is a debugging diagnostic, not execution or a language runtime error. For now the single-instruction function expects a valid byte offset supplied by its caller.

There is no `iota`. Return's printing and one-byte advance fit directly in `DisassembleInstruction` without a separate `simpleInstruction` helper; the constant instruction has its own helper because it also decodes an operand.

## Sections 14.5.1–14.5.2: store constants separately

`value.go` defines `type Value = float64`. The equals sign makes `Value` an alias for Go's `float64`, not a distinct new type. This matches the book's initial numeric-only values.

`ValueArray` wraps `Values []Value`, keeping the book's value-array structure. Its pointer-receiver `Write(value Value)` appends to that slice. A zero-value `ValueArray` is already usable, just like our bytecode slice; no explicit init or free helpers are needed.

`Chunk.Constants` holds this array separately from `Chunk.Code`. `AddConstant(value Value)` appends a value and returns `len(c.Constants.Values) - 1`: the zero-based index of the newly stored value. This is a constant-pool index, not a bytecode offset. Adding a constant does not write an instruction, and duplicate values receive separate indexes.

Storage alone does not load a value. The next step connects an instruction to one constant-pool entry.

## Section 14.5.3: describe a load-constant instruction

We originally added constant `1.2`, then wrote `OpConstant`, its one-byte constant-pool index, and `OpReturn` by hand. Challenge 2 below replaces those first three calls with `WriteConstant(1.2, 123)`. The result is unchanged: `Code` contains `[1, 0, 0]` and the constant pool contains `[1.2]`. The two zero bytes have different roles: index 0 and the return opcode.

`byte(constant)` explicitly converts an integer index to a byte. This one-byte format can address indexes 0–255; converting a larger index would silently discard its upper bits. `WriteConstant` now chooses the correct width before converting. There is still no compiler.

`constantInstruction` reads the index at `offset + 1`, prints the opcode name and index using the book's layout, and calls `PrintValue` to display the corresponding value with `%g`. It returns `offset + 2` so the next operand byte is not mistaken for an opcode. This is hand-building and displaying a load instruction, not executing it.

## Section 14.6: preserve source lines for every byte

The original section used `Lines []int` parallel to `Code []byte`, recording a line for every byte including operands. Challenge 1 below replaces that representation while preserving the association. `main` still uses the book's placeholder source line 123 for all three bytes. There is no source parser yet.

The disassembler now uses `GetLine(offset)` and `GetLine(offset-1)`. It prints `|` when the two lines match and the offset is greater than zero. This still compares adjacent bytes, including operands, exactly as in the book. It does not change how many bytes an instruction occupies.

## Challenge 1: index same-line ranges by starting offset

We first used counted runs, `{Line, Count}`, with a linear scan. The approved replacement is `Lines []LineEntry` storing `{Offset, Line}` at the start of each consecutive same-line range. Our three-byte main chunk now has one entry, `{Offset: 0, Line: 123}`, while its bytecode remains `[1, 0, 0]`.

Entries are ordered by **byte offset**, not by source line. Lines `[7, 7, 7, 19, 7, 7]` become entries `{Offset: 0, Line: 7}`, `{Offset: 3, Line: 19}`, and `{Offset: 4, Line: 7}`. A line returning later starts a separate range. Each range ends just before the next entry, or at the end of `Code` for the final range. Operands count as byte positions too.

`GetLine(offset int) (int, bool)` uses the standard library's `sort.Search`. It finds the first entry with `Offset > offset`, then takes its predecessor: the last entry whose start is at or before the requested byte. At an exact range start, that range's own line applies. If no later entry exists, the final entry applies. Empty chunks, negative offsets, and offsets at or past `len(Code)` still return `(0, false)`; valid lookups return `(line, true)`. The flag distinguishes failure from a stored line value of zero. Disassembly continues to require a valid instruction offset and metadata produced by `Write`.

Lookup is now \(O(\log r)\) for \(r\) ranges instead of the counted version's \(O(r)\); the original per-byte array had \(O(1)\) lookup. This is a lookup-algorithm change, not a claim of faster bytecode execution. A single range can be cheaper to scan than to binary-search.

### Measured memory and lookup costs

On this orb (Go 1.27.4, Linux amd64), `int` is 8 bytes and both counted and starting-offset entries are 16 bytes. Both range representations had identical lengths, capacities, and construction allocation totals on all three synthetic 8,192-byte inputs. There was **no measured memory reduction over counted runs**.

Final addressable backing storage, excluding the common 24-byte slice header, bytecode, allocator rounding, and other interpreter data:

| Synthetic input | Per-byte ints | Counted runs | Starting offsets |
| --- | ---: | ---: | ---: |
| One line for every byte | 73,728 B | 16 B | 16 B |
| Repeated range lengths 1, 3, 12, 48 | 73,728 B | 8,192 B | 8,192 B |
| Line changes every byte | 73,728 B | 139,264 B | 139,264 B |

These totals are capacity times entry size, not just used entries. In the last case, used payload was 65,536 B for the per-byte array and 131,072 B for each range representation; each had another 8,192 B of spare capacity. Two ints per range can cost more than a per-byte int array for short ranges. These are isolated metadata measurements, not whole-process savings.

Warm-cache lookup medians from three 200 ms runs with one Go scheduler thread were, respectively, per-byte / counted / starting offsets: 0.917 / 1.554 / 3.221 ns for the one-range case; 0.925 / 147.1 / 16.64 ns for mixed ranges; 0.918 / 2,369 / 78.16 ns for every-byte changes. Inputs and queries are synthetic; there is no VM execution workload. No further representation change is implied by these results.

[Detailed measurement report](https://ampcode.com/artifacts/line-metadata-measurements-35eeade1-bf3a-4fb8-8979-b27019c9070d), including lengths, capacities, used/spare storage, allocation totals, timing ranges, methodology, and a reproduction bundle.

## Challenge 2: choose a constant instruction's width

`WriteConstant(value Value, line int) error` appends a value to the pool and writes the instruction referring to its new index. The index, not the value's magnitude, determines the format. A first constant of `1000000` still has index 0 and uses the short form.

| New constant's index | Instruction bytes | Total width |
| --- | --- | ---: |
| 0–255 | `OpConstant`, index | 2 bytes |
| 256–16,777,215 | `OpConstantLong`, high byte, middle byte, low byte | 4 bytes |

We chose **big-endian** order: the most significant byte comes first. Index `0x010203` (66,051) becomes operand bytes `[1, 2, 3]`. In Go, `index >> 16` moves the high byte into the lowest eight bits; `byte(...)` keeps those eight bits. The middle and low bytes use shifts of eight and zero bits. This is an explicit bytecode format, independent of the host CPU's byte order.

`constantLongInstruction` reverses that encoding:

```go
constant := int(chunk.Code[offset+1])<<16 |
	int(chunk.Code[offset+2])<<8 |
	int(chunk.Code[offset+3])
```

`|` combines nonoverlapping groups of bits. Convert each byte to `int` **before** shifting so the intermediate result can hold more than eight bits. The helper prints the reconstructed index and its value, then returns `offset + 4`. The short helper still returns `offset + 2`. Advancing every instruction by the same amount would treat operands as opcodes or skip the following instruction.

All opcode and operand bytes go through `Write`, so the same binary-search line lookup still works for every byte. The line argument labels the whole emitted instruction, not just its opcode.

### Reject overflow before changing anything

Three operand bytes have a finite ceiling: the maximum index is `0xFFFFFF`, addressing 16,777,216 entries because indexes start at zero. If the next index is larger, `WriteConstant` returns an error **before** appending the value, code, or line metadata. It never truncates the index. `AddConstant` remains the lower-level pool-only operation; it does not enforce an instruction width.

The Go result `error` is `nil` on success. `main` checks it with `if err := chunk.WriteConstant(1.2, 123); err != nil`, prints any error to stderr, and calls `os.Exit(1)`. This is bytecode-construction error handling in our Go program, not Zacscript's future exception handling or an executing VM's runtime-error policy.

### Why keep both widths?

Always using a three-byte index would simplify encoding and decoding, but make every constant instruction four bytes. The short form uses two bytes for early pool entries, leaving more instructions in the same cache space and potentially improving locality. We have not measured an execution-speed benefit; there is no VM yet. Variable widths cost another opcode, an encoding branch, and width-aware decoders. Wider indexes also do not remove memory limits or the 24-bit ceiling.

## Run and check

From the `zacscript` directory, with Go 1.27 or newer available:

```sh copy Copy Run Commands
go run .
go test -v ./...
go vet ./...
```

In this orb, Go is installed at `/usr/local/go/bin/go`. If `go` is not on your shell's PATH, use that full path for these commands.

The program exits successfully and prints:

```text
== test chunk ==
0000  123 OP_CONSTANT         0 '1.2'
0002    | OP_RETURN
```

The disassembler describes the instruction; it does not execute it.

The test checks that a new chunk is empty and that writes preserve all bytes in their original order. It uses different byte values so replacing or reversing earlier writes cannot accidentally pass. These bytes are test data, not a valid executable program. Keeping `Write` byte-oriented follows the book: later it must also store instruction operands, not only opcodes.

`debug_test.go` uses Go's executable example tests: `go test` compares their printed output against the `// Output:` comments. They check empty chunks, mixed instructions, unknown bytes, nonzero constant indexes and byte offsets, two-byte constant advancement, and changed/repeated source lines. A deliberately different operand-line entry tests comparison with the previous byte rather than the previous opcode.

The storage tests check empty zero values, ordered values including a duplicate, returned indexes, exact starting offsets and every line lookup through 1,200 writes and slice growth, and constants coexisting with bytecode and line metadata. A smaller case checks same-line writes sharing an entry, a line returning as a separate range, every range boundary, a stored zero line, and invalid offsets.

Challenge 2 tests compare exact encoded bytes at indexes 0, 255, 256, and `0x010203`, check appended values and existing entries, and look up source lines for every emitted byte. Executable examples round-trip short and long instructions through disassembly, including all three operand bytes, a nonzero instruction offset, the returned next offset, and a following return instruction. The boundary example's instruction offsets are 0, 2, and 6.

An isolated validation outside the normal suite also exercises the real last index `0xFFFFFF` and the first rejected index `0x1000000`, checking that repeated rejection leaves all pool values, bytecode, and line entries unchanged. It needs a 128 MiB numeric pool; keeping that check separate avoids a large allocation on every normal test run.

## Your turn: check your understanding

With entries `{Offset: 0, Line: 7}`, `{Offset: 3, Line: 19}`, and `{Offset: 4, Line: 7}`, which lines should `GetLine(2)` and `GetLine(3)` return? Why does binary search compare offsets rather than source-line numbers?

For the new instruction: if a long constant starts at byte offset 5, where does the next instruction start? What would go wrong if the disassembler returned `offset + 2`? Does the numeric value `256` itself require the long form?

Stop here, after Chapter 14 challenge 2. No Chapter 15 VM, scanner, parser, or Zacscript extensions are implemented yet.
