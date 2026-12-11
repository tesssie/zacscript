# Add delegation

**Status** Implemented (phase 1); phase 2 remains proposed

## Introduction

Zacscript adds typed forwarding of methods. A class declares each part as `delegate engine: Engine;`, and the VM forwards to those parts any method the class does not answer itself. A delegate can also name the methods it forwards, as in `delegate engine: Engine (start, stop);`. Inside a forwarded method, `this` is the part, not the outer object.

Context explains why Zacscript needs this and how delegation differs from forwarding. Decisions lists what Zacscript takes from other languages, its own rules, and what this ADR leaves out. The sections after Decisions give the details of each decision.

## Context

Before this change, classes had methods and dynamic fields, but no automatic way to reuse another class's behavior. Inheritance was not implemented, and `super` was a reserved word with no meaning. To give a `Car` an engine's behavior, a program wrote one forwarding method per call:

```text
class Car {
  init(engine) { this.engine = engine; }
  start() { return this.engine.start(); }
  stop() { return this.engine.stop(); }
}
```

Zacscript does not support inheritance today, and that is a deliberate choice: the language prefers composition over inheritance. A class should be built from parts it holds and names, such as a `Car` that has an `Engine`, not from a parent class it extends. Delegation is the composition tool this ADR adds: it removes the forwarding boilerplate above while each part stays a separate object, so classes never form a hierarchy. For the same reason, this ADR keeps inheritance out of the language and frees `super` for ordinary use.

### Delegation and forwarding

Delegation and forwarding both mean that an object hands a call it cannot answer to another object, one of its parts. They differ in what `this` means inside the method that runs.

- **Forwarding.** The part runs the method as its own. `this` is the part, so any call the method makes on `this` stays inside the part.
- **Delegation.** The original object passes itself along. `this` is still the original object, so a call on `this` inside the part can reach the original object's methods. Henry Lieberman named this in 1986 in his work on prototype objects, which Self later built on. The Gang of Four's *Design Patterns* and Bloch's *Effective Java* use the word only in this strict sense, and Bloch calls the other kind "forwarding methods".

The same program gives a different answer under each:

```text
class Engine {
  start() { return this.describe() + " running"; }
  describe() { return "Engine"; }
}

class Car {
  delegate engine: Engine;
  init(engine) { this.engine = engine; }
  describe() { return "Car"; }
}

print Car(Engine()).start();
// forwarding (Zacscript): Engine running
// delegation:             Car running
```

Under forwarding, `Engine.start` calls `this.describe()` on the engine and gets `Engine`. Under delegation, `this` is the car, so the same call reaches `Car.describe` and gets `Car`. Zacscript forwards, so this program prints `Engine running`.

Kotlin and most newer languages call the forwarding kind "delegation". Go's specification calls it embedding with promoted methods, though Go programmers often say delegation. This ADR keeps the keyword `delegate`, because it names what the programmer does, and uses "forward" for the mechanism.

### How other languages delegate

The word "delegation" covers three different features:

- **Delegation (self-binding).** A lookup that fails on an object continues in another object, and the method runs with `this` bound to the original object. Self, JavaScript prototypes and Lua metatables work this way. It is how these languages share behavior instead of using classes.
- **Forwarding.** A class names a part and passes calls on to it, and the method runs with `this` bound to the part. The class either declares this (Kotlin `by`, Go embedding, Scala 3 `export`) or writes each forwarding method by hand or with a macro (Rust). Ruby's `method_missing` and Objective-C's `forwardingTargetForSelector:` forward any unknown name at runtime.
- **Callback delegates.** An object holds a reference it calls back for decisions, as in Cocoa's `UITableViewDelegate`, or a `delegate` is a type for a function reference, as in C#. Kotlin's property delegates (`val x by lazy { ... }`) hand one property's getter and setter to another object. None of these reuse a class's methods.

| Language | Feature | Kind | `this` in the part's method | Part's fields reachable through the outer object |  |
| --- | --- | --- | --- | --- | --- |
| Self | parent slots | Delegation | outer object | yes |  |
| JavaScript | prototype chain | Delegation | outer object | yes |  |
| Lua | `__index` metatables | Delegation | outer object, for `obj:method()` calls | yes |  |
| Kotlin | `class Car(e: Engine) : Engine by e` | Forwarding to an interface | part | interface properties only |  |
| Go | struct embedding | Forwarding | part (the embedded value) | yes, fields are promoted |  |
| Rust | hand-written trait impls, `delegate` and `ambassador` crates | Forwarding, per method | part | no |  |
| Scala 3 | `export engine.{start, stop}` | Forwarding, listed members | part | listed members only |  |
| Ruby | `Forwardable`, `method_missing` | Forwarding, listed or dynamic | part | no, fields are private |  |
| Swift, Objective-C | delegate protocols | Callback delegate | not applicable | not applicable |  |
| C# | `delegate` types | Function reference | not applicable | not applicable |  |
| Zacscript (this ADR) | `delegate engine: Engine;` or `delegate engine: Engine (start, stop);` | Forwarding, typed, whole class or listed methods | part | no |  |

### One example in Go, Rust and Zacscript

The same `Car` with an `Engine` part, written in each language, shows where Zacscript follows Go and where it follows Rust. In each version, `Engine.start` calls `describe` on itself, and `Car` defines its own `describe`.

Go embeds the engine, and the language promotes its methods and fields to `Car`:

```go
type Engine struct{ HP int }
func (e *Engine) Start() string    { return e.Describe() + " running" }
func (e *Engine) Describe() string { return "Engine" }

type Car struct{ *Engine }
func (c *Car) Honk() string     { return "Beep" }
func (c *Car) Describe() string { return "Car" }

car := Car{&Engine{HP: 300}}
car.Start() // "Engine running"
car.HP      // 300
```

Rust has no built-in forwarding, so `Car` writes each forwarding method itself, or generates it with the `delegate` crate:

```rust
struct Engine { hp: u32 }
impl Engine {
    fn start(&self) -> String { format!("{} running", self.describe()) }
    fn describe(&self) -> String { "Engine".into() }
}

struct Car { engine: Engine }
impl Car {
    fn honk(&self) -> String { "Beep".into() }
    fn describe(&self) -> String { "Car".into() }
    fn start(&self) -> String { self.engine.start() } // forwarded by hand
}

car.start()  // "Engine running"
car.hp       // compile error: no field `hp` on type `Car`
```

Zacscript declares the part, and the VM forwards every method:

```text
class Engine {
  init() { this.hp = 300; }
  start() { return this.describe() + " running"; }
  describe() { return "Engine"; }
}

class Car {
  delegate engine: Engine;
  init(engine) { this.engine = engine; }
  honk() { return "Beep"; }
  describe() { return "Car"; }
}

var car = Car(Engine());
print car.start();  // Engine running
print car.hp;       // runtime error: Undefined property 'hp'. Car forwards only methods to engine; use engine.hp.
```

| Behavior | Go | Rust | Zacscript |
| --- | --- | --- | --- |
| How `Car` holds the engine | embedded field `*Engine` | named field `engine: Engine` | `delegate engine: Engine;` |
| Who writes the forwarding | the language, for every method | the programmer, one method at a time | the language, for every method or only the listed ones |
| `car.start()` | `Engine running` | `Engine running` | `Engine running` |
| `this` inside `Engine.start` | the engine | the engine | the engine |
| `car.describe()` | `Car`, the outer method wins | `Car` | `Car`, the outer method wins |
| `car.hp` | `300`, fields are promoted | compile error, write `car.engine.hp` | runtime error with a hint, write `car.engine.hp` |
| `Engine` and a `Radio` part both define `stop` | error only where `car.Stop()` is called | no clash, `Car` forwards the one it chooses | error only where `car.stop()` is called, unless `Car` lists `stop` for one part |
| `car.fly()`, which no part defines | compile error | compile error | runtime error, a compile error once phase 2 lands |
| A part of a part, such as `car.engine.starter` | promoted through every level | forwarded by hand at each level | forwarded level by level, nearest wins |

Zacscript follows Go in how calls are forwarded and found, and follows Rust in keeping a part's fields behind its name.

## Decisions

Zacscript uses typed forwarding of methods, as defined in "Delegation and forwarding" above.

What Zacscript takes from other languages:

- **From Go.** Go's struct embedding is the model for how a call finds its method. Take a `Car` with `delegate engine: Engine;` and `delegate radio: Radio;`, where `Engine` has `delegate starter: Starter;`.
  - **Several parts.** A class may hold more than one part, each in its own named field. Here `Car` has two: `engine` and `radio`.
  - **Nearest part wins.** When `Car` has no method of that name, the VM looks in its own parts first, then in their parts, one level at a time. `car.start()` finds `Engine.start` at the first level. `car.crank()` finds `Starter.crank` only at the second level, through `car.engine.starter`. If `Engine` and `Starter` both had `start`, the engine's would win because it is one level closer.
  - **Clashes fail only when called.** If `Engine` and `Radio` both define `stop`, the `Car` class is still accepted. Only a call such as `car.stop()` fails, with an error asking `Car` to define `stop` itself or to call `car.engine.stop()` or `car.radio.stop()`.
  - **The part runs the method.** Inside `Engine.start`, `this` is the engine, not the car.
  - **Parts match by their methods.** An embedded Go interface accepts any type that has its methods, with no "implements" line. A Zacscript delegate does the same with a class: `delegate engine: Engine;` accepts an `ElectricEngine` or a test double as long as its class has the methods `Engine` has.
- **From Kotlin.** The class declares each delegate by name and type, as Kotlin's `class Car(e: Engine) : Engine by e` does in the class header. `this` stays the delegate, and Kotlin documents the same limit: a delegate does not see methods the outer class defines.
- **From Rust.** Only methods are forwarded, never fields. A part's fields are reached by naming the part, as in `car.engine.hp`, and the Rust community treats reaching fields through `Deref` as an anti-pattern.
- **From Ruby.** A forwarded call is an ordinary call on the part, as with `def_delegators :@engine, :start`, so `car.start()` and `car.engine.start()` always run the same code. A saved method looks up the part each time it runs, as `car.method(:start)` does.
- **From Scala 3 and Ruby.** A delegate may name the methods it forwards, as Scala 3's `export engine.{start, stop}` and Ruby's `def_delegators :@engine, :start, :stop` do. Rust's `delegate` crate works the same way.

Zacscript's own rules:

- **Every delegate declares its class.** `delegate engine;` does not compile, so the VM can reject a wrong object when the field is set.
- **A delegate field always holds a valid object.** Assignment checks the object's methods and rules out loops, a class with delegates must define `init`, `init` must set every delegate, and `delete` refuses them. A forwarded call on a delegate that is not set yet fails with a named error.
- **A part needs the declared class's methods, not the class itself.** Any instance whose class has every method `Engine` answers can fill `delegate engine: Engine;`. With a list, only the listed methods are required. Calls are still routed by `Engine`, so extra methods of an `ElectricEngine` are not forwarded.
- **The declared classes choose the part, and the part answers.** The part stored in the field then handles the call as `car.engine.start()` would: its own fields first, then its class's methods, then its own delegates.
- **No forwarding loops.** A class cannot name itself as a delegate type, and the VM rejects any delegate assignment that would lead back to the object being changed, so every lookup ends.
- **A method list is optional.** `delegate engine: Engine (start, stop);` forwards only `start` and `stop`. `delegate engine: Engine;` forwards every method.
- **The class's own methods come first.** If `Car` and `Engine` both define `start`, `car.start()` runs `Car.start`. Naming `start` in the engine's list is then a compile error.
- **No forwarding of the initializer.** Calling `Car(...)` runs only `Car`'s own `init`.
- **Reserved words change.** `delegate` becomes a reserved word, and `super` stops being one. Nothing in the repository uses `delegate` as a name, and every other Zacscript keyword is reserved, so `delegate` is not a soft keyword.
- **Compile-time checks come in two phases.** A class naming itself, a class with delegates but no `init`, and bad method lists are compile errors with this ADR. Missing and ambiguous calls become compile errors in phase 2.

What this ADR does not do:

- **True delegation**, as in Self, JavaScript and Lua. `this` never refers back to the outer object, so a part cannot call methods of the class that holds it.
- **Inheritance**, as in Lox and Java. Zacscript prefers composition over inheritance.
- **Field forwarding**, as in Go embedding. Assignment creates fields in Zacscript, so a forwarded field read would split state silently (see "Methods are forwarded, fields are not").
- **Interfaces as delegate types**, as in Kotlin and Go. Zacscript has no interfaces, so a delegate's type is a class. The method check makes that class work like an interface, and a method list works like a small one.
- **Renaming or excluding in a list**, as in Scala 3's `export engine.{start => ignite}` and `export engine.{describe => _, *}`. A list only names methods to forward. Each extra form would add syntax, rules and errors.
- **Dynamic forwarding**, as in Ruby's `method_missing`. Forwarding any unknown name to an untyped object would make loops and missing methods impossible to catch before the call.
- **Callback and property delegates**, as in Cocoa, C# and Kotlin's `by lazy`. They share the name but solve a different problem.

## Syntax and behavior

```text
classBody    → "{" ( delegateDecl | method )* "}" ;
delegateDecl → "delegate" IDENTIFIER ":" IDENTIFIER methodList? ";" ;
methodList   → "(" IDENTIFIER ( "," IDENTIFIER )* ")" ;
```

```text
class Engine {
  init() { this.hp = 300; }
  start() { return "Engine running"; }
}

class Car {
  delegate engine: Engine;
  init(engine) { this.engine = engine; }
  honk() { return "Beep"; }
}

var car = Car(Engine());
print car.honk();   // prints: Beep            (Car's own method)
print car.start();  // prints: Engine running  (forwarded to car.engine)
print car.fly();    // runtime error: Car delegates fly to engine, but Engine has no method fly.
print car.hp;       // runtime error: Undefined property 'hp'. Car forwards only methods to engine; use engine.hp.
```

`delegate engine: Engine;` declares that the `engine` field of every `Car` holds an instance supplying Engine's required method names, and that `Car` forwards those names when it cannot answer them itself. The instance may belong to another class. A class may declare several delegates. With a method list, as in `delegate engine: Engine (start, stop);`, `Car` forwards only the listed methods (see "Method lists").

### This is forwarding

Inside a forwarded method, `this` is the delegate, not the original object. Inside `Engine.start`, `this` is the engine, and the engine does not know a car called it. This is forwarding, as defined in "Delegation and forwarding" above.

The consequence is that a delegate cannot call back into the outer class's methods. An `Engine` method cannot reach `Car.honk()` unless the car hands it a reference explicitly, as an argument or a field. The keyword stays `delegate`, because it describes what the programmer does, which is hand the job to a part. The ADR uses "forward" for the mechanism.

The same holds for return values. If `Engine.setSpeed` ends with `return this;`, `car.setSpeed(5)` returns the engine, not the car, and `car.setSpeed(5).honk()` fails with `Undefined property 'honk'.` Forwarding does not rewrite return values or ban chaining. The simplest way to keep working with the car is to make separate calls:

```text
var car = Car(Engine());
car.setSpeed(5);
car.honk();
```

Variables keep the existing syntax, with no `: Car` annotation or inferred fixed type. This chained-call error remains a runtime error in phase 1. A class that wants chaining defines the method itself and returns `this`:

```text
class Car {
  delegate engine: Engine;
  init(engine) { this.engine = engine; }
  setSpeed(n) { this.engine.setSpeed(n); return this; }
  honk() { return "Beep"; }
}

var car = Car(Engine());
print car.setSpeed(5).honk();  // Beep
```

### Methods are forwarded, fields are not

Only methods are forwarded. Reading `car.hp`, where `hp` is a field of the engine, fails:

```text
Undefined property 'hp'. Car forwards only methods to engine; use engine.hp.
```

The hint appears when a direct delegate has a field with that name. Otherwise the missing-name diagnostic identifies the delegates that do not promise that method, as for `car.fly()` above.

Forwarding field reads would hide a silent split. Zacscript creates a field on assignment, so `car.hp = 400` would create a field on the car while `car.engine.hp` stays 300. A forwarded read would return 300 before that assignment and 400 after it, from two different objects, with no error. Forwarding writes as well would change the meaning of every assignment to a missing field.

This rule fits the existing lookup. An own field still hides a forwarded method, exactly as it hides a class method today, and `delete` makes the method visible again. Rust makes the same choice. Its idiomatic forwarding, whether through manual trait impls or the `delegate` and `ambassador` crates, forwards only methods. Using `Deref` to reach a wrapped value's fields as well is considered an anti-pattern. [Deref polymorphism anti-pattern](https://rust-unofficial.github.io/patterns/anti_patterns/deref.html)

Once a call reaches a part, the part's own fields come first there too (see "Lookup, level by level"). A part's field can answer only a name that its declared class already routes to that part, so it never makes a field such as `hp` reachable through the car.

### Lookup, level by level

A method call or method read that the instance's own fields and class do not answer is resolved level by level, following Go's depth rule for embedded fields:

1. The instance's own fields.
2. The class's own methods.
3. The methods of each direct delegate's declared class. A delegate with a method list matches only the names in its list.
4. The methods of those delegates' delegates, and so on, one level deeper each time. A name a list leaves out is not searched below that delegate either.

The first level with any match decides. With exactly one match at that level, it wins. With two or more matches at the same level, the call is ambiguous (see below). A deeper match never competes with a shallower one, so a class settles any conflict among its delegates by defining the method itself.

Steps 3 and 4 look only at the declared classes, and they only choose which direct part gets the call. The VM then makes an ordinary call on the part stored in that field, exactly as `car.engine.start()` would: the part's own fields first, then its class's methods, then its own delegates by these same rules. So `car.start()` always behaves like `car.engine.start()`, and `car.crank()` like `car.engine.crank()`. Ruby works the same way: `def_delegators :@engine, :start` makes `car.start` a plain `@engine.start` call.

Two things follow from the ordinary call:

- **A part's field can answer.** If a test stores a fake function in `engine.start`, `car.start()` calls the fake, as `car.engine.start()` does. Fields are still never forwarded for reads, so `car.hp` fails.
- **A substituted part runs its own method.** If `car.engine` holds an `ElectricEngine`, `car.start()` goes to the engine, because `Engine` has `start`, and runs `ElectricEngine.start`. A method that only `ElectricEngine` has is not forwarded, because `Engine` does not promise it. The method check on assignment guarantees that the stored part answers every name that can reach it.

A forwarded method runs with `this` bound to the object that owns it. For a method found two levels down through `car.engine.starter`, that is the starter. `car["start"]()` and computed reads follow the same rules. `init` is never forwarded: calling `Car(...)` runs only `Car`'s initializer.

Reading `car.start` without calling it returns a saved method bound to the car, not to the part. Each time it runs, it repeats the forwarding from the car, so it uses whatever part the field holds at that moment:

```text
var s = car.start;
car.engine = ElectricEngine();  // from "The delegate field is always a valid object"
print s();                      // Electric running
```

Ruby behaves the same way: `car.method(:start)` returns the forwarding method, which reads `@engine` on every call.

The VM can cache, per class, which direct part each name goes to, or that the name is ambiguous or missing. A class's methods and delegates are fixed once its declaration finishes running, so the cache never needs invalidation. Each hop costs an own-field check on the object that receives the call plus one cached lookup. Compared with looking only at class methods, the ordinary call on the part adds one field lookup per hop.

### When the class and a delegate define the same method

The class's own method wins. The VM checks the class's methods at level 2, before any delegate, so the delegate's method is never reached through the outer object:

```text
class Engine {
  start() { return "Engine running"; }
  stop() { return "Engine stopped"; }
}

class Car {
  delegate engine: Engine;
  init(engine) { this.engine = engine; }
  start() { return "Seatbelts on, " + this.engine.start(); }
}

var car = Car(Engine());
print car.start();  // Seatbelts on, Engine running  (Car's own start)
print car.stop();   // Engine stopped                 (Car has no stop, so it is forwarded)
```

This is how a class replaces or wraps one method of a part: it defines the method itself and, when it wants the part's version too, calls it by name, as `this.engine.start()` does above. Go and Kotlin work the same way. Inside `Engine`, a call to `this.start()` still runs `Engine.start`, because `this` is the engine.

With a method list, naming a method the class defines itself is a compile error, because the listed method could never run: `Car defines start itself, so engine's list cannot name start.`

### Ambiguous calls

Several delegates may provide the same method. Declaring them is not an error. Only a call that reaches the conflict is, as in Go:

```text
class Car {
  delegate engine: Engine;
  delegate motor: Motor;     // both Engine and Motor define start
  init(e, m) { this.engine = e; this.motor = m; }
}

car.start();                 // error
```

```text
Car delegates start to both engine and motor. Define start in Car, or call engine.start() or motor.start() directly.
```

With this ADR alone, an ambiguous call is always a runtime error. Once phase 2 lands, it becomes a compile error when the receiver's class is known and closed, and computed names such as `car["st" + "art"]()` stay runtime errors. A compile error knows the receiver's variable name, so its hint reads `call car.engine.start() or car.motor.start()`. At deeper levels, the message names the paths, such as `engine.starter and motor`.

Defining `start` in `Car` settles the conflict, because the class's own method is found at an earlier level. An own field named `start` also settles it, for that instance. A method list settles it too: `delegate engine: Engine (start);` sends `car.start()` to the engine, because a listed name beats an unlisted delegate at the same level. `-lint` also warns at the class declaration when two delegates at the same level both forward a method the class does not define and no list settles, so the conflict shows up before any call reaches it.

Shared parts are ambiguous too. If `Engine` and `Radio` each hold a `Battery`, `car.charge()` finds `charge` through `engine.battery` and through `radio.battery`, both at level 2:

```text
class Battery { charge() { return "Charging"; } }

class Engine {
  delegate battery: Battery;
  init(battery) { this.battery = battery; }
  start() { return "Engine running"; }
  stop() { return "Engine stopped"; }
}

class Radio {
  delegate battery: Battery;
  init(battery) { this.battery = battery; }
  play() { return "Music"; }
}

class Car {
  delegate engine: Engine;
  delegate radio: Radio;
  init(e, r) { this.engine = e; this.radio = r; }
}

var car = Car(Engine(Battery()), Radio(Battery()));
car.charge();   // error
```

```text
Car delegates charge to both engine.battery and radio.battery. Define charge in Car, or call engine.battery.charge() or radio.battery.charge() directly.
```

The call fails even though both paths end in `Battery.charge`, because the two batteries can be different objects, as they are here. Go reports the same `ambiguous selector car.Charge`. Any of these settles it:

- **A method list.** `delegate engine: Engine (start, stop, charge);` sends `car.charge()` to the engine's battery.
- **A method on the class.** `Car` defines `charge` and calls the battery it wants.
- **A direct call.** The caller writes `car.engine.battery.charge()`.

### Method lists

A delegate may name the methods it forwards. `delegate engine: Engine (start, stop);` forwards `start` and `stop` and nothing else:

```text
class Engine {
  start() { return "Engine running"; }
  stop() { return "Engine stopped"; }
  describe() { return "Engine"; }
}

class Car {
  delegate engine: Engine (start, stop);
  init(engine) { this.engine = engine; }
}

var car = Car(Engine());
print car.start();            // Engine running
print car.engine.describe();  // Engine
print car.describe();         // runtime error: Undefined property 'describe'. Car does not forward describe to engine; add it to the list or use engine.describe().
```

A list keeps the outer class stable. A method added to `Engine` later is not forwarded until `Car` names it, so it cannot add methods to `Car` or start a clash with another part. A list also settles a clash: if `Engine` and `Radio` both have `stop`, naming `stop` in the engine's list sends `car.stop()` to the engine.

The list controls everything reached through that delegate, including the delegate's own parts. Say `Engine` has `delegate starter: Starter;`. With `delegate engine: Engine (start, stop);`, `car.crank()` does not reach the starter, because `crank` is not listed. With `delegate engine: Engine (start, stop, crank);`, it does, because a listed name may be a method `Engine` only forwards.

These rules apply to a list:

- **Every listed name must exist.** Naming a method that `Engine` neither defines nor forwards fails: `Car forwards fly to engine, but Engine has no method fly.` It is a compile error when the compiler knows which class the name `Engine` refers to. Otherwise the VM checks the list when the declaration runs.
- **A name appears in one list only.** `Car lists stop for both engine and radio.` (compile error)
- **A listed name beats an unlisted delegate.** At the same level, a delegate that lists the name wins over one that forwards it only because it has no list.
- **The class cannot list its own method.** `Car defines start itself, so engine's list cannot name start.` (compile error at the class's closing brace, because the method can come after the list in the body)
- **`init` cannot be listed.** `init cannot be forwarded.` (compile error)
- **An empty list does not compile.** `Expect a method name in delegate list.`

The list has costs. Each list must be kept up to date by hand, and the language gains a second form of `delegate`. A list also does two jobs, filtering what goes through and winning a clash with an unlisted part, so a reader needs both rules to predict where `car.stop()` goes.

### No forwarding loops

A forwarded call pushes no call frame, so a loop would hang the program instead of ending in a stack overflow. Two rules keep every lookup finite.

**A class cannot name itself.** `class Node { delegate child: Node; }` is a compile error: `Node cannot delegate to itself.` A class's name is bound before its body runs, but every other delegate type must already exist, with its delegates fixed. A class redefined in the REPL is a new class object, and older classes keep pointing at the old one. The compiler rejects a self-reference by name; the VM also checks class identity when it installs a delegate.

**A part cannot lead back to its holder.** The method check accepts any object with the right methods, and a class that forwards a method counts as having it. So `car.engine = car;` passes the method check, because `Car` answers `start` by forwarding it, and `car.start()` would then loop forever. The same loop can run across objects:

```text
class Loop {
  delegate car: Car;
  init(car) { this.car = car; }
}

car.engine = Loop(car);  // runtime error: Field 'engine' would make this Car forward to itself.
car.engine = car;        // same error
```

When a delegate field is assigned, the VM follows the new part's delegate fields, and their delegate fields in turn, and rejects the assignment if they reach the object being changed. The field keeps its old part. Fields that are not set yet are skipped. Every delegate assignment is checked, and delegate fields cannot be deleted or set to nil, so no loop can form and every lookup ends. The walk visits each reachable part once, usually one or two objects.

A function stored in a field that calls back into the car is ordinary recursion and ends with the usual stack overflow error. A saved forwarder stored in a part's field can recurse without entering a function body, so dispatch also has a recursion limit. Both failures can be rescued.

### The delegate field is always a valid object

A delegate field must hold an instance whose class provides its required methods. The VM enforces this in four places:

- **Assignment.** `this.engine = "V8";` fails with `Field 'engine' expects Engine, got str.` Assigning `nil` reports `got nil` instead. An instance whose class lacks a required method fails too: `Field 'engine' expects Engine, but Radio has no method start.` So does an assignment that would create a loop (see "No forwarding loops"). Once `init` returns, a delegate is never `nil`.
- **Construction.** When an initializer returns, every delegate field must be set: `Car() must set engine before returning.` A class with delegates must define `init`, because nothing else could set them. Without one, the compiler reports `Car must define init to set engine.` at the class's closing brace.
- **Unset delegates.** Before `init` sets `engine`, a forwarded call such as `this.start()` fails with `Car's engine is not set yet.` The same error covers an object leaked from an `init` that failed, for example one stored in a global before `init` raised and a `rescue` caught the error. Such an object can keep unset delegates, but a forwarded call on it fails with this named error instead of reaching `nil`.
- **Deletion.** `delete(car, "engine")` fails with `Cannot delete delegate field 'engine'.`

The check is on methods, not on the exact class. An object passes when its class unambiguously answers every callable method of `Engine`, defined or forwarded, other than `init`. A name already ambiguous in the declared contract remains a lookup error; it does not prevent using unrelated methods. With a list, only the listed callable methods are required. Only method names are checked, so a `start` with the wrong number of parameters fails when it is called. An instance field cannot supply a missing class method for this assignment check, although it can shadow an existing method when called.

```text
class ElectricEngine {
  start() { return "Electric running"; }
  stop() { return "Electric stopped"; }
}

class Car {
  delegate engine: Engine;   // Engine has start and stop
  init(engine) { this.engine = engine; }
}

var car = Car(ElectricEngine());
print car.start();           // Electric running
car.engine = Radio();        // runtime error: Field 'engine' expects Engine, but Radio has no method start.
```

A class's methods are fixed once its declaration runs, so each delegate caches compatibility results by actual class. Go's interface checks also compare method signatures; this phase checks names only. Type names in errors are `num`, `str`, `bool`, `nil`, `fun`, `map`, `class`, or a class name for an instance.

### A delegate must declare its type

`delegate engine;` is a compile error: `Expect ':' and a class name after delegate field.` The type lets the VM reject a wrong object when the field is set, before any call is forwarded. It also tells the compiler which methods the delegate provides and which classes are in the chain.

The type is resolved when the class declaration runs, like any other name, so `Engine` must be defined before `class Car` executes. A name that does not refer to a class fails when the declaration runs: `Delegate type 'Engine' must be a class.`

### What the compiler can reject

The compiler rejects these when it can prove them:

- **A class naming itself.** `class Node { delegate child: Node; }` needs only the class name and the delegate type name, so this check lands with this ADR.
- **A class with delegates but no `init`.** Checked at the class's closing brace, so it also lands with this ADR.
- **Bad method lists.** A listed name the delegate's class lacks, a name in two lists, a listed name the class defines itself, and a listed `init`. These need only class declarations, so they also land with this ADR.
- **Missing methods.** Such as `car.fly()` when no class in Car's chain defines `fly`, reported with the runtime error's text.
- **Ambiguous calls.** As described above.

The last two need the receiver's class, and they need to know that no own field with that name exists. Today any field can be added at runtime and shadows methods, and the compiler rarely knows a receiver's class. Typed receivers come from [ADR 0011](0011-add-optional-types.md): its phase 1 infers receiver types such as `var car = Car();`, and its phase 2 adds closed classes. Delegation therefore lands in two phases:

1. **This ADR alone.** Syntax, forwarding, method lists, the lookup rules, the self-delegation, missing-`init` and method list compile errors, every runtime check, and the `-lint` warnings.
2. **With types and closed classes.** Missing and ambiguous calls on a known, closed receiver class become compile errors.

The compiler remembers only earlier, straight-line top-level class declarations in the current compilation. Calls and global writes invalidate this information, and it is not retained across REPL inputs. If the compiler cannot establish the target class, the VM checks listed names when the declaration executes. This avoids rejecting valid programs based on stale class names. With `-lint`, ambiguous names are reported when the class declaration executes, before any call reaches the conflict, using the actual class objects.

### No inheritance, and `super` is no longer reserved

Delegation replaces inheritance as the way to share behavior, because Zacscript prefers composition over inheritance. Class inheritance (`class B < A`) and `super` are not planned.

This ADR removes `super` from the reserved words. It has never had a meaning, so no working program uses it as a keyword, and programs may now use `super` as a variable, field or method name. Adding inheritance later would need its own ADR, and reserving `super` again then would break programs that use it as a name.

## Compiler and VM

The VM resolves a method call in `invoke` and a method read in the `OP_GET_PROPERTY` path. Both check the instance's fields first, then its class's methods, and report `Undefined property 'name'.` when neither matches. Delegation adds further steps to that same lookup.

1. **Scanner.** Add a `delegate` keyword token. `delegate` becomes a reserved word, so a variable named `delegate` stops compiling. Remove the `super` keyword token, so `super` scans as an ordinary identifier.
2. **Class body.** In `classDeclaration`, accept any number of `delegate name: Type;` and `delegate name: Type (a, b);` declarations alongside methods.
  - Compile each as a read of `Type` followed by `OP_DELEGATE`, whose operand indexes a declaration descriptor in the chunk. The descriptor holds the field name, type name and optional list. `OP_DELEGATE_LONG` uses a 24-bit index.
  - When it reads a delegate, the compiler rejects a type that names the class being declared.
  - At the class's closing brace, the compiler rejects a class with delegates but no `init`, and a list that names a method the class defines. Both need the whole body, because methods can come after the delegate.
  - The VM pops the type, checks it is a class, checks that every listed name exists in it, and appends `{field, class, list}` to the class under construction.
3. **Class shapes.** Keep conservative, per-compilation class shapes for listed-name checks, as described above. `OP_END_CLASS` enables the resolution cache and emits ambiguity warnings when `-lint` is enabled.
4. **Class objects.** Store an ordered `delegates` list and a lazily filled resolution cache on `ObjClass`. Metadata names and cache keys are Go strings. The string collector traverses delegate classes and compatibility-cache classes, preserving their managed strings.
5. **One lookup helper.** Replace the separate class-method lookups in `invoke`, the property read path and `OP_INVOKE_INDEX` with one helper.
  - It searches level by level through the declared classes, skipping delegates whose list leaves the name out, and returns one of: the direct delegate to call, an ambiguity error, a missing-method error, or a missing-field error with the forwarding or method list hint. The result is cached per class.
  - At call time it reads the chosen delegate field. An unset field fails with `Car's engine is not set yet.` Otherwise it makes an ordinary call on the stored part, which checks the part's own fields, then its class's methods, then its own delegates.
  - `invoke` replaces the receiver slot on the stack with the part at each hop, so `this` is bound to the object that owns the method.
  - A forwarded method read returns a bound forwarder that holds the car and the method name. Calling it repeats the forwarding from the car. The collector traces the receiver; the method name is a Go string.
6. **Field checks.** In the property and index set paths, check that the stored object's class has every method the delegate requires, and cache the answer per pair of classes. Then walk the new part's delegate fields and reject the assignment if they reach the object being changed. When an initializer returns, check that every delegate field is set. `delete` refuses delegate fields.
7. **Disassembly.** Print each delegate's descriptor and `OP_END_CLASS`.

All of these runtime failures are ordinary runtime errors, so `begin`/`rescue` can handle them.

## Error messages

| Situation | Message |
| --- | --- |
| `delegate engine;` | `Expect ':' and a class name after delegate field.` (compile error) |
| Type is not a class | `Delegate type 'Engine' must be a class.` |
| A class names itself as a delegate type | `Node cannot delegate to itself.` (compile error) |
| A class with delegates has no `init` | `Car must define init to set engine.` (compile error) |
| Assignment would create a loop | `Field 'engine' would make this Car forward to itself.` |
| Forwarded call before the delegate is set | `Car's engine is not set yet.` |
| No class in the chain has the method | `Car delegates fly to engine, but Engine has no method fly.` |
| Two matches at the same level | `Car delegates start to both engine and motor. Define start in Car, or call engine.start() or motor.start() directly.` (the compile error names the receiver, as in `car.engine.start()`) |
| Reading a delegate's field through the outer object | `Undefined property 'hp'. Car forwards only methods to engine; use engine.hp.` |
| Wrong value assigned | `Field 'engine' expects Engine, got str.` |
| Object's class lacks a required method | `Field 'engine' expects Engine, but Radio has no method start.` |
| Initializer leaves it unset | `Car() must set engine before returning.` |
| Deleting it | `Cannot delete delegate field 'engine'.` |
| Calling a method the list leaves out | `Undefined property 'describe'. Car does not forward describe to engine; add it to the list or use engine.describe().` |
| Listing a method the delegate's class lacks | `Car forwards fly to engine, but Engine has no method fly.` (compile error when the compiler knows `Engine`; runtime otherwise) |
| One name in two lists | `Car lists stop for both engine and radio.` (compile error) |
| Listing a method the class defines | `Car defines start itself, so engine's list cannot name start.` (compile error) |
| Listing `init` | `init cannot be forwarded.` (compile error) |
| Empty list | `Expect a method name in delegate list.` (compile error) |

With several delegates, the "no method" error lists every delegate, as in `Car delegates fly to engine and motor, but none has method fly.` Missing-initializer and unset-field errors name the first delegate that needs attention.

## Alternatives and tradeoffs

- **Class inheritance with `super`.** This is the Lox path (Crafting Interpreters chapter 29). It ties classes into a hierarchy, and every subclass inherits all of its parent's methods whether it needs them or not. Zacscript prefers composition over inheritance, so this path is rejected. Forwarding names exactly which part handles which job, at the cost of no callbacks from part to whole.
- **True delegation, passing the original object along.** `this` inside `Engine.start` would be the car, so engine methods could call car methods. But an engine method could then never rely on its own fields or methods through `this`, and every class delegated to would be coupled to every class that delegates to it.
- **Forward fields too.** This is closer to Go embedding, but in a language where assignment creates fields it splits state silently, as described above. It would also make the set of forwarded names depend on runtime state.
- **Forward to the part's class methods only.** Skipping the part's own fields would keep forwarding strictly about methods, but `car.start()` and `car.engine.start()` could then run different code on the same engine, for example when a test stores a fake in `engine.start`.
- **Bind a saved method to the part.** Binding `car.start` to the engine when it is read matches Lox's bound methods, but the saved method would keep using an engine the car has replaced.
- **Error at declaration for any shared method name.** Rejecting a class whenever two delegates share a method name would be simpler to explain. But a class that never calls the shared method, or defines it itself, would be rejected for nothing. Go reports only ambiguous uses, and `-lint` gives the early warning.
- **Treat a shared part as one match.** `car.charge()` could pick either path when both end in `Battery.charge`. But the two paths can reach different batteries, so the choice would silently decide which one charges.
- **First declared delegate wins.** This avoids the ambiguity error but makes the result depend on declaration order, so reordering two lines could silently change which method runs.
- **Untyped delegates.** `delegate engine;` would be shorter, but a wrong or missing object would fail only when a forwarded call reaches it.
- **Exact class match.** Accepting only instances of `Engine` itself is simpler and needs no method check. But a `Car` could then never hold an `ElectricEngine` or a test double, because Zacscript has no inheritance or interfaces, and swapping parts is the main reason to prefer composition. A redefined `Engine` in the REPL would also fail, with the confusing `expects Engine, got Engine`.
- **Require a list on every delegate.** Every forwarded method would then be visible in the outer class, but a small part whose methods all belong there, such as a `Logger` with `log` and `warn`, would repeat every name. The list is optional, and `delegate logger: Logger;` still forwards everything.
- **A soft `delegate` keyword**, as Kotlin's `by`. It would keep `delegate` usable as a name, but nothing in the repository uses that name, every other Zacscript keyword is reserved, and a soft keyword adds a special case to the parser.

## Consequences

Classes can reuse behavior from several parts without forwarding boilerplate or a class hierarchy. Any object whose class has the required methods can fill a delegate, so parts and test doubles can be swapped, and a forwarded call runs the same code as calling the selected part directly. Every class with delegates needs an initializer that sets them, and delegate fields cannot be nil or deleted. Delegate fields must be read explicitly, as `car.engine.hp`. A class that lists its methods forwards only those, so methods added to a part later do not change it.

Calls the class answers itself use the existing field-first lookup. A forwarded call adds a cached route lookup per hop, and each delegate assignment walks the new part's delegates to rule out a loop. `delegate` becomes reserved and `super` becomes an ordinary name. Missing and ambiguous calls remain runtime errors until ADR 0011's closed classes provide sound receiver information. No variable annotations, fixed inferred types or closed classes are added here.

## Limitations

These are the limits of phase 1 that programs will run into. Each one was checked against the interpreter.

- **A forwarded method that returns `this` returns the part.** If `Engine.setSpeed` ends with `return this;`, `car.setSpeed(5)` returns the engine, so `car.setSpeed(5).honk()` calls `honk` on the engine and fails. This is the "self problem" of forwarding, which Go, Rust and Ruby share. Use separate calls, `car.setSpeed(5); car.honk();`, or a `Car` method that calls the engine and returns `this`. No return value is replaced automatically, and chaining stays legal.
- **A part cannot call back into the car.** Inside a forwarded method, `this` is the part, so an `Engine` method reaches `Car.honk()` only if the car passes itself in as an argument or a field.
- **Fields are not forwarded.** `car.speed` fails with `Undefined property 'speed'. Car forwards only methods to engine; use engine.speed.` Code reads a part's fields by naming the part.
- **Most mistakes are found only when the line runs.** Calling a method no part has, chaining onto the part, storing a part that lacks a method, and a clash between two parts are runtime errors. Go and Rust report the same mistakes before the program runs. Phase 2 can move them to compile time where the receiver's class is known.
- **Compile-time list checks stop after a call.** The compiler checks a list such as `(fly)` against the part's class only when nothing before it could have rebound the class name. After any call, the same mistake is reported when the class declaration runs, still before any forwarded call.
- **The method check compares names only.** A replacement part whose `start` takes a different number of parameters is accepted when stored, and the call fails with `Expected 1 arguments but got 0.`
- **A shared part still counts as a clash.** If the engine and the radio both delegate to a battery, `car.charge()` fails with the ambiguity error, even when both hold the same battery. A method list, a `charge` method on `Car`, or a direct call such as `car.engine.battery.charge()` settles it.
- **Every class with parts needs an `init`.** Without one, nothing could set the parts, so `class Truck { delegate engine: Engine; }` fails to compile with `Truck must define init to set engine.`

## Verification

The source-level contract is exercised through `TestDelegationCLI`, with REPL reuse in `TestVMDelegationAcrossInputs`, wide operands in `TestVMDelegateOperandWidths`, and collector stress in `TestVMGCDelegates`. The validation scope includes:

- **Forwarding.**
  - Forwarded calls and computed forwarded calls.
  - `this` inside a forwarded method is the delegate, and a delegate cannot reach the outer class's methods.
  - A saved method `var s = car.start;` uses the new part after `car.engine = ElectricEngine();`.
  - A part's method that returns `this` returns the part, so `car.setSpeed(5).honk()` fails, while a `Car.setSpeed` that returns `this` chains.
  - `init` is not forwarded.
- **Precedence.**
  - The class's own method wins over a delegate's.
  - An own field hides a forwarded method, and `delete` reveals it again.
  - A function stored in `engine.start` answers both `car.start()` and `car.engine.start()`, while `car.hp` still fails.
  - A shallower match beats a deeper one, and the owner at depth two is `this`.
- **Ambiguity.**
  - Two delegates at the same level: a direct call and a computed call fail with the ambiguity error.
  - Defining the method on the class settles it.
  - An unrelated method on either delegate still forwards.
  - Shared parts: `car.charge()` fails when the engine and the radio each hold a battery, and a method list, a `Car.charge` method, and `car.engine.battery.charge()` each work.
  - `-lint` warns at the declaration.
- **Method lists.**
  - A listed method forwards, and an unlisted one fails with the list hint, including through a computed call.
  - A listed name reaches a method the part forwards from its own part, and an unlisted one does not.
  - A listed name beats an unlisted delegate at the same level.
  - Each list compile error in the table, including a list that names a method defined later in the class body, and the runtime check when a type name is rebound.
- **Method check.**
  - An instance of another class with every required method is accepted, and calls run its methods.
  - A class missing one method is rejected with the error in the table.
  - With a list, only the listed methods are required.
  - A method only the stored part's class has is not forwarded.
- **Construction.**
  - A forwarded call in `init` before the field is set fails with `Car's engine is not set yet.`
  - An object leaked from a failing `init` and caught by `rescue` fails with the same error on a forwarded call.
  - A class with delegates and no `init` fails to compile.
- **Fields.** `car.hp` fails with the forwarding hint. `car.hp = 400` creates a field on the car and leaves `car.engine.hp` unchanged.
- **Loops.**
  - `class Node { delegate child: Node; }` fails to compile, in a file and in the REPL.
  - `car.engine = car;` and `car.engine = Loop(car);` fail with the loop error, and the field keeps its old part.
  - Two parts that share one sub-part are accepted.
- **Reserved words.** `delegate` cannot be used as a name, and `super` can be used as a variable, field and method name.
- **Errors.** Each remaining runtime error in the table, including `rescue` handling a forwarded failure.
- **Garbage collection.** A stress run with delegate classes, cached resolutions, saved forwarded methods, and delegate fields retained only through a delegating object.

`testdata/smoke.zac` includes forwarding, unchanged return identity, separate calls, saved-method replacement and failed-assignment preservation. `ExampleDisassembleChunk_delegates` shows both operand widths. The language guide assigns rules OBJ-06 to OBJ-10 to forwarding. The full test suite, race checks and `go vet` pass for phase 1.

## Implementation scope

Phase 1 changes the scanner, class compiler, bytecode, method dispatch, property assignment and deletion, and string-collector roots. `delegation.go` owns declared-method resolution, structural method checks, cycle checks and forwarding diagnostics. No separate type checker or variable annotations are introduced.

Phase 2's receiver-aware compile-time checks wait for phase 2 of ADR 0011, which adds closed classes. ADR 0011's phase 1 already makes storing a value of a known non-instance type in a delegate field a compile error. Forwarding does not depend on accepting that proposal.

## Open questions

1. **Where types are required.** For phase 2, should types be required everywhere, as in Go, or only at delegation boundaries? [ADR 0011](0011-add-optional-types.md) proposes optional types for the whole language, with delegate fields as the only place a type is required, and both should share one answer. ADR 0011 settled it: types are optional and inferred, and delegate fields still require one.

   Phase 1 requires a class name only on delegate declarations. It supplies the promised method names; it does not fix a variable's type. `var car = Car(Engine());` stays valid, and no variable, parameter or return annotation syntax is added here. Any broader typing policy belongs to ADR 0011.

  - **Static types throughout the language.** Go can infer local variable types, so static typing does not require annotations on every variable. A similar system could catch more call mistakes before execution, but would need rules for reassignment, dynamic fields and computed access. This ADR does not introduce that system.
  - **Class contracts on delegate fields only.** The current choice keeps variables dynamic and catches incompatible parts when assigned. Missing or ambiguous calls still fail at runtime. Structural compatibility checks method names, not signatures or return types.

   Phase 2 needs sound information about a call's receiver and its fields. Whether that information comes from annotations, inference or another restriction is a separate decision; it is not needed for phase 1.

1. **An optional method list.** Should a delegate be able to name the methods it forwards, as in `delegate engine: Engine (start, stop);`?

   Yes. This ADR adds the list in its first version. "Method lists" under "Syntax and behavior" gives the rules and costs, and "When the class and a delegate define the same method" covers a clash with the class's own method.
