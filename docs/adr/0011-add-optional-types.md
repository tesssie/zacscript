# Add optional types

**Status** Proposed

## Context

A Zacscript function cannot say what it expects. A caller learns only from a runtime error inside the callee, which points at the wrong line:

```text
fun fee(amount) { return amount * 0.02; }
fee("ten");   // Runtime error at line 1, inside fee: Operands must be numbers.
```

TypeScript and Python type hints document what a function expects, but neither checks while the program runs: Python ignores hints unless a separate tool such as mypy reads them, and TypeScript erases them when it compiles. Under the "trust but verify" principle in [ADR 0010](0010-add-assertions.md), a type that nobody checks is a promise nobody keeps. Zacscript therefore checks a written type every time, before the program runs when the mistake is obvious, and while it runs otherwise.

Types are optional. Code without them runs exactly as today, so no existing program, test or guide example changes. The only place a type is already required is a delegate field, `delegate engine: Engine;`, from [ADR 0009](0009-add-delegation.md).

## Syntax and behavior

```text
type     → ( "num" | "str" | "bool" | "map" | "fun" | IDENTIFIER ) "?"? ;
varDecl  → "var" IDENTIFIER ( ":" type )? ( "=" expression )? ";" ;
function → IDENTIFIER "(" ( param ( "," param )* )? ")" ( ":" type )? block ;
param    → IDENTIFIER ( ":" type )? ;
```

```text
fun fee(amount: num): num { return amount * 0.02; }

class Account {
  init(owner: str) { this.owner = owner; this.balance = 0; }
  deposit(amount: num): num {
    this.balance = this.balance + amount;
    return this.balance;
  }
}

var total: num = fee(100);
fee("ten");         // compile error: fee expects amount to be num, got str.
fee(readAmount());  // checked when the call runs, because the result's type is unknown
```

The types are:

- `num`, `str`, `bool`
- `map` for HashMaps
- `fun` for anything callable
- a class name, meaning an instance of a class with that name

A trailing `?` also allows `nil`, as in `str?`. Without it, `nil` is rejected, so a typed `var` needs a starting value. Type names are contextual: they mean types only after `:`, so a variable named `str` still works. An initializer cannot declare a return type, because it always returns its instance.

A type annotation works like an `assert` the language writes for you: `fun fee(amount: num): num` checks that `amount` is a number when `fee` starts and that the result is a number when it returns.

### Checked before the program runs, when obvious

The compiler tracks a type only for expressions whose type is obvious while it reads them:

- literals: `12` is `num`, `"a"` is `str`, `true` is `bool`, `nil` is `nil`
- a name declared with a type
- a call to a typed function whose declaration the compiler has already compiled
- `-`, `*` and `/` on two `num` operands, and `!`, comparisons, `==` and `!=`, which always give `bool`

Every other expression's type is unknown. When an argument, a value stored in a typed variable, or a returned value has a known type that does not match, the compiler reports a compile error with exit 65. An unknown type never fails at compile time.

### Checked while the program runs, always

The VM checks every value that enters a typed place and was not already proved:

- **Arguments**, when a typed function or method starts, however it was called: directly, through a variable, a saved method, a map entry or a delegate.
- **Returns**, when a typed function returns, including the implicit `nil` at the end of a function that declares a non-`?` type.
- **Typed variables**, on every store. A typed global keeps its type in its binding, so code compiled in an earlier prompt input that assigns it is checked too.

A failed check is an ordinary runtime error with exit 70, handled by `rescue` the same way as a failed assertion. No setting turns the checks off.

### What this ADR leaves out

- **Types on fields and closed classes.** Instances keep dynamic fields. Declared fields, and the compile-time delegation checks in phase 2 of ADR 0009 that depend on them, need a later ADR.
- **Checking untyped code.** `"Score: " + 95` stays a runtime error. Checking operators in code without types would turn some existing programs into compile errors, so it is left for a later decision.
- **Inference beyond the obvious cases above,** and generics such as a map of numbers.

## Compiler and VM

1. **Parser.** Parse annotations in `varDeclaration`, parameter lists and after a parameter list. Store each type with its local, in a compile-time table for globals that lasts across prompt inputs, and on `ObjFunction` as parameter and return types.
2. **Obvious types.** Add a field to the parser holding the type of the expression just compiled. Literal, name and call rules set it, the listed operators combine it, and every other rule clears it to unknown. Argument lists, typed `var` initializers, assignments and `return` compare it before emitting code.
3. **Runtime checks.** `callFunction` checks arguments against the function's parameter types. The `OP_RETURN` path checks the result against the return type. A new `OP_CHECK_TYPE` instruction, with a type operand, guards stores of unknown-typed values into typed locals. `OP_SET_GLOBAL` and `OP_DEFINE_GLOBAL` check a typed binding.
4. **Class names.** A class type matches an instance whose class has that name. Comparing names, not class identity, works even when a function is compiled before its class exists, but two different classes with the same name pass each other's checks (see open question 2).

## Error messages

| Situation | Message |
|---|---|
| Wrong argument | `fee expects amount to be num, got str.` |
| Wrong return | `fee must return num, got nil.` |
| Wrong variable value | `total expects num, got str.` |
| Typed variable without a value | `total needs a starting value, because num does not allow nil.` (compile error) |
| Return type on an initializer | `An initializer cannot declare a return type.` (compile error) |

Type names in messages are `num`, `str`, `bool`, `nil`, `map`, `fun`, or the class name for an instance.

Any type name other than the built-in ones is read as a class name, because the class may be declared later in the file. A misspelling such as `amount: nmu` therefore fails when it is checked, with `fee expects amount to be nmu, got num.` `-lint` warns about a class type that names no class declared in the file.

## Alternatives and tradeoffs

- **Types required everywhere, as in Go.** The most checking, but every existing program would need annotations before it runs again.
- **Hints that are never checked, as in Python and TypeScript.** No runtime cost, but it breaks the principle.
- **A full compile-time type checker.** Giving every expression a type and checking operators everywhere would catch more mistakes before running. It is about 700 lines and changes what existing programs mean, so it is deferred.
- **Proving types before the program runs.** Like assertions, types are a natural target for a later VeGo-style prover, which would remove the runtime check for every type it proves.

## Consequences

Functions can state what they accept and return, and Zacscript enforces it. Obvious mistakes are caught before the program runs, and everything else is checked at the handover. Calls into typed functions cost one comparison per typed argument and result. Code without types is unchanged.

## Language guide changes

Add a "Say what a value should be with types" section under Functions, and add three rule identifiers:

| Rule | Covers |
|---|---|
| TYPE-01 | Annotation syntax, the type names, `?` for `nil`, and type names being contextual |
| TYPE-02 | Obvious mismatches are compile errors; unknown types are never compile errors |
| TYPE-03 | Arguments, returns and typed variables are checked at runtime on every store and call, with no off switch |

## Verification

Add `TestCLI` rows for each annotation site, a compile-time and a runtime failure at each check, `?` types accepting `nil`, typed functions called through a variable, a saved method, a map entry and a delegate, a function called before its declaration (checked only at runtime), a typed global assigned by an earlier prompt input, and each compile error in the table. Add a smoke check for a typed function.

## Size

About 260 lines of Go: 70 for parsing, 60 for obvious types, 90 for runtime checks, 30 for type tables and their garbage-collector roots, and 10 for the `-lint` warning. Tests add about 120 lines and the guide about 60. Roughly three to four days of work.

## Open questions

1. **Nil.** Should typed places reject `nil` unless the type ends in `?` (proposed), or accept `nil` everywhere to start with?
2. **Class identity.** Is comparing class names acceptable for the first version?
3. **Typed locals.** Are types on `var` worth their cost, or should the first version allow types only on parameters and returns?
