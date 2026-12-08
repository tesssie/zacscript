# Add block comments and a shebang line

**Status** Implemented

## Context

Zacscript had only `//` line comments, inherited from Lox. A programmer could not comment out a multi-line region or write a long header without prefixing every line, and a script could not start with `#!/usr/bin/env zacscript` to run as `./script.zac`.

Zacscript's surface syntax is C-like, with braces, semicolons, `var` and `fun`. Go, the project's reference for `switch` and map behavior, has `//` and `/* */`. Python and Ruby use `#`. Ruby also writes string interpolation as `"#{name}"`, so `#` is a candidate for later syntax.

## Options

- **A: Go style.** `//` and `/* */`, plus a `#!` first line.
- **B: Add Ruby's `#` alongside `//` and `/* */`.** This is the friendliest option for Ruby and Python users. It gives every comment two spellings, so style drifts between files, and it uses up `#`.
- **C: Ruby only.** `#` and `=begin`/`=end`. This breaks every existing `//` comment and needs a column rule for `=begin`.

## Decision

Adopt option A.

1. **Block comments.** `/*` starts a comment that ends at the next `*/`. Block comments do not nest, as in Go: in `/* a /* b */ c */`, `c */` is ordinary code. The scanner counts newlines inside the comment so later line numbers stay correct. If the source ends first, it reports `Unterminated block comment.` on the line where the comment opened.
2. **Shebang.** If a source starts with `#!`, the scanner skips that first line and keeps its newline. Each REPL input is scanned as a new source, so the prompt ignores one too.
3. **`#` anywhere else.** A compile error with a hint: `Unexpected '#'. Use // for comments.` This keeps `#` free for later syntax.

```text
#!/usr/bin/env zacscript
/*
 * Person keeps a name and greets.
 */
class Person {
  init(name) { this.name = name; }   // store the name
  greet() { return "Hello, " + /* inline */ this.name; }
}
```

## Implementation

All changes are in the scanner. `NewScanner` starts scanning after a leading `#!` line. `skipWhitespace` also skips `/* ... */`, incrementing `Line` at each newline, and reports the opening line when the source ends inside a comment. `ScanToken` turns that into an error token and clears interpolation state, as an unterminated string does. A `#` token returns the new error message.

Strings are scanned separately from comments, so `//`, `/*` and `*/` inside a string stay text. Inside a `${...}` interpolation the scanner skips comments before counting braces, so a `}` in a comment does not end the interpolation.

## Consequences

No valid program breaks. `/*` used to scan as `/` followed by `*`, which never formed a valid expression, and `#` was already an "Unexpected character." error. A `#` now gets the more helpful message. An unterminated block comment reports the line where it opened, while an unterminated string still reports the line where the source ended.

## Verification

- **`TestScannerTokens`.**
  - Block comments spanning lines, empty and `/***/` comments, and the first `*/` ending a comment.
  - A comment inside an expression, and comment markers inside a string.
  - Unterminated comments, including `/*/`.
  - A first-line shebang, a shebang-only source, and `#!` that is not at the very start.
  - `#` as an error.
- **`TestScannerInterpolation`.** A `}` inside a block comment within `${...}`, and an unterminated comment there.
- **`TestCLI`.**
  - A script with a shebang, a multi-line header, an inline comment, comment markers in a string, and an unnested comment.
  - A compile error on the line after a three-line comment, reported as line 4.
  - An unterminated comment, reported at its opening line.
  - `#!` on line 2.
  - The REPL ignoring a shebang line, `/* a /* b */ c */` failing, and `#` failing.

The full suite, the race-checked run CI uses, `go vet` and `testdata/smoke.zac` pass.
