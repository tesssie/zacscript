# Add lists

**Status** Implemented

## Context

Zacscript's only collection is the HashMap. A program that needs an ordered group of values, such as the items in a cart or the scores in a game, has to fake it with number keys and a separate counter:

```text
var scores = HashMap();
var count = 0;
scores[count] = 95; count = count + 1;
scores[count] = 87; count = count + 1;
for (var i = 0; i < count; i = i + 1) { print scores[i]; }
```

Python, Ruby, JavaScript and Go all have an ordered list as their most used collection, and Zacscript's language guide lists arrays under "What you cannot use yet".

### How other languages do it

| | Python `list` | Ruby `Array` | JavaScript `Array` | Go slice | Zacscript (proposed) |
|---|---|---|---|---|---|
| Write one | `[1, 2, 3]` | `[1, 2, 3]` | `[1, 2, 3]` | `[]int{1, 2, 3}` | `[1, 2, 3]` |
| Mixed values | Yes | Yes | Yes | No, one type | Yes |
| Read past the end | Error | `nil` | `undefined` | Crash (panic) | Error |
| `xs[-1]` | Last item | Last item | `undefined` | Error | Error |
| Add to the end | `xs.append(4)` | `xs.push(4)` | `xs.push(4)` | `xs = append(xs, 4)` | `push(xs, 4)` |
| Remove the last | `xs.pop()` | `xs.pop` | `xs.pop()` | `xs = xs[:len(xs)-1]` | `pop(xs)` |
| Length | `len(xs)` | `xs.length` | `xs.length` | `len(xs)` | `len(xs)` |
| Loop over items | `for x in xs:` | `xs.each { \|x\| ... }` | `for (const x of xs)` | `for _, x := range xs` | `for (var x in xs)` |
| `ys = xs` | Same list | Same list | Same list | Shares storage until `append` grows it | Same list |
| `==` | Same contents | Same contents | Same object | Not allowed | Same contents |
| Printed | `[1, 2, 'a']` | `[1, 2, "a"]` | `[ 1, 2, 'a' ]` | `[1 2 3]` | `[1, 2, "a"]` |
| Typed items | Hints: `list[int]` | No | TypeScript: `number[]` | Always: `[]int` | Inferred, or written `[num]` |

## Decision

Add a list type with Python's and Ruby's everyday behavior, Go's strictness about indexes, and the built-in function style Zacscript's HashMap already uses.

- **Literals like Python, Ruby and JavaScript.** `[1, 2, 3]` and `[]` are the most familiar syntax there is, and Zacscript's scanner already has the bracket tokens.
- **Functions like the HashMap API.** `len(xs)`, `push(xs, 4)` and `pop(xs)` follow `len(map)`, `has(map, key)` and `delete(map, key)`. Method syntax such as `xs.push(4)` would make lists the only non-instance values with methods, and Zacscript has no way to add them for users.
- **Out of range is an error, as in Python and Go.** Ruby and JavaScript return `nil` or `undefined`, which hides the mistake until something later fails. This matches `Undefined map key.` and the "trust but verify" principle from ADR 0010.
- **No negative indexes, as in Go.** `xs[-1]` for the last item is convenient, but `xs[i - 1]` with `i` at 0 then silently reads the last item instead of failing. That is a common Python bug. `xs[len(xs) - 1]` says what it means.
- **Assignment shares the list, as in Python, Ruby and JavaScript.** Go's slices share storage until `append` happens to reallocate, which surprises even experienced Go programmers.
- **`==` compares contents, as in Python and Ruby.** Tests in comments (ADR 0012) check list results this way: `/// assert evens([1, 2, 3, 4]) == [2, 4];`. Identity, as for HashMaps, would make that test always fail.
- **A loop over items, like Python's `for x in xs`,** in the C-style parentheses Zacscript already uses for `for`. Ruby's `each` with a block needs closures, which Zacscript does not have.
- **Item types, inferred the TypeScript way and kept like Go's.** `[1.5, 2.0]` is a list of `num` without writing anything, so `push(prices, "tea")` is a compile error, in line with ADR 0011's goal that a value's type does not change. Unlike TypeScript, which removes types when it compiles, the list remembers its item type while running, as a Go slice does, so untyped code cannot add a wrong item either.

## Syntax and behavior

```text
primary  → "[" ( expression ( "," expression )* ","? )? "]" | ... ;
forStmt  → "for" "(" "var" IDENTIFIER "in" expression ")" statement | ... ;
```

```text
var cart = ["tea", "milk"];
push(cart, "bread");
print len(cart);       // 3
print cart[0];         // tea
cart[1] = "oat milk";
print cart;            // ["tea", "oat milk", "bread"]
print pop(cart);       // bread

for (var item in cart) {
  print item;
}
```

### Indexes

- An index must be a whole number from `0` to `len(xs) - 1`. Anything else is a runtime error: `List index 3 is out of range for a list of length 3.` or `List index must be a whole number.` A negative index is out of range too, so `xs[-1]` fails with `List index -1 is out of range for a list of length 3.` Use `xs[len(xs) - 1]` for the last item.
- `xs[i] = value` replaces an existing item and gives back `value`, like map assignment. It cannot add an item: `xs[len(xs)] = 4` is out of range. `push` adds one.
- `xs[i](args)` calls a callable item, as maps allow.

### Built-in functions

| Function | Does | Gives back |
|---|---|---|
| `len(xs)` | Counts the items (now lists or HashMaps) | A number |
| `push(xs, value)` | Adds `value` to the end | `nil` |
| `pop(xs)` | Removes the last item | The removed item; `Cannot pop from an empty list.` if empty |
| `insert(xs, i, value)` | Puts `value` at index `i`, moving later items up; `i` may be `len(xs)` | `nil` |
| `remove(xs, i)` | Takes out the item at index `i`, moving later items down | The removed item |

`push` and `insert` give back `nil`, as Python's `append` does, so nobody depends on a return value that other languages define differently. Like `HashMap` and `len`, these are ordinary built-in names that a program can declare again.

### Looping over items

`for (var item in list) statement` runs the body once per item, in order, with `item` a new local holding the current item. `next;` moves to the next item. The loop reads the list's current length before each item, so items pushed during the loop are visited too, as in Python. Looping over anything other than a list is a runtime error: `Can only loop over a list.` `in` becomes a reserved word.

### Equality and printing

- `xs == ys` is true when both are lists of the same length whose items are equal in order, comparing nested lists the same way. A list that contains itself compares by identity at that point, so comparison always ends.
- `print` shows `[1, 2, "a"]`, with strings in quotes so `["1"]` and `[1]` look different. A list that contains itself prints `[...]` at that point.

### Item types (ADR 0011)

```text
type → "[" type "]" | "list" | ... ;
```

```text
var prices = [1.5, 2.0];   // [num], inferred
push(prices, "tea");       // compile error: List holds num, so it cannot hold str.
var first = prices[0];     // num
var names: [str] = [];     // the empty literal takes the declared item type
var mixed = [1, "a"];      // list: flexible items
fun total(xs: [num]): num { ... }
```

- **Inference.** A literal whose items all have the same known type gets that item type. A literal stored in a typed place, such as a typed variable, a typed parameter of a function declared earlier, a typed return, or an item of a typed list, takes that place's item type, so `[]` can be typed. An empty literal elsewhere, or one with mixed or unknown items, is a flexible list, written `list`.
- **Known item types.** `xs[i]`, `pop(xs)`, `remove(xs, i)` and a `for (var x in xs)` variable have the item type. `push`, `insert` and `xs[i] = value` check the value against it while compiling.
- **Kept while running.** Each list stores its item type. `push`, `insert`, `xs[i] = value` and the literal itself check every value against it, so a wrong item fails even from code that does not know the type: `List holds num, so it cannot hold str.`
- **Exact matches.** `[num]` accepts only a list created with item type `num`. A flexible list fails there even if every item is a number, and `[Car]` is not `[Engine]`, because a list of Engines could later receive a Truck. `list` accepts any list.
- These are the only generic types. User-written generics such as `Box<T>` stay out.

## Compiler and VM

1. **Value.** Add `listKind` and an `ObjList` holding a Go slice of values and its item type. Both garbage collectors trace its items, including nested and cyclic lists, the way they trace HashMap entries.
2. **Literal.** Give `[` a prefix rule. It compiles each item and emits `OP_LIST` with the item count and the item type, which builds the list from the stack and checks the items. A literal has at most 255 items. The parser passes the type of the place being stored into, when it knows it, to a literal that starts the expression.
3. **Indexes.** The existing `OP_GET_INDEX`, `OP_SET_INDEX` and `OP_INVOKE_INDEX` gain a list branch beside the HashMap branch.
4. **Built-ins.** Add `push`, `pop`, `insert` and `remove` as natives next to `len`. The compiler checks calls to them against the list argument's item type. `len` accepts lists.
5. **Loop.** `for (var x in xs)` compiles to two hidden locals, the list and a position, and one new instruction, `OP_FOR_EACH`. It checks the position against the current length and either pushes the next item into `x` or jumps past the loop. `next` jumps back to it, as it jumps to a `for` loop's increment.
6. **Equality and printing.** `==` and `print` handle lists, with cycle tracking.

## Alternatives and tradeoffs

- **Methods, as in Ruby and JavaScript (`xs.push(4)`).** They read well, but Zacscript's HashMap uses functions, and only instances have methods. Mixing the two styles would confuse readers.
- **Return `nil` past the end, as in Ruby and JavaScript.** Fewer crashes, but mistakes surface far from where they happen.
- **Negative indexes, as in Python and Ruby.** Convenient for the last item, at the cost of hiding off-by-one mistakes. Rejected (see Settled questions).
- **Identity equality, matching HashMaps.** Consistent, but list tests would need a helper to compare contents.
- **A `List()` constructor, matching `HashMap()`.** A literal is shorter and familiar from every language in the table; `[]` is the empty list.
- **Untyped lists, like HashMap values.** Simpler, about a day less work, but every item read would have an unknown type, and a list's contents could change type unnoticed, against ADR 0011's goal.
- **Item types matched by contents.** Accepting a flexible list as `[num]` when all its items are numbers would be friendlier, but the list could later receive a string through its flexible name, so the promise would not hold.
- **Map literals at the same time.** Useful, but separate syntax decisions (`{"a": 1}` conflicts with blocks); left for a later ADR.

## Consequences

Programs get an ordered collection with familiar syntax, a loop over its items, item types that hold while running, and tests that can compare whole lists. Typed list stores cost one check each. `in` becomes reserved, and `push`, `pop`, `insert` and `remove` become built-in names, so a program that assigns one of those names without declaring it first gets a compile error under ADR 0011's types. Slicing, sorting, searching and joining are left out; they can be added as built-ins later.

## Language guide changes

Add list sections under Collections, add `for (var x in xs)` under Loops, add `list` and `[num]` to the Types table, remove "Arrays" and "collection iteration" from "What you cannot use yet", add `in` to the reserved words, and add rule identifiers:

| Rule | Covers |
|---|---|
| LIST-01 | List literals, item types, sharing on assignment, `==` by contents, and printing |
| LIST-02 | Indexes: whole numbers from 0 to `len - 1`, errors otherwise, replacing and calling items |
| LIST-03 | `len`, `push`, `pop`, `insert` and `remove` |
| LIST-04 | `for (var x in xs)`, including `next` and items pushed during the loop |

## Verification

Add `TestCLI` rows for literals (empty, nested, trailing comma), item type compile errors, a typed list keeping its type in untyped code and across prompt inputs, a Car in an `[Engine]` list, each index error, negative and fractional indexes, replacing and calling items, each built-in and its errors, sharing on assignment, equality of nested and self-containing lists, printing with strings and cycles, `for (var x in xs)` with `next`, `rescue` and pushing during the loop, looping over a non-list, a `list` type annotation, and an item reaching a typed parameter. Add a differential test that runs random push, pop, insert, remove and index operations against a Go slice, and stress-GC tests for nested and cyclic lists under both collectors. Add smoke checks for a list and a loop.

## Size

About 450 lines of Go, including item types: about 210 in the compiler for the literal, item types, indexes, the built-in checks and the loop, about 170 in the VM for the instructions, indexes and built-ins, and about 70 for equality, printing, types and garbage collection. Tests add about 230 lines and the guide about 70.

## Settled questions

1. **Negative indexes are errors,** as in Go. `xs[-1]` does not mean the last item, so a computed index that drops below zero fails instead of silently reading from the end.
2. **Lists have item types,** inferred or written `[num]`, and kept while running.
3. **`==` compares contents,** so tests can compare whole lists.
4. **A loop visits items pushed during it,** as in Python.
5. **`in` is a reserved word.**

## Open questions

1. **Looping over a HashMap.** Maps have no order today. Should a later ADR add ordered maps, or a loop over keys in an unspecified order?
