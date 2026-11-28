# Zacscript: Chapter 14, step 1

We now hand-build and disassemble a constant instruction, including its value and source line, and compress consecutive source-line entries into runs. We do not execute instructions yet.
Follow [Crafting Interpreters, Chapter 14](https://craftinginterpreters.com/chunks-of-bytecode.html), through section 14.6.1 and challenge 1, alongside this small Go adaptation. No Part II implementation is required.

## Before running: make a prediction

Open `chunk.go`, `main.go`, and `debug.go`. Why does `OpReturn` appear at byte offset 2 even though it has the same source line as `OpConstant`?

## Only the Go we need

`package main` groups these files into a runnable program. Execution starts at `func main()`. Reaching the end of `main` returns normally, with a successful exit status; no explicit `return 0` is needed in Go.

In `chunk.go`:

```go
const OpReturn byte = 0
const OpConstant byte = 1
```

An **opcode** is a number identifying an operation. These are our spellings of the book's `OP_RETURN` and `OP_CONSTANT`. A Go `byte` is an unsigned 8-bit integer, with values from 0 to 255. We keep return as explicit 0 and assign constant explicit 1. The byte stores the number, not the name or its letters.

```go
type LineRun struct {
	Line  int
	Count int
}

type Chunk struct {
	Code      []byte
	Lines     []LineRun
	Constants ValueArray
}
```

A **chunk** holds bytecode. `struct` groups fields together. `[]byte` is a slice: a view onto an underlying array, with a length and capacity. The book keeps a byte pointer, count, and capacity separately; our slice provides those together. `len(chunk.Code)` gives the count and `cap(chunk.Code)` gives the capacity.

```go
func (c *Chunk) Write(b byte, line int) {
	c.Code = append(c.Code, b)
	last := len(c.Lines) - 1
	if last >= 0 && c.Lines[last].Line == line {
		c.Lines[last].Count++
	} else {
		c.Lines = append(c.Lines, LineRun{Line: line, Count: 1})
	}
}
```

This is a method: call it with `chunk.Write(...)`. `b byte` is the byte argument; `line int` is its source line. `c *Chunk` lets it update the original chunk, rather than a copy. `append` adds an element, growing the underlying storage when necessary. We must assign each returned slice back to its field. Every call appends bytecode, but the line metadata either extends the last run or starts a new one.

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

`main` adds constant `1.2`, then writes `OpConstant`, its one-byte constant-pool index, and `OpReturn`. With our explicit opcode numbers, `Code` contains `[1, 0, 0]` and the constant pool contains `[1.2]`. The two zero bytes have different roles: index 0 and the return opcode.

`byte(constant)` explicitly converts the returned integer index to a byte. It is safe for this hand-built example's index 0. This one-byte format can address indexes 0–255; it does not represent arbitrary integer indexes. We have not added compiler validation or the optional long-constant challenge.

`constantInstruction` reads the index at `offset + 1`, prints the opcode name and index using the book's layout, and calls `PrintValue` to display the corresponding value with `%g`. It returns `offset + 2` so the next operand byte is not mistaken for an opcode. This is hand-building and displaying a load instruction, not executing it.

## Section 14.6: preserve source lines for every byte

The original section used `Lines []int` parallel to `Code []byte`, recording a line for every byte including operands. Challenge 1 below replaces that representation while preserving the association. `main` still uses the book's placeholder source line 123 for all three bytes. There is no source parser yet.

The disassembler now uses `GetLine(offset)` and `GetLine(offset-1)`. It prints `|` when the two lines match and the offset is greater than zero. This still compares adjacent bytes, including operands, exactly as in the book. It does not change how many bytes an instruction occupies.

## Challenge 1: run-length encode the line metadata

`Lines []LineRun` stores pairs of `Line` and `Count`. Count means consecutive **byte positions**, not instructions. Our three-byte main chunk now has one run, `{Line: 123, Count: 3}`, while its bytecode remains `[1, 0, 0]`.

`Write` merges only with the last run when its line matches. A source line returning after another line starts a separate run: lines `[7, 7, 7, 19, 7, 7]` become runs `{7, 3}`, `{19, 1}`, `{7, 2}`. We do not combine nonadjacent occurrences.

`GetLine(offset int) (int, bool)` adds run counts until the accumulated end is greater than the requested byte offset. Run ends are exclusive: a run of count 3 covers offsets 0, 1, and 2, not 3. Empty chunks, negative offsets, and offsets at or past `len(Code)` return `(0, false)`; valid lookups return `(line, true)`. The flag distinguishes failure from a stored line value of zero. Disassembly continues to require a valid instruction offset and metadata produced by `Write`.

The trade-off is lookup time of \(O(r)\) for \(r\) runs instead of the old \(O(1)\) array lookup. Each run stores **two ints** rather than one int per byte. Long same-line runs can save space, but one-byte runs use more space and two-byte runs use the same number of ints, before slice capacity and allocation overhead. Compression is not guaranteed to reduce memory for every chunk. The instruction bytes, constant pool, and disassembler output are unchanged.

## Run and check

From the `zacscript` directory, with Go 1.27 or newer available:

```sh
go run .
go test -v ./...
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

The storage tests check empty zero values, ordered values including a duplicate, returned indexes, exact runs and every line lookup through 1,200 writes and slice growth, and constants coexisting with bytecode and line metadata. A smaller case checks same-line merging, a line returning as a separate run, every run boundary, a stored zero line, and invalid offsets.

## Your turn: check your understanding

In the runs `{7, 3}`, `{19, 1}`, `{7, 2}`, which source lines should `GetLine(2)` and `GetLine(3)` return? Why must the two runs for line 7 remain separate?

Stop here, after Chapter 14 challenge 1. No Chapter 15 VM, long-constant challenge, scanner, parser, or Zacscript extensions are implemented yet.
