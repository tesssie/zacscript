# Classify errors with exception families

**Status** Implemented. Run `go run . -test testdata/exceptions.zac` for [receipt delivery examples](../../testdata/exceptions.zac).

## Why I want families

When a receipt fails to reach a customer, I want to record which delivery failed without charging the customer again. If email and SMS delivery share that response, I can already write `rescue EmailFailed, SmsFailed (err)`. When several callers need the same list, I want to give it a name.

I want the sender to raise a specific failure and the caller to decide which failures it can handle together. Neither class needs to inherit anything. I also want to keep writing `var family = "Smith";`.

## Decision: name a closed list of exceptions

```text
exception EmailFailed;
exception SmsFailed;
exception ChargeFailed;

exception family ReceiptDeliveryError {
    EmailFailed,
    SmsFailed
}

fun sendReceipt(channel) {
    if (channel == "sms") raise SmsFailed("Phone unreachable");
    if (channel == "email") raise EmailFailed("Mailbox full");
}

begin {
    sendReceipt("sms");
} rescue ReceiptDeliveryError (err) {
    print err.kind;    // SmsFailed
    print err.message; // Phone unreachable
}
```

The handler receives the original exception, including its fields, cause and trace. `ChargeFailed` passes through. Adding a new `PushFailed` declaration changes no handler until someone adds it to the family. Review that edit as a change to every rescue using the family.

A family names alternatives for **one** raised exception. An aggregate would hold several failures that actually occurred. A family has no instances, constructor or methods. It cannot be raised, called or used as a value. It says nothing about whether retrying is safe.

## Keep `family` available as a name

Leave the scanner unchanged. In the [declaration parser](../../compiler.go), recognise `family` only after `exception` and only when another identifier follows. As with [contextual `as`](../../use.go), ordinary uses remain valid. These are separate examples:

| Source | Meaning |
|---|---|
| `var family = "Smith";` | Ordinary variable |
| `exception family;` | Short exception named `family` |
| `exception family { init() {} }` | Exception class named `family` |
| `exception family DeliveryError { EmailFailed, SmsFailed }` | Family named `DeliveryError` |

## Let the compiler check which failures can reach a handler

Declare a family once at the top level, before use. Its name must be unused. List at least one distinct, already declared exception, including built-ins. Reject unknown names, non-exceptions, repeated members and nested families. An exception may belong to several families.

Expand family names in [rescue filters](../../rescue.go) to the existing exception IDs. Preserve source order and exact-class matching from [ADR 0015](0015-add-structured-exceptions.md). Reject duplicate alternatives within a clause. Across clauses, remove already covered members and reject a named clause if none remain. Keep catch-all last.

```text
begin {
    sendReceipt("sms");
} rescue SmsFailed {
    print "Check the phone number";
} rescue ReceiptDeliveryError (err) {
    print err.message; // Only EmailFailed can reach this handler.
}
```

Reversing these handlers makes `rescue SmsFailed` unreachable. Report the earlier family that covered it. Keep `ignore;` restricted to explicitly named concrete exceptions so editing a family cannot silently suppress a new failure. If the first handler only rethrows `SmsFailed`, keep it: deleting it would turn propagation into recovery by `ReceiptDeliveryError`. This follows [ADR 0016](0016-opinionated-compiler-and-safe-refactoring.md).

## Reuse the existing VM

Keep family definitions as compiler metadata. Store successful declarations for later REPL submissions and include them in `-test` setup. Failed compilation leaves no family behind. If execution stops before a member class is defined, discard the incomplete family. Emit the same filters as a handwritten list. The [VM](../../exceptions.go) needs no new matching instruction, runtime family object or inheritance lookup.

I took the idea of explicit membership from [Zig error sets](https://ziglang.org/documentation/0.15.2/#Error-Set-Type) and the reusable handler list from [Python's `except` clause](https://docs.python.org/3/reference/compound_stmts.html#except-clause). Zacscript would check the list at compile time without requiring function signatures to declare possible failures.

## Regression checks

- Compare a family with the equivalent handwritten filters for both members, an unrelated failure and a rethrow. Check identity, cause and original trace.
- Exercise specific-first, family-first and partially overlapping families. Reject a fully covered handler before any script code runs.
- Test `family` as a variable, parameter, field and exception name. Check failed REPL declarations, `-check` and isolated documentation tests.
- Keep the existing built-in exception kinds and arithmetic behaviour unchanged. Decide any reclassification separately.
