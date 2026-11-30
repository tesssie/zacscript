package main

import (
	"bytes"
	"context"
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
	if err := os.WriteFile(script, []byte("print 1 + 2;\n"), 0600); err != nil {
		t.Fatal(err)
	}
	broken := filepath.Join(dir, "broken.zac")
	if err := os.WriteFile(broken, []byte("@\n\"unterminated"), 0600); err != nil {
		t.Fatal(err)
	}
	empty := filepath.Join(dir, "empty.zac")
	if err := os.WriteFile(empty, nil, 0600); err != nil {
		t.Fatal(err)
	}
	const header = "== tokens (scanning only; not executed) ==\n"
	const numberLine = header + "   1 21 '1'\n   2 39 ''\n"
	const badLine = header + "   1 38 'Unexpected character.'\n   2 39 ''\n"
	const listing = header + "   1 31 'print'\n   | 21 '1'\n   |  7 '+'\n   | 21 '2'\n   |  8 ';'\n   2 39 ''\n"
	for _, test := range []struct {
		name       string
		args       []string
		input      string
		status     int
		stdout     string
		stderrPart string
	}{
		{"REPL EOF", nil, "", 0, "> \n", ""},
		{"REPL continues after errors", nil, "@\n1\n", 0, "> " + badLine + "> " + numberLine + "> \n", "[line 1] Error: Unexpected character.\n"},
		{"REPL final unterminated line", nil, "1", 0, "> " + header + "   1 21 '1'\n   | 39 ''\n\n", ""},
		{"REPL long line", nil, strings.Repeat(" ", 70*1024) + "1\n", 0, "> " + numberLine + "> \n", ""},
		{"script token dump", []string{script}, "", 0, listing, ""},
		{"trace does not execute source", []string{"-trace", script}, "", 0, listing, ""},
		{"empty script", []string{empty}, "", 0, header + "   1 39 ''\n", ""},
		{"lexical errors fail scripts", []string{broken}, "", 65,
			header + "   1 38 'Unexpected character.'\n   2 38 'Unterminated string.'\n   | 39 ''\n",
			"[line 1] Error: Unexpected character.\n[line 2] Error: Unterminated string.\n"},
		{"missing file", []string{filepath.Join(dir, "missing.zac")}, "", 74, "", "Could not read file"},
		{"directory is not a script", []string{dir}, "", 74, "", "Could not read file"},
		{"too many paths", []string{script, script}, "", 64, "", "Usage: zacscript [-trace] [path]\n"},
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
			if strings.Contains(stderr.String(), "It is what it is.") {
				t.Error("compile and I/O errors must not print the runtime-failure phrase")
			}
		})
	}
}
