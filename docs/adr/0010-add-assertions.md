# Add assertions

**Status** Implemented

## Principle

> **Trust but verify.** A Zacscript program hands work to functions, methods and [delegates](0009-add-delegation.md) without proving anything in advance, and checks the result wherever the programmer says it matters.

This ADR adds the basic check, `assert`. [ADR 0011](0011-add-optional-types.md) adds types the TypeScript way, which are checks the language writes for you, and [ADR 0012](0012-add-tests-in-comments.md) adds tests written as assertions in comments. Together they are the minimal form of verification. Proving programs correct before they run, as Verus, Gobra and VeGo do, is a possible later step (see Alternatives).

## Context

Zacscript has no way to state an assumption. A wrong value passes silently until something else fails, often far from the mistake. In this program the balance goes negative with no error:

```text
class Account {
  init(balance) { this.balance = balance; }
  withdraw(amount) { this.balance = this.balance - amount; }
}
var acct = Account(100);
acct.withdraw(500);
print acct.balance;   // prints: -400
```

Most languages have an assertion statement. Python's `assert` and C's `assert` macro both disappear in optimized builds (`python -O`, `-DNDEBUG`), so a program that passed its tests can run unchecked in production. Rust's `assert!` always runs, and only `debug_assert!` is removed.

## Syntax and behavior

```text
statement  → assertStmt | ... ;
assertStmt → "assert" expression ( "," STRING )? ";" ;
```

```text
withdraw(amount) {
  assert amount > 0, "amount must be positive";
  assert amount <= this.balance;
  this.balance = this.balance - amount;
}
```

- `assert` evaluates its condition every time the statement runs. If the condition is falsey (`false` or `nil`, the existing truthiness rule), it raises a runtime error. Otherwise it does nothing.
- With a message, the error is `Assertion failed: amount must be positive.` A period is added unless the message already ends in `.`, `!` or `?`.
- Without a message, the error repeats the condition's source text: `Assertion failed: amount <= this.balance.` The compiler copies that text from the source when it compiles the statement, joining a condition written over several lines onto one line.
- The message is a string literal. Zacscript has no way to turn a number into text yet, so a computed message would rarely work. Once string interpolation lands, the message can become any string expression (see settled question 2).
- A failed assertion is an ordinary runtime error. It prints the line and call frames like any other, ends the program with exit code 70, and `begin`/`rescue` can handle it (see settled question 1).
- `assert` is a statement, not an expression, so `var ok = assert x;` is a compile error. It may appear anywhere a statement may, including at the prompt.

### No off switch

No flag, environment variable or build mode removes or skips `assert`. `-trace` and `-lint` only add output. This is the point of the principle: an assertion that might not run is not a check anyone can rely on.

## Compiler and VM

1. **Scanner.** Add `TokenAssert` and recognize `assert` in the `a` keyword branch beside `and`. `assert` becomes a reserved word. Nothing in the repository uses it as a name.
2. **Statement starts.** Add `TokenAssert` to the declaration-start lists in `compile`, `synchronize` and `parsePrecedence`, as for every statement keyword.
3. **Compiling.** `assertStatement` records the condition's source text, compiles the condition, and emits a new `OP_ASSERT` with a 24-bit operand: the constant-pool index of the message, either the given string or `Assertion failed: <source text>.` built at compile time.
4. **VM.** `OP_ASSERT` pops the condition. If it is falsey, it raises the message as a runtime error through `handleRuntimeError`, so `rescue`, call frames and the error trailer work unchanged.
5. **Disassembler.** `OP_ASSERT` prints like the other constant-operand instructions.

No other instruction changes, and a passing assertion costs one condition and one instruction.

## Error messages

| Source | Message |
|---|---|
| `assert amount > 0, "amount must be positive";` with `amount` 0 | `[line 2] Runtime error: Assertion failed: amount must be positive.` |
| `assert amount <= this.balance;` failing | `[line 3] Runtime error: Assertion failed: amount <= this.balance.` |
| `assert;` | `[line 1] Error at ';': Expect expression.` |
| `assert x, 42;` | `[line 1] Error at '42': Expect a string message after ','.` |
| `assert x` | `[line 2] Error at end: Expect ';' after assertion.` |
| `var ok = assert x;` | `[line 1] Error at 'assert': Expect expression.` |
| `var assert = 1;` | `[line 1] Error at 'assert': Expect variable name.` |

## Alternatives and tradeoffs

- **The name `verify`.** It matches the principle and avoids Python's habit of removing asserts. `assert` is the word every programmer already knows, so Zacscript uses it, and the language guide states plainly that it never removes one.
- **Removable in optimized builds, as in Python and C.** Faster in production, but rejected by the principle.
- **An `assert()` built-in function.** It needs no new keyword, but it cannot show the condition's source text, and it would evaluate the message on every call.
- **Contracts with `requires` and `ensures`.** These name whose fault a failure is, as in Eiffel. They are a larger change and can be built on `OP_ASSERT` later.
- **Proving assertions before the program runs.** Tools such as Verus, Gobra and [VeGo](https://arxiv.org/abs/2608.22630) prove conditions for every input with a solver. VeGo's "gradual mode" is the model for a later step: prove what it can, and keep a runtime check for every assertion it cannot prove. Programs written with this ADR would not need changing. That step needs types, whole numbers and a syntax tree first.

## Consequences

Programs can state the assumptions they depend on, and a broken assumption stops the program at the line that states it, not wherever the bad value causes trouble later. `assert` becomes a reserved word. ADRs 0011 and 0012 build on this ADR.

## Language guide changes

Add a "Check assumptions with `assert`" section under Error handling, add `assert` to the reserved words, and add two rule identifiers:

| Rule | Covers |
|---|---|
| ASSERT-01 | `assert` evaluates its condition every time it runs and raises a runtime error when the condition is falsey; no setting skips it |
| ASSERT-02 | The error uses the given string message, or the condition's source text; `rescue` can handle it like any runtime error |

## Verification

Add `TestCLI` rows for a passing and a failing assertion, each message form, a failure inside a nested call with its call frames, `rescue` handling a failure, `nil` and `0` conditions (truthiness), and each compile error in the table. Extend `TestScannerKeywords` with `assert`, and add a smoke check that rescues a failed assertion.

The implementation added these as six `TestCLI` rows, one of them a script whose condition spans two lines and which exits with code 70, plus two smoke checks.

## Size

About 40 lines of Go: 5 in the scanner, 20 in the compiler, 10 in the VM and 5 in the disassembler. Tests add about 40 lines and the guide about 30. Roughly one day of work.

The implementation came to about 50 lines of Go, close to the estimate.

## Settled questions

1. **`rescue` can handle a failed assertion,** as in Python and Eiffel. The check still always runs, and recovering from it is visible code.
2. **The message stays a string literal for now.** Once string interpolation lands, it can become any string expression evaluated only when the assertion fails. That is a separate change.
3. **The principle is "Trust but verify" alone.** The earlier line about Zac, "Delegate the work, never the checking", is dropped.
