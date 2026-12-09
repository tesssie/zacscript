package main

import (
	"bytes"
	"math"
	"testing"
)

func TestJaroWinkler(t *testing.T) {
	for _, test := range []struct {
		name        string
		left, right string
		want        float64
	}{
		{"identical", "score", "score", 1},
		{"empty", "", "score", 0},
		{"no common characters", "abc", "xyz", 0},
		{"insertion", "oops", "ooops", 0.9466666667},
		{"transposition with shared prefix", "martha", "marhta", 0.9611111111},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := jaroWinkler(test.left, test.right); math.Abs(got-test.want) > 1e-8 {
				t.Errorf("similarity = %v, want %v", got, test.want)
			}
		})
	}
}

func TestGlobalLint(t *testing.T) {
	for _, test := range []struct {
		name, source, want string
	}{
		{
			"one warning per missing name",
			"var ooops;\nprint oops;\nprint oops;\n",
			"[line 2] Warning: Undefined global 'oops'. Did you mean 'ooops'?\n",
		},
		{
			"no unrelated suggestion",
			"var cat;\nprint zzz;\n",
			"[line 2] Warning: Undefined global 'zzz'.\n",
		},
		{
			"no ambiguous suggestion",
			"var score1; var score2;\nprint score;\n",
			"[line 2] Warning: Undefined global 'score'.\n",
		},
		{
			"prefer the closest candidate",
			"var score1; var score12;\nprint score;\n",
			"[line 2] Warning: Undefined global 'score'. Did you mean 'score1'?\n",
		},
		{
			"forward declaration",
			"print later;\nvar later;\n",
			"",
		},
		{
			"existing binding",
			"print existing;\n",
			"",
		},
		{
			"undefined assignment",
			"missing = 1;\n",
			"[line 1] Warning: Undefined global 'missing'.\n",
		},
		{
			"constants are declarations and never warn",
			"const LIMIT = 3;\nprint LIMIT;\nprint LIMTI;\n",
			"[line 3] Warning: Undefined global 'LIMTI'. Did you mean 'LIMIT'?\n",
		},
		{
			"local bindings apply only within their block",
			"{ var local; local = 1; print local; }\nprint local;\n",
			"[line 2] Warning: Undefined global 'local'.\n",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			var vm VM
			if vm.Interpret("var existing;") != InterpretOK {
				t.Fatal("could not initialize global")
			}
			var chunk Chunk
			lint := globalLint{declarations: make(map[string]struct{})}
			if !compile(test.source, &chunk, &vm, &lint) {
				t.Fatal("could not compile script")
			}
			var warnings bytes.Buffer
			lint.warn(&warnings, &vm.globals)
			if got := warnings.String(); got != test.want {
				t.Errorf("warnings = %q, want %q", got, test.want)
			}
		})
	}
}
