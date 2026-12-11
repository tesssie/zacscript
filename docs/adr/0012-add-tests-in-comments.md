# Add tests in comments

**Status** Implemented

## Context

Examples are the quickest way to show how a function is meant to be used, and a test is an example that a machine checks. Zacscript has neither in the source itself: its tests live in Go files that only maintainers read, and a comment such as `// fee(100) is 2` goes stale silently when the code changes.

Rust solves this with documentation tests. Code examples inside `///` doc comments are compiled and run by `cargo test`, never by `cargo build` or `cargo run`, so documentation that stops matching the code fails the tests. Each example becomes its own small program that sees only the library's declarations. Python's `doctest` does the same with `>>>` examples in docstrings.

Zacscript can do it with nothing new to learn: a test is an [`assert`](0010-add-assertions.md) statement written in a `///` comment, run the Rust way.

## Syntax and behavior

A comment that starts with `///` is a doc comment. A doc comment line that contains an `assert` statement is a test:

```text
/// Returns the 2% fee on an amount.
/// assert fee(100) == 2;
/// assert fee(0) == 0;
fun fee(amount) {
  return amount * 0.02;
}

print fee(250);
```

- **Normal runs ignore tests.** A `///` line is still a comment, so `go run . bank.zac` prints `5` exactly as today and costs nothing extra.
- **`-test` runs only the declarations and the tests.** `go run . -test bank.zac` defines the file's functions, classes and constants, then runs each test. It skips every other top-level line, so `print fee(250);` does not run.
- **Each test starts fresh.** Before each test, the declarations are set up again in a new interpreter, so one test cannot change what another sees.
- **Other `///` lines are documentation.** They are not run, so prose and tests can sit together. The `assert` keyword is found by the scanner, so a word such as "assertion" does not make a line a test.
- **One line, one test.** A test line may hold several statements, such as `/// var f = fee(10); assert f == 0.2;`, but a test cannot continue onto the next line.
- **Tests can appear anywhere** in the file, including inside a class body.

### What a test can see

Top-level code is every line outside a function or class body. Under `-test`:

| Top-level line | Under `-test` |
|---|---|
| `fun` declaration | Kept |
| `class` declaration | Kept |
| `const` declaration | Kept; its value is known before the program runs |
| `var` declaration | Skipped, because its value may need the program to run |
| Any other statement, such as `print`, `if` or a call | Skipped |

This matches Rust, where a test sees functions, types and constants but no program run. A test that needs a value creates it on its own line, as in `/// var a = Account("Zac"); assert a.balance == 0;`. A function that reads a skipped global fails inside the test with the usual `Undefined variable 'price'.` error.

Skipped lines are still compiled, so a mistake anywhere in the file is still a compile error under `-test`.

### Output

Each failure shows its error, then a `FAIL` line naming the test's line in the file. The summary comes last, on standard output:

```text
[line 3] Runtime error: Assertion failed: fee(50) == 2.
FAIL line 3: assert fee(50) == 2;
2 passed, 1 failed.
```

The error comes first because the interpreter prints it while the test runs, before the runner knows the test failed, as `go test` prints a test's log before its `--- FAIL` line. The usual `Runtime error while executing source.` line is replaced by the `FAIL` line.

With every test passing, it prints only `3 passed.` Errors inside a test report the test's own line in the file, not line 1. A file with no tests prints `0 passed.` and exits 0.

### Exit codes

| Result | Exit code |
|---|---|
| Every test passed | 0 |
| A test failed, by a failed assertion, another runtime error or a compile error in the test line | 1 |
| The file itself failed to compile | 65, and no tests run |
| Setting up the declarations failed at runtime | 70, and no tests run |

Exit code 1 is new. It is the usual code for failed tests in other tools, and it keeps failed tests apart from errors in the program itself.

### Limits

- **`-test` works only on files,** not at the prompt.
- **Tests cannot use top-level variables.** A test builds what it needs on its own line, or the file uses `const` for shared values.

## Compiler, scanner and CLI

1. **Scanner.** When it skips a `//` comment whose next character is also `/`, the scanner records the comment's line number and text in a list on the scanner. This finds tests only in real comments: `///` inside a string or a block comment is not recorded.
2. **Compiler.** Add a declarations-only mode. In that mode, `declaration` compiles each top-level `var` and statement as usual, then removes its bytecode with `Chunk.truncate`, the helper constant folding already uses. Jumps inside a skipped statement are patched within it, so removing it whole is safe. The source is still read once, and every compile error is still reported.
3. **CLI.** Add a `-test` flag. `runTests` first sets up the file in declarations-only mode to report compile errors, then scans it again to collect the doc comments. For each line that contains the `assert` keyword, it creates a new VM, compiles and runs the file in declarations-only mode, then compiles and runs the test, prefixed with enough newlines that its line numbers match the file. It counts passes and failures and prints the summary.
4. **No VM changes.** Tests are ordinary source, compiled and run through the existing paths. They depend on ADR 0010 for `assert`.

Setting up the declarations again for each test repeats the compile, which takes well under a millisecond for files of the size Zacscript runs today.

## Alternatives and tradeoffs

- **Run the whole file first, then the tests, in one shared state.** This is simpler, about half a day less work, and lets tests use top-level variables. It was rejected because the file's own output and work, such as printing a report, would happen during testing, and one test could change what the next one sees.
- **Run tests on every normal run.** This would catch a broken example as soon as anyone runs the file. It was rejected because every run would get slower, test output would mix with the program's output, and scripts would fail for a broken example unrelated to what they do. Rust, Go and Python all keep tests out of normal runs. The shell already gives "test, then run" without a new feature: `go run . -test app.zac && go run . app.zac` runs the program only when every test passes.
- **`where` blocks after a function,** as in Pyret. They keep examples beside the code too, but they add new syntax to the language. Comments keep the language itself unchanged.
- **Python-style `>>>` examples with expected output on the next line.** This compares printed text, so formatting changes break tests, and each example takes two lines. Using `assert` reuses a statement the language already has.
- **Rust-style fenced code blocks inside doc comments.** These allow multi-line examples, but need a small Markdown reader. Single `assert` lines cover most cases and can grow into fenced blocks later.
- **Separate test files.** These suit large suites, but they move examples away from the code they document, and Zacscript has no `import` for a test file to load the code.

## Consequences

Functions can carry checked examples that double as documentation, and `go run . -test file.zac` shows whether the examples still hold without running the program itself. Nothing changes for files that do not use `-test`, and the language gains no new syntax beyond what ADR 0010 adds.

Once this lands, the project's own `go test` run can call `-test` on example files, so their documented examples are checked in CI on every push.

## Language guide changes

Add a "Write tests in comments" section after Error handling, add `-test` and exit code 1 to the CLI section, and add three rule identifiers:

| Rule | Covers |
|---|---|
| TEST-01 | A `///` comment line containing an `assert` statement is a test; normal runs ignore it |
| TEST-02 | `-test` keeps top-level `fun`, `class` and `const` declarations, skips every other top-level line, and sets them up fresh for each test |
| TEST-03 | `-test` reports failures with their file lines and a summary; exit codes 0, 1, 65 and 70 |

## Verification

Add `TestCLI` rows for:

- passing and failing tests, with their exit codes and output;
- a top-level `print` and `var` that do not run under `-test`, while functions, classes and constants are visible;
- a test that reads a skipped global and fails with `Undefined variable`;
- a test that sets a global, followed by a test that does not see it;
- a compile error in a skipped line still reported with exit 65;
- a compile error inside a test line, and a runtime error inside a test reported at the test's file line;
- `///` inside a string and inside a block comment not treated as a test, and prose `///` lines ignored;
- a file with no tests, and a normal run ignoring tests.

The scanner records doc comments as part of these runs, so the `TestCLI` rows cover it without separate scanner tests.

## Size

About 100 lines of Go: 15 in the scanner, 20 in the compiler, 3 in the VM and 65 in the CLI. Tests add about 45 lines and the guide about 50.

## Settled questions

1. **Tests run the Rust way.** `-test` keeps only top-level `fun`, `class` and `const` declarations and skips every other top-level line.
2. **Each test is isolated.** The declarations are set up again before each test, so tests cannot affect each other.
3. **Normal runs never run tests.** "Test, then run" is `-test` followed by a normal run with `&&`.
4. **Tests can appear anywhere in the file,** not only directly above a function or class.
5. **A test is a `///` line containing an `assert` statement,** so a test can set up values before its assertion on the same line.
