package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCLI(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	dir := t.TempDir()
	binary := filepath.Join(dir, "zacscript")
	if output, err := exec.CommandContext(ctx, "go", "build", "-o", binary, ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, output)
	}
	script := filepath.Join(dir, "example script.zac")
	if err := os.WriteFile(script, []byte("-(1 + 2) * 4 / 2 - 1\n"), 0600); err != nil {
		t.Fatal(err)
	}
	broken := filepath.Join(dir, "broken.zac")
	if err := os.WriteFile(broken, []byte("@"), 0600); err != nil {
		t.Fatal(err)
	}
	empty := filepath.Join(dir, "empty.zac")
	if err := os.WriteFile(empty, nil, 0600); err != nil {
		t.Fatal(err)
	}
	recovery := filepath.Join(dir, "recovery.zac")
	if err := os.WriteFile(recovery, []byte("print 1 + ;\nprint 2\nprint 3 + ;\n"), 0600); err != nil {
		t.Fatal(err)
	}
	typo := filepath.Join(dir, "typo.zac")
	if err := os.WriteFile(typo, []byte("var ooops;\nprint oops;\n"), 0600); err != nil {
		t.Fatal(err)
	}
	const traceOutput = "" +
		"stack:\n0000    1 OP_CONSTANT         0 '2'\n" +
		"stack: [ 2 ]\n0002    2 OP_RETURN\n2\n"
	const notEqualTrace = "" +
		"stack:\n0000    1 OP_CONSTANT         0 '2'\n" +
		"stack: [ 2 ]\n0002    | OP_CONSTANT         1 '3'\n" +
		"stack: [ 2 ] [ 3 ]\n0004    | OP_NOT_EQUAL\n" +
		"stack: [ true ]\n0005    2 OP_RETURN\ntrue\n"
	var manyLocals strings.Builder
	manyLocals.WriteString("{ ")
	for i := range 257 {
		fmt.Fprintf(&manyLocals, "var v%d = %d; ", i, i)
	}
	manyLocals.WriteString("print v255 = v256 + 1; print v256 = v255 + 1; print v256; } { var v0 = 42; print v0; }\n")
	for _, test := range []struct {
		name       string
		args       []string
		input      string
		status     int
		stdout     string
		stderrPart string
	}{
		{"REPL EOF", nil, "", 0, "> \n", ""},
		{"REPL continues after errors", nil, "@\n1\n", 0, "> > 1\n> \n", "[line 1] Error: Unexpected character.\n"},
		{"REPL final unterminated line", nil, "1", 0, "> 1\n\n", ""},
		{"REPL long line", nil, strings.Repeat(" ", 70*1024) + "1\n", 0, "> 1\n> \n", ""},
		{"arithmetic script", []string{script}, "", 0, "-7\n", ""},
		{"operator precedence and associativity", nil, "-2 * 3 + 24 / 4 / 2 - 1\n", 0, "> -4\n> \n", ""},
		{"long constant instruction", nil, strings.Repeat("1 + ", 256) + "1\n", 0, "> 257\n> \n", ""},
		{"trace executes source", []string{"-trace"}, "2\n", 0, "> " + traceOutput + "> \n", ""},
		{"Boolean and nil literals", nil, "true\nfalse\nnil\n", 0, "> true\n> false\n> nil\n> \n", ""},
		{"truthiness", nil, "!nil\n!false\n!true\n!0\n!!42\n", 0, "> true\n> true\n> false\n> false\n> true\n> \n", ""},
		{"comparison and equality precedence", nil, "1 + 2 * 3 >= 7 == true\n2 <= 2\n3 < 2\n4 > 3\n", 0, "> true\n> true\n> false\n> true\n> \n", ""},
		{"equality across types", nil, "nil == nil\ntrue == true\ntrue == false\n0 == false\n1 != true\n2 != 2\n", 0, "> true\n> true\n> false\n> false\n> true\n> false\n> \n", ""},
		{"NaN ordered comparisons", nil, "0 / 0 <= 1\n0 / 0 >= 1\n", 0, "> false\n> false\n> \n", ""},
		{"arithmetic type error and recovery", nil, "1 + true\n2 + 2\n", 0, "> > 4\n> \n", "[line 1] Runtime error: Operands must be two numbers or two strings.\n"},
		{"negation type error", nil, "-nil\n", 0, "> > \n", "[line 1] Runtime error: Operand must be a number.\n"},
		{"comparison type error", nil, "false < 1\n", 0, "> > \n", "[line 1] Runtime error: Operands must be numbers.\n"},
		{"inequality uses a single instruction", []string{"-trace"}, "2 != 3\n", 0, "> " + notEqualTrace + "> \n", ""},
		{"strings and concatenation", nil, "\"hi\" + \"!\"\n\"\" + \"café\"\n", 0, "> hi!\n> café\n> \n", ""},
		{"string equality by text", nil, "(\"h\" + \"i\") == \"hi\"\n\"hi\" != \"Hi\"\n\"1\" == 1\n!\"\"\n", 0, "> true\n> true\n> false\n> false\n> \n", ""},
		{"mixed string addition", nil, "\"hi\" + 1\n", 0, "> > \n", "[line 1] Runtime error: Operands must be two numbers or two strings.\n"},
		{"non-additive string arithmetic", nil, "\"hi\" - \"h\"\n", 0, "> > \n", "[line 1] Runtime error: Operands must be numbers.\n"},
		{"empty script", []string{empty}, "", 65, "", "[line 1] Error at end: Expect expression.\n"},
		{"lexical errors fail scripts", []string{broken}, "", 65, "", "[line 1] Error: Unexpected character.\n"},
		{"recover at semicolon and print keyword", []string{recovery}, "", 65, "", "[line 1] Error at ';': Expect expression.\n[line 3] Error at 'print': Expect ';' after value.\n[line 3] Error at ';': Expect expression.\n"},
		{"lint suggests a declared global and still executes", []string{"-lint", typo}, "", 70, "", "[line 2] Warning: Undefined global 'oops'. Did you mean 'ooops'?\n[line 2] Runtime error: Undefined variable 'oops'."},
		{"script lint is opt-in", []string{typo}, "", 70, "", "[line 2] Runtime error: Undefined variable 'oops'."},
		{"lint skips REPL input", []string{"-lint"}, "var ooops;\nprint oops;\n", 0, "> > > \n", "[line 1] Runtime error: Undefined variable 'oops'."},
		{"globals persist and can be redeclared", nil, "var greeting = \"Yess\";\ngreeting = greeting + \"f\";\nprint greeting;\nvar greeting; print greeting;\n", 0, "> > > Yessf\n> nil\n> \n", ""},
		{"global assignment produces a value", nil, "var a; var b; print a = b = 5; print b;\n", 0, "> 5\n5\n> \n", ""},
		{"local shadowing, assignment, and slot reuse", nil, "var a = 1; { var a = 2; { var b; print b = a = 3; } { var b; print b; } print a; } print a;\n", 0, "> 3\nnil\n3\n1\n> \n", ""},
		{"local slots across the byte boundary", nil, manyLocals.String(), 0, "> 257\n258\n258\n42\n> \n", ""},
		{"local self-initialization", nil, "var a = 1; { var a = a; }\n", 0, "> > \n", "Cannot access a local variable in its own initializer."},
		{"duplicate local", nil, "{ var a; var a; }\n", 0, "> > \n", "Already a variable with this name in this scope."},
		{"missing closing brace", nil, "{ var a;\n", 0, "> > \n", "Expect '}' after block."},
		{"undefined assignment does not create a global", nil, "missing = 1;\nprint missing;\n", 0, "> > > \n", "[line 1] Runtime error: Undefined variable 'missing'.\nIt is what it is.\nRuntime error while executing source.\n[line 1] Runtime error: Undefined variable 'missing'.\n"},
		{"invalid global assignment target", nil, "var a; a + 1 = 2;\n", 0, "> > \n", "Error at '=': Invalid assignment target."},
		{"global operand after 255 constants", nil, strings.Repeat("0; ", 256) + "var a = 7; print a;\n", 0, "> 7\n> \n", ""},
		{"missing closing parenthesis", nil, "(1 + 2\n", 0, "> > \n", "[line 2] Error at end: Expect ')' after expression.\n"},
		{"nested conditionals parse without executing", nil, "1 + 2 ? 3 ? 4 : 5 : 6 ? 7 : 8\n", 0, "> > \n", "[line 1] Error at '?': Conditional expressions cannot be executed yet.\n"},
		{"conditional missing colon", nil, "1 ? 2\n", 0, "> > \n", "[line 2] Error at end: Expect ':' after the middle operand.\n"},
		{"conditional missing final operand", nil, "1 ? 2 :\n", 0, "> > \n", "[line 2] Error at end: Expect expression.\n"},
		{"trailing input", nil, "1 2\n", 0, "> > \n", "[line 1] Error at '2': Expect end of expression.\n"},
		{"missing file", []string{filepath.Join(dir, "missing.zac")}, "", 74, "", "Could not read file"},
		{"directory is not a script", []string{dir}, "", 74, "", "Could not read file"},
		{"too many paths", []string{script, script}, "", 64, "", "Usage: zacscript [-trace] [-lint] [path]\n"},
		{"unknown flag", []string{"-unknown"}, "", 64, "", "flag provided but not defined"},
	} {
		t.Run(test.name, func(t *testing.T) {
			cmd := exec.CommandContext(ctx, binary, test.args...)
			cmd.Stdin = strings.NewReader(test.input)
			var stdout, stderr bytes.Buffer
			cmd.Stdout, cmd.Stderr = &stdout, &stderr
			err := cmd.Run()
			if err != nil {
				if _, ok := err.(*exec.ExitError); !ok {
					t.Fatal(err)
				}
			}
			if got := cmd.ProcessState.ExitCode(); got != test.status {
				t.Fatalf("exit = %d, want %d; stderr: %s", got, test.status, &stderr)
			}
			if stdout.String() != test.stdout {
				t.Errorf("stdout = %q, want %q", &stdout, test.stdout)
			}
			if test.stderrPart == "" && stderr.Len() != 0 || !strings.Contains(stderr.String(), test.stderrPart) {
				t.Errorf("stderr = %q, want %q", &stderr, test.stderrPart)
			}
			if got, want := strings.Contains(stderr.String(), "Warning:"), strings.Contains(test.stderrPart, "Warning:"); got != want {
				t.Errorf("lint warning present = %t, want %t", got, want)
			}
			if got, want := strings.Contains(stderr.String(), "It is what it is."), strings.Contains(test.stderrPart, "Runtime error:"); got != want {
				t.Errorf("runtime-failure phrase present = %t, want %t", got, want)
			}
		})
	}
}
