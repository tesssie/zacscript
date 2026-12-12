# An opinionated compiler and safe refactoring

**Status** Implemented for exception diagnostics and `-check`. Automatic editing remains proposed.

## Why I want the compiler to speak up

Suppose I ask an AI to fix a failing checkout test. It adds `rescue { return 0; }` around the price calculation. The test passes. Have we fixed checkout, or have we made every product free whenever the catalog goes offline?

I'd want the same question in a review whether I wrote that code or an AI did. The compiler can tell me that every failure returns zero. Only someone who understands checkout can decide whether zero is an acceptable price.

**I want Zacscript to reject what it can prove violates a language rule, warn when intent matters, and change my code only when it can preserve what the program does.**

## Decision

Use three separate decisions for every proposed rule. A compile error does not automatically justify a fix.

| Question | Decision | Example from [structured exceptions](0015-add-structured-exceptions.md) |
|---|---|---|
| Can the compiler establish a specific violation without guessing my intent? | Reject the submission before execution in every mode. | An empty rescue omits the explicit decision Zacscript requires. |
| Can the compiler identify a risk, but a reasonable program might need it? | Warn under `-lint` and explain the risk. | A worker retries indefinitely. |
| Can the compiler show that a particular edit preserves behavior? | Describe the edit. Offer automation later, only on request. | Remove a handler that only propagates the same failure to the same caller. |

If none applies, leave it to review. For example, logging and rethrowing might record the only job ID an operator has. I wouldn't reject it or add a warning just because the pattern is easy to find.

An empty handler illustrates the cost of being opinionated. I deliberately require the programmer to name a failure they intend to ignore. The compiler can prove the name is missing. It cannot choose that name, decide to propagate instead, or invent a fallback. Ship the restriction with a migration path. [ADR 0015](0015-add-structured-exceptions.md) owns the exception syntax, diagnostic codes and exact cases.

## What I expect during a refactor

Imagine I remove a fallback from a catalog importer. I'm left with two handlers that just rethrow. This example assumes `CatalogOffline` is declared.

```text
var row = currentRow();
begin {
    var row = nextRow();
    importRow(row);
} rescue CatalogOffline {
    raise;
} rescue (err) {
    raise err;
}
print row;
```

I want one diagnostic for the whole decision, rather than a new error each time I delete a handler:

```text
[line 5] Error at 'rescue': EH004: All handlers rethrow unchanged. Remove 'begin' and its handlers; keep the braces to preserve scope.
```

```text
var row = currentRow();
{
    var row = nextRow();
    importRow(row);
}
print row;
```

The last line must still print the original row. Now change the second handler to `rejectRow(row, err);`. Removing the first handler would send an outage to `rejectRow`. **Keep both handlers.** This is why the compiler needs the complete group before reporting an error.

For each diagnostic, point to the source, give a stable code, explain the consequence and suggest the smallest safe next step. If several choices change behavior, describe the choices and leave the edit to me. Never add a log, a dummy statement or `ignore;` just to make a diagnostic disappear.

## Checking comes before rewriting

The [command line](../../main.go) runs successfully compiled scripts with `-lint` alone. Use `-check -lint` to review a payment script without submitting a payment. Warnings that depend on running class declarations are unavailable in this mode.

| Invocation | Behavior |
|---|---|
| `zacscript -check app.zac` | Compile without executing or editing. Fail on compilation errors. |
| `zacscript -check -lint app.zac` | Also report advisory warnings. Warnings alone leave the exit status successful. |
| `zacscript -fix -dry-run app.zac` | Later, preview eligible edits without writing or executing. |
| `zacscript -fix app.zac` | Later, apply only verified edits without executing. |

Start in the existing compiler. Keep enough information about each handler to check the group at its end. A diagnostic needs no new VM instruction. These rules apply with [contract monitoring](0014-add-function-contracts.md) on or off. Checking a script does not evaluate contracts or prove that a payment will succeed.

Defer source rewriting until the compiler can identify exact source ranges and preserve comments, scope, evaluation order, side effects, cleanup and exception routing. Preserve the original raising expression and trace, allowing for source lines moving with edits. Skip ambiguous or overlapping edits. Recompile the candidate in memory before replacing the file. If errors remain, leave the file untouched. Recompilation checks validity; each rewrite still needs its own argument for equivalence.

## How I'd decide a rule is ready

1. Show a rejected example and its closest legal counterpart. Test both with and without lint and contract monitoring. Check that an error prevents even an earlier top-level statement from running.
2. For warnings, show a legitimate use and confirm that enabling lint changes neither program output nor success status. Keep diagnostics on the diagnostic stream.
3. For `-check`, use a valid script with a visible side effect and verify it never runs. Confirm that ordinary compilation and checking agree on errors.
4. Before enabling a fix, compare the preview with the applied change. Test shadowed locals, comments, a real fallback and an outer handler. Verify a second pass proposes nothing and that an unrelated compile error leaves the original file intact.

I take inspiration from [Go's treatment of unused declarations](https://go.dev/doc/faq#unused_variables_and_imports), [Rust's diagnostic guidance](https://rustc-dev-guide.rust-lang.org/diagnostics.html) and [Ruff's distinction between safe and unsafe fixes](https://docs.astral.sh/ruff/linter/#fix-safety). For Zacscript I'd start with safe fixes only. If we can't explain why an edit is safe, we shouldn't automate it.
