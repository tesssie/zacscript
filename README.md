# Zacscript: Chapter 14, step 1

We now hand-build and disassemble a constant instruction, including its value and source line, and index consecutive same-line ranges by their starting byte offsets. We do not execute instructions yet.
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

`main` adds constant `1.2`, then writes `OpConstant`, its one-byte constant-pool index, and `OpReturn`. With our explicit opcode numbers, `Code` contains `[1, 0, 0]` and the constant pool contains `[1.2]`. The two zero bytes have different roles: index 0 and the return opcode.

`byte(constant)` explicitly converts the returned integer index to a byte. It is safe for this hand-built example's index 0. This one-byte format can address indexes 0–255; it does not represent arbitrary integer indexes. We have not added compiler validation or the optional long-constant challenge.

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

The storage tests check empty zero values, ordered values including a duplicate, returned indexes, exact starting offsets and every line lookup through 1,200 writes and slice growth, and constants coexisting with bytecode and line metadata. A smaller case checks same-line writes sharing an entry, a line returning as a separate range, every range boundary, a stored zero line, and invalid offsets.

## Your turn: check your understanding

With entries `{Offset: 0, Line: 7}`, `{Offset: 3, Line: 19}`, and `{Offset: 4, Line: 7}`, which lines should `GetLine(2)` and `GetLine(3)` return? Why does binary search compare offsets rather than source-line numbers?

Stop here, after Chapter 14 challenge 1. No Chapter 15 VM, long-constant challenge, scanner, parser, or Zacscript extensions are implemented yet.
