# Add mark-and-sweep garbage collection

**Status** Implemented

## Context

Before this change, Zacscript interned string literals and concatenation results in a table owned by each VM, retaining strong Go references to every distinct string it had seen. A program that repeatedly built and discarded strings therefore retained them for the VM's lifetime, including across REPL submissions. Go's garbage collector cannot reclaim objects that the intern table still references.

Strings are the only heap object type in the current runtime. Numbers, booleans, and nil are stored directly in `Value`. Global names are ordinary Go strings indexed by stable IDs; they are not `ObjString` values. Functions, closures, and user-defined objects are not implemented yet.

Follow the precise, stop-the-world mark-and-sweep design in [Crafting Interpreters, Chapter 26](https://craftinginterpreters.com/garbage-collection.html), adapted to a Go host and the objects Zacscript supports today. This decision concerns language-object reachability, not replacing Go's allocator or garbage collector.

## Decision

### Collect unreachable interned strings

Give managed strings a mark bit. At a collection point, pause execution of that VM, mark its live string roots, remove unmarked strings from its intern table, and reset the surviving strings' marks for the next collection.

Treat the intern table as weak for Zacscript reachability: membership alone must not keep a string alive. Its Go pointers remain strong until the sweep explicitly removes them. Use the intern table as the current inventory of managed strings rather than adding a second allocation list for the same objects. Strings contain no references to other Zacscript objects, so marking them requires no recursive traversal or gray worklist yet.

Sweep must clear references held by removed entries. Rebuild or compact the intern table when necessary so tombstones and an oversized bucket array do not grow indefinitely under repeated allocation and collection. Preserve lookup probe invariants and retain exactly one canonical object for each surviving string text.

Do not erase a swept object's text or use `unsafe` to free it. Removing VM ownership makes an otherwise unreachable object eligible for Go collection. A Go caller may still hold a string value or a hand-built chunk, and that reference must remain valid. Reclamation of Go heap memory and return of pages to the operating system occur on Go's schedule.

### Mark all current roots

The collector must preserve string values in:

- The live VM stack, including locals and expression temporaries.
- Defined global bindings, including globals retained between REPL submissions.
- Constants in the chunk currently executing.
- Constants in the chunk currently being compiled.
- Explicit temporary roots held across an operation that can trigger Zacscript collection.

Do not mark unused stack capacity or the intern table as roots. Error handlers currently store only instruction targets and stack heights, so they add no string roots. Global-name metadata remains Go-managed and is outside this collector.

Register and release the compilation root on both success and failure. When the active chunk is replaced, stop treating the previous chunk as a root unless it is otherwise in use. Stack cleanup after scope exit, `next`, rescue, and retry must continue to clear discarded slots. A failed compilation or execution must not leave temporary collector roots installed.

### Centralize collection points and protect temporaries

Route VM-owned string creation through a collection-aware path used by both compilation and execution. Run collection before creating a new managed string when the allocation threshold would be exceeded. Go slice or table growth alone does not invoke the Zacscript collector; any later change to that rule must audit its temporary roots.

Keep concatenation operands on the VM stack until the result is ready to replace them. Keep a newly interned literal protected until it has been inserted into the compiling chunk's constants. Never run a collection between creating an unrooted object and publishing it to a root.

Continue re-interning strings loaded from caller-supplied chunks into the executing VM. Such chunks can contain standalone `StringValue` objects or values from another VM. They must remain reusable without letting duplicate string objects break the VM's pointer-based equality. Collection must not mutate caller-owned chunks or invalidate their values.

### Use a bounded, adaptive allocation threshold

Track an estimate of managed string bytes: string payload lengths plus per-object storage. Start with a 1 MiB collection threshold. After collection, set the threshold to the greater of 1 MiB and twice the estimated live string bytes. These are initial policy choices, not measured performance guarantees.

The estimate excludes Go allocator overhead, intern-table buckets, bytecode, stacks, source text, and global-name metadata. It is neither process memory usage nor a hard memory limit. Account for the incoming string when deciding whether to collect, and keep threshold arithmetic from overflowing. One large live allocation may exceed the threshold and must still be allowed if Go can allocate it.

Provide an internal stress mode that collects at every managed string-allocation opportunity. Do not add a language-level collection command or change normal CLI output. The collector runs synchronously within one VM; this decision adds no concurrent collector or concurrent-use guarantee for a VM.

## Alternatives

- **Rely only on Go's collector.** This cannot reclaim strings while the VM's intern table strongly references them. A weak-reference interner could be a separate host-specific design, but would not implement the requested book-style collector.
- **Clear the entire intern table between submissions.** This cannot collect during a long-running script and can create duplicate objects for strings still reachable through globals, breaking pointer-based string equality.
- **Reference counting.** This requires updates whenever ownership changes. Mark-and-sweep follows the book and provides a path to future cyclic object graphs without a separate cycle collector.
- **Port the C allocator and object hierarchy literally.** Go already manages physical storage. A generic object hierarchy, linked allocation list, and gray worklist add unnecessary machinery while strings are the only managed objects.

## Consequences

Discarded strings can become reclaimable during a running script rather than only when its VM is discarded. Live globals, locals, literals, and temporary results keep their values and canonical equality. Script syntax, results, diagnostics, and exit codes remain unchanged.

Zacscript will perform reachability work in addition to Go's collector. Each collection pauses its VM and scans the roots and intern-table buckets. Missing a root can remove a still-live string from the canonical pool and cause incorrect equality even if a Go reference prevents physical deallocation. Stress tests must therefore check behavior and canonicalization, not merely absence of crashes.

Adding functions, closures, containers, or other reference-bearing objects will require extending the allocation inventory, tracing child references, and enumerating new roots. Those features must not assume that the string-only collector already handles them. Collecting stable global-name IDs and other non-string runtime metadata is outside this decision.

## Verification contract

- Run a long concatenation loop and show automatic collections reclaim discarded intermediate strings. Compare managed object and byte counts rather than asserting a particular RSS reduction.
- Under stress collection, verify that live globals survive multiple submissions, stack locals survive allocation, and nested concatenations preserve both contents and equality.
- Compile multiple distinct string literals under stress and use earlier constants after later allocations. Verify compile failure releases compilation roots without damaging existing globals.
- Reuse hand-built chunks and execute equivalent string constants from different sources in the same VM. Equality must remain correct before and after collection.
- Exercise scope exit, `next`, rescue, retry, and unhandled runtime errors. After the relevant roots are discarded, a subsequent collection must remove their otherwise-unreachable strings.
- Repeat allocation and collection cycles to check that intern lookups still terminate, surviving entries remain findable, and bucket storage does not grow with cumulative discarded strings.
- Run the existing suite, race detector, and `go vet`; retain focused collector regressions through observable execution behavior and managed-heap inspection where reclamation itself is the contract.

## Implementation and verification results

`gc.go` implements collection before new managed string allocation. Compilation registers its in-progress chunk as a root and releases that registration with `defer`. Concatenation keeps operands on the VM stack until its result is ready. New literals need no separate temporary-root list because no Zacscript collection point occurs between interning them and inserting them into the constant array. `unsafe.Sizeof` is used only to estimate object storage; no unsafe memory access or manual freeing is performed.

- The 4,000-concatenation regression retained 4,001 strings and 8,002,000 payload bytes before implementation. With automatic collection, the same program retained 203 strings and 783,901 payload bytes at completion. The remaining unreachable strings are eligible for removal in the next collection; these figures are not Go heap or RSS measurements.
- Stress tests cover compiler and executing-chunk roots, live globals and locals, expression temporaries, repeated submissions, failed compilation, caller-owned chunks, scope exit, `next`, rescue, and retry. Repeated compaction retains the surviving global while shrinking its intern table back to eight buckets.
- Isolated mutation checks confirmed the retained tests reject all five deliberately faulty variants: missing stack, global, executing-chunk, or compiler roots, and mark bits not reset between cycles.
- A bounded 10-second property-fuzz run passed 62,045 generated executions, comparing string contents and equality against a Go reference model under stress collection. A separate large-live-heap check preserved 2,800,072 estimated managed bytes, raised the next threshold to 5,600,144 bytes, and restored the initial threshold after those roots were discarded.
- `go test ./... -count=1`, `go test -race ./... -count=1`, and `go vet ./...` passed. All 91 applicable upstream Lox conformance cases passed. Performance on large real-world programs and operating-system memory-return timing remain unmeasured.

## Reference

Design baseline: revision `68788b54d32876cd1760c72a18a543dd07643af5`, inspecting `value.go`, `hash_table.go`, `compiler.go`, `chunk.go`, and `vm.go`. The implementation and verification results above describe the subsequent local worktree changes.
