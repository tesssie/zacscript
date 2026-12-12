# Preserve failures during recovery and cleanup

**Status** Implemented. See the [language guide](../language-specification.md#handle-only-the-failures-you-understand) for migration notes.

## Why I want the original failure to survive

Suppose an order times out. I try to record the timeout, but the log is full. If the only error I see is “Log full”, I know why logging failed. I still don't know which order needs my attention.

I would first ask whether this function needs a rescue at all. If it can't recover or add useful information, let the exception travel to a caller that can. But even necessary work, such as rolling back a transaction, can fail. I want Zacscript to keep that evidence without asking every caller to put another rescue inside the first one.

## Decision: expose two relationships

| Question | Read-only property | When absent |
|---|---|---|
| Which earlier failure did this one wrap or arise while handling? | `err.cause` | `nil` |
| What else failed as `use` released resources? | `err.cleanupFailures` | An empty list |

Keep `cause` for both explicit and automatic links, as Ruby does. Record the distinction internally so [ADR 0020](0020-source-aware-diagnostics-and-stack-traces.md) can label the relationship accurately. There is no public `context` or `suppressed` property. No new keywords are needed.

### A failure in recovery becomes the new exception

```javascript
exception OrderTimeout;
exception LogFull;

fun recordFailure() {
    raise LogFull("Cannot append to order log");
}

begin {
    begin {
        raise OrderTimeout("No reply for order 42");
    } rescue OrderTimeout {
        recordFailure();
    }
} rescue LogFull (err) {
    print err.kind;  // LogFull
    print err.cause.kind; // OrderTimeout
}
```

The logger failed **while handling** the timeout. The timeout did not fill the log. If the caller instead writes `raise OrderFailed("Could not save order 42", err);`, the programmer is explicitly saying **caused by**. An explicit cause wins, even when a different failure is active. Keep the existing cause intact and never append unrelated errors to its chain.

Attach an automatic cause only on the first raise of a different exception without a cause. Use the innermost active rescue, even in a function it calls. A bare `raise;` or raising the same instance again preserves its identity, first trace and existing links. Restoring an outer rescue must also restore its original error, even if the inner handler reassigned its binding.

### A failure in cleanup stays with the operation that failed

This example simulates a transaction. It requires no database library.

```javascript
exception WriteTimeout;
exception RollbackFailed;

class Transaction {
    acquire() {}
    release(error) {
        if (error != nil) raise RollbackFailed("Connection lost");
    }
}

begin {
    use Transaction() {
        raise WriteTimeout("No confirmation for order 42");
    }
} rescue WriteTimeout (err) {
    print err.kind; // WriteTimeout
    print err.cleanupFailures[0].kind; // RollbackFailed
}
```

If the body succeeds and release fails, propagate the release exception, cancelling any pending return or jump. If an exception is already escaping, keep it primary and attach each escaping release failure in execution order, innermost first. Continue releasing outer scopes. If release handles its own error, there is nothing to attach. A release that rethrows the primary does not create a second failure.

Return a fresh list containing the actual exceptions, including their own causes and traces. Changing that list must not change later diagnostics. [Exception families](0018-classify-errors-with-exception-families.md) and ordinary rescue filters match only the propagating exception. An enabled contract violation anywhere in the escaping failure remains fatal and bypasses rescue.

### A retry limit must be checked before successful cleanup

Previously [the compiler](../../rescue.go) closed scopes before [the VM](../../vm.go) checked the retry budget. A `use` surrounding `retry(1);` inside the rescue received `nil` twice. A failing final release could replace the original error.

Check the budget while the original failure and managed scopes are still active. If another attempt is allowed, exit the crossed scopes with `release(nil)` and restart only if cleanup succeeds. On exhaustion, propagate the last failure through those scopes using `release(error)`. Skip handlers that the retry would leave, so they cannot intercept exhaustion. Preserve the existing meaning of `retry(1)`: one additional attempt.

`OP_RETRY` checks the limit. `OP_COMMIT_RETRY` counts the restart immediately before jumping back to the protected body. A failed release cancels that jump. If an intervening handler recovers from the cleanup failure, the unused attempt is still available. The [regression tests](../../recovery_test.go) cover both cancellation and exhaustion.

Keeping evidence does not establish that repeating an operation is safe. This decision does not automatically block every retry after a cleanup failure. A failed metrics flush and an unconfirmed rollback need different responses. For transactions, check the outcome before repeating a write. Decide any new retry restriction separately.

## What changes in the VM

1. Use the hidden original exception saved by [the rescue compiler](../../rescue.go). Track the active handler's frame and stack slot across calls. Restore the previous context on fallthrough, return, `next`, retry and exceptional exit. Do not rely on a mutable user binding.
2. Extend [exception information](../../exceptions.go) with the origin of the cause link and replace cleanup strings with exception references. During release, don't automatically link a secondary failure back to the primary. If a user explicitly supplies that back-reference, preserve both failures and let the formatter mark the repeated object instead of recursing. Never create an automatic cause cycle.
3. Both the [collector](../../gc.go) and the VM follow causes and cleanup failures. Before linking an unraised exception that someone already used as a cause, the VM checks whether the rescued error already reaches it. Fresh errors skip that search. After a contract violation the VM also checks linked failures for fatality, even if a wrapper predates the violation.

## Regression checks

- Raise inside a helper called from rescue, then outside rescue. Only the first failure should acquire an automatic cause. Test nested rescues, explicit causes, binding reassignment and rethrows.
- Fail two releases after a failed body. Check identity, order, traces, mutation of the returned list, repeated references and collection under both collectors.
- Put `use` inside a rescue around `retry(1);`. Expect `nil` on the first exit and the original error on the second. Fail the second release and verify the original still reaches the outer handler.
- Check cleanup after a successful return, a failed contract and an ordinary failure with contracts disabled. Run the examples through the CLI and check both caught and uncaught reports.

## Inspiration

[Michael Feathers in *Clean Code*, chapter 7](https://www.oreilly.com/library/view/clean-code-a/9780136083238/chapter07.xhtml) asks for enough context to understand the operation. [Martin Fowler's validation example](https://martinfowler.com/articles/replaceThrowWithNotification.html) shows how stopping dependent work avoids a second failure. Neither prescribes this VM design. I borrowed the single public cause from [Ruby](https://docs.ruby-lang.org/en/3.3/Exception.html), the distinction between deliberate wrapping and accidental failure from [PEP 3134](https://peps.python.org/pep-3134/), and preservation of cleanup failures from [Java](https://docs.oracle.com/en/java/javase/21/docs/api/java.base/java/lang/Throwable.html).
