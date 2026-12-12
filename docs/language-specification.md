# Zacscript language guide

**This is the rulebook for the Zacscript you can run today.** It explains what you can write, what it means, and what is not supported yet.

Start with the examples. Read the precise details and testing notes at the end when you need them. Nothing in this guide changes how the interpreter works.

**Find a topic:**

| Topic | What you will learn |
|---|---|
| [Getting started](#getting-started) | A complete small program and how to run it |
| [Program structure](#program-structure) | Statements, semicolons, names, comments and keywords |
| [Variables and values](#variables-and-values) | Declaration, booleans, nil, numbers, strings, reassignment and scope |
| [Operators and comparisons](#operators-and-comparisons) | Arithmetic, equality, truthiness, `and` and `or` |
| [Conditions](#conditions) | Choosing work with `if`, `else` and `switch` |
| [Loops](#loops) | Repeating work with `while`, `for`, `for (var x in list)` and `next` |
| [Functions](#functions) | Parameters, calls, return values and current limitations |
| [Types](#types) | Parameter and return types, inference, and when types are checked |
| [Classes and objects](#classes-and-objects) | Classes, instances, initializers, methods and fields |
| [Collections](#collections) | Lists, HashMaps, keys, membership and deletion |
| [Managed scopes](#managed-scopes-with-use) | Automatic cleanup with `use`, `acquire()` and `release(error)` |
| [Error handling](#error-handling) | Compile/runtime errors, `begin`, `rescue`, `retry` and `assert` |
| [Function contracts](#function-contracts) | Optional `require` and `ensure` checks, `old` and `result` |
| [Tests](#tests) | Tests in `///` comments and running them with `-test` |
| [Built-in functions](#built-in-functions) | The functions Zacscript provides |

After the language sections, see [differences from Lox](#what-zacscript-does-differently-from-lox), [unsupported features](#what-you-cannot-use-yet), and [precise details](#precise-details) such as limits, CLI behavior and GC.

## Getting started

This program creates a person, saves a score, and prints both:

```javascript
class Person {
  init(name) { this.name = name; }
  greet() { return "Hello, " + this.name; }
}

var person = Person("Tessy");
var scores = HashMap();
scores[person.name] = 95;

print person.greet();       // prints: Hello, Tessy
print scores[person.name]; // prints: 95
```

`class` describes a kind of object. `Person("Tessy")` creates one object. `var` gives a value a name. `HashMap()` creates a collection of keys and values. `print` displays a value.

Save a program in a file and run it from the repository root:

```sh
go run . example.zac
```

Use a file for multi-line programs. Running `go run .` without a path starts the interactive prompt, which accepts one complete program or expression **per input line**. It does not gather several lines into a declaration.

## Program structure

### End ordinary statements with a semicolon

```javascript
var score = 95;
score = score + 1;
print score; // prints: 96
```

Use `;` after variable declarations, expression statements, `print`, `return`, `next` and `retry`. Function and class declarations end with their closing brace instead.

There is one convenience exception: a whole submission containing just an expression without `;` prints its result. This works in the prompt **and in a file**:

```javascript
2 + 3 // prints: 5
```

Writing `2 + 3;` instead evaluates the expression and discards the answer. A normal `add(2, 3);` call also discards its returned value; use `print` to display it.

Empty files and files containing only comments or whitespace succeed without printing anything. The interpreter checks the whole submission for compile errors before executing it. A compile error prevents all statements in that submission from running.

### Comments

```javascript
#!/usr/bin/env zacscript
/*
 * Person keeps a name and greets.
 */
var total = 1 + /* inline */ 2; // until the end of the line
print total;                    // prints: 3
```

`//` starts a comment that lasts to the end of the line. `/*` starts a block comment that ends at the next `*/`, so it can span lines or sit in the middle of an expression. Block comments do not nest: in `/* a /* b */ c */`, the comment ends after `b`, and `c */` is ordinary code. A file that ends before the closing `*/` fails with `Unterminated block comment.`, reported on the line where the comment opened. Inside a string, `//`, `/*` and `*/` are ordinary text.

A first line starting with `#!` is skipped, so a script can run directly as `./script.zac` on systems that support it. Each prompt input counts as a first line, so the prompt ignores one too. `#` anywhere else is a compile error, `Unexpected '#'. Use // for comments.`, and stays reserved for later syntax.

A comment starting with `///` can hold a test; see [Tests](#tests).

Rule references: **LEX-07, LEX-08, LEX-09**.

### Names and keywords

Names may contain English letters, digits and `_`, but cannot start with a digit. Capitalization matters: `score` and `Score` are different names. Non-ASCII text such as `茶` is allowed in strings, not in names.

Space, tab, carriage return, newline and comments separate tokens. Error line numbers start at 1 and advance at each newline, including newlines inside block comments and strings.

These words belong to the language and cannot be ordinary variable names:

```text
and     assert  begin   case    class   const   default
delegate else   exception false for     fun     if      ignore
in      next    nil     or      print   raise   rescue  retry   return
switch  this    true    use     var     while
```

`super` is an ordinary identifier. `HashMap`, `len` and the other built-in names are ordinary names, not keywords. `continue`, `break`, `catch` and `throw` have no special statement meaning.

Rule references: **LEX-01, LEX-02, LEX-03, STMT-01, STMT-02, CLI-01, CLI-02**.

## Variables and values

### What values can a variable hold?

| Kind of value | Examples | Meaning |
|---|---|---|
| Number | `42`, `3.14`, `-5` | A numeric value; whole and fractional numbers use the same type |
| String | `"Hello"`, `""` | Text inside double quotes; `""` is empty text |
| Boolean | `true`, `false` | A yes/no or true/false value |
| Nil | `nil` | An explicit “no value” value; also the default for an uninitialized variable |
| Function | A function declared with `fun` | Code you can save and call later |
| Built-in function | `clock`, `len` | A function supplied by the interpreter |
| Class | A declared class such as `Person` | A class value you can call to create an instance |
| Instance | The result of `Person("Tessy")` | One object, with its own fields |
| Saved method | `person.greet` | A method remembering the object it belongs to |
| HashMap | `HashMap()` | A mutable collection of keys and values |

The function, class and method examples assume those names have been declared. Later sections show how to create and use each one.

Write booleans and `nil` in lowercase, without quotes. `true` is a boolean, but `"true"` is text. Likewise, `nil` is different from `"nil"`, `false`, `0` and `""`. Zacscript does not automatically convert one kind of value to another.

### Declare a variable with `var`

A variable is a name that holds a value. A declaration has these parts:

```text
var name = value;
│   │      │
│   │      └─ the starting value
│   └──────── the name you choose
└──────────── declares the variable
```

For example:

```javascript
var age = 25;
var price = 19.95;
var name = "Tessy";
var isActive = true;
var isFinished = false;
var result = nil;

print age;        // prints: 25
print price;      // prints: 19.95
print name;       // prints: Tessy
print isActive;   // prints: true
print isFinished; // prints: false
print result;     // prints: nil
```

Use `var`, a space, a valid name, `=`, a starting value, then `;`. You do not need to write a type: the starting value gives the variable its type (see the next sections and [Types](#types)). Go's `:=` declaration syntax is not supported.

### Leaving out the starting value gives `nil`

```javascript
var result;
print result; // prints: nil

result = 42;
print result; // prints: 42
```

`var result;` declares the variable with `nil`. Later, `result = 42;` updates it. Use `var` to declare a name; use `=` without `var` to update an existing variable.

### A variable keeps the type of its first value

```javascript
var answer = 42;
answer = 43;          // fine: still a number
answer = "forty-two"; // compile error: answer is num, so it cannot hold str.
```

The first value fixes the variable's type, as in TypeScript and Go. Use a second name for a value of another kind.

A variable is **flexible**, holding any value as in earlier versions, when it starts without a value or with a value whose type the compiler cannot know, such as a HashMap entry:

```javascript
var result;              // flexible
result = 42;
result = "forty-two";    // fine

var price = prices["tea"]; // flexible
```

Write a type to fix a flexible variable, as in `var result: str?;` (see [Types](#types)). Operations still need matching types: `1 + "2"` is a compile error, not an automatic conversion.

Rule reference: **TYPE-02**.

Reading an undefined global or assigning to one raises a runtime error. Assignment does not create a variable.

### Inner blocks have their own local names

```javascript
var name = "outside";
{
  var name = "inside";
  print name; // prints: inside
}
print name;   // prints: outside
```

This is called **scope**: where a name is visible. An inner name can temporarily hide an outer name. It does not replace the outer variable.

- A global name can be declared again with `var`.
- A local name cannot be declared twice in the same scope.
- A local variable cannot read itself while its initial value is being calculated.
- Function parameters and the function's outer body share a scope.
- A variable declared in a `for` initializer belongs to that loop.

An ordinary `{ statements }` block creates a scope. The braces around a class or switch body have their own syntax and are not ordinary statement blocks.

Rule references: **VAL-01, SCOPE-01, SCOPE-02**.

### Fix a value for good with `const`

A constant is a name whose value never changes. The compiler works out the value before the program runs and puts it wherever the name appears.

```javascript
const MINUTE = 60;
const HOUR = 60 * MINUTE;        // 3600, worked out before the program runs
const GREETING = "Hi " + "Tessy";
const DEBUG = false;

print HOUR;                      // prints: 3600
HOUR = 1;                        // compile error: Cannot assign to constant 'HOUR'.
```

The value after `=` may use only:

- `nil`, `true`, `false`, numbers and strings
- constants declared earlier
- `( )`, `-`, `!`, `+`, `*`, `/`, `==`, `!=`, `<`, `<=`, `>`, `>=`, `and`, `or` and `?:`

Anything that needs the program to run is a compile error: calling a function or class such as `HashMap()`, reading a variable, `this`, and field or map access. So a constant holds only `nil`, a boolean, a number or a string, never a map or an object. A type error such as `const BAD = 1 + "a";` is a compile error with the message the program would have raised at runtime. Arithmetic matches runtime results, so `const INF = 1 / 0;` is positive infinity.

Constants follow the same scope rules as `var`:

- At the top level, `const` declares a global constant. Inside a block or function, the constant ends with the block.
- An inner block may hide a constant with its own `var` or `const`, and a parameter may hide a global constant.
- A function may use the constants of the function around it, even though closures are not supported yet.
- Assigning to a constant is a compile error everywhere, including inside functions.

A global constant must be declared before any code that uses its name, because the compiler reads the program once and cannot put in a value it has not seen yet:

```javascript
fun reset() { LIMIT = 0; }
const LIMIT = 3;  // compile error: Constant 'LIMIT' must be declared before any code that uses its name.
```

A global constant cannot be declared again with `var`, `const`, `fun` or `class`, and a name already used as a global variable cannot become a constant. At the prompt these rules hold across inputs: a constant keeps its value for the rest of the session, and an input with a compile error adds no constants. `const` cannot be the body of an unbraced `if` or loop, or a `for` initializer.

Rule references: **CONST-01, CONST-02, CONST-03, CONST-04, CONST-05**. Design details: [ADR 0006](adr/0006-add-constants.md).

### Numbers

Zacscript currently has one number type, backed by Go's `float64`. It does not have separate integer and decimal types. A source number is digits with an optional fractional part, such as `12` or `12.34`; the minus in `-5` is an operator.

Write `0.5`, not `.5`, and `123.0`, not `123.`. Exponents such as `1e3`, hexadecimal numbers and digit separators are not supported as numeric literals. A literal outside what the number parser accepts is a compile error.

### Strings are text between double quotes

```javascript
var name = "Tessy";
print "Hello, " + name; // prints: Hello, Tessy
print "caf" + "é";     // prints: café
```

Strings may contain non-ASCII text and actual line breaks. Their text is kept as written; no Unicode normalization is performed.

**There are no escape sequences yet.** Writing `\n` inside a string gives a backslash and an `n`, not a line break. A backslash also cannot escape a double quote. A string without a closing quote is an error.

**Interpolation does not work yet.** A string containing `${...}` fails compilation. The scanner recognizes that notation, but the compiler cannot execute it. Use string concatenation for now. There is also no implemented escape for writing a literal `${` within a string.

Rule references: **LEX-04, LEX-05, LEX-06**.

## Operators and comparisons

### Arithmetic

```javascript
print 2 + 3 * 4;   // prints: 14
print (2 + 3) * 4; // prints: 20
print 9 / 2;       // prints: 4.5
print 10 - 3 - 2;  // prints: 5
```

`-`, `*`, `/` and numeric comparisons require numbers. `+` accepts either two numbers or two strings. It does not convert between them automatically.

### Only `false` and `nil` count as false

```javascript
if (0) print "zero counts as true"; // prints: zero counts as true
print !nil;                        // prints: true
print !false;                      // prints: true
print !"";                         // prints: false
```

Zero and the empty string count as true, as do all objects. `!` means “not” and always produces a boolean.

### Equality compares values, not their printed appearance

```javascript
print 1 == "1";               // prints: false
print "hel" + "lo" == "hello"; // prints: true
print 3 >= 2;                 // prints: true
print nil != false;           // prints: true
```

Use `==` and `!=` for equality. Different types are unequal. Strings compare by text. Numbers and booleans compare by value, and `nil` equals `nil`.

For classes, instances, functions, maps and saved methods, equality asks whether both values refer to the **same object**, not whether their contents match. Copying a saved method keeps its identity; retrieving the method again creates another saved-method value. Copies of the same built-in function compare equal.

`<`, `<=`, `>` and `>=` compare numbers only, not strings.

### `and` and `or` skip unnecessary work

```javascript
var changed = false;
false and (changed = true);
print changed;            // prints: false
print nil or "fallback";  // prints: fallback
print "ready" and 42;     // prints: 42
```

`and` stops if its left value is falsey. `or` stops if its left value is truthy. They return the selected operand, which does not have to be a boolean.

### Choose a value with `?:`

```javascript
var score = 72;
print score >= 50 ? "passed" : "try again"; // prints: passed
print 0 ? "yes" : "no";                      // prints: yes

var calls = 0;
fun count() { calls = calls + 1; return calls; }
print false ? count() : 0;                   // prints: 0
print calls;                                 // prints: 0
```

`condition ? a : b` evaluates the condition once, then only the chosen operand. Only `false` and `nil` choose the final operand, so `0` and `""` choose the middle one. Unlike `score >= 50 and "passed" or "try again"`, it still gives the middle value when that value is `false` or `nil`.

Rule references: **VAL-02, VAL-03, VAL-04, EVAL-02, EVAL-04**. Number edge cases and operator order are in [Precise details](#precise-details).

## Conditions

### Choose with `if` and `else`

```javascript
var score = 72;
if (score >= 50) {
  print "passed"; // prints: passed
} else {
  print "try again";
}
```

The `else` part is optional. Without braces, an `else` belongs to the nearest unmatched `if`. Put variable, function and class declarations inside a block when using them as a branch or loop body.

### Choose a matching case with `switch`

```javascript
var role = "admin";
switch (role) {
  case "admin": print "full access"; // prints: full access
  case "guest": print "read only";
  default: print "unknown role";
}
```

The first equal case wins. Only its body runs, even if that body is empty. There is no fallthrough into the next case and no need for `break`.

The switch value is evaluated once. Case expressions run in order until a match is found; later ones do not run. An optional `default` must come last and runs only if nothing matches. A case label does not create its own scope; use `{ ... }` inside a case for local declarations.

Rule references: **FLOW-01, FLOW-03**.

## Loops

### Repeat while a condition is true with `while`

```javascript
var n = 3;
while (n > 0) n = n - 1;
print n; // prints: 0
```

Check the condition before each iteration. If it is false at the start, the body does not run.

### Count or update a variable with `for`

```javascript
var total = 0;
for (var i = 0; i < 5; i = i + 1) {
  if (i == 2) next;
  total = total + i;
}
print total; // prints: 8
```

The three parts of `for` are the initializer, condition and increment. The initializer runs once, the condition is checked before each iteration, and the increment runs after the body or a `next;`.

All three parts are optional. If the condition is absent, it is treated as true. There is no `break` statement.

### Loop over the items of a list with `for (var x in list)`

```javascript
var total = 0;
for (var price in [2, 3, 5]) {
  total = total + price;
}
print total; // prints: 10
```

The body runs once per item, in order, with `price` a new local holding the current item. `next;` moves to the next item. The loop reads the list's current length before each item, so items pushed during the loop are visited too. Looping over anything other than a list is an error: a compile error when the compiler knows the value is not a list, and otherwise `Can only loop over a list.` while running. A typed list gives the loop variable its item type.

Rule reference: **LIST-04**.

### Skip the rest of an iteration with `next`

`next;` means “skip the rest of this iteration.” In a `for` loop, it still runs the increment. In a `while` loop, it returns to the condition. It targets the nearest loop, even from a switch inside that loop. It cannot jump into a caller's loop or be used outside a loop.

Rule references: **FLOW-01, FLOW-02**.

## Functions

### Declare a function, call it, and return an answer

```javascript
fun add(a, b) {
  return a + b;
}

print add(2, 3); // prints: 5
```

`a` and `b` are the function's parameters. A call supplies arguments for them. The argument count must match exactly. `add(2)` is a compile error when `add` was declared earlier in the same input; otherwise the count is checked when the call runs, after the arguments are evaluated left to right.

`return value;` ends the current function immediately. `return;` and reaching the end return `nil`. Each call has its own local variables. A `return` exits any loops and protected blocks inside that function as well. You cannot use `return` at the top level of a script.

Functions can call themselves, be assigned to variables, and be passed or returned like other values:

```javascript
fun twice(n) { return n * 2; }
fun apply(operation, value) { return operation(value); }

var operation = twice;
print apply(operation, 6); // prints: 12
```

Functions and saved methods can also be stored in fields or maps. Classes and built-ins are callable too. Trying to call a number, string or another non-callable value raises `Can only call functions and classes.`

### Important limit: no closures yet

A nested function can exist, but it cannot use a local variable or parameter belonging to an enclosing function. That requires **closures**, which are not implemented.

This is rejected:

```javascript
fun outer(name) {
  fun inner() { return name; }
}
// compile error: Cannot capture an enclosing local variable before closures are supported.
```

The same restriction applies to capturing an outer `this`, local class name, or a local function's own enclosing declaration. It is rejected instead of silently using a same-named global. A nested function that does not capture outer locals is allowed.

Global recursion and mutual recursion are allowed, provided the required globals have been defined before the calls execute.

Rule references: **FUN-01, FUN-02, FUN-03, FUN-04**.

## Types

### Write types on parameters and return values

```javascript
fun fee(amount: num): num {
  return amount * 0.02;
}

var total = fee(100); // total is num, worked out from fee's return type
var note: str?;       // a variable without a starting value
```

Write `name: type` after a parameter or variable name, and `: type` after a function's parameter list for its return value. Ordinary variables get their type from their first value, so most code needs types only on functions. An initializer cannot declare a return type.

| Type | Holds |
|---|---|
| `num`, `str`, `bool` | A number, a string, a boolean |
| `map` | A HashMap |
| `fun` | Anything callable: a function, a saved method, a built-in or a class |
| `list`, `[num]` | Any list, or a list of `num` items (see [lists](#store-values-in-order-with-a-list)) |
| A class name, such as `Engine` | An instance of that class, or of any class that answers every method of it |

A trailing `?` also allows `nil`, as in `str?`. Without it, `nil` is rejected. Type names are not keywords: they mean types only after `:`, so a variable named `str` still works.

Rule reference: **TYPE-01**.

### Mistakes between known types stop the program before it runs

```javascript
fun fee(amount: num): num { return amount * 0.02; }

fee("ten");        // compile error: fee expects amount to be num, got str.
fee(1, 2);         // compile error: Expected 1 arguments but got 2.
var count = 5;
count = "five";    // compile error: count is num, so it cannot hold str.
print "Score: " + 95; // compile error: Operands must be two numbers or two strings.
```

The compiler knows the type of literals, constants, variables with a fixed type, `this`, operator results, calls to functions declared earlier with a return type, calls to classes, and the built-ins `clock`, `len`, `HashMap`, `has` and `hasField`. When both sides of a store, argument, return or operator have known types that do not match, the file does not start: exit code 65. The compiler reports every such mistake it finds, not only the first. Storing a value of a known non-instance type in a delegate field, such as `car.engine = "V8";`, is a compile error too.

Rule reference: **TYPE-03**.

### Values of unknown type are checked while running

```javascript
var prices = HashMap();
prices["tea"] = "cheap";
fee(prices["tea"]); // Runtime error: fee expects amount to be num, got str.
```

A HashMap entry, a field, a method call's result and an untyped function's result have no type the compiler can know. Zacscript checks them where they reach a typed place: a typed parameter when the function starts, a typed function's result when it returns (including reaching the end with `nil`), and a variable with a fixed type when it is assigned. A global's fixed type is also checked when code compiled before its declaration, or at an earlier prompt input, assigns it. Redeclaring a global with `var`, `fun` or `class` gives it a new type.

A failed check is an ordinary runtime error with exit code 70, and `rescue` can handle it. No setting turns type checks off.

A class type accepts an instance of that class, or of a class that answers all of its methods, the same rule a delegate field uses. So a `Car` that delegates to an `Engine` can be passed where an `Engine` is expected:

```javascript
fun service(e: Engine) { return e.start(); }
print service(Car()); // works: Car answers start through its engine
```

Rule reference: **TYPE-04**. Design details: [ADR 0011](adr/0011-add-optional-types.md).

## Classes and objects

### A class describes objects; calling it creates one

```javascript
class Person {
  init(name) { this.name = name; }
  greet() { return "Hello, " + this.name; }
}

var person = Person("Tessy");
print person.name;    // prints: Tessy
print person.greet(); // prints: Hello, Tessy
```

`person` is an **instance**: one object created from the class. It has its own fields. `this` means the instance whose method is running.

`init` runs when the instance is created. Its arguments come from the class call. A class without `init` accepts no arguments.

An initializer always returns its instance, including when it ends with `return;`. It cannot return a different value with `return expression;`. Calling `person.init(...)` explicitly, or through a saved method, also returns that instance. An ordinary function named `init` is just an ordinary function.

Class declarations create distinct class objects, even if they share a printed name. Class names are retained for printing. Classes themselves do not have instance fields or static methods. Inheritance is not implemented. You cannot assign to `this` or use it outside a class method context.

### A saved method remembers its original object

```javascript
class Person {
  init(name) { this.name = name; }
  greet() { return "Hello, " + this.name; }
}

var person: Person? = Person("Tessy");
var sayHello = person.greet;
person = nil;
print sayHello(); // prints: Hello, Tessy
```

Access without parentheses saves the method; parentheses call it. A saved method keeps its original receiver even if it is stored on another object. This is supported, even though general closures are not.

Methods can call other methods through `this`. A saved `init` method follows the same initializer rules as a direct call.

Rule references: **OBJ-01, OBJ-02, OBJ-03**.

### Add fields when you need them

```javascript
class Person {}
var person = Person();

person.name = "Tessy";
person["sc" + "ore"] = 95;

print person.name;     // prints: Tessy
print person["score"]; // prints: 95
```

Dot access uses a name written in the program. Bracket access lets the program calculate the name. For instance fields and methods, the computed name must be a string. Fields can hold any value, and assigning a field returns the assigned value.

A field is checked before a method with the same name. If that field is `nil` or not callable, a method call does not silently fall back to the class method.

### Missing, empty and deleted are different

```javascript
class Person {}
var person = Person();

person.name = nil;
print hasField(person, "name"); // prints: true
print delete(person, "name");   // prints: true
print hasField(person, "name"); // prints: false
print delete(person, "name");   // prints: false
```

Setting a field to `nil` does not remove it. `delete` removes an own field and tells you whether it existed. `hasField` and `delete` examine own fields, not class methods. Deleting a field that hid a method makes that method visible again.

Reading a name that is neither a field nor a method raises an error such as `Undefined property 'name'.` Use `hasField` to check for an own field, or handle a failing access with `rescue`.

Rule references: **OBJ-04, OBJ-05**.

### Forward methods to named parts

```javascript
class Engine {
  init() { this.speed = 0; }
  start() { return "Running"; }
  setSpeed(n) { this.speed = n; return this; }
}
class Car {
  delegate engine: Engine;
  init(engine) { this.engine = engine; }
  honk() { return "Beep"; }
}
var car = Car(Engine());
print car.start(); // prints: Running
car.setSpeed(5);
print car.honk();  // prints: Beep
print car.engine.speed; // prints: 5
```

`delegate engine: Engine;` forwards methods promised by `Engine`, including its own forwarded methods, except `init`. It never exposes arbitrary fields: read `car.engine.speed`, not `car.speed`. Variables keep the ordinary `var car = ...` syntax.

Inside the method, `this` is the part. `car.setSpeed(5)` returns the engine, so `car.setSpeed(5).honk()` raises a runtime error. Use separate calls as above, or define `Car.setSpeed` to call its engine and return `this` when you want car-level chaining. Forwarding never changes a returned value.

Rule reference: **OBJ-06**.

### Resolve multiple parts by depth, then by method list

Calls check the object's own fields, then its class's own methods, then the shortest path through declared delegate classes. Equal-depth paths are ambiguous even when they reach the same object. An own method or field settles the conflict. Otherwise call the part explicitly, such as `car.engine.start()`.

A list narrows the forwarded names: `delegate engine: Engine (start, setSpeed);`. It also filters nested names. At the same depth, a listed name wins over an unlisted delegate. A nearer unlisted method still beats a deeper listed one.

Once a route picks a part, that part receives an ordinary call: its fields first, then its methods, then its delegates. A function stored in `car.engine.start` therefore answers `car.start()` too. Extra methods or fields on the actual part never enlarge the declared forwarding surface.

Rule references: **OBJ-07, OBJ-08**.

### Replace parts without invalidating saved forwarders

Reading `var start = car.start;` saves the car and the method name. Each `start()` call looks up the car's current engine. Dot calls, computed calls such as `car["start"]()`, and saved calls use the same forwarding rules.

A delegate assignment accepts any instance whose class supplies the required method names, regardless of class name or argument counts. With a list, only those names are required. Without a list, every unambiguous method promised by the declared class is required. An ambiguous name remains an error when used. Normal call-time argument checks still apply.

Every delegate must be set before `init` returns; a class with delegates must declare `init`. An early forwarded call reports `Car's engine is not set yet.`, including on an object that escaped a failing initializer. Delegate fields cannot hold `nil` or be deleted. Assignment rejects a loop through delegate fields and leaves the old value unchanged; ordinary back-reference fields are allowed.

Rule reference: **OBJ-09**.

### Reject invalid declarations before dispatch

Duplicate delegate fields, duplicate list entries, a name in two lists, an empty list, listed `init`, and a list naming an outer class's own method are compile errors. A class naming itself as its delegate type is also a compile error.

Listed names must exist in the declared class. The compiler checks trustworthy earlier top-level declarations in the same compilation; calls and global writes discard that information. Otherwise the VM checks the list when the declaration executes. Class information is not carried between REPL inputs. Missing or ambiguous calls remain runtime errors, catchable with `rescue`. A delegate field given a value of a known non-instance type, such as `car.engine = "V8";`, is a compile error (see [Types](#types)).

`-lint` warns about ambiguous forwarded names when a class declaration executes, without rejecting the class. See [ADR 0009](adr/0009-add-delegation.md) for the design and diagnostics.

Rule reference: **OBJ-10**.

## Collections

### Store values in order with a list

```javascript
var cart = ["tea", "milk"];
push(cart, "bread");
print len(cart);       // prints: 3
print cart[0];         // prints: tea
cart[1] = "oat milk";
print cart;            // prints: ["tea", "oat milk", "bread"]
print pop(cart);       // prints: bread
insert(cart, 0, "coffee");
print remove(cart, 1); // prints: tea
```

Write a list with square brackets; `[]` is an empty list, and a trailing comma is allowed. A list can hold any values, including other lists. Assignment shares the list rather than copying it. `==` compares contents: two lists are equal when they have the same length and equal items in order, so `[1, [2]] == [1, [2]]` is true. `print` shows strings inside a list in quotes, and a list that contains itself prints `[...]` where it repeats. A literal can have at most 255 items; build longer lists with `push`. Lists cannot be HashMap keys or constants.

Rule reference: **LIST-01**.

### List indexes start at 0 and must be in range

`xs[i]` reads an item and `xs[i] = value` replaces one. An index must be a whole number from `0` to `len(xs) - 1`. Anything else is an error, including a negative index: `xs[-1]` fails with `List index -1 is out of range for a list of length 3.` instead of reading the last item. Use `xs[len(xs) - 1]` for the last item. Writing at `len(xs)` does not add an item; use `push`. `xs[i](args)` calls a callable item.

Rule reference: **LIST-02**.

### Add and remove items with `push`, `pop`, `insert` and `remove`

`push(xs, value)` adds to the end and `insert(xs, i, value)` puts a value at index `i`, moving later items up; `i` may be `len(xs)`. Both give back `nil`. `pop(xs)` removes and gives back the last item, and fails with `Cannot pop from an empty list.` on an empty list. `remove(xs, i)` removes and gives back the item at index `i`.

Rule reference: **LIST-03**. Design details: [ADR 0013](adr/0013-add-lists.md).

### A list keeps the type of its items

```javascript
var prices = [1.5, 2.0];  // a list of num
push(prices, "tea");      // compile error: List holds num, so it cannot hold str.
var first = prices[0];    // first is num
var names: [str] = [];    // an empty list needs its item type written
var mixed = [1, "a"];     // mixed items: a flexible list
```

A list literal whose items share one type is a list of that type, written `[num]`. A list literal stored in a typed place, such as `var names: [str] = [];` or a `[str]` parameter, takes that place's item type. An empty literal elsewhere, or one with mixed items, is a flexible list, written `list`, which holds anything.

A typed list remembers its item type while the program runs, so code that does not know the type still cannot add a wrong item: pushing `"tea"` into a list of `num` from an untyped function fails with the same message. A `[num]` parameter accepts only lists created as lists of `num`, so a flexible list fails there even if every item happens to be a number. Item types must match exactly: a `[Car]` is not a `[Engine]`.

### Store values under keys with a HashMap

```javascript
var scores = HashMap();
scores["Tessy"] = 95;
scores["Alex"] = 80;

print scores["Tessy"];       // prints: 95
print has(scores, "Alex");   // prints: true
print len(scores);           // prints: 2
print delete(scores, "Alex"); // prints: true
print len(scores);           // prints: 1
```

`HashMap()` takes no arguments and creates an empty map. Use brackets to read or write entries, not dots. Assignment returns the value you stored. Values can include objects, functions, saved methods, other maps, or the map itself.

Allowed keys are strings, numbers, booleans and `nil`. `1`, `"1"` and `true` are different keys. Strings match by text. Positive and negative zero identify the same key. Infinities are allowed, but NaN is rejected for all key operations, including calls through entries. Objects, functions and maps cannot be keys.

### A missing key is not the same as a key storing `nil`

```javascript
var values = HashMap();
values["answer"] = nil;

print has(values, "answer"); // prints: true
print values["answer"];     // prints: nil
print has(values, "absent"); // prints: false
```

Reading or calling a missing entry raises `Undefined map key.` Overwriting an entry does not increase length. Deleting an absent key returns false and leaves length unchanged. Length counts existing entries, not reserved storage or deleted buckets.

Assigning a map to another variable shares it; it does not make a copy:

```javascript
var first = HashMap();
var second = first;
second["x"] = 7;

print first["x"];          // prints: 7
print first == second;     // prints: true
print first == HashMap();  // prints: false
```

You can call a function or saved method stored in a map with `map[key](arguments)`. Maps do not yet have literals, iteration, a promised entry order, or comparison by contents.

Rule references: **MAP-01, MAP-02, MAP-03, MAP-04, MAP-05**.

## Managed scopes with `use`

Turn on detailed logging temporarily. Even if a function returns from inside the block, the next operation sees the previous setting.

```javascript
class Settings { init() { this.verbose = false; } }
class VerboseLogging {
  init(settings) { this.settings = settings; }
  acquire() {
    this.previous = this.settings.verbose;
    this.settings.verbose = true;
    return this.settings;
  }
  release(error) { this.settings.verbose = this.previous; }
}

var settings = Settings();
use VerboseLogging(settings) as active {
  print active.verbose; // true
}
print settings.verbose; // false
```

`use` evaluates the manager once. It checks both methods before calling `acquire()`. The optional `as` name is local to the block and holds the result of `acquire()`. Omit `as active` when you don't need that result. `as` is still a normal name elsewhere.

The compiler rejects known non-instance managers. At runtime, missing methods or wrong argument counts raise `TypeError` before acquisition. Leave the single parameter of `release(error)` untyped so it accepts `nil` and any failure. Methods may be delegated. Changing the local name or replacing a delegate cannot redirect the saved cleanup method.

- If `acquire()` fails, the block never starts and this manager gets no `release` call.
- After successful entry, `release(nil)` runs exactly once on normal completion or when `return`, `next` or an allowed `retry` leaves the block. An exhausted retry passes the last exception to `release(error)` instead. A return expression runs before cleanup and postconditions run afterwards.
- An escaping exception runs `release(error)` before an outer rescue. Recovery inside the block leaves the manager active. Contract violations pass a failure with `kind` equal to `"ContractViolation"` and still bypass rescue.
- Nested managers release in reverse order. A release return value never suppresses a failure. A failing release cancels a normal exit. If an exception is already escaping, it stays primary. `err.cleanupFailures` contains the exceptions that escaped release, innermost first. Rethrowing the primary adds no duplicate. Rescue filters match only the primary. A contract violation during cleanup still bypasses rescue.

`use` manages cleanup, not ownership. It cannot prevent a caller from keeping a reference or calling the methods directly. Run `go run . -test testdata/use.zac` for [examples](../testdata/use.zac) or see [ADR 0017](adr/0017-managed-scopes-with-use.md).

## Error handling

### Compile errors prevent a program from starting

Missing syntax, invalid assignment targets and forbidden uses such as top-level `return` are compile errors. `rescue` cannot catch them. An unterminated string is also a compile error.

### Runtime errors can be handled with `rescue`

```javascript
var values = HashMap();
begin {
  print values["missing"];
} rescue {
  print "No value was stored"; // prints: No value was stored
}
print "Still running";         // prints: Still running
```

Run the `begin` body. If it succeeds, skip `rescue`. If a language runtime error escapes it, stop that body and run `rescue`. After rescue finishes, continue after the whole statement.

This also works when a called function fails. Failed calls and inner local variables are discarded; surviving outer variables remain. An error in a rescue body can reach an outer handler, but is not caught again by that same handler.

### Handle only the failures you understand

```javascript
exception ImportFailed;
fun readPrice(catalog, key) {
  begin {
    return catalog[key] * 2;
  } rescue KeyError (err) {
    raise ImportFailed("Missing product: " + key, err);
  }
}

begin {
  print readPrice(HashMap(), "book");
} rescue ImportFailed (err) {
  print err.message;        // Missing product: book
  print err.cause.kind;     // KeyError
  print err.cause.function; // readPrice
}
```

If the catalog contains a string instead of a number, the multiplication raises `TypeError`. Neither handler catches it. A broken price should never look like a missing product.

Declare an exception at top level before use. Its global name cannot be reassigned. The short form takes a string message and an optional exception as its cause. The class form, `exception Missing { init(key) { this.key = key; } }`, supports methods and fields and defaults the message to the class name. Only exception instances can be raised. A dynamically supplied non-exception raises `TypeError`.

Handlers match the exact class in source order. Use `rescue KeyError, IndexError (err)` to share a response. The binding is optional and local to the handler. A final `rescue (err)` or `rescue` catches any remaining script exception. Duplicate names and handlers after a catch-all are compile errors. Contract violations and compiler errors bypass all handlers.

Built-in exceptions are `KeyError` (missing map key), `IndexError` (invalid list position or empty pop), `NameError` (undefined global), `PropertyError` (property lookup), `AssertionError`, `StackOverflowError` and `TypeError` (invalid operands, arguments, assignments and other type failures).

`err.kind` and `err.message` describe the failure. `err.cause` holds the explicit cause, or `nil` if absent. When a new exception first arises inside a rescue or a helper it calls, Zacscript automatically saves the innermost rescued error as its cause unless you supplied one. Bare `raise;` propagates the original failure outward, skipping sibling handlers. Raising an existing exception preserves its first trace and cause.

Use `err.frames[0]` for the exact origin. Frames list `file`, `line`, `column` and `function`, innermost first. `err.file`, `err.column` and `err.function` come from the first frame. For compatibility, `err.line` and the strings in `err.stack` keep the original instruction line. A lookup spanning lines 2 to 4 can report line 4 there, while the CLI and `err.frames[0]` point to the start on line 2. Before the first raise, the origin fields are `nil` and both lists are empty. Each read of `frames`, `stack` or `cleanupFailures` returns a fresh list. Cleanup entries are the actual exceptions, each with its own trace.

All diagnostic properties are read-only. **Migration:** rename custom exception fields, methods or delegates named `file`, `column`, `frames` or `cleanupFailures`. These names remain available on ordinary classes.

| Diagnostic | What to do |
|---|---|
| EH001: empty or comment-only rescue | Recover, remove the handler, or explicitly ignore a named failure. |
| EH004: redundant rethrow | Remove the redundant clause. If all handlers just rethrow, drop `begin` and the handlers but keep the braces for scope. A rethrow that shields a failure from a real fallback is allowed. |
| EH005: misplaced `ignore;` | Use it alone in a named handler, such as `rescue KeyError { ignore; }`. Never ignore a catch-all. |

These errors stop compilation in every mode. `-lint` also warns about a literal fallback in a catch-all (EH002) and a direct unbounded retry (EH003). See [the runnable examples](../testdata/exceptions.zac) and [the compiler policy](adr/0016-opinionated-compiler-and-safe-refactoring.md).

### Exception families

Give a repeated list of rescue filters a name. The exception keeps its original class, fields, cause and trace.

```javascript
exception family LookupFailure { KeyError, IndexError }
var family = "Smith";
begin {
  print HashMap()[family];
} rescue LookupFailure (err) {
  print err.kind; // KeyError
}
```

Declare a family once at top level, after its members and before using it. Include at least one concrete exception. Built-ins are allowed, duplicates and nested families are not. `family` stays an ordinary name outside this declaration. A family can only appear as a rescue filter. Raise a specific exception and use `ignore;` only with explicitly named concrete exceptions.

Put specific rescues first. After `rescue KeyError`, a later `rescue LookupFailure` still handles `IndexError`. Reversing them is a compile error because the family already covers `KeyError`. Different families can share members across handlers, but each exception may appear only once within one handler's expanded list. See [ADR 0018](adr/0018-classify-errors-with-exception-families.md).

### Retry repeats the whole protected body

```javascript
var values = HashMap();
var attempts = 0;

begin {
  attempts = attempts + 1;
  print values["answer"]; // prints: 42
} rescue {
  values["answer"] = 42;
  retry;
}
print attempts; // prints: 2
```

The first attempt fails before printing the missing value. Rescue stores it and restarts the whole `begin` body. The second attempt succeeds.

**Retry does not undo changes.** Keep a payment outside the block if only receipt delivery should repeat. `retry;` has no limit. `retry(3);` allows three **additional** attempts. On the fourth failure it propagates the last exception outward. Use a positive integer literal from 1 to 16777215. All handlers share the number of retries already used for this invocation. A fresh entry resets it. Retry targets the nearest enclosing rescue in the same function and cannot restart a caller's rescue.

**Only a restart counts.** Suppose a receipt fails to send and `retry(1);` must leave a `use` block. If `release(nil)` fails, Zacscript raises that cleanup failure instead of sending the receipt again. If you handle it and explicitly retry again, you still have one attempt left. Zacscript never retries automatically after a failed release.

Inside a loop, retry repeats the protected work in the current iteration. `next;` instead advances the nearest loop. These jumps and function returns discard the locals and handlers they leave behind, while preserving handlers that still enclose the destination.

Rule references: **ERR-01, ERR-02, ERR-03, ERR-04**.

### Check assumptions with `assert`

```javascript
fun withdraw(account, amount) {
  assert amount > 0, "amount must be positive";
  assert amount <= account.balance;
  account.balance = account.balance - amount;
}
```

`assert` checks its condition every time it runs. If the condition is true, nothing happens. If it is falsey (`false` or `nil`), the program stops at that line with a runtime error:

```text
AssertionError: Assertion failed: amount must be positive.
  --> bank.zac:2:3
```

Without a message, the error repeats the condition as written: `Assertion failed: amount <= account.balance.` The message must be a string literal. A failed assertion is an ordinary runtime error, so it shows call frames, ends a script with exit code 70, and `rescue` can handle it.

**Zacscript never removes an assertion.** Python's `-O` and C's `NDEBUG` delete assertions from optimized programs; no Zacscript flag or setting does. Use `assert` for things that must be true in correct code, not to check what a user typed: a check that is expected to fail sometimes belongs in an ordinary `if`.

`assert` is a statement, so it cannot appear inside an expression such as `var ok = assert x;`.

Rule references: **ASSERT-01, ASSERT-02**. Design details: [ADR 0010](adr/0010-add-assertions.md).

### Function contracts

An editor's undo history can be empty. Handle that case with an `if` in every run. Once the caller knows there is an edit, it can call a helper that requires one:

```javascript
fun takeLast(xs: [str]): str {
  require len(xs) > 0;
  ensure len(xs) == old(len(xs)) - 1;
  ensure result == old(xs[len(xs) - 1]);
  return pop(xs);
}

fun undo(history: [str]): str? {
  if (len(history) == 0) return nil;
  return takeLast(history);
}

print undo([]);                  // nil
print undo(["rename", "paste"]); // paste
```

Write zero or more `require` clauses followed by zero or more `ensure` clauses at the start of a function or method, before declarations or statements. Separate the keyword from the expression with a space: `require (x > 0);` is a contract, while `require(x);` calls a function named `require`. Types are optional. Each condition must produce a `bool`.

1. `require` checks the caller's promise after argument checks and before the body. Calling `takeLast([])` directly fails here before the index read in `old`.
2. Each `old(expression)` saves its value once at entry, after all preconditions pass. `old(len(xs))` saves a number. `old(xs)` saves the list reference, so changes to that list remain visible. Captures run even if the later condition short-circuits. Do not nest `old` or use `result` inside it.
3. `ensure` checks the function's promise after return type checks on every successful exit. `result` is the returned value, `nil` for ordinary fallthrough or `return;`, and the instance for an initializer. A runtime error escaping the body skips these checks.

Conditions can read literals, parameters, constants, `this`, fields and indexed values. They can use operators and the built-in `len` and `has` queries. Assignments, mutable global reads, shadowed queries and other calls are compile errors. Put required work, input validation and expected rejections in ordinary code.

**Normal runs validate but do not execute contracts.** Enable them with `-contracts`, `-debug` or `-test`. Use `-contracts=false` to override either default. `assert` stays active. A contract violation reports the clause and call stack, stops the script (exit 70), fails the current documentation test or ends the current REPL input. `rescue` cannot catch it. No mutation is rolled back.

Try `go run . -test testdata/contracts.zac` for the [undo and withdrawal examples](../testdata/contracts.zac). [ADR 0014](adr/0014-add-function-contracts.md) explains the compiler and VM behavior.

## Tests

### Write tests in `///` comments

```javascript
/// Returns the 2% fee on an amount.
/// assert fee(100) == 2;
/// assert fee(0) == 0;
fun fee(amount) {
  return amount * 0.02;
}

print fee(250);
```

A comment that starts with `///` is a doc comment. A doc comment that contains an `assert` statement is a test. A test can hold several statements on its one line, such as `/// var a = Account("Zac"); a.deposit(50); assert a.balance == 50;`. Other doc comments, including ones that only use words such as "assertion", are documentation.

**A normal run ignores tests**, because they are comments: `go run . bank.zac` prints `5`. Tests can sit anywhere in the file, including inside a class body. `///` inside a string or a block comment is not a test.

Rule reference: **TEST-01**.

### Run them with `-test`

```sh
go run . -test bank.zac
```

`-test` works the way Rust runs documentation tests. It keeps the file's top-level `fun`, `class`, `exception` and `const` declarations and skips every other top-level line, so `print fee(250);` and any top-level `var` do not run. Each test then runs in a fresh interpreter with only those declarations, so one test cannot change what another sees. A test that needs a value creates it on its own line. A function that reads a skipped global fails inside the test with `Undefined variable`.

Skipped lines are still compiled, so a mistake anywhere in the file stops `-test` with exit code 65 before any test runs.

Rule reference: **TEST-02**.

### Reading test results

With every test passing, `-test` prints only the count, such as `3 passed.`, and exits with 0. A failed test shows its error, then a `FAIL` line with the test's line in the file:

```text
AssertionError: Assertion failed: fee(50) == 2.
  --> bank.zac:2:5
FAIL line 2: assert fee(50) == 2;
2 passed, 1 failed.
```

Any error in a test counts as a failure: a failed assertion, another runtime error, or a compile error in the test line. The summary goes to standard output, and the exit code is 1, so scripts and CI can tell failed tests apart from a broken program (65 or 70). A file without tests prints `0 passed.`

To test a file and run it only when every test passes: `go run . -test app.zac && go run . app.zac`.

Rule reference: **TEST-03**. Design details: [ADR 0012](adr/0012-add-tests-in-comments.md).

## Built-in functions

| Function | What it does |
|---|---|
| `HashMap()` | Creates a fresh empty map |
| `len(collection)` | Counts a list's items or a map's live entries |
| `push(list, value)`, `pop(list)` | Add to or remove from the end of a list |
| `insert(list, index, value)`, `remove(list, index)` | Add or remove a list item at an index |
| `has(map, key)` | Checks whether a map contains a key |
| `hasField(instance, name)` | Checks whether an instance has an own field |
| `delete(receiver, key)` | Removes a map entry or own instance field; returns whether it existed |
| `clock()` | Returns elapsed seconds from a process-wide monotonic starting point |

`len` works on lists and maps, and `has` is map-only; neither works on strings or instances. `hasField` is instance-only. `delete` accepts either a map or an instance; an instance field name must be a string. Argument counts and types are checked.

Built-ins can be saved, passed around, shadowed or redeclared like ordinary global values. There are no built-in conversion, input, file-access or explicit garbage-collection functions.

`clock()` measures elapsed time, including waiting and time between prompt inputs. It is not a calendar timestamp or CPU-time measurement.

Rule references: **API-01, API-02**.

## What Zacscript does differently from Lox

The main deliberate additions are:

- **More control flow:** `switch`, `next;` and `begin`/`rescue`/`retry;`.
- **Computed field names:** `person["na" + "me"]`.
- **Field membership and deletion:** `hasField` and `delete`.
- **HashMaps:** first-class maps, membership, length and deletion.
- **Assertions:** `assert` checks a condition every time and can never be switched off.
- **Types:** variables keep the type of their first value, functions can declare parameter and return types, and mismatches between known types are compile errors, the way TypeScript works. Values of unknown type are checked while running.
- **Tests in comments:** `/// assert ...;` lines are tests that `-test` runs, as Rust runs documentation tests.
- **Lists:** `[1, 2, 3]` literals, `push`, `pop`, `insert`, `remove`, `for (var x in list)`, and typed lists such as `[num]`.
- **Constants:** Go-style `const` names whose values the compiler works out before the program runs.
- **Expression convenience:** a sole expression without `;` prints its answer, including in a file.
- **More comment forms:** Go-style `/* ... */` block comments and a first-line `#!` shebang.
- **Method forwarding:** named, replaceable parts declared with `delegate`, without inheritance or field promotion.
- **Larger indexes:** long constant/local instructions and a growing value stack.
- **Different tooling/runtime choices:** opt-in lint and trace flags, elapsed-time `clock()`, extra runtime-error text, and GC integrated with Go.

Saved methods and errors for missing properties are also in complete clox. They are **not** Zacscript-only additions. Empty programs succeeding, nil defaults and most ordinary expression behavior also follow Lox.

Features missing from complete Lox are a separate matter: **closures and inheritance are not implemented**. That is a current limitation, not a claim that Lox itself lacks them.

## What you cannot use yet

- Closures and inheritance. `super` has no special meaning.
- String interpolation such as `${value}`.
- Union types such as `num | str`, typed maps, typed or declared fields, or a separate integer type.
- Map literals, looping over a map, list slicing or sorting, or modules/imports.
- Custom bracket-access behavior for user-defined classes.
- Static methods, custom equality/hash behavior, general operator overloading or user-defined printing hooks.
- Automatic resource cleanup with `defer` or `finally`.
- Automatic conversions between strings, numbers and other types.

Forwarding is implemented; compile-time verification of calls on known receiver classes remains proposed. Earlier `begin`/`catch`/`throw` ideas are proposals; the working syntax is `begin`/`rescue`.

## Precise details

These details matter for edge cases and for writing conformance tests. You do not need them to follow the earlier examples.

### Operator order

From weakest binding to strongest:

1. Assignment: `=`
2. Conditional: `?:`
3. `or`
4. `and`
5. Equality: `==`, `!=`
6. Comparison: `<`, `<=`, `>`, `>=`
7. Addition/subtraction: `+`, `-`
8. Multiplication/division: `*`, `/`
9. Unary: `!`, `-`
10. Calls, dot access and bracket access

Parentheses override this order. Assignment groups from the right (`a = b = 5`); ordinary binary arithmetic groups from the left (`10 - 3 - 2`). Binary operands and call arguments evaluate left to right.

Assignment to a variable, field or map entry evaluates to the assigned value. An invalid assignment target is a compile error.

For immediate `object.method(args)` and `object[key](args)` calls, Zacscript evaluates the receiver, the computed key if present, and the arguments **before** looking up the field, method or entry. An argument that changes the entry can change which callable runs.

Writing `(object.method)(args)` or `(object[key])(args)` retrieves the callable first, before evaluating the arguments. This applies to instance calls and callable map entries. See the [invocation guide](functions.md#methods-initializers-and-method-values).

`?:` groups from the right: `a ? b : c ? d : e` means `a ? b : (c ? d : e)`, and `x = c ? a : b` assigns the chosen value. The middle operand may be an assignment, so `c ? x = 1 : y` assigns `x` when `c` is truthy. The final operand may not: `c ? a : b = 1` is a compile error, `Invalid assignment target.`, so write `c ? a : (b = 1)`.

Rule references: **EVAL-01, EVAL-03, EVAL-05**.

### Floating-point edge cases

Current arithmetic follows Go's floating-point operations:

- `1 / 0` gives positive infinity, not a catchable divide-by-zero error.
- `0 / 0` gives NaN, meaning “not a number.”
- NaN does not equal itself. All ordered comparisons involving NaN are false.
- Positive and negative zero compare equal.
- There are no dedicated NaN or infinity literals.

These are current implementation semantics, not a separate integer or decimal arithmetic design. Strings are compared by text through the interpreter's canonical string inventory; Unicode-normalized-equivalent spellings are not automatically merged.

Rule reference: **VAL-05**.

### Output and diagnostics

`print` and standalone-expression mode append a newline. Strings print without quotes. Numbers currently use Go `%g` formatting.

| Value | Printed form |
|---|---|
| No value | `nil` |
| Boolean | `true` or `false` |
| Class | Its name, such as `Person` |
| Instance | `Person instance` |
| Function or saved method | `<fn name>` |
| Built-in function | `<native fn>` |
| Map | `<HashMap>` |

Maps do not print their contents recursively, so printing a cycle does not recurse forever. There are no user-defined printing hooks.

An unhandled exception writes its class, message and origin to stderr. Nested calls show named frames back to the script. Compile errors include the same location format. Lines and columns start at 1. Columns count Unicode code points. Each input must be smaller than 4 GiB. REPL inputs have names such as `<repl:1>`; functions retain their defining location. The terminal and `-debug` show source excerpts. Redirected stderr omits excerpts by default.

```text
KeyError: Undefined map key.
  --> orders.zac:2:10
Stack trace:
  price()  orders.zac:2:10
  checkout()  orders.zac:5:10
  script  orders.zac:7:1
```

`Caused by` identifies explicit wrapping, `While handling` identifies an automatic cause, and `Cleanup also failed` identifies a release failure. Handled exceptions remain quiet. Tools parsing stderr should use the class header and location instead of the former generic runtime footer. Exit codes are unchanged.

These formatting and ordering details are observations of the current implementation, not claims that each was separately chosen as permanent language policy.

Rule references: **OUT-01, ERR-05**.

### CLI behavior and exit codes

Put flags before the script path: `go run . -lint example.zac` or `go run . -trace example.zac`. A file does not need a `.zac` extension.

- `-trace` shows the stack and instructions before execution.
- `-check` compiles one file without running or editing it. Combine with `-lint` for static warnings. Runtime forwarding warnings require execution. `-check` and `-test` cannot be combined.
- `-contracts` enables [function contracts](#function-contracts). `-debug` and `-test` enable them by default. An explicit `-contracts=false` takes precedence in either flag order.
- `-lint` adds advisory undefined-global warnings for successfully compiled files, sometimes suggesting a similar name. It also warns about ambiguous forwarded names when class declarations execute. It does not stop execution, change name resolution, check receiver types or apply to interactive input.
- `-test` runs a file's `///` tests instead of the file (see [Tests](#tests)). It needs a file path and ignores `-lint`.
- `-h` or `-help` displays help successfully.
- Options stop being parsed at the first positional path.

The interactive prompt displays `>` followed by a space. Globals survive across lines. Compile/runtime errors do not exit the prompt or undo earlier successful state changes. EOF ends normally, even without a final newline.

| Built executable exit code | Meaning |
|---|---|
| 0 | Success |
| 1 | A test failed under `-test` |
| 64 | Invalid flags or usage |
| 65 | Lexical or compile error |
| 70 | Unhandled runtime failure |
| 74 | File or input I/O failure |

For exact exit-code tests, run a built executable. The `go run` tool can wrap a program's nonzero exit code.

Rule reference: **CLI-03**. Script and prompt rules also appear under CLI-01/CLI-02 earlier.

### Implementation limits

- A function or method can declare at most **255 parameters**, and a call can supply at most **255 arguments**.
- There can be **64 active call frames including the script**, so at most 63 active user calls. Exceeding this produces a recoverable `Stack overflow.` error. There is no tail-call optimization guarantee.
- Forwarding does not add a call frame per hop. Recursive dispatch through fields holding saved forwarders has a separate 64-level guard and the same recoverable error.
- The value stack grows with available Go memory. It no longer has the original 256-value ceiling.
- Short local indexes cover 0–255. Long local, constant and global-name indexes fit 24 bits: 0–16,777,215. This is an encoding limit, not a promise that enough memory exists to fill it.
- Branch/loop distances fit 65,535 bytecode bytes. Oversized spans are compile errors.

These are implementation limits, not the range of numeric values. See [local-capacity ADR](adr/0001-expand-local-variable-capacity.md).

Rule references: **LIMIT-01, LIMIT-02**.

### Memory and garbage collection

Go reclaims physical object, table and bytecode storage. Zacscript additionally tracks which interned strings remain reachable and removes unreachable ones from its inventory. A deleted map entry releases its key/value references, but bucket storage is not promised to shrink automatically.

Reachable values include those needed by the stack, globals, executing and compiling code, suspended calls, fields, class methods, saved receivers and map keys/values. Cycles are supported. A host-only Go reference is not automatically a root for Zacscript's own string collector.

The synchronous collector is the default, including in the CLI. The concurrent string collector is an internal opt-in experiment, not a CLI option or a claim of better overall performance. A VM supports only one interpreting caller; concurrent collection does not make its objects/maps safe for concurrent user access.

There is no language promise about exactly when memory is reclaimed or whether process memory usage immediately falls. Malformed bytecode supplied by host code is an internal VM failure, not a source-level exception contract.

Rule references: **MEM-01, MEM-02**. Design details: [synchronous GC](adr/0004-add-mark-and-sweep-garbage-collection.md), [experimental concurrent GC](adr/0005-design-concurrent-string-garbage-collection.md).

## For maintainers: scope and test evidence

This guide describes the implementation at [commit bc11111](https://github.com/tesssie/zacscript/commit/bc11111961cc35ffc434a124c54cb69a33171b5e), with the accompanying smoke test, plus constants from [ADR 0006](adr/0006-add-constants.md), assertions from [ADR 0010](adr/0010-add-assertions.md), tests in comments from [ADR 0012](adr/0012-add-tests-in-comments.md), phase 1 types from [ADR 0011](adr/0011-add-optional-types.md), lists from [ADR 0013](adr/0013-add-lists.md), conditional expressions from [ADR 0007](adr/0007-add-conditional-expressions.md), the comment syntax from [ADR 0008](adr/0008-add-block-comments-and-shebang.md) and phase 1 forwarding from [ADR 0009](adr/0009-add-delegation.md). It is not a complete formal grammar or a promise of full Lox compatibility. The earlier Chapter 14–16 notes and unpublished learning-thread drafts describe older behavior or proposals, not the current supported language.

The **50 rule identifiers** from the earlier reference are preserved in the relevant sections for test mapping. LEX-07 to LEX-09 cover comments, OBJ-06 to OBJ-10 cover forwarding, EVAL-04 and EVAL-05 cover conditional expressions, CONST-01 to CONST-05 cover constants, ASSERT-01 and ASSERT-02 cover assertions, TEST-01 to TEST-03 cover tests in comments, TYPE-01 to TYPE-04 cover types, and LIST-01 to LIST-04 cover lists, for 78 in total. They do not mean every boundary or interaction is tested. “Current observation” also does not mean “deliberate language difference.” Investigate unexpected behavior before treating it as a permanent rule.

Existing test entry points:

| Area | Where to look |
|---|---|
| Source tokens, comments and scanner-only interpolation | `TestScannerTokens`, `TestScannerKeywords`, `TestScannerInterpolation` |
| Language behavior and actual CLI | Named cases in `TestCLI`; `testdata/smoke.zac` |
| Functions, objects and wide indexes | `TestVMFunctionChunks`, `TestVMFunctionConstantWidths`, `TestVMClassPropertyConstantWidths` |
| Forwarding, replacement, ambiguity and contracts | `TestDelegationCLI`, `TestVMDelegationAcrossInputs`, `TestVMDelegateOperandWidths`, `TestVMGCDelegates` |
| HashMaps and underlying tables | `TestVMHashMapMatchesGoMap`, `TestTableMatchesGoMap`, `TestTablePrimitiveKeys` |
| Constants | Constant cases in `TestCLI`, `TestGlobalLint`, `TestVMGCConstants` |
| Assertions | Assertion cases in `TestCLI`; `testdata/smoke.zac` |
| Function contracts | `TestContractValidation`, `TestContractExecution`, `TestDisabledContractBytecode`, contract cases in `TestCLI`; `testdata/contracts.zac` |
| Tests in comments | Doc test cases in `TestCLI` |
| Types | `types:` cases in `TestCLI`; `testdata/smoke.zac` |
| Lists | `lists:` cases in `TestCLI`, `TestVMListMatchesGoSlice`, `TestVMGCLists`; `testdata/smoke.zac` |
| Lint and internal bytecode | `TestGlobalLint`, VM tests and examples |
| Limits and constants | Argument/local/jump/frame cases in `TestCLI`; `TestChunkWriteConstant` |
| Memory preservation and reclamation | `gc_test.go`, `concurrent_gc_test.go`, `TestVMCollectsDiscardedStrings` |

The smoke script checks 70 conditions and runs through `TestCLI`. The exploratory upstream runner passed 183 selected Lox fixtures, not the whole corpus; it does not verify compile-error messages/locations and is not yet a maintained repository command.

GitHub Actions runs vet, the full Go test suite and race checks on pushes and pull requests. Still needed: a reviewed test mapping for every rule, stronger diagnostic checks, bounded fuzz targets and the complete upstream-corpus inventory. Code coverage and this guide do not prove complete language conformance.

Run existing checks from the repository root:

```sh
go test ./... -count=1
go test -race ./... -count=1
go vet ./...
go run . testdata/smoke.zac
```

Primary sources: [scanner](../scanner.go), [compiler](../compiler.go), [values](../value.go), [VM](../vm.go), [CLI](../main.go), [lint](../lint.go), [hash table](../hash_table.go) and the [functions/API guide](functions.md). The decisions for [next](adr/0003-add-next-for-loops.md) and [rescue/retry](adr/0002-add-begin-rescue-and-retry.md) have separate ADRs. Update the affected rules and tests together when behavior changes.
