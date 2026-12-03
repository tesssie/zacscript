# Add begin, rescue, and retry

**Status** Proposed

## Context

Some runtime errors can be recovered by changing state and trying the current operation again. An exception handler can make that choice locally, including when the operation is part of a loop.

## Proposed syntax and behavior

```text
beginStmt → "begin" block "rescue" block ;
retryStmt → "retry" ";" ;
```

Run the `begin` body once. If it succeeds, skip `rescue`. If a recoverable runtime error escapes the body, leave the body's scope and execute the associated `rescue`. If `rescue` reaches its end, execution resumes after the entire statement. Errors raised in a rescue body propagate to an enclosing active handler or end execution with the usual runtime diagnostic.

`retry` is valid inside a lexically enclosing `rescue` and restarts its matching `begin` body. It reinstalls that body's handler so another failure can be rescued. Inside a loop, the current iteration stays active and the increment runs when the loop body finishes. The retry discards locals from the scopes it exits. Changes to surviving variables and other completed side effects carry forward.

## Example

```text
for (var i = 0; i < 2; i = i + 1) {
  var value = false;
  var attempted = false;

  begin {
    print value + 1;
    print "processed";
  } rescue {
    if (i == 0 and !attempted) {
      attempted = true;
      value = 10;
      retry;
    }
    print "skipped";
  }
}
```

The first iteration fixes the invalid operand and starts the protected body again. It prints `11` and `processed`. The second iteration prints `skipped` from the rescue body, then the loop finishes normally.

## Compiler and VM

1. **Register the handler.** Emit a handler-entry instruction before the protected body. Backpatch its forward offset to the rescue body. When the VM runs it, record the rescue target and the current value-stack height in a separate handler stack. On normal completion, remove the handler and jump past the rescue. In the disassembler, show the handler's target like a forward jump.
2. **Dispatch recoverable errors.** Route Zacscript runtime errors such as invalid operands and undefined globals through a common path before printing a diagnostic. On a handled error, remove the innermost handler, clear and truncate the value stack to its saved height, and resume at its rescue target. Keep the existing diagnostic for unhandled errors. Invalid bytecode still returns a VM error.
3. **Compile retry.** Track the protected entry point, live local count, and active handler depth for each enclosing rescue. Emit cleanup for the locals and handlers crossed by the jump, then reuse the backward jump to the handler-entry instruction. Registering the handler again makes repeated attempts behave like the first attempt. A `retry` outside a rescue is a compile error.
4. **Integrate loop exits and reset handler state.** Record the active handler depth at each [`next` target](0003-add-next-for-loops.md). When compiling `next`, remove handlers for protected regions the jump exits. Clear the handler stack when the VM starts a new chunk.

Any stack restoration must keep the VM's stack slice and `StackTop` in sync. Scope cleanup emitted for a jump affects that execution path. The compiler still needs its local declarations and handler depth when compiling the rest of the enclosing body.

## Alternatives and tradeoffs

Explicit status checks and an ordinary loop can express retries with the existing control flow when the operation returns a status. A rescue handler lets runtime errors transfer control directly to recovery code. It adds VM state and requires cleanup on every exit that crosses a protected region.

The first version catches language runtime errors with a single rescue clause. Typed catches, exception values, and `ensure` would add separate semantics. A retry can run forever if the handler always retries and the operation keeps failing. Code can bound attempts with a counter declared outside the protected body.

## Verification

- Check normal completion, handled and unhandled errors, and propagation when a rescue itself fails.
- Verify that retry repeats the whole body, preserves outer updates, and can catch a second failure.
- Verify that retry inside a for loop repeats the same iteration, cleans up nested locals, and leaves the loop increment to the end of the iteration. Include a loop nested inside a protected region that must retain its outer handler.
- Verify that next exits a protected region without leaving its handler installed, and keeps handlers for regions enclosing the target loop.
- Check that nested rescues use the nearest lexical retry target, that invalid uses report compile errors, and that VM reuse starts with an empty handler stack.
