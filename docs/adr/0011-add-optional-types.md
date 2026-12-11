# Add types the TypeScript way

**Status** Implemented (phase 1); phase 2 remains proposed

## Goal

A value's type should not change by accident, and a mistake that the compiler can see should stop the program before it runs. Programmers should get this the way TypeScript gives it: by writing types on function parameters, return values and fields, and letting the compiler work out the rest.

## Benefits for programmers

- **Mistakes show up before the program runs.** `fee("ten")`, `count = "five"` after `var count = 5;`, and `"Score: " + 95` are compile errors with exit code 65, not failures halfway through a run.
- **A variable keeps its type.** After `var car = Car();`, `car` holds a Car for its whole life, so code that reads it later can rely on that.
- **Errors point at the real mistake.** `fee expects amount to be num, got str.` names the call that passed the wrong value. Without types, the same mistake surfaces later, inside `fee`, as `Operands must be numbers.`
- **Signatures document themselves.** `fun fee(amount: num): num` says what `fee` takes and returns, and the language holds it to that.
- **Little to write.** Ordinary variables need no types. A program with no annotations at all still gets inference and operator checks.
- **Types can't be broken from outside.** Values the compiler cannot see, such as HashMap entries, are checked when they reach a typed place, so a type never silently becomes false.

## Rationale

Zacscript is dynamically typed today. Every type mistake is found only when its line runs, which may be deep into a long run or never in testing. The principle from [ADR 0010](0010-add-assertions.md) is "trust but verify", and the language comparison showed three ways to verify types:

| | Python with hints | Ruby with Sorbet | TypeScript | Zacscript |
|---|---|---|---|---|
| Where types go | In the code | In `sig` blocks or separate files | In the code | In the code |
| Who checks | A separate tool (mypy) | A separate tool | The compiler | The compiler |
| Variables | Inferred by the tool | Inferred by the tool | Inferred | Inferred |
| Does a program with a type error run? | Yes | Yes | Compiling stops by default | No |
| Checked while running? | No | With Sorbet's runtime library | No, types are removed | Yes, where the compiler could not prove it |
| Nil | `str \| None` | `T.nilable(String)` | `string \| null` | `str?` |
| Escape hatch | Skip the tool | `T.untyped` | `any` | None |
| Editor support | Good | Good | Excellent | None |

TypeScript's everyday experience, where types go on function boundaries and fields and everything else is inferred, is the easiest to write. Its weak point is that types are removed when it compiles, so data from outside can break them unnoticed. Zacscript takes TypeScript's way of writing types and adds Sorbet's runtime check where the compiler cannot see, so a written or inferred type is always true.

TypeScript's harder features, such as generics, interfaces, union types and type-level programming, are left out. Version 1 has only simple types and `?` for nil.

**Class types match the way delegate fields already do.** `delegate engine: Engine;` from [ADR 0009](0009-add-delegation.md) accepts any instance that answers every method of Engine, like a Go interface. A type annotation `e: Engine` uses the same rule, so `: Engine` means the same thing everywhere in the language. A Car that delegates to an Engine therefore passes as an Engine wherever only Engine's methods are needed.

## Syntax and behavior

### Types

```text
type → ( "num" | "str" | "bool" | "map" | "fun" | IDENTIFIER ) "?"? ;
```

- `num`, `str`, `bool`
- `map` for HashMaps
- `fun` for anything callable: functions, methods, natives and classes
- a class name, for an instance that answers every method of that class

A trailing `?` also allows `nil`, as in `str?`. Without it, `nil` is rejected. The type names mean types only after `:`, so a variable named `str` still works.

### Where you write them

```text
fun fee(amount: num): num { return amount * 0.02; }

class Account {
  init(owner: str) { this.owner = owner; this.balance = 0; }
  deposit(amount: num): num {
    this.balance = this.balance + amount;
    return this.balance;
  }
}

var result: str?;     // a variable without a starting value
```

```text
varDecl  → "var" IDENTIFIER ( ":" type )? ( "=" expression )? ";" ;
function → IDENTIFIER "(" ( param ( "," param )* )? ")" ( ":" type )? block ;
param    → IDENTIFIER ( ":" type )? ;
```

Write types on parameters and return values. Ordinary variables get theirs by inference. An initializer cannot declare a return type, because it always returns its instance.

### Inference

The first value fixes a variable's type:

```text
var count = 5;        // num
count = "five";       // compile error: count is num, so it cannot hold str.
var car = Car();      // Car
var total = fee(10);  // num, from fee's return type
```

The compiler knows the type of:

- literals, and constants
- variables with a fixed type, and `this` inside a method
- `-`, `*` and `/`, which give `num`; `+`, which gives `num` or `str` when either operand's type is known; `!`, comparisons, `==` and `!=`, which give `bool`
- calls to functions declared earlier with a return type, to classes (an instance), and to the built-ins `clock`, `len`, `HashMap`, `has` and `hasField`
- `?:`, `and` and `or` when both sides have the same type

Everything else, such as a HashMap entry, a field, a method call or an unannotated function's result, has an unknown type.

### Flexible variables

A variable starts flexible, holding any value as today, when its starting value has an unknown type or is `nil`:

```text
var price = prices["tea"];   // flexible
var result;                  // flexible
var fixed: num = prices["tea"];   // fixed as num, checked once when it runs
```

Leaving `var result;` flexible keeps the many existing programs that declare a variable before giving it a value working. Writing a type, as in `var result: str?;`, fixes it.

### Checked before the program runs

When both sides have known types, the compiler reports a mismatch as a compile error with exit 65:

- a value stored in a fixed variable, by its declaration or by assignment
- an argument passed to a function declared earlier, and the number of arguments
- a returned value
- operator operands, such as `"Score: " + 95` or `-"a"`
- a value stored in a delegate field, such as `car.engine = "V8";`

An unknown type never fails at compile time.

### Checked while the program runs

The VM checks every value that enters a typed place without having been proved:

- **arguments**, when a function with typed parameters starts, however it was called
- **returns**, when a function with a return type returns, including falling off its end with `nil`
- **fixed local variables**, when a value of unknown type is stored
- **fixed global variables**, on every store, so code compiled earlier at the prompt cannot change a global's type

A failed check is an ordinary runtime error with exit 70, and `rescue` can handle it. No setting turns checks off.

### Delegation

```text
class Engine { start(rpm: num): str { return "vroom"; } }
class Car {
  delegate engine: Engine;
  init() { this.engine = Engine(); }
}
fun service(e: Engine) { return e.start(1000); }

var car = Car();
car.engine = "V8";   // compile error: Field 'engine' expects Engine, got str.
car = "a car";       // compile error: car is Car, so it cannot hold str.
service(car);        // works: Car answers start through its engine
```

## Phases

1. **Phase 1, implemented:** annotations on variables, parameters and returns; inference; flexible variables; the compile-time and runtime checks above; class types that match like delegate fields.
2. **Phase 2:** closed classes, where a class declares its fields with types, as in `balance: num;`. Undeclared fields become compile errors, field reads get known types, and method calls on a known class get their return types. This also delivers phase 2 of ADR 0009: `car.fly()`, when neither Car nor its parts have `fly`, becomes a compile error.

## Compiler and VM

1. **Static types.** The parser records the type of the expression it just compiled. Each expression rule sets it, and binary operators combine the two sides. The single pass keeps working: a rule knows its operands' types as soon as it has compiled them.
2. **Variables.** Each local, and a compile-time type for each global, holds its fixed type or unknown. Global types are kept on the global binding and committed only when the whole input compiles, as constants are. A global declared twice in one input with different types stays flexible while running, so a store between the two declarations is not rejected by the later type.
3. **Annotations** are parsed in `varDeclaration`, parameter lists and after a parameter list. Parameter and return types are stored on `ObjFunction`.
4. **Runtime checks.** `callFunction` checks typed parameters and `OP_RETURN` checks a typed result. A new `OP_CHECK_TYPE` instruction checks a value of unknown type before it is stored in a fixed local. `OP_SET_GLOBAL` checks the global's fixed type.
5. **Limits of one pass.** A function compiled before something it uses is declared sees that name's type as unknown, so its uses are checked at runtime instead.

## Error messages

| Situation | When | Message |
|---|---|---|
| Wrong value for a variable | compile or run | `count is num, so it cannot hold str.` |
| Typed variable without a value | compile | `count needs a starting value, because num does not allow nil.` |
| Wrong argument | compile or run | `fee expects amount to be num, got str.` |
| Wrong number of arguments | compile or run | `Expected 1 arguments but got 2.` |
| Wrong return value | compile or run | `fee must return num, got nil.` |
| Wrong operands | compile or run | `Operands must be two numbers or two strings.`, `Operands must be numbers.`, `Operand must be a number.` |
| Wrong delegate field value | compile or run | `Field 'engine' expects Engine, got str.` |
| Return type on an initializer | compile | `An initializer cannot declare a return type.` |

Type names in messages are `num`, `str`, `bool`, `nil`, `map`, `fun`, `class`, or the class name for an instance.

## Breaking changes

Programs that relied on these now fail to compile, and need a small edit:

- reusing a variable for another kind of value: use a second name, or start it flexible with `var x;`
- an operator mistake, a wrong argument count or a wrong argument on a line that never ran
- assigning a non-function to a name declared with `fun`, or a non-class to a name declared with `class`

The language guide section "A variable can later hold a different kind of value" changes to describe flexible variables.

## Alternatives and tradeoffs

- **Types required everywhere, as in Go.** Everything is checked before running, but every program needs annotations.
- **Hints that are never checked, as in Python.** Nothing breaks, but types can be false.
- **Types removed after compiling, as in TypeScript.** No runtime cost, but data from outside can break them.
- **Class types matched by name only.** Simpler, but `: Engine` would mean something different on a delegate field than on a parameter, and a Car that delegates to an Engine could not be passed as one.
- **`num | str` union types and typed maps.** Useful, but they bring the hardest parts of TypeScript. They can be added later without changing the syntax above.

## Consequences

Most type mistakes in ordinary code become compile errors, and every type the compiler infers or a programmer writes holds while the program runs. Typed calls and returns cost one check per typed value, and fixed globals cost a check per store. Some existing programs need small edits, listed above.

## Language guide changes

Add a "Types" section after Functions, rewrite "A variable can later hold a different kind of value" for flexible variables, and add four rule identifiers:

| Rule | Covers |
|---|---|
| TYPE-01 | Annotation syntax, the type names, `?` for nil, and type names being contextual |
| TYPE-02 | Inference fixes a variable's type from its first value; unknown or `nil` starting values give a flexible variable |
| TYPE-03 | Mismatches between known types are compile errors: variables, arguments, argument counts, returns, operators and delegate fields |
| TYPE-04 | Typed parameters, returns, fixed locals given unknown values, and fixed globals are checked while running, with no off switch; class types match like delegate fields |

## Verification

Add `TestCLI` rows for each annotation site, each compile error and runtime failure in the table, `?` types accepting `nil`, inference from literals, calls and constructors, flexible variables, a function called before its declaration, a fixed global changed by code from an earlier prompt input, a HashMap value reaching a typed parameter, and a Car passing as an Engine. Update tests and smoke checks that relied on behavior listed under breaking changes, keeping runtime-path coverage by using values of unknown type. Add smoke checks for a typed function and a rescued type error.

## Size

Phase 1 took about 580 lines of Go: about 330 in the compiler for static types, annotations and inference, 200 for type descriptions, runtime matching and messages, and 50 in the VM, chunk and disassembler. Tests changed by about 150 lines, mostly existing rows that used literal type errors such as `nil + 1` to cause a runtime error, and the guide gained a Types section. Phase 2 is about another week.

## Settled questions

1. **Nil.** Typed places reject `nil` unless the type ends in `?`.
2. **Class types** match like delegate fields: an instance of the class, or one that answers all its methods.
3. **Typed variables** are allowed, mainly for variables without a starting value.
4. **HashMap values** stay flexible. Storing one in a typed place is checked while running.
5. **No union types** in version 1, other than `?` for nil.

## Open questions

1. **Editor support.** TypeScript's main daily value is errors shown while typing. Zacscript has no editor integration; that is a separate project.
