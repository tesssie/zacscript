# Manage resource lifetimes with `use`

**Status** Proposed. Zacscript does not support `use` yet. This is the proposed alternative to the `defer` sketch in [ADR 0015](0015-add-structured-exceptions.md).

## Why I want `use`

Suppose I want to turn on detailed logging for one order. I save the current setting, turn logging on, process the order and put the setting back. Then someone adds an early return:

```text
fun inspectOrder(settings, orders) {
    var previous = settings.verbose;
    settings.verbose = true;
    if (len(orders) == 0) return nil;
    var order = orders[0];
    settings.verbose = previous;
    return order;
}
```

The empty list returns `nil`, exactly as expected. The bug shows up **on the next order**, which now runs with detailed logging enabled. Adding `rescue` won't fix it. Returning `nil` isn't an exception. Garbage collection won't fix it either. The application still needs the settings object.

I want to say **use this setting only while doing this work**. The person who writes the logging utility knows how to restore the previous setting. Why should every caller have to remember how to undo it, or revisit every exit path when they refactor?

## Decision: the caller chooses the scope, the class defines cleanup

Introduce one statement, `use`, with an optional local name after `as`. Keep `as` contextual. `acquire` and `release` are ordinary methods. An ordinary class can participate by providing both methods with the required argument counts. This agreement is called a **context manager protocol**. It needs no inheritance, new `resource` declaration or closures.

```text
use managerExpression {
    // Work that needs this context.
}

use managerExpression as value {
    // Work that also needs the value returned by acquire().
}
```

Here's what I want the caller to write:

```text
fun inspectOrder(settings, orders) {
    use VerboseLogging(settings) {
        if (len(orders) == 0) return nil;
        return orders[0];
    }
}
```

And here's what I write once in the logging utility:

```text
class VerboseLogging {
    init(settings) {
        this.settings = settings;
    }

    acquire() {
        this.previous = this.settings.verbose;
        this.settings.verbose = true;
        return this.settings;
    }

    release(error) {
        this.settings.verbose = this.previous;
    }
}
```

If I write `use VerboseLogging(settings) as active`, `active` refers to the settings object. The VM still calls `release` on the **original `VerboseLogging` object**. Restoring the previous value matters: an inner scope must leave logging on if its caller already enabled it.

Use this pattern for paired actions such as opening and closing a file, holding and releasing a lock, or starting and stopping a timer. Use an ordinary variable for a customer or a list. A plain block limits where a name is visible. A managed block also runs cleanup when execution leaves it.

## What happens when the block ends?

Evaluate the manager expression once. Resolve and retain both bound methods before acquiring anything. Call `acquire()` once. Only after it succeeds, register cleanup and optionally bind its result inside the block. The VM must call `release(error)` exactly once per successful entry, even if the caller changes the local binding.

| Event | Behaviour |
|---|---|
| The expression or method checks fail | Skip the body. No acquisition or release. |
| `acquire()` fails | Skip the body and propagate the failure. The manager owns any partial cleanup. |
| The body reaches `}` | Call `release(nil)` before the next statement. |
| `return` leaves the block | Evaluate the result once, call `release(nil)`, then continue returning. |
| `next` or `retry` leaves the block | Call `release(nil)` before jumping. Re-entering the block acquires again. |
| A handler **inside** the block recovers | Keep the context active. The work hasn't left the block. |
| An exception escapes | Call `release(err)` before an outer rescue runs. Preserve the original exception and trace. |

Release nested contexts from the inside out. A return value from `release` never suppresses a failure. Only [explicit recovery](0015-add-structured-exceptions.md) can do that. If release fails during a normal exit, cancel the pending return or jump and propagate the failure. If another failure is already escaping, keep it primary and report cleanup failures alongside it. Continue releasing outer contexts in either case.

[Contract checks](0014-add-function-contracts.md) can be disabled. Cleanup cannot. Check a function's postconditions after its managed scopes have closed successfully. A contract violation inside a scope must still trigger cleanup without becoming rescuable. Pass a non-`nil` failure description to `release` on that path; the precise representation needs agreement before implementation. Abrupt process termination and a broken VM are outside this guarantee.

## Why a transaction needs an extra decision

Imagine this future database API:

```text
use db.transaction() as tx {
    tx.withdraw(from, amount);
    if (tx.isClosed(to)) return false;
    tx.deposit(to, amount);
}
```

The programmer returned halfway through a transfer. `release(nil)` means no exception escaped. **It does not mean the transfer succeeded.** Committing whenever `error == nil` could debit one account without crediting the other.

For the first transaction API, I'd require an explicit `tx.commit()` after both writes. The manager rolls back a still-open, uncommitted transaction on exit, including early return. A lost commit reply requires checking the outcome before retrying. The database supplies atomicity. `use` only guarantees a cleanup attempt. Keep automatic commit and richer exit reasons out of the first version.

## Where the design comes from

| Inspiration | What I'd keep or change |
|---|---|
| [Python's `with` and PEP 343](https://peps.python.org/pep-0343/) | Separate the manager from the value it supplies. Unlike Python, don't let a cleanup return value hide an exception. |
| [Ruby's `File.open` block](https://docs.ruby-lang.org/en/master/File.html#method-c-open) | Let the library author write cleanup once. A Zacscript block keeps the caller's ordinary `return`, `next` and `retry` semantics. |
| [Kotlin's `use`](https://kotlinlang.org/api/core/kotlin-stdlib/kotlin.io/use.html) | Borrow the direct name and block lifetime. Kotlin provides a library function for closeable resources. We propose a statement that also supports temporary settings. |
| [Go's `defer`](https://go.dev/blog/defer-panic-and-recover) | Keep reverse cleanup order. I don't want callers to remember a separate cleanup line, or keep every file open until a loop's enclosing function returns. |

`finally` can express arbitrary cleanup, but each caller still has to write it. I'd start with one construct and revisit general cleanup only when we find a case the protocol cannot express cleanly.

## How I'd implement it in Zacscript

1. **Parse the statement.** In the [scanner](../../scanner.go) and [compiler](../../compiler.go), recognise `use expression [as name] { ... }`. Reserving `use` breaks existing identifiers with that spelling. Keep `as`, `acquire` and `release` valid as ordinary names elsewhere. Give the optional binding the same scope as a block local.
2. **Check the protocol before entry.** Follow [ADR 0016](0016-opinionated-compiler-and-safe-refactoring.md): reject a known invalid manager at compile time only when the compiler can prove it. For dynamic values, resolve callable `acquire()` and `release(error)` with normal method lookup, including delegation. Report a `TypeError` before acquisition if either is missing or has the wrong arity.
3. **Record successful entry.** Emit managed-scope entry and exit instructions in the [chunk](../../chunk.go). In the [VM](../../vm.go), keep the bound release method, owning frame and scope depth until exit. Use ordinary call frames for both methods. Mark a cleanup as started before calling user code so a failing `release` cannot invoke itself again.
4. **Unwind in lexical order.** Track the destination depth for `return`, `next` and [retry](../../rescue.go). Interleave cleanup with [exception handlers](../../exceptions.go) in nesting order. Today propagation discards frames and locals directly. First suspend that transfer, run only the cleanups it crosses, then resume it. A release failure must follow the handlers still in scope. Apply the same cleanup path before reporting an unrescuable contract violation.
5. **Keep suspended work alive.** Include managers, bound methods, pending results and failures in [both collectors' root traversal](../../gc.go). Show entry and exit in `-trace`. `-check` must never call either method.

## What I'd verify before accepting this design

- Reproduce the logging leak with an empty list. Verify restoration after normal completion, early return and a raised exception, starting with both `true` and `false`.
- Record nested events. Expect `enter A, enter B, exit B, exit A`. If B fails to acquire, only A releases. If B fails to release, A still releases once.
- Put `use` inside a retried `begin`, then reverse the nesting. Three attempts should produce three acquisitions in the first case and one in the second. Check `next` with the same distinction.
- Return a value different from the manager, change the local binding and force garbage collection. Verify the original manager releases once and the saved result survives.
- Check that a body failure survives a cleanup failure, an outer rescue sees the original trace, and contract failures bypass rescue without skipping cleanup.

**Limit of this proposal:** `use` guarantees cleanup once the programmer enters the block. It cannot stop someone from calling `acquire()` directly or keeping a reference after release. I would keep constructors free of resource acquisition and postpone mandatory ownership rules until we have a concrete resource API to test them against.
