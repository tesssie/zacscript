# Add structured exceptions and selective recovery

**Status** Implemented for structured exceptions, bounded retry and diagnostics. [ADR 0017](0017-managed-scopes-with-use.md) covers cleanup. Result types remain a separate proposal.

## Why I want exceptions in Zacscript

I agree with [Uncle Bob](https://www.oreilly.com/library/view/clean-code-a/9780136083238/chapter03.xhtml) that I should be able to read what a function does without working through a series of error codes. I also agree with [Martin Fowler](https://martinfowler.com/articles/replaceThrowWithNotification.html) that when I ask a user to fill in a form, I should expect some answers to be wrong. Why throw an exception for the first mistake when I can show the user everything they need to correct in one go?

For me, the difference is simple. If I ask the bank whether I can withdraw 500 and it says no, I got an answer. If the bank times out after I submit the withdrawal, I don't know whether the money left my account. **I need to check what happened before I try again.** Returning `false` for both cases loses the one detail I need to recover safely.

That's what I want Zacscript to help me express. When I write `rescue`, I want to be able to say which failure I'm expecting and what I can do about it. If I can't answer that second question, I'd rather leave out the handler and let the caller decide.

## Decision

Extend [begin, rescue and retry](0002-add-begin-rescue-and-retry.md) with named exception classes, `raise`, selective handlers and cause chains. Match by class identity without inheritance. Keep ordinary outcomes as return values and [contract violations](0014-add-function-contracts.md) outside `rescue`.

**If I want to ignore a failure, I have to name it.** Reject empty handlers at compile time. Allow `ignore;` only as the entire body of a named rescue. This rule applies in every mode, even without `-lint` or with contracts disabled.

Run the [receipt example](../../testdata/exceptions.zac) with `go run . testdata/exceptions.zac`. [ADR 0016](0016-opinionated-compiler-and-safe-refactoring.md) explains when to block compilation, warn or suggest a safe edit.

## A missing price and a broken price are different failures

```text
fun price(catalog, key) {
    begin {
        return catalog[key] * 2;
    } rescue {
        return 0;
    }
}

var catalog = HashMap();
catalog["book"] = "bad data";
print price(catalog, "missing"); // 0
print price(catalog, "book");    // 0
```

This catch-all discards the reason. A missing product and a multiplication error both look like a free product. `-lint` reports EH002 here. `rescue KeyError` would let the arithmetic error propagate.

If absence is expected, the simplest fix already works: check `has(catalog, key)` and return `nil` for a missing price. Let invalid arithmetic fail. Exceptions matter when the failure originates deeper in a call chain and the intermediate functions have no useful recovery to offer.

## Why choose exceptions when Go and Rust do not?

Consider `checkout → quote → loadCatalog`. A missing catalog file prevents the quote. Only `checkout` knows whether a cached quote is acceptable.

| Language | What happens in `quote`? | What does the caller know? |
|---|---|---|
| Go | Inspect `err`, then handle it or explicitly return it, optionally adding context with `%w`. | An `error` return advertises possible failure. Go permits ignoring it. |
| Rust | `load_catalog()?` extracts success or returns a compatible error from `quote`. | `Result<Quote, E>` makes failure part of the type. Using a `Quote` requires obtaining the success value. Ignoring a `Result` normally warns. |
| Ruby | A raised exception passes through `quote` unless it handles it. | The signature need not mention failure. `rescue` can select exception classes. |
| Zacscript | Let the exception pass through `quote` unless that layer adds context. | The signature describes success. Document public failure kinds and handle only the ones the caller understands. |

The [Go FAQ](https://go.dev/doc/faq#exceptions) argues that `try`/`catch`/`finally` can complicate control flow and encourage treating routine failures such as failing to open a file as exceptional. Multiple returns let Go report a value and an error separately. [Panic and recover](https://go.dev/blog/defer-panic-and-recover) still provide exceptional control flow; `recover` operates in a deferred function during a panic. Go does not recommend panic as the ordinary API for a missing file.

[Rust's error model](https://doc.rust-lang.org/book/ch09-00-error-handling.html) distinguishes failures a caller can act on from broken assumptions. [`Result` and `?`](https://doc.rust-lang.org/book/ch09-02-recoverable-errors-with-result.html) make propagation concise while keeping it visible at the call and in the return type. `panic!` can unwind or abort. [`catch_unwind`](https://doc.rust-lang.org/std/panic/fn.catch_unwind.html) catches only unwinding panics and is not a general replacement for `Result`.

Zacscript already has stack unwinding and [Ruby-like recovery](https://docs.ruby-lang.org/en/master/syntax/exceptions_rdoc.html). Selective exceptions let a short script handle a failure once without changing every intermediate signature. The tradeoff is real: a call can exit early without a visible `?`. Keep protected blocks small, document failure kinds, preserve the original cause and warn about overly broad handlers. This is a choice about readability and responsibility, not a claim that exceptions are faster.

## Choose the mechanism by what the caller can do

| Situation | Mechanism | Example |
|---|---|---|
| A normal decision | Return a value, `nil`, or a named outcome | A withdrawal is declined. Return `false` if the reason doesn't matter. |
| An operation cannot complete | Raise a structured exception | The payment service timed out. A caller may retry a safe operation or show an error. |
| A programmer broke an agreement | `require` or `ensure` in checked runs | Declining a withdrawal changed the balance. No ordinary rescue. |
| An assumption must be checked on every run | Existing `assert` | A failed assertion remains rescuable for compatibility. |
| Invalid source or broken VM state | Stop compilation or execution | Neither a syntax error nor malformed bytecode is a script exception. |

Recoverability depends on the API. A product search can return `nil` when nothing matches. An order importer that must resolve every product can raise `UnknownProduct` for the same fact. Never rely on a removable contract to enforce required validation.

## Programmers can define exception classes without inheritance

```text
exception CatalogTimeout;
exception CatalogOffline;

exception UnknownProduct {
    init(key) { this.key = key; }
    description() { return "Missing product: " + this.key; }
}
```

The short form takes a message and an optional cause. The extended form uses ordinary class fields, methods and `init`; its default message is the class name. Reserve the diagnostic properties below. Only built-in and declared exception instances can be raised. A string, map or ordinary class instance with a `message` field is not an exception.

An open set of exception classes does not require a common superclass. Test whether a value is an exception for `raise`, compare exact class identities for a named rescue, and omit the filter to catch any rescuable failure. Neither shared method names nor delegation make two exceptions interchangeable.

## I name exceptions after the decision the caller has to make

Before I add an exception, I ask: **What will the caller do differently if I give this failure its own name?** That's the lesson I take from Michael Feathers in [Chapter 7 of *Clean Code*](https://www.oreilly.com/library/view/clean-code-a/9780136083238/chapter07.xhtml).

`PaymentError` tells me where something went wrong. It doesn't tell me whether I can safely ask for another payment. I'd design the payment API around these distinctions:

| What I know | What I report | How the caller can respond |
|---|---|---|
| The bank declined the card. | A normal `Declined` outcome | Ask for another payment method. |
| The provider was unavailable before the request was sent. | `PaymentUnavailable` | Offer to try again later. |
| The request went out, but I never received confirmation. | `PaymentStatusUnknown` | Look up the original transaction before considering another charge. |

I don't need a new exception for every message a provider sends me. If two failures call for the same action, I can give them one application-level name and keep the technical difference in `err.cause`. If all I know is that something failed, I should let the original exception travel up the stack rather than replace it with `Error("Something went wrong")`.

Here's how I'd fix the price example. The importer knows how to report an unknown product. It has no business deciding what a broken price is worth.

```text
fun importPrice(catalog, key) {
    if (!has(catalog, key)) {
        raise UnknownProduct(key);
    }
    return catalog[key] * 2;
}

begin {
    print importPrice(catalog, "missing");
} rescue UnknownProduct (err) {
    print err.description();
}
```

The missing product prints a message. Changing the key to `"book"` propagates `TypeError` instead. The handler cannot silently turn it into a zero price.

## Why I want Zacscript to reject an empty `rescue`

When I see `rescue { }` in a review, I can't tell whether someone made a decision or forgot to finish the code. This is one place where I want Zacscript to be opinionated. A warning is too easy to miss, especially when an AI has just made a failing test pass by hiding the failure.

Say I'm cleaning up a temporary file. If the file is already gone, my job is done. If I don't have permission to delete it, the file may still be there. I want the difference to be visible in the code:

```text
exception FileNotFound;

fun deleteIfExists(path) {
    begin {
        deleteFile(path);
    } rescue FileNotFound {
        // The file is already gone.
        ignore;
    }
}
```

`deleteFile` illustrates a future file API. Only `FileNotFound` counts as success here. A permission failure or a new exception added later still propagates. Keep the protected block small: `ignore;` applies to a matching exception from **any** call inside it.

| Handler | Compiler decision |
|---|---|
| `rescue { }` or `rescue FileNotFound { /* expected */ }` | **EH001:** Empty rescue. Comments don't count as statements. |
| `rescue FileNotFound { ignore; }` | Accept. Continue after the whole `begin` statement. |
| `rescue FileNotFound, AlreadyRemoved { ignore; }` | Accept if both names are declared and distinct. |
| `rescue { ignore; }` or `rescue (err) { ignore; }` | **EH005:** Name the exceptions you intend to ignore. Binding `err` doesn't narrow the match. |
| `rescue FileNotFound (err) { log(err); ignore; }` | **EH005:** `ignore;` must stand alone. To log and continue, use just `log(err);`. |
| `ignore;` outside a named rescue or inside a nested block | **EH005:** `ignore;` belongs directly in a named rescue. |

`ignore;` tells the compiler that I chose to accept this specific failure. The VM performs normal handler cleanup and continues. No new opcode, retry or rollback is needed. A handler that already does work can finish normally without `ignore;`. The compiler can reject an empty block; it can't prove that an arbitrary nonempty handler actually fixed the problem.

This deliberately breaks existing empty rescues. Ship the restriction together with named exception matching so programmers have a precise replacement. When migrating, remove the handler if the failure should propagate, implement recovery if needed, or name the one failure that can safely be ignored. Never replace an empty rescue with a dummy statement.

## When I'd use a catch-all

At the top of a scheduled job, I may need to record any exception that escapes so the operator knows which job failed. I still want the scheduler to see the failure. That's why the last line is `raise;`. If I remove `recordFailure(err)`, I can remove that whole catch-all and get the same propagation.

```text
fun loadCatalog() {
    begin {
        refreshCatalog();
    } rescue CatalogTimeout, CatalogOffline (err) {
        useRecentCatalogIfAvailable(err);
    }
}

begin {
    loadCatalog();
} rescue (err) {
    recordFailure(err);
    raise;
}
```

- Declare separate exceptions when callers need different recovery. List several names when they share one response. Map existing runtime failures to built-in exception classes such as `KeyError`, `IndexError`, `TypeError` and `AssertionError`.
- Try handlers in source order against the raised exception itself, never its causes. Keep `rescue { ... }` and add `rescue (err) { ... }` as optional final catch-alls. Neither catches compilation errors, contract violations or internal VM failures. If no handler matches, continue outward.
- Bind `err` only in its handler. A handler never catches itself. Bare `raise;` rethrows the current exception with its original trace. Bare `raise;` and `retry;` target the nearest lexical rescue in the same function. Reject them elsewhere.

If the fallback can't supply a recent catalog, it must report failure. A sibling `rescue` wouldn't catch a failure inside that fallback. That's why I put the job-level handler around `loadCatalog()`.

## Why I'd reject a redundant rethrow

If I write `rescue CatalogTimeout { raise; }` as the only handler, what have I added? The same exception already reaches the same caller with the same trace. I'd make that **EH004, a compile error in every mode**. If it's the last remaining handler, remove the `begin` and `rescue` together, keeping an ordinary block where needed to preserve local scope.

The compiler must read all the handlers before it decides. I'd keep this code:

```text
begin {
    importRow(row);
} rescue CatalogOffline {
    raise;
} rescue (err) {
    rejectRow(row, err);
}
```

I can reject a bad row and continue. If the whole catalog is offline, I want the caller to stop the import. Deleting the first handler would turn one outage into thousands of rejected rows. The rethrow makes a real decision here.

Keep EH004 narrow. Check only handlers whose sole statement is `raise;` or `raise err;` using that handler's original binding. Comments don't count as work. Reject a redundant group only if removing it sends every matched failure to the same destination with the same exception and trace. If the compiler can't establish that, accept the handlers.

If every handler only rethrows, report **one EH004 for the whole group**. Suggest keeping the protected body in braces and removing `begin` and all its handlers together. If a real fallback remains, keep every rethrow that shields a failure from it. [ADR 0016 shows both cases](0016-opinionated-compiler-and-safe-refactoring.md#what-i-expect-during-a-refactor).

## How I'd help someone fix EH004

Suppose I remove the catch-all from the import example. I haven't touched `rescue CatalogOffline`, but now the script won't compile. Telling me “unnecessary rethrow” alone leaves me guessing what changed. I want the compiler to point at `rescue`, explain why it's redundant, and show me the smallest safe edit.

```text
[line 3] Error at 'rescue': EH004: CatalogOffline propagates unchanged without this handler.
  Remove this handler and the matching 'begin'. Keep the body in braces to preserve scope.
```

If another handler remains, suggest removing **only** the redundant clause. Never suggest `ignore;`, `return false;` or a log statement as a way to silence EH004. Those edits change what the program does.

When I'm debugging, I may just want to see where an exception started. I'd use the original trace and `-trace` to inspect execution. If we add a debugger, I'd want a breakpoint on the exception itself. I shouldn't have to add a handler to inspect it. If I'm documenting a failure for callers, I'd put that information next to the function declaration.

When an AI adds `log(err); raise;`, I ask **who will read this log and what will they learn that the caller doesn't already know?** Recording a job ID at the job boundary can help. Printing the same message in five functions makes one failure look like five. The compiler can't tell those apart, so I leave that decision to review.

For a regression test, put an outer handler around the import. With the inner catch-all present, a catalog outage must reach the outer handler exactly once and reject zero rows. Remove the catch-all and expect EH004. Apply the suggested edit and check the same outcome, original failure line and trace. Also check that a local declared inside the old `begin` block still shadows an outer variable without changing it.

## What I want the compiler to warn me about

When I review code, especially code an AI wrote for me, I look at what changed inside `rescue`. A test can start passing because the code stopped reporting a failure. I'd like `-lint` to flag these patterns after a successful compile, without changing how the program runs.

| Proposed warning | Example | What I'd check |
|---|---|---|
| EH002: Catch-all hides the original failure. | `rescue { return 0; }` | Is zero a valid answer for **every** possible failure here? |
| EH003: Unconditional retry has no limit. | `rescue CatalogTimeout { retry; }` | What changes between attempts? When should I give up? |

Report the most specific warning once per handler. For EH002, start with catch-alls that return a literal fallback. Don't flag a catch-all just for recording context and rethrowing. I keep EH003 as a warning because a worker may deliberately keep trying until a service returns. The compiler can see there's no limit, but it can't decide how long the worker should wait or whether repeating the operation is safe.

```text
[line 4] Warning: EH002: Catch-all returns 0 for every failure.
  Name the exception you can handle or let the failure propagate.
```

**A mistake the compiler can prove should stop compilation.** A misspelled exception name, a duplicate filter, a handler after a catch-all, `retry(-1);` or a bare `raise;` outside `rescue` is an error even without `-lint`.

## Build, compilation and execution have different responsibilities

1. **Build the interpreter.** `go build .` compiles the Go compiler and VM into an executable. It does not read application scripts. Declaring a new exception in a `.zac` file requires no Go rebuild.
2. **Compile the script.** Zacscript compiles each file or REPL submission before executing it. Start with top-level exception declarations before use and immutable exception names. Retain successful declarations across REPL submissions and include them in `-test` setup. Resolve filters to exception declarations, reject unknown or ordinary class names, duplicate filters, unreachable handlers after a catch-all, invalid retry counts and misplaced `retry;` or `raise;`. Reject known non-exception operands of `raise`. A compile error prevents the entire submission from running. Do not require callers to list every possible failure in their signatures.
3. **Emit bytecode.** Extend the current `OP_TRY`/`OP_END_TRY` mechanism with ordered filter and handler targets, an optional exception binding and a retry entry point. Normal completion unregisters the handler and skips all rescue bodies. Keep recovery active even with `-contracts=false`.
4. **Execute.** Check dynamic `raise` operands at runtime and report `TypeError` for non-exceptions. Save the original trace before unwinding. Restore the chosen handler's frame and stack depth, remove that handler and bind the exception. A retry reinstalls the protected region. Falling through a rescue continues after the statement. Rethrow and exhausted retry go outward, never to a sibling catch-all. The compiler cannot predict a timeout, prove retry is safe or roll back prior writes.

## Preserve the cause when adding context

```text
exception OrderImportFailed;
begin {
    importPrice(catalog, key);
} rescue (err) {
    raise OrderImportFailed("Could not import row 17", err);
}
```

Expose read-only `kind`, `message`, `line`, `function`, `stack` and `cause`. Capture the origin at first raise, before discarding frames. `stack` records function names and source lines, innermost first. `cause` defaults to `nil`. A wrapper gets its own origin and retains the original error. Rethrowing an existing error preserves its origin. Never match on human-readable text.

Print one diagnostic with the original stack and cause chain only if the exception escapes. Preserve current unhandled script exit code 70, REPL recovery and documentation test isolation. Do not print automatically when a handler accepts an exception.

## Cleanup is a separate decision

[ADR 0017](0017-managed-scopes-with-use.md) introduced `use` so the resource author defines cleanup once. The earlier `defer` alternative below would require each caller to register cleanup explicitly.

`defer file.close();` means **remember to close the file when this function ends**. Leave it open for `readOrders`. Close it once before the caller receives either the orders or an error. If opening the file itself fails, we never reach the cleanup instruction. This syntax is not implemented yet.

```text
fun importOrders(path) {
    var file = open(path);
    defer file.close();
    return readOrders(file);
}
```

`open` and `readOrders` illustrate a future file API. Go-style `defer` runs at function exit. A caught error or `retry` inside the same function does not exit it. A `use` block inside the retried operation would release its resource before each new attempt.

If cleanup fails, run remaining cleanups. Preserve an already-propagating failure as primary and report cleanup failures alongside it. Otherwise propagate the first cleanup failure. Cleanup cannot turn a contract violation into a rescuable exception. No cleanup guarantee applies to a broken VM or abrupt process termination. `ensure` remains a removable postcondition, never a cleanup action.

## Why I keep the payment outside the retry block

`retry;` is already part of Zacscript. What worries me is how easy it is to put one extra line inside `begin`. Suppose I write this:

```text
exception DeliveryTimeout;
begin {
    var receipt = charge(order);
    deliverReceipt(receipt);
} rescue DeliveryTimeout {
    retry(3);
}
```

If the charge succeeds but receipt delivery keeps timing out, this code can call `charge` four times. A retry limit bounds the damage. It doesn't make the operation safe.

Before I write `retry`, I ask two questions: **Could the next attempt succeed? What if the last attempt already succeeded and I just missed the reply?** Here I'd move the payment outside the block and reuse the same receipt ID on every delivery attempt.

```text
exception DeliveryTimeout;
var receipt = charge(order);
begin {
    deliverReceipt(receipt);
} rescue DeliveryTimeout (err) {
    retry(3);
}
```

I'd make `retry(3);` mean three **additional** attempts after the first. On the fourth failure, rethrow the last exception to the enclosing handler. Require a positive integer literal. Reject `retry(0);` at compile time. If I want no further attempts, I can omit the handler or use `raise;` when propagation serves a purpose. Share the retry count across handlers of one protected invocation. Reset it when a fresh invocation begins. Keep existing unbounded `retry;` compatible.

`retry` restarts the entire protected body. It never undoes completed effects. The delivery service still needs to recognize a repeated receipt ID and avoid sending a duplicate. If the **payment** times out, I check its status using the original transaction reference. Retrying the receipt cannot settle that question.

## Delivery order and verification

1. **Error values and propagation.** Give each runtime failure a stable kind at its source. Extend the [existing VM handler stack](../../vm.go) to select a handler before unwinding, capture the trace on failure and keep errors reachable through garbage collection. Add catch bindings, filters, `raise` and cause chains together. Verify that the two price failures diverge, nested handlers preserve the origin, and rethrow works across calls. Test unhandled diagnostics, contracts, assertions and existing bare rescues.
2. **Explicit suppression and diagnostics.** Ship named `ignore;` and the empty-handler restriction together. EH001, EH004 and EH005 must stop compilation before any code runs, with or without `-lint`. Test empty and comment-only handlers, nested `ignore;`, both catch-all forms and mixed statements. Verify that a named ignore continues exactly once and that an unrelated exception reaches the outer handler. Check that EH002 and EH003 only warn under `-lint`. Test both direct rethrow forms, one diagnostic for a group of rethrows and a later catch-all that actually recovers. Verify that the catalog outage reaches the outer handler without rejecting a row and that logging then rethrowing stays legal. Test misspelled filters, ordinary classes, duplicate matches, catch-all ordering and two unrelated exceptions with identical methods.
3. **Bounded retries.** Reject zero and negative counts. Check success on the last attempt, exhaustion, nested loops and counter reset. Count charges separately from delivery attempts.

Automated edits belong to [ADR 0016](0016-opinionated-compiler-and-safe-refactoring.md). [ADR 0017](0017-managed-scopes-with-use.md) covers resource cleanup and its interaction with retry. Revisit `Result<T, E>` and exhaustive matching when Zacscript has the type support.

Division by zero is a separate arithmetic decision. Preserve today's floating-point behavior, including `1 / 0` producing positive infinity, in both checked and unchecked runs. Changing arithmetic or adding an exception hierarchy requires a separate decision.
