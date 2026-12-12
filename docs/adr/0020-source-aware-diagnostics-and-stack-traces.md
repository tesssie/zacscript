# Source-aware diagnostics and stack traces

**Status** Implemented. See [output and diagnostics](../language-specification.md#output-and-diagnostics).

## Why I want to see the expression that failed

When I see “Undefined map key”, my first question is which lookup failed. If a line contains two lookups, a line number alone cannot answer that. I want the first screen of the diagnostic to show the failure, the expression and the call that led there.

Save this example as `orders.zac`:

```javascript
fun price(catalog) {
  return catalog["book"];
}
fun checkout() {
  return price(HashMap());
}
checkout();
```

The previous CLI printed:

```text
[line 2] Runtime error: Undefined map key.
[line 2] in price()
[line 5] in checkout()
[line 7] in script
Runtime error while executing source.
```

`zacscript -debug orders.zac` now prints one report:

```text
KeyError: Undefined map key.
  --> orders.zac:2:10
  2 |   return catalog["book"];
    |          ^^^^^^^^^^^^^^^
Stack trace:
  price()  orders.zac:2:10
  checkout()  orders.zac:5:10
  script  orders.zac:7:1
```

The source already shows the literal key. If the lookup uses a variable, highlight the variable expression without dumping the customer's runtime data. Source itself can contain secrets. Show excerpts in interactive diagnostics and explicit debug output; default to locations only for redirected output. Never dump locals, arguments or whole objects automatically.

## Decision: keep the trace separate from its presentation

Keep `err.kind`, `err.message`, `err.line`, `err.function` and the existing `err.stack` list of strings compatible. Preserve the first trace on rethrow. Add read-only `err.file` and `err.column` for the origin, and `err.frames` for tools that need structured information. Each frame exposes `file`, `line`, `column` and `function`. Return a fresh list, innermost first. An exception never raised has no frames and `nil` origin properties. An unavailable location stays `nil` rather than inventing a position.

```javascript
// Inside a rescue with an err binding:
for (var frame in err.frames) {
    print frame.function;
    print frame.file;
    print frame.line;
    print frame.column;
}
```

Use one-based lines and columns. Count Unicode code points for the public column, and convert to display width for carets, including tabs and wide characters. Use the script path supplied by the caller. Label interactive inputs `<repl:1>`, `<repl:2>` and so on. A function defined in an earlier input retains its defining source. Documentation assertions point back to the actual file and comment location.

## Report related failures without hiding the primary one

Print the propagating exception first. Use the relationships from [ADR 0019](0019-preserve-failures-during-recovery-and-cleanup.md) to explain what happened. For example, a failed write and rollback might produce this abbreviated report:

```text
WriteTimeout: No confirmation for order 42
  --> orders.zac:25:9

Cleanup also failed:
  RollbackFailed: Connection lost
    --> transaction.zac:12:5
    rollback()   transaction.zac:12:5
    release()    transaction.zac:18:9
```

Use `Caused by` for explicit wrapping and `While handling` for an automatic cause. Include each distinct failure's own location. Collapse only identical trailing frames shared with the parent trace, reporting the count. Track visited exception identities and mark repeated references. Limit display depth and state how many entries were omitted when known. Never truncate the stored trace to suit the terminal.

Keep handled exceptions quiet. Keep exit codes 65 for compilation failures and 70 for unhandled runtime failures. Remove the redundant CLI footer for a complete report, but retain a fallback when the VM has no diagnostic. This changes stderr text. Update CLI tests and migration notes together.

## Implementation order

1. **Show the exception class and file first.** Carry source identity from [the CLI](../../main.go) into each compiled [chunk](../../chunk.go). Reuse the existing line table and [first-raise capture](../../exceptions.go). Share a formatter for unhandled exceptions, contract failures and test diagnostics. Compile errors use the same location style without a fictional runtime stack.
2. **Point to the failing operation.** Carry start and end offsets from [the scanner](../../scanner.go) through [the compiler](../../compiler.go). Map instruction ranges to source spans, including calls, subscripts and contract expressions. Keep source information aligned when moving postconditions or truncating test setup. Attribute caller frames to their call sites. Use a shared source record per input, with excerpts only when available. Never silently use changed file contents for an older trace.
3. **Expose structured frames.** Format strings and construct public frame lists on demand. Check custom exception field collisions before reserving new names. Keep console formatting independent of the data model. Defer a public formatting function and JSON until a caller needs them.

## Cost of saved traces

The compiler stores 32-bit byte offsets for operations that can fail or call a function. A trace keeps those offsets and the original instruction line. The VM resolves the expression's starting line and Unicode column when a caller requests them or prints a diagnostic. For multiline expressions, `err.line` and `err.stack` preserve the instruction line; use `err.frames[0]` for the matching line and column shown by the CLI.

Without excerpts the source record keeps the path and position indexes, dropping the input text. With excerpts enabled it keeps the original text so a later report cannot quote a changed file. Functions and traces from one input share a source record.

## Verification and performance considerations

- Compare the example above with an equivalent Ruby `Hash#fetch` failure. Verify the class, path, exact columns, innermost-first order and a bare rethrow.
- Fail each of two lookups on one line in separate runs. Check multiline calls, tabs, Unicode, missing source and a method called from a later REPL entry.
- Verify that failing preconditions identify the caller's obligation and failing postconditions identify the implementation's guarantee. Never evaluate an expression again to display its value.
- Test explicit causes, automatic causes, nested cleanup failures, cycles and shared frames. Check redirected stderr, documentation tests and the absence of output for handled errors.
- Measure bytecode metadata size, retained source memory and normal execution separately from raising, rescuing and printing. Don't build diagnostic strings on successful calls.

## What I borrowed from Ruby

[Ruby's exception API](https://docs.ruby-lang.org/en/3.3/Exception.html) separates the message, printable backtrace, structured locations and complete report. [Ruby's location objects](https://docs.ruby-lang.org/en/3.3/Thread/Backtrace/Location.html) provide paths, lines and method labels. Ruby can highlight supported errors such as a misspelled method. Precise columns on Zacscript frames are an additional design choice.
