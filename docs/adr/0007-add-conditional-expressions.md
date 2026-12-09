# Add conditional expressions

**Status** Proposed

## Context

Zacscript can choose between two statements with `if`/`else`, but it has no expression that chooses between two values. Code that needs a value from a choice writes a temporary variable:

```text
var label;
if (score >= 50) label = "passed"; else label = "try again";
```

`and`/`or` can imitate a choice (`score >= 50 and "passed" or "try again"`), but the result is wrong whenever the middle value is `false` or `nil`. C, JavaScript and Ruby provide `condition ? a : b`. Python writes `a if condition else b`, and Go deliberately has no conditional expression.

### Why the compiler rejects `?:` today

The parser already accepts the full syntax. Commit `2980767` ("Compile expressions and support tagged VM values") added it as "parser-only conditional syntax". It follows Crafting Interpreters chapter 17, challenge 3, which asks the reader to hook C's `?:` operator up to the clox parser and says "You don't have to generate any bytecode, just show how you would hook it up to the parser and handle the operands." Chapter 6's challenge asks the same question for the tree-walking jlox interpreter, which Zacscript does not use.

The pieces in `compiler.go` are:

- `precConditional` sits between `precAssignment` and `precOr`. `TokenQuestion` is registered as an infix operator at that precedence.
- `conditional()` runs after the Pratt loop has compiled the condition and consumed `?`. It compiles the middle operand with `parsePrecedence(precConditional)`, consumes `:` ("Expect ':' after the middle operand."), and compiles the final operand at the same precedence so `a ? b : c ? d : e` groups to the right. It records the first `?` token in `parser.firstConditional`.
- `finish()` checks `firstConditional` after a submission compiles without other errors and rejects the whole submission with `[line N] Error at '?': Conditional expressions cannot be executed yet.` (exit 65).

The rejection prevents wrong results. `conditional()` emits the condition, the middle operand and the final operand one after another with no jumps, so running that bytecode would evaluate every operand and leave three values on the stack. `TestCLI` pins this with "nested conditionals parse without executing", "conditional missing colon" and "conditional missing final operand".

## Syntax and behavior

```text
conditional → logic_or ( "?" expression ":" conditional )? ;
```

Evaluate the condition once. If it is truthy, evaluate only the middle operand. Otherwise evaluate only the final operand. The chosen operand's value is the result. Truthiness follows the existing rule: only `false` and `nil` are false, so `0 ? "yes" : "no"` gives `yes`.

```text
var score = 72;
print score >= 50 ? "passed" : "try again"; // prints: passed

var calls = 0;
fun count() { calls = calls + 1; return calls; }
print false ? count() : 0;                   // prints: 0
print calls;                                 // prints: 0
```

### Precedence and grouping

`?:` binds more loosely than `or` and more tightly than assignment, as in C and JavaScript:

| Source | Groups as |
|---|---|
| `x = c ? a : b` | `x = (c ? a : b)` |
| `a or b ? c : d` | `(a or b) ? c : d` |
| `c ? a : b or d` | `c ? a : (b or d)` |
| `a ? b : c ? d : e` | `a ? b : (c ? d : e)` |
| `a ? b ? c : d : e` | `a ? (b ? c : d) : e` |

The middle operand sits between `?` and `:`, so it can be any expression, including an assignment: `c ? x = 1 : y` means `c ? (x = 1) : y`, matching C and JavaScript. Today's parser rejects this with "Expect ':' after the middle operand." The plan changes the middle operand to `parsePrecedence(precAssignment)`.

The final operand stays at conditional precedence, so `c ? a : b = 1` remains a compile error, `Invalid assignment target.`, as in C. JavaScript reads it as `c ? a : (b = 1)`. Rejecting it avoids a line whose meaning depends on which language the reader knows, and `c ? a : (b = 1)` with parentheses still works. A conditional is never an assignment target itself.

## Compiler

Compile the conditional exactly like `ifStatement`, with expressions in place of statements:

```text
<condition>
OP_JUMP_IF_FALSE  else
OP_POP                     // discard the condition
<middle operand>
OP_JUMP           end
else:
OP_POP                     // discard the condition
<final operand>
end:
```

`OP_JUMP_IF_FALSE` leaves the condition on the stack, which is why both paths pop it, just as `logicalAnd`, `logicalOr` and `ifStatement` do. Each path leaves exactly one value, so the stack effect matches any other binary expression. No new opcode is needed, and the VM, disassembler and garbage collector need no changes.

In `compiler.go`:

1. Rewrite `conditional()` to emit the jumps above with `emitJump`, `patchJump` and `OpPop`. Compile the middle operand with `precAssignment` and the final operand with `precConditional`.
2. Delete `parser.firstConditional` and the rejection in `finish()`.
3. Keep `precConditional`, the `TokenQuestion` rule and the existing missing-`:` and missing-operand errors.

### Jump limit

Each branch is a forward jump with a 16-bit distance, so either operand can hold at most 65,535 bytes of bytecode. `patchJump` already reports `Too much code to jump over.` Pass the `?` token when patching the jump over the middle operand and the `:` token for the jump over the final operand, so the error points at the branch that is too large. Only generated code reaches this limit. Nesting does not add up: each conditional patches its own jumps.

### Interactions

- **Standalone-expression mode.** A submission that is only a conditional, with no `;`, prints its result in the REPL and in a file: `true ? 1 : 2` prints `1`. Today the same input reaches `finish(OpReturn)` and fails with the rejection error.
- **`switch`.** A conditional consumes its own `:`, so it works as a switch value or a case label: `case ready ? 1 : 2:` compiles the conditional, then the case's colon. Case labels without `?` are unchanged.
- **`begin`/`rescue`/`retry`.** A conditional contains no statements, so `next`, `retry` and `return` cannot appear inside it, and it installs no handlers. A runtime error in the chosen operand is rescued like any other. The handler already truncates the stack to its saved height, which discards a half-evaluated conditional.
- **Expression statements.** `ready ? start() : wait();` is a valid expression statement whose result is popped, like `start();` today.
- **`-lint`.** Undefined-global warnings are static, so names in both operands are still checked even though only one runs, as with `and` and `or`. Lint needs no change.
- **`-trace`.** Disassembly shows the existing `OP_JUMP_IF_FALSE`, `OP_POP` and `OP_JUMP` instructions.

## Alternatives and tradeoffs

- **Python's `a if c else b`.** It reads well but puts the value before the condition, adds `if`/`else` keywords in expression position, and would discard the existing parser work and tests.
- **`if` as an expression, as in Ruby and Rust.** `var label = if (c) "a" else "b";` unifies statements and expressions, but it needs block values and changes how statements are compiled, which is far larger than one operator.
- **A new opcode such as `OP_SELECT`.** It would evaluate both operands and pick one, breaking the rule that only the chosen branch runs. The jump sequence is already proven by `if` and `or`.
- **Keep rejecting it.** `and`/`or` cover some cases, but they give the wrong answer when the middle value is falsey, and the guide lists `?:` as a gap.

## Consequences

Programs can choose values inline, and the parser stops carrying syntax that only produces an error. The compiler loses one parser field and one special case in `finish()`. A conditional costs the same instructions as the equivalent `if`/`else`. Nested conditionals without parentheses are legal, so readability depends on style. A possible future `:=` token does not conflict: no expression starts with `=`, so a conditional's `:` is never directly followed by `=` in valid code.

## Language guide changes

- **Operator order.** Insert "Conditional: `?:`" between assignment and `or`. State that it groups from the right, that the middle operand may be an assignment, and that the final operand may not. Delete the paragraph saying `?:` is recognized by a parser exercise but rejected before execution.
- **Operators and comparisons.** Add a short "Choose a value with `?:`" subsection with the short-circuit and truthiness examples above.
- **What you cannot use yet.** Remove "conditional expressions such as `condition ? a : b`" from the interpolation bullet.
- **Rule identifiers.** Add two:

| Rule | Covers |
|---|---|
| EVAL-04 | The condition is evaluated once, only the chosen operand is evaluated, and only `false` and `nil` choose the final operand |
| EVAL-05 | `?:` sits between assignment and `or`, groups from the right, accepts assignment in the middle operand and rejects it in the final operand |

## Verification

Replace "nested conditionals parse without executing" in `TestCLI`: the same input, `1 + 2 ? 3 ? 4 : 5 : 6 ? 7 : 8`, should now print `4`. Keep the missing-colon and missing-operand rows. Add rows for:

- Each falsey and truthy condition kind: `false`, `nil`, `0`, `""`, an instance.
- Short-circuiting: a call with a side effect in the branch that is not taken never runs, checked through a counter.
- Every grouping in the precedence table above, with values chosen so a wrong grouping prints a different answer.
- `c ? x = 1 : y` assigning `x`, and `c ? a : b = 1` failing with `Invalid assignment target.`.
- A conditional in a `return`, a call argument, a `switch` value, a `case` label, and as a standalone expression without `;` in a file and in the REPL.
- A runtime error inside the chosen operand handled by `rescue`, with the program continuing correctly.
- An oversized middle operand and an oversized final operand, built like the existing "oversized if jump" row, each reporting `Too much code to jump over.` at `?` and `:` respectively.

Add checks to the first section of `testdata/smoke.zac` for the value choice, short-circuiting, truthiness of `0` and right-associative nesting, then update the expected check count in `TestCLI`'s smoke run.

## Size

The compiler change is about 20 lines: rewrite `conditional()` and delete `firstConditional` and its check. Tests add about 30 lines of `TestCLI` rows and 6 smoke checks, and the language guide changes by about 30 lines. That is a few hours of work, smaller than constants.

## Open questions

1. **Assignment in the middle operand.** Allow `c ? x = 1 : y` as in C and JavaScript (proposed), or keep today's restriction? The plan assumes it is allowed.
2. **Assignment in the final operand.** Keep `c ? a : b = 1` as a compile error, as in C (proposed), or read it as `c ? a : (b = 1)`, as in JavaScript? The plan assumes an error.
3. **Nesting style.** Allow unparenthesized nesting with no warning (proposed), or have `-lint` warn about a conditional nested in the middle operand? The plan assumes no warning.
4. **Short form.** Add `a ?: b` (Elvis operator) for "use `a` unless it is falsey"? The plan leaves it out, because `a or b` already does this.
