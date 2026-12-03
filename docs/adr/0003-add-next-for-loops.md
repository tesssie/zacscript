# Add next for loops

**Status** Implemented

## Context

Some loop iterations can be skipped early. A loop body can use a conditional to guard the remaining work, but nested blocks can make that structure hard to follow. Ruby uses `next` to end the current iteration early. [Ruby control expressions](https://docs.ruby-lang.org/en/master/syntax/control_expressions_rdoc.html#label-next+Statement)

## Decision

Add `next;` as a statement that targets the nearest enclosing loop. In a `while` loop it jumps to the condition. In a `for` loop it jumps to the increment if present, or to the condition or loop entry otherwise. A `switch` inside a loop leaves the enclosing loop as the target. Using `next;` outside a loop is a compile error.

```text
for (var i = 0; i < 3; i = i + 1) {
  var value = i + 10;
  if (i == 1) next;
  print value;
}
```

This prints `10` and `12`. On the skipped iteration, the jump discards `value` and runs the increment with `i` still in scope.

## Implementation

While compiling each loop body, record its backward jump target and the number of locals live at entry. A nested loop temporarily becomes the active target. Compile `next;` into one `OP_POP` per local introduced since that entry, then an `OP_LOOP` to the recorded target. Keep the compiler's local list intact so paths that reach the remaining statements still have the right stack slots.

The existing backward jump and stack instructions handle execution and disassembly. The statement takes no value. Ruby's value-bearing `next` supplies a result to an iterator block, which has no direct counterpart in Zacscript's current loop syntax.

If [begin, rescue, and retry](0002-add-begin-rescue-and-retry.md) are implemented, `next` must also remove handlers for protected regions it exits. A `retry` will restart the protected body within the current iteration. A `next` will advance the nearest loop.

## Verification

Cover a `for` loop with and without an increment, a nested `while` with `next` inside a switch case, cleanup of nested locals, and compile errors for a missing semicolon or an absent enclosing loop.
