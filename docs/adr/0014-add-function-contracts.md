# Add optional contracts to functions and methods

**Status** Implemented

## Why types alone are not enough

The signature `fun takeLast(xs: [str]): str` tells us that the caller supplies a list of strings and gets a string back. [Zacscript's types](0011-add-optional-types.md) catch a list of numbers or a numeric return value. They cannot tell us whether the list is empty, which string the function should return, or how the list should change.

Suppose a refactor replaces `return pop(xs);` with `return remove(xs, 0);`. Both implementations type-check. Both shorten the list by one. Both pass a test with a single item. Only one returns `"blue"` for `["red", "blue"]`.

Bertrand Meyer describes this problem in [*Building bug-free O-O software: An introduction to Design by Contract*](https://archive.eiffel.com/doc/manuals/technology/contract/), especially sections 2–3 and 6–7. His dictionary example separates what the caller must supply from what the insertion routine promises in return. Stating those obligations helps programmers agree on behavior before choosing an algorithm. Checking them helps locate a defect when the implementation changes. See also Meyer's [*Applying “Design by Contract”*](https://doi.org/10.1109/2.161279), IEEE Computer, October 1992.

## Decision

Use Eiffel's `require` for the caller's obligation and `ensure` for the function's guarantee. Both are optional, with or without type annotations. Write all `require` clauses first, then all `ensure` clauses, before the body does any work. Keep the always-on [assertion rule](0010-add-assertions.md) unchanged.

| Run | Check contracts? |
|---|---|
| `go run . testdata/contracts.zac` | No |
| `go run . -contracts testdata/contracts.zac` | Yes |
| `go run . -debug testdata/contracts.zac` | Yes |
| `go run . -test testdata/contracts.zac` | Yes, in every documentation test |
| `go run . -test -contracts=false testdata/contracts.zac` | No, but each `assert` still runs |

An explicit `-contracts=true` or `-contracts=false` takes priority over `-debug` and `-test` regardless of flag order. `-trace` shows the instructions for the selected mode. The choice applies when Zacscript compiles the script or REPL input. You don't need to rebuild the Go interpreter.

## Example: undo the most recent edit

```text
/// var xs = ["red", "blue"]; assert takeLast(xs) == "blue"; assert xs == ["red"];
fun takeLast(xs: [str]): str {
    require len(xs) > 0;
    ensure len(xs) == old(len(xs)) - 1;
    ensure result == old(xs[len(xs) - 1]);

    return pop(xs);
}
```

The caller promises a nonempty list. The function promises to remove one item and return the original last string. The example also checks what remains. The two postconditions alone would miss an implementation that returned the right string but changed the remaining items. Keep [executable examples](0012-add-tests-in-comments.md) alongside contracts.

## When to use a contract

Use a contract when a rule should survive a change of implementation and breaking it would mean a programmer made a mistake. Examples include a rejected withdrawal leaving the balance unchanged, a queue returning its oldest entry, or a dictionary replacement preserving its size. Skip clauses that repeat a type check or merely copy the implementation.

| Question | What to write |
|---|---|
| What values can cross this boundary? | A type such as `[str]` or `str?` |
| What should happen if an empty list is a legitimate input? | `if (len(xs) == 0) return nil;` in a function returning `str?` |
| Has an internal caller already established that the list is nonempty? | `require len(xs) > 0;` to check that agreement |
| Did the function return the original last item? | `ensure result == old(xs[len(xs) - 1]);` |
| Must a failed assumption stop this path in every mode? | `assert` with its existing runtime error and `rescue` behavior |

**Deleting the clauses must leave a correct program correct.** Keep input validation, authorization, expected business decisions and required side effects in ordinary code. If a caller can legitimately receive an empty list, handle that case before calling `takeLast`. Disabling `require` does not disable `pop`'s own empty-list error.

## What happens when we call `takeLast`?

The caller must establish that the list is nonempty. It need not repeat an `if` when it already knows that.

```text
fun undo(history: [str]): str? {
    if (len(history) == 0) return nil;
    return takeLast(history);
}

print undo([]);                   // nil: no call to takeLast
print takeLast(["red", "blue"]);  // blue: already known to be nonempty
```

| Call | Contracts on | Contracts off |
|---|---|---|
| `undo([])` | The `if` returns `nil`. | Same. |
| `takeLast(["red", "blue"])` | `require` passes. Save `2` and `"blue"`. After `pop`, both `ensure` checks pass. Return `"blue"`, leaving `["red"]`. | `pop` returns `"blue"`, leaving `["red"]`. No captures or contract checks. |
| `takeLast([])` directly | Report a caller violation before reading the old last item or running `pop`. | `pop` raises `Cannot pop from an empty list.` |
| `takeLast(["red", "blue"])` with the faulty `remove(xs, 0)` | The length check passes, but the result check reports a function defect. The caller gets no result. The list is already `["blue"]`. | The caller gets `"red"` and the list is `["blue"]`. No error signals the mistake. |

## Example: a declined withdrawal must leave the balance alone

A customer can ask for more than the account holds. Using `require cents <= this.balance;` would blame the caller for a legitimate request. Instead, return `false` and check what happened to the money on **both** return paths.

```text
class Account {
    init(cents: num) {
        ensure this.balance == cents;
        this.balance = cents;
    }

    withdraw(cents: num): bool {
        ensure this.balance == old(this.balance) - (result ? cents : 0);
        if (cents <= 0 or cents > this.balance) return false;
        this.balance = this.balance - cents;
        return true;
    }
}
```

With 500 cents, withdrawing 125 leaves 375. A subsequent request for 400 returns `false` and must leave 375. If a refactor deducts money before declining, `ensure` reports the defect. It cannot undo the deduction. Run the [examples and their seven tests](../../testdata/contracts.zac) with the commands above.

## Execution rules

1. Check `require` clauses in source order after parameter checks and before the body. A failed precondition points to the caller. Only then capture each `old(expression)` by value, once per call, even if a short circuit later skips its use.
2. Run the body normally. On each successful exit, check the return type, then evaluate `ensure` clauses in source order before handing the result to the caller. `result` denotes the actual return value, including `nil` for an ordinary bare return or fallthrough, and the instance for an initializer. An escaping runtime error skips postconditions. A failed postcondition points to the implementation. No check rolls back a mutation.
3. `old` is valid only in a postcondition. `old(len(xs))` saves a number. `old(xs)` saves a reference to the same [mutable list](0013-add-lists.md), so `len(old(xs))` reads its current length. No implicit deep copies.
4. Keep expressions observational. Start with literals, parameters, `this`, constants, field and index reads, ordinary non-assigning operators and trusted queries such as `len` and `has`. Reject mutations and arbitrary calls in every mode. A shadowed `len` is not a trusted query. Reject a query if the compiler cannot establish its identity.
5. Report the failed clause, routine, source location and caller. A violation fails the current debug submission or documentation test. Ordinary `rescue` must not turn a debug-only check into an application recovery path. Preserve the original diagnostic if evaluating a clause itself fails and identify the clause.

## Compiler and VM

The compiler parses and validates clauses in every mode. It rejects known non-Boolean conditions, assignments and arbitrary calls. The VM checks dynamically typed conditions when monitoring is on. Neither step proves that every future call satisfies the contract. The compiler binds `len` and `has` directly to the native functions so a later REPL redefinition cannot inject a side effect.

With monitoring on, the compiler emits entry checks and captures into the function and saves the `ensure` instructions for one shared exit block. Hidden stack slots hold `result` and the captures, so recursion and garbage collection work as for other locals. `OP_CHECK_RETURN` validates each return before it jumps to that block. `OP_FINISH_RETURN` delivers the value and releases the frame. `OP_CONTRACT` identifies the active clause so even a failed index read reports its context and bypasses `rescue`.

With monitoring off, the compiler uses a temporary chunk for validation and discards it. The executable function has no contract instructions, diagnostic constants, hidden locals or mode tests. Compilation still costs time and temporary memory. Required type and bounds checks remain. Compare `-trace` with `-trace -contracts` on the same file to see the difference.

## Alternatives and consequences

Ordinary `if` statements express different outcomes. Manual `assert` statements can check the same properties, but require hand-written captures and checks on each return path. Always monitoring every contract would catch more production defects, but checking sortedness before every binary search would turn a logarithmic operation into a linear one. Optional monitoring trades that detection for predictable execution cost. Passing tests does not prove that an unchecked call is safe.

We chose Eiffel's verbs over [C++26](https://wg21.link/P2900R14)'s `pre` and `post` so a clause reads as a responsibility. Class invariants, delegation rules, smart type narrowing, division by zero and formal proof are separate decisions.

## Verification

- Run the example in all modes. Substitute `remove(xs, 0)` and confirm the two-item case fails the result postcondition in debug and test modes, while a singleton still passes. Confirm empty input fails the precondition before mutation in checked runs.
- Cover early returns, fallthrough, nested and recursive calls, captured references under GC, escaping errors and a violation inside `begin`/`rescue`. Verify callers cannot swallow violations.
- Reject malformed and side-effecting clauses in every mode. Include assignments, `pop(xs)` inside a clause and a user-defined `len`. Check ordinary uses of `require`, `ensure`, `old` and `result` as names.
- Compare normal bytecode, constants and local slots with the same function stripped of clauses, allowing for source line differences. Compare output and mutations for valid calls in both modes. Keep existing `assert`, type errors and bounds checks active in both.
