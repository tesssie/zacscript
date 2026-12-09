# Add constants

**Status** Implemented

## Context

Every Zacscript binding can be reassigned. A name such as `MAX_RETRIES` or `SECONDS_PER_DAY` signals intent only by convention, and nothing stops a function from overwriting it. Python relies on the same convention, Ruby warns when a capitalized constant is reassigned, and JavaScript rejects assignment to a `const` binding but lets it hold any value, including a map that keeps changing. Go accepts only constant expressions, evaluates them while compiling, and replaces each use with the value. [Go constants](https://go.dev/ref/spec#Constants) [Go constant expressions](https://go.dev/ref/spec#Constant_expressions)

Zacscript follows Go. A constant is a value known before the program runs, not a variable that happens to be read-only.

Two facts about the current implementation shape this decision. The compiler is single pass: the Pratt parser emits bytecode as it reads each token and builds no syntax tree. Globals are resolved to numeric IDs while compiling: `globalTable.intern` turns each name into an index into `vm.globals.bindings`, and that table survives across REPL inputs. Any name an earlier input mentioned already has an ID there, even if it was never defined.

## Syntax and behavior

```text
declaration → constDecl | varDecl | funDecl | classDecl | statement ;
constDecl   → "const" IDENTIFIER "=" constExpr ";" ;
```

A constant expression may contain only:

- `nil`, `true`, `false`, number and string literals
- names of constants already in scope
- grouping with `( )`
- unary `-` and `!`
- binary `+`, `-`, `*`, `/`, `==`, `!=`, `<`, `<=`, `>`, `>=`
- `and`, `or` and `?:` ([conditional expressions](0007-add-conditional-expressions.md))

The compiler evaluates the expression before the program runs, with the same rules the VM uses at runtime, and replaces every use of the name with the resulting value. A constant therefore holds only `nil`, a boolean, a number or a string, and can never hold a map, instance, function or class.

```text
const MINUTE = 60;
const HOUR = 60 * MINUTE;      // 3600, computed while compiling
const GREETING = "Hi " + "Tessy";
const DEBUG = false;

print HOUR;                    // prints: 3600
HOUR = 1;                      // compile error: Cannot assign to constant 'HOUR'.
const TABLE = HashMap();       // compile error: a call needs the program to run
```

Anything that needs the program to run is a compile error: function, method and class calls, reading a variable, `this`, field and map access, and assignment. A type error such as `const BAD = 1 + "a";` is also a compile error, reported with the message the VM would raise at runtime. Arithmetic matches runtime results, so `1 / 0` folds to positive infinity (see settled question 4).

### Scope

Scope follows `var`. At the top level, `const` declares a global constant. Inside a block or function, it declares a constant that ends with the block. An inner block may shadow a constant with `var` or `const`, and a parameter or local may shadow a global constant. Redeclaring a name in the same block keeps the existing error, `Already a variable with this name in this scope.`

A constant must be declared before its first use. The compiler is single pass, so it cannot inline a value it has not seen yet. Go allows forward references to package constants because it type-checks the whole package before generating code. In Zacscript, a top-level name used before its `const` declaration has already been compiled as a global variable, so the declaration reports an error:

```text
fun reset() { LIMIT = 0; }   // compiled as a global assignment
const LIMIT = 3;             // compile error: Constant 'LIMIT' must be declared before any code that uses its name.
```

This keeps assignment to a constant a compile error even from inside a function written above the declaration.

Because constants are values, a nested function may use an enclosing function's constants. Inlining copies the value, so nothing needs to be captured. This works even though closures are not implemented.

```text
fun outer() {
  const STEP = 2;
  fun inner(n) { return n * STEP; } // allowed; capturing a var here is still an error
  return inner(5);
}
```

`const` is not allowed as an unbraced branch or loop body, matching `var`, or in a `for` initializer, since the increment would have to assign it. A `const` initializer reports one error and the rest of the loop is read as if it said `var`, so a JavaScript habit does not cause follow-on errors. `const` becomes a reserved word, so a script that uses `const` as a variable name stops compiling.

### Constants stay out of the globals table

A global constant never gets a binding in `vm.globals`. The compiler keeps global constants in a separate name-to-value table on the VM, `vm.constants`, which survives across REPL inputs like the globals table does. Every reference compiles to the value, so the VM never reads or writes a constant.

So the VM needs no runtime check. A function from an earlier REPL input that assigns a name a later input declares constant fails at compile time: the earlier input already interned the name as a global, so the later `const` reports the "declared before any code that uses its name" error. Nothing at runtime can change a constant, because no instruction refers to one.

### The REPL

- A global constant stays constant for the rest of the session. A later input that assigns it reports `Cannot assign to constant`. Redeclaring it with `var`, `const`, `fun` or `class` reports `Cannot redeclare constant`. The original value stays. Allowing redefinition would leave earlier inputs' functions with the old value inlined.
- A name that was a `var` global in an earlier input cannot become a constant: `Cannot redeclare variable 'LIMIT' as a constant.` Functions from those inputs still refer to the global binding.
- Constants are committed when their input compiles. An input with a compile error adds no constants. An input that compiles and then fails at runtime keeps its constants, because they were computed before it ran. This differs from `var`, whose binding is created when its line runs.
- An input with a compile error can still intern the names it mentioned, so a later `const` with one of those names reports the "declared before any code that uses its name" error. Restarting the prompt clears this.

## Compiler and VM

### Constant folding in a single pass

The compiler folds an initializer by compiling it normally, evaluating the bytecode it just emitted, and then discarding that bytecode. The source is still read once, and no syntax tree is built.

1. Record the current code offset and enter constant-initializer mode, a counter on the parser.
2. Compile the initializer with `parsePrecedence(precAssignment)` into the current chunk. References to constants already compile to `OP_CONSTANT`, `OP_NIL`, `OP_TRUE` or `OP_FALSE`. In constant-initializer mode, the few places that would emit anything else report an error at the offending token:
   - `namedVariable` for a non-constant name, with a "cannot call" message when `(` follows it
   - `call`, for a call on a parenthesized value such as `(1)()`
   - `dot` and `subscript`, for access on a literal such as `"key".size`, with the message `Constant expression cannot access fields or map entries.`
   - `this`, which resolves through `namedVariable` like a name

   Because names are checked first, `HashMap()` and `person.name` report at the name.
3. Evaluate the emitted bytes with a small stack evaluator, `foldConstant`. It accepts only:
   - `OP_CONSTANT`, `OP_CONSTANT_LONG`, `OP_NIL`, `OP_TRUE`, `OP_FALSE`
   - `OP_NEGATE`, `OP_NOT`
   - the arithmetic, comparison and equality instructions
   - `OP_JUMP`, `OP_JUMP_IF_FALSE` and `OP_POP`, which `and`, `or` and `?:` emit

   Any other instruction is an internal error, because the hooks in step 2 already rejected its source.
4. Truncate the chunk's code and line table back to the recorded offset with a new `Chunk.truncate`. The constant-pool entries the initializer added stay, unused. That costs a few pool slots but keeps strings reachable while folding.
5. Store the value: global constants go into a per-submission pending table that `finish()` copies into `vm.constants` on success. Local constants go into a scoped list on `functionCompiler`.

Folding must give the same results and errors as the VM. Extract the VM's unary and binary operations from the dispatch loop into helpers that return a value or an error message, and call them from both the VM and `foldConstant`. This is a refactor with no behavior change. The VM keeps its operands on the stack while concatenating so the string collector still sees them. `foldConstant` instead adds each string it produces to the current chunk's constant pool before the next allocation, which keeps intermediate results reachable. String results are interned, so constant strings compare equal to runtime strings with the same text.

Emitting and then discarding the bytecode avoids two alternatives. A separate expression evaluator over tokens would duplicate the precedence table. A "fold mode" in every Pratt rule would add a branch to each of them.

### Declaring and resolving names

- **Scanner.** Add `TokenConst` (56) and recognize `const` in the existing `c` keyword branch beside `case` and `class`.
- **Statement starts.** Add `TokenConst` everywhere the parser lists declaration tokens: the single-expression check in `compile`, `declaration`, `synchronize`, and the statement-boundary check in `parsePrecedence`. Missing it from `compile` would parse a one-line `const` REPL input as an expression.
- **Local constants.** Keep them in their own list with `name`, `depth` and `value`, not in `locals`. A constant has no stack slot, and local slot numbers come from positions in `locals`. `endScope` drops constants declared in the closing scope. `declareLocal` and the constant declaration each check the other list for same-scope duplicates.
- **Resolution order in `namedVariable`.**
  1. The innermost matching local or local constant in the current function. When both lists match, the deeper scope wins.
  2. Enclosing functions, innermost first. A matching constant is inlined, and a matching local variable keeps today's capture error.
  3. Pending and committed global constants.
  4. Global variables.

  A constant compiles to `OP_NIL`, `OP_TRUE`, `OP_FALSE` or `OP_CONSTANT`. With `=` after it, it reports `Cannot assign to constant`.
- **Global declarations.** For a top-level `const`, report an error if the name is already in `vm.globals`: "Cannot redeclare variable … as a constant" when the binding is defined, "must be declared before any code that uses its name" otherwise. For a top-level `var`, `fun` or `class`, report `Cannot redeclare constant` if the name is a pending or committed constant.

### VM and GC

The VM gains no opcode, and global reads and writes are unchanged. Its only changes are the extracted operation helpers and the `constants` table. The string collector must trace the string values in `vm.constants` as roots, so later inputs can still inline them. Both collectors share one root traversal, so this is one loop in `gc.go`. The disassembler and `-trace` show inlined constants as ordinary `OP_CONSTANT` instructions.

## Fit with a possible `:=` declaration

Whether `x := 1` replaces `var x = 1;` is undecided, and this design does not depend on that decision. Go pairs `const X = 1` with `x := 1`, and Zacscript can do the same. Do not add `const X := 1`.

If `:=` lands, it follows `var`'s rules against constants. `LIMIT := 4` in the same block as `const LIMIT = 3` is a redeclaration error, and in an inner block it shadows the constant. Whichever feature lands second adds its token to the declaration-start lists.

## Lint

References to a constant compile to values, never to global references, so `-lint` never warns about them. However, lint builds its "Did you mean" candidates from global declarations and defined bindings, so a misspelled constant would get no suggestion. When the compiler declares a global constant, it also adds the name to `lint.declarations`. That one line is the only lint change, and no new warnings are added.

## Error messages

| Source | Message |
|---|---|
| `const LIMIT;` | `[line 1] Error at ';': Expect '=' after constant name.` |
| `const T = HashMap();` | `[line 1] Error at 'HashMap': Constant expression cannot call 'HashMap'.` |
| `const R = rate * 2;` | `[line 1] Error at 'rate': Constant expression cannot read variable 'rate'.` |
| `const N = person.name;` | `[line 1] Error at 'person': Constant expression cannot read variable 'person'.` |
| `const BAD = 1 + "a";` | `[line 1] Error at 'BAD': Operands must be two numbers or two strings.` |
| `LIMIT = 4;` | `[line 2] Error at 'LIMIT': Cannot assign to constant 'LIMIT'.` |
| `var LIMIT = 4;` after `const LIMIT` | `[line 2] Error at 'LIMIT': Cannot redeclare constant 'LIMIT'.` |
| `const LIMIT = 3;` after `var LIMIT` | `[line 2] Error at 'LIMIT': Cannot redeclare variable 'LIMIT' as a constant.` |
| `const LIMIT = 3;` after a function that uses `LIMIT` | `[line 2] Error at 'LIMIT': Constant 'LIMIT' must be declared before any code that uses its name.` |
| `{ const A = 1; const A = 2; }` | `[line 1] Error at 'A': Already a variable with this name in this scope.` |
| `const F = (1)();` | `[line 1] Error at '(': Constant expression cannot call a value.` |
| `const S = "key".size;` | `[line 1] Error at '.': Constant expression cannot access fields or map entries.` |
| `const S = this;` in a method | `[line 1] Error at 'this': Constant expression cannot read variable 'this'.` |
| `for (const i = 0; i < 3; i = i + 1)` | `[line 1] Error at 'const': Use 'var' in a for loop initializer, not 'const'.` |
| `if (ready) const A = 1;` | `[line 1] Error at 'const': Expect expression.` |
| `var const = 1;` | `[line 1] Error at 'const': Expect variable name.`, then `Expect constant name.`, as `var class = 1;` reports two errors today |

All of them are compile errors with exit code 65. A folding type error points at the constant's name, because the evaluator works on bytecode and does not know which operator token produced the failing instruction. `this` outside a method keeps its existing error.

## Alternatives and tradeoffs

- **JavaScript-style constants.** Any expression, evaluated once at runtime and stored in a read-only binding, would allow `const scores = HashMap();`. But the map behind the name could still change, globals would need a new opcode, and the VM would need a runtime check for code compiled in earlier REPL inputs. Zacscript rejects it in favor of values that are fixed before the program runs.
- **Constants as read-only globals with inlining.** Giving constants a global binding as well would let code compiled earlier read them, but it brings back the runtime check and the opcode. The "declared before use" rule gets the same safety with no VM work.
- **Literal-only constants.** Accepting only a single literal would avoid folding, but `const HOUR = 60 * 60;` and `const HOUR = 60 * MINUTE;` are the main reason to have constants.
- **Folding every expression.** Computing `print 60 * 60;` at compile time is a separate optimization. The extracted helpers and `foldConstant` make it possible later without changing what programs mean.

## Consequences

`const` becomes a reserved word. Programs gain names whose values are fixed before the program runs, and reading a constant costs one `OP_CONSTANT` instead of a global or local access. Each use adds a constant-pool entry, which can push a large function into the four-byte constant form sooner.

The compiler gains constant scopes, a resolution step and a folding pass for initializers. The VM gains only shared operation helpers and a GC root. Constants must be declared before use. In the REPL, a name mentioned in any earlier input, even one that failed to compile, can no longer become a constant until the prompt restarts.

## Language guide changes

Add a "Constants" subsection under Variables and values. Add `const` to the reserved word list, and remove constants from the unsupported features section. Add five rule identifiers:

| Rule | Covers |
|---|---|
| CONST-01 | `const` requires an initializer made only of literals, earlier constants, grouping and the listed operators, evaluated before the program runs |
| CONST-02 | Every use is replaced by the value; assigning a constant is a compile error, including inside functions; a constant must be declared before its first use |
| CONST-03 | Constants are block scoped like `var`; inner scopes may shadow them; nested functions may use enclosing constants; same-scope redeclaration is an error |
| CONST-04 | A global constant cannot be redeclared or created from an existing global, including across REPL inputs; constants are committed when their input compiles |
| CONST-05 | Folding uses runtime arithmetic, comparison and concatenation; a type error in a constant expression is a compile error |

## Verification

Add rows to `TestCLI` covering:

- **Folding.** A global constant and a local constant in a block. `60 * MINUTE` and other chains of earlier constants. String concatenation, `and`, `or` and grouping in an initializer. `1 / 0` matching runtime arithmetic. A constant used as a `case` label.
- **Scope.**
  - An inner block that shadows a constant with `var`, and with `const`.
  - A parameter shadowing a global constant.
  - A nested function that uses an enclosing function's constant, while capturing a `var` there still fails.
- **Each compile error** in the table above, with exit 65 and its message. Also the forward use from inside a function declared above the constant, an unbraced `const` branch body, and redeclaring a constant with each of `var`, `fun` and `class`.
- **REPL inputs.**
  - Assigning and redeclaring a constant from an earlier input is rejected, and the original value stays.
  - A `var` global cannot become a constant.
  - A function from an earlier input that assigns or reads the name blocks a later `const`.
  - An input that fails at runtime after `const X = 1;` keeps `X`.
  - An input with a compile error adds no constant.
- **`-lint`.** No warning for a constant reference, and a misspelled constant gets a suggestion.
- **`-trace`.** Disassembly shows `OP_CONSTANT` with the folded value where the constant is used.

Run the existing VM tests unchanged after extracting the operation helpers. Add a GC stress test that declares a string constant, forces collection between REPL inputs, and inlines it afterward. Extend `TestScannerKeywords` with `const`, and add a constants section to `testdata/smoke.zac`.

The implementation added these as ten `TestCLI` rows, a `TestGlobalLint` row, `TestVMGCConstants` and three smoke checks. `TestVMGCConstants` fails if the collector stops treating `vm.constants` as a root, because strings compare by identity and a released constant would not equal a freshly interned copy.

## Size

The estimate is about 150 lines of Go:

| Area | Lines |
|---|---|
| Scanner | 6 |
| Compiler: declaration, scopes and resolution | about 50 |
| Compiler: initializer hooks and `foldConstant` | about 40 |
| `Chunk.truncate` | 8 |
| VM operation helpers (mostly moved code) | about 40 |
| GC root | 3 |
| Lint | 1 |

Tests add about 110 lines, mostly `TestCLI` rows, and the language guide gains about 80 lines. That is roughly one and a half to two days of work, including review. The JavaScript-style design would take about one day, because it needs no folding.

The implementation came to about 290 lines of Go outside tests, about twice the estimate. Most of the difference is comments, the separate redeclaration messages and the shared operation helpers, which moved code out of the VM's dispatch loop instead of shrinking it.

## Settled questions

Constant values were settled in the proposal: literals and constant expressions only, folded at compile time. The other questions were settled with the proposed answers when the feature was implemented.

1. **A later REPL input cannot redeclare a constant.** It reports `Cannot redeclare constant`, and the original value stays, because functions from earlier inputs keep the old value inlined.
2. **Shadowing is allowed with no warning.** A local `var`, `const` or parameter may hide a global constant, and an inner block may hide an outer one, as in Go.
3. **There is no naming rule.** Constant names may use any case, and lint does not suggest uppercase.
4. **Division by zero folds to infinity.** `const X = 1 / 0` is positive infinity, as the VM computes at runtime, so folding never changes a result. Go would reject it.
5. **Functions and classes stay reassignable.** `fun f() {} f = 1;` still works. Making them unassignable is a separate decision.
