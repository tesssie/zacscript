# Calls and functions

Zacscript implements the core of [Crafting Interpreters Chapter 24](https://craftinginterpreters.com/calls-and-functions.html), including function objects, calls, call frames, return statements, stack traces and the `clock()` native. It also adapts [Chapter 28: Methods and Initializers](https://craftinginterpreters.com/methods-and-initializers.html) to function objects without implementing closures. Optional chapter challenges such as inline caches, cached initializer lookup and extra natives are not included.

## Declare, call and return

```javascript
fun add(a, b) {
  var total = a + b;
  return total;
}

print add(2, 3); // 5
```

Arguments are evaluated left to right. The number of arguments must match the number of parameters; a mismatch is a runtime error. Declarations and calls accept up to 255 parameters/arguments. Parameters and body locals share a scope, so duplicate names in that scope are compile errors. An inner block may shadow a parameter.

`return value;` immediately returns that value, including from inside loops, blocks, switches or protected `begin` blocks. `return;` and reaching the end of the function return `nil`. Returning from top-level code is a compile error. Ordinary function calls do not print the returned value automatically; use `print`, or enter the call as a standalone REPL expression.

Functions are values. They can be assigned, passed as arguments, returned, or stored in instance fields. Printing a function displays `<fn name>`.

```javascript
fun twice(n) { return n * 2; }
fun apply(operation, value) { return operation(value); }

var operation = twice;
print apply(operation, 6); // 12
```

## Methods, initializers and method values

```javascript
class Person {
  init(name) { this.name = name; }
  greet() { print "Hello, " + this.name; }
}

var person = Person("Tessy");
person.greet(); // Hello, Tessy
var sayHello = person.greet;
sayHello();    // Hello, Tessy
```

Parentheses call a method; accessing it without parentheses produces a bound-method value that remembers its original receiver. This is like Go's method values, but uses Zacscript's existing `var` syntax, not Go's `:=`. Saving it on another instance does not rebind `this`. Each method access produces a distinct method value; copying an existing value preserves its identity. Printing one displays `<fn greet>`.

`this` occupies local slot zero in method frames. It cannot be assigned or used outside a class. Methods may recursively call other methods on `this`. Nested classes have their own receivers. A nested ordinary function cannot capture `this` or other enclosing locals until closures are implemented.

Calling a class allocates an instance and forwards the arguments to its `init` method, if present. Without an initializer, only zero arguments are accepted. Initializers implicitly return the instance, including on `return;` and explicit calls to `person.init(...)`; returning a value from an initializer is a compile error. An ordinary function named `init` is not an initializer.

Fields take priority over methods, even if the field is `nil` or is not callable. The existing string-key bracket syntax also reads or calls methods: `person["greet"]()` and `var saved = person["greet"];`. `hasField` and `delete` still inspect or remove **own fields only**, not class methods. Deleting a field that shadows a method reveals the method again. Missing names retain the `Undefined property 'name'.` diagnostic and can be rescued.

Direct calls emit `OP_INVOKE` (or its 24-bit-name form) and avoid creating a temporary bound-method object. As in the book, the receiver and arguments are evaluated before invocation performs field/method lookup; use `(person.greet)(...)` to retrieve the method before evaluating arguments if those arguments mutate the same field. Computed-name calls use the same rules. Saved method values use the ordinary call instruction. All routes share the existing arity, frame-limit, stack-trace and rescue handling.

## Calls have separate local variables

```javascript
fun fib(n) {
  if (n < 2) return n;
  return fib(n - 2) + fib(n - 1);
}

print fib(10); // 55
```

Each function owns a bytecode chunk, parameter count and name. Each active invocation has a call frame holding its function, stack-window base, saved execution position and handler boundary. Local instructions address slots relative to that base. Indices remain valid when Go grows the value stack.

The VM saves the caller's next instruction before entering a callee. A return preserves the result, clears the callee's stack window and handlers, restores the caller, and leaves the result in place of the call. Function calls use the VM's dispatch loop, not recursive Go calls.

The call stack allows 64 frames including the script, so at most 63 user-function calls can be active at once. Exceeding that limit reports `Stack overflow.`; it does not overflow Go's call stack. Runtime failures inside functions show the failing line followed by named frames from the innermost call to the script.

## Errors cooperate with rescue and retry

```javascript
fun readName(person) { return person.name; }
class Person {}
var person = Person();

begin {
  print readName(person);
} rescue {
  person.name = "Tessy";
  retry;
}
```

A caller's `rescue` can catch an error from a callee. Unwinding discards failed call frames and their values while preserving the handler's caller locals. Returning normally removes only handlers installed by that invocation. `next` and `retry` cannot jump from a function body into an enclosing function's loop or rescue block.

## Measure elapsed time with clock

```javascript
var start = clock();
print fib(20); // After declaring fib above: 6765
print clock() - start;
```

`clock()` takes zero arguments and returns elapsed seconds from a process-wide monotonic clock origin. This Go adaptation measures elapsed wall time, including waits and scheduling, rather than the C example's process CPU time. Like other built-ins, `clock` is an ordinary shadowable global value. This timing facility is not a benchmark methodology or evidence of a speed improvement.

## Garbage collection includes functions

Zacscript's string collector traces function names and constants, nested function constants, active and suspended frames, class method tables, and bound methods' receivers and functions. It follows these objects from globals, stack values and instance fields using an iterative, cycle-aware traversal. Compiler-created functions enter the enclosing constant pool before another string allocation can collect. Both the synchronous collector and the experimental opt-in concurrent collector use this root traversal. The worker still receives only immutable string pointers.

Go reclaims function objects and chunk storage after their Go references disappear; Zacscript's collector removes unreachable canonical strings from its interner. It does not replace Go's collector. Unreachable functions therefore stop retaining their names and constants once inactive script constants and other roots have also been released.

## Current boundaries and compatibility

- Nested declarations work when they do not capture enclosing locals. Capturing an enclosing local, including a locally declared function's self-reference, is explicitly rejected until Chapter 25 implements closures. Global recursion and global mutual recursion work.
- Inheritance and `super` remain unimplemented. A plain function stored in an instance field stays a plain function; it does not automatically receive `this`.
- The line-oriented REPL accepts a complete function declaration on one input line. Use a script file for multi-line declarations.
- Existing arithmetic, dynamic fields, `hasField`, `delete`, and standalone-expression output remain unchanged. No static typing was added.
- The script has its own execution frame without an extra value-stack slot, preserving existing raw `InterpretChunk` local indexes and trace output. Legacy script-level `OpReturn` still prints an expression result; the same instruction inside a function returns silently to its caller. `OpHalt` is script-only.

## Checks

```sh
go test ./... -count=1
go test -race ./... -count=1
go vet ./...
```

CLI regressions cover calls, returns, recursion, first-class functions, methods, saved receivers, initializers, field shadowing, recovery, scope rules and the parameter/argument limit. VM tests exercise caller-relative slots, wide constant names and malformed bytecode. GC tests exercise compilation, suspended callers, returned functions, field-held functions, bound-receiver cycles, reclamation, and publication while the concurrent worker is paused in each phase.
