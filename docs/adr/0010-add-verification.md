# Add verification

**Status** Proposed

## Principle

> **Delegate the work, never the checking.** Zac hands jobs to the right people, and he still checks the result.

Verification is not optional in Zacscript. A program may hand work to functions, methods and [delegates](0009-add-delegation.md), but every value that enters a typed place is checked: before the program runs when the compiler can prove a mistake, and while it runs otherwise. No setting turns the checks off.

## Context

Zacscript is dynamically typed, and every type mistake is found only when its line runs. `"Score: " + 95` fails with `Operands must be two numbers or two strings.` the first time it executes, which may be deep into a long run or never in testing. Nothing records what a function expects, so a caller learns it only from a runtime failure inside the callee.

Most mainstream languages verify in one of two ways:

- **Before the program runs.** Go checks every type at compile time.
- **While the program runs.** Python's `assert` checks a condition at runtime, but `python -O` removes every assert. Type hints are never checked at runtime at all.

Gradual systems such as Dart and Typed Racket check annotations statically where they can and insert runtime checks where typed and untyped code meet.

The compiler is single pass: each Pratt rule emits bytecode as it reads tokens, and no syntax tree exists. Globals are numeric IDs in a table shared by the compiler and VM that persists across REPL inputs. Instance fields are dynamic: any field can be added at runtime and shadows a method of the same name.

## Syntax and behavior

### Type annotations

```text
type      → ( "num" | "str" | "bool" | "map" | "fun" | IDENTIFIER ) "?"? ;
varDecl   → "var" IDENTIFIER ( ":" type )? ( "=" expression )? ";" ;
function  → IDENTIFIER "(" ( param ( "," param )* )? ")" ( ":" type )? block ;
param     → IDENTIFIER ( ":" type )? ;
fieldDecl → IDENTIFIER ":" type ";" ;      // inside a class body
```

```text
class Account {
  owner: str;
  balance: num;
  init(owner: str) { this.owner = owner; this.balance = 0; }
  deposit(amount: num): num {
    verify amount > 0, "amount must be positive";
    this.balance = this.balance + amount;
    return this.balance;
  }
}

fun pay(amount: num): num { return amount * 2; }

var total: num = pay(10);  // checked
print "Score: " + 95;      // compile error: Operands must be two numbers or two strings.
pay("ten");                // compile error: pay expects amount to be num, got str.
```

The types are:

- `num`, `str`, `bool`
- `map` for HashMaps
- `fun` for any callable
- a class name, meaning an instance of that class

A trailing `?` also allows `nil`, as in `str?`. Without it, `nil` is rejected, so a typed variable needs an initializer. The type names are contextual: they mean types only after `:`, so a variable named `str` still works.

A class that declares fields is closed. Only declared fields may be set, read or deleted on its instances, and each one is checked against its type. A class with no field declarations keeps today's dynamic fields. Declared fields are what let the compiler prove that a field neither exists nor shadows a method, which the delegation ADR's compile-time check needs.

### Static checks

The compiler reports every type mistake it can prove, as a compile error with exit 65.

Each expression reports a static type alongside the bytecode it emits:

- **Literals:** `12` is `num`, `"a"` is `str`, `true` is `bool`, `nil` is `nil`.
- **Names:** an annotated local or global has its declared type. An unannotated name is unknown.
- **Calls:** a call to a function whose declaration the compiler has already seen has that function's return type. So does a method call on a receiver of known class.
- **Operators:** `-`, `*`, `/` on `num` give `num`. `+` gives `num` or `str`. Comparisons, `==`, `!=` and `!` give `bool`. `and` and `or` keep a type only when both operands share it.
- **Constants and conditionals:** constants from the [constants ADR](0006-add-constants.md) have their folded value's type. A [conditional](0007-add-conditional-expressions.md) has its branches' type when they agree.
- **Everything else is unknown.**

The compiler checks four places whenever both types are known:

- **Assignment** to a typed variable or declared field.
- **Arguments** against parameter types.
- **`return` values** against the declared return type.
- **Operands** of arithmetic and comparison operators, where `"Score: " + 95` fails at compile time with the message the VM uses today.

An unknown type never fails at compile time. It is checked at runtime instead.

### Runtime checks

Nothing passes unchecked. The VM verifies:

- **Function entry.** Each argument against its parameter type, for every call: direct, through a variable, a saved method, a map entry or a delegate.
- **Return.** The returned value against the declared return type, including the implicit `nil` when a typed function reaches its end.
- **Typed fields.** Every set of a declared or delegate field, by dot, computed name or initializer, plus the closed-class rule.
- **Typed variables.** Every store of a value whose static type the compiler did not know. A typed global records its type in its binding, so code compiled in an earlier REPL input that assigns it is checked too.

A failed check is a runtime error, for example `pay expects amount to be num, got str.` A check the compiler already proved needs no runtime instruction, so fully typed code pays only at boundaries with unknown values.

### `verify`

```text
verifyStmt → "verify" expression ( "," expression )? ";" ;
```

`verify condition, "message";` evaluates the condition every time it runs. If the condition is falsey (`false` or `nil`), it raises the runtime error `Verification failed: message.` The message is evaluated only on failure, and without one the error is `Verification failed.` A non-string message is a type error, at compile time when its type is known.

### No off switch

No flag, environment variable or build mode disables type checks or `verify`. This is the difference from Python, where `-O` deletes assert statements. `-trace` and `-lint` only add output. A failed check is an ordinary runtime error, so `begin`/`rescue` can handle it. The check still runs, and recovering from it is visible code (see open question 2).

## Limits of a single pass

- **Calls before a declaration.** A function called above its declaration has an unknown signature when the call is compiled, so its arguments and result are checked only at runtime. Global recursion and mutual recursion still work. The alternative is a pre-pass that collects signatures before compiling, rejected below for now.
- **Methods need known classes.** A method call is checked statically only when the receiver's class is known and the class declaration was compiled earlier. The compiler records each class's declared fields, methods and signatures, and delegates, in a table that persists across REPL inputs.
- **Declared fields.** Field reads such as `account.balance` have a static type only on closed classes. Dynamic classes give unknown types.
- **Class identity.** A class-typed check compares the instance's class name, because two declarations may share a name and functions are compiled before their classes exist at runtime. Two different classes with the same name satisfy each other's annotations. A later version can resolve names to class identity when declarations run.

## Rollout

Annotations and `verify` are new syntax, so no existing program uses them. The static operand check is different: it also applies to unannotated code, so `print "Score: " + 95;` on a line that never runs would turn from a latent runtime error into a compile error.

1. **Phase 1.** Annotations, closed classes, `verify` and every runtime check are on from the start. Static mismatches are reported as `-lint` warnings, such as `[line 9] Warning: pay expects amount to be num, got str.`, and the program still runs.
2. **Phase 2.** Once the test suite and examples are clean, static mismatches become compile errors with exit 65, and `-lint` stops reporting them.

## Compiler and VM

1. **Scanner.** Add a `verify` keyword. `num`, `str`, `bool`, `map` and `fun` stay identifiers and are interpreted only in type positions. `verify` becomes reserved.
2. **Parser.**
   - Parse annotations in `varDeclaration`, parameters, return types, and class-body field declarations.
   - Store each type with its local, in a compile-time global type table, on `ObjFunction` as parameter and return types, and on `ObjClass` as field types.
3. **Static types.** Add the static type of the expression just compiled to the parser. Each Pratt rule sets it, and assignment, call, return and operator rules compare it before emitting code.
4. **Runtime checks.**
   - `callFunction` checks arguments against the function's parameter types. The return path checks the result.
   - The property and index set paths check field types.
   - A new `OP_CHECK_TYPE` instruction, with a type operand, guards stores of unknown-typed values into typed locals. `OP_SET_GLOBAL` and `OP_DEFINE_GLOBAL` check a typed binding.
5. **`verify`.** Compile the condition, a jump over the failure path, then the optional message and a new `OP_VERIFY_FAIL`. That instruction raises the runtime error through the existing handler path.
6. **Lint.** Phase 1 routes static mismatches to `lint` as warnings instead of `errorAt`.

## Error messages

| Situation | Message |
|---|---|
| Wrong argument | `pay expects amount to be num, got str.` |
| Wrong return | `pay must return num, got nil.` |
| Wrong variable value | `total expects num, got str.` |
| Wrong field value | `Field 'balance' expects num, got str.` |
| Undeclared field on a closed class | `Account has no field 'nickname'.` |
| Operator types | `Operands must be two numbers or two strings.` (same text as the runtime error) |
| Typed variable without a value | `total needs a value, because num does not allow nil.` (compile error) |
| Failed `verify` | `Verification failed: amount must be positive.` |

Type names in messages are `num`, `str`, `bool`, `nil`, `fun`, `map`, `class`, or the class name for an instance.

## Alternatives and tradeoffs

- **Static types everywhere, as in Go.** This is the most checking, but every existing program, test and guide example would need annotations, and dynamic fields, computed field names and field `delete` would go away for all classes. It is open question 1.
- **Hints that are never checked, as in Python and TypeScript.** This has no runtime cost, but it breaks the principle: an annotation would be a promise nobody keeps.
- **Runtime checks only.** This is simpler for a single-pass compiler, but mistakes the compiler could prove would still wait until their line runs.
- **A signature pre-pass.** Scanning the source once for declarations before compiling would remove the call-before-declaration limit. It doubles scanning work and complicates the REPL, so it is deferred until the limit proves painful.
- **An optimization flag that drops checks.** This is rejected by the principle.
- **Proved contracts, as in Verus or Dafny.** `requires` and `ensures` clauses proved by an SMT solver before the program runs would verify behavior, not just types. They need static types, integers and loop invariants first, so they are a possible later step built on this ADR. A runtime-checked `requires`/`ensures` could reuse `verify`'s failure path sooner.

## Consequences

Programs can state what each function, field and variable holds, and Zacscript holds them to it. Typed code catches many mistakes before it runs, and every remaining boundary is checked at runtime. Calls into typed functions cost a type comparison per typed argument and result. Closed classes lose dynamic fields, which is the tradeoff for checked field types.

Phase 2 can reject an existing program that has a provable operand mistake on a line that never ran. This is the largest language change so far: it touches the scanner, every expression rule in the compiler, the call and property paths in the VM, and lint.

## Verification of this change

Add `TestCLI` rows covering:

- **Annotations.** Each annotation site, both static and runtime failure of each check, and `?` types accepting `nil`.
- **Closed classes.** Setting, reading and deleting declared and undeclared fields.
- **REPL.** An earlier input's untyped function assigning a typed global.
- **Calls.** Typed functions called through variables, saved methods, map entries and delegates. A function called before its declaration, checked only at runtime.
- **`verify`.** Its message evaluated only on failure, the no-message form, and `rescue` handling a failure.
- **Rollout.** Phase 1 `-lint` warnings that still run the program. Phase 2 compile errors with exit 65.

Add a verification section to `testdata/smoke.zac`. Add a new TYPE rule family and VERIFY-01 to the language guide.

## Size

This is the largest planned change: about 700 lines of Go.

| Area | Lines |
|---|---|
| Static types in every expression rule | 300 |
| Annotation and field-declaration parsing | 100 |
| Runtime checks | 120 |
| Closed classes | 80 |
| `verify` | 30 |
| Lint plumbing | 30 |
| Type tables and GC tracing | 40 |

Tests add about 400 lines, and the guide about 150. Phase 1 is roughly two weeks of work, and phase 2 a few days once the suite is clean.

## Open questions

1. **Where types are required.** Should every variable, parameter and field need a type, as in Go, which breaks current programs? Or should types be required only where work is delegated: delegate fields, and the parameters and returns of methods reached through a delegate? Unannotated code would still get every runtime check it can, such as operand types. The plan assumes types are optional except at delegation boundaries. The [delegation ADR](0009-add-delegation.md) shares this question.
2. **Rescuing failed checks.** Should `rescue` be able to handle a failed type check or `verify` (proposed, since the check still ran and recovery is explicit code), or should those failures always end the program?
3. **Closed classes.** Should declaring one field close the class (proposed), or should closing be an explicit marker?
4. **Class identity.** Is comparing class names acceptable for the first version, or must class-typed checks use class identity from the start?
