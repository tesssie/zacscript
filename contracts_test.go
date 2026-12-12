package main

import (
	"bytes"
	"reflect"
	"testing"
)

func TestDisabledContractBytecode(t *testing.T) {
	compileBody := func(clauses string) *Chunk {
		var vm VM
		var script Chunk
		if !compile(`fun last(xs: [str]): str { `+clauses+` var i = len(xs)-1; return xs[i]; }`, &script, &vm, nil) {
			t.Fatal("compile failed")
		}
		return &script.Constants.Values[0].function.chunk
	}
	plain := compileBody("")
	unchecked := compileBody(`require len(xs) > 0; ensure result == old(xs[len(xs)-1]); ensure result != "unused";`)
	if !bytes.Equal(plain.Code, unchecked.Code) || !reflect.DeepEqual(plain.Constants, unchecked.Constants) || !reflect.DeepEqual(plain.typeChecks, unchecked.typeChecks) {
		t.Fatal("disabled contracts changed instructions, slots, constants or type checks")
	}
}

func TestContractValidation(t *testing.T) {
	for _, source := range []string{
		`fun f(x) { require; }`,
		`fun f(x) { var a = x; ensure a == x; }`,
		`fun f(x) { require x > ; }`,
		`fun f(x) { require x = true; }`,
		`fun f(x) { ensure (x.a = 1) == 1; }`,
		`fun f(x) { ensure old(x[0] = 2) == 2; }`,
		`fun f(x) { ensure pop(x) == 1; }`,
		`fun f(x) { ensure x.run(); }`,
		`fun f(x) { ensure x[0](); }`,
		`fun f(x) { require (x)(); }`,
		`fun f(x) { require result == 0; }`,
		`fun f(x) { require old(x) == x; }`,
		`fun f(x) { ensure old(result) == x; }`,
		`fun f(x) { ensure old(old(x)) == x; }`,
		`fun f(x) { ensure true; require true; }`,
		`fun f(x: num) { require x; }`,
		`fun f(x) { require missing == x; }`,
		`fun f(len) { require len([]) == 0; }`,
		`fun len(x) { return 0; } fun f(x) { require len(x) == 0; }`,
		`fun f(x) { require has(x, 0); } fun has(a,b) { return true; }`,
		`fun f(x) { require len(x) == 0; } len = pop;`,
		`fun f(x) { require len(x) == 0; } const len = 0;`,
		`fun f(x) { require len(x,x) == 0; }`,
	} {
		for _, enabled := range []bool{false, true} {
			vm := VM{Contracts: enabled}
			if got := vm.Interpret(source); got != InterpretCompileError {
				t.Errorf("contracts=%t: expected compile error, got %v for %s", enabled, got, source)
			}
		}
	}
}

func TestContractsAcrossInputs(t *testing.T) {
	vm := VM{Contracts: true}
	if vm.Interpret(`fun f(xs) { require len(xs) == 1; ensure result == old(xs[0]); return pop(xs); }`) != InterpretOK {
		t.Fatal("could not define function")
	}
	if vm.Interpret(`fun len(xs) { pop(xs); return 0; } assert f([42]) == 42;`) != InterpretOK {
		t.Fatal("redefining len changed an existing contract")
	}
	if vm.Interpret(`fun g(xs) { require len(xs) == 1; }`) != InterpretCompileError {
		t.Fatal("new contract accepted shadowed len")
	}
}

func TestContractExecution(t *testing.T) {
	for _, tc := range []struct {
		name, source string
		want         InterpretResult
	}{
		{"recursive slots", `fun f(n) { ensure result == old(n); if (n == 0) return 0; var v = f(n-1); return v+1; } assert f(10) == 10;`, InterpretOK},
		{"early return in block", `fun f() { ensure result == 3; begin { var n = 4; return n; } rescue { return 3; } } f();`, InterpretRuntimeError},
		{"implicit nil", `fun f() { ensure result != nil; } f();`, InterpretRuntimeError},
		{"bare nil", `fun f() { ensure result != nil; return; } f();`, InterpretRuntimeError},
		{"body error skips checks", `fun f() { ensure false; assert false; } var caught=false; begin { f(); } rescue { caught=true; } assert caught;`, InterpretOK},
		{"type check before ensure", `fun f(x): num { ensure false; return x; } var caught=false; begin { f("bad"); } rescue { caught=true; } assert caught;`, InterpretOK},
		{"dynamic condition must be boolean", `fun f(x) { require x; } f(1);`, InterpretRuntimeError},
		{"mutating wrong end", `fun f(xs) { ensure len(xs) == old(len(xs))-1; ensure result == old(xs[1]); return remove(xs,0); } f([2,7]);`, InterpretRuntimeError},
		{"reference and scalar captures", `fun f(xs) { ensure len(old(xs)) == 0 and old(len(xs)) == 1; ensure old(xs[0]) == "a"+"b"; pop(xs); var s="z"+"y"; } f(["a"+"b"]);`, InterpretOK},
		{"map and constants", `const KEY="sku"; fun f(m) { require !has(m,KEY); ensure has(m,KEY); m[KEY]=5; } f(HashMap());`, InterpretOK},
		{"nested function", `fun f(n) { ensure result == old(n)+1; fun g(x) { require x > 0; ensure result > x; return x+1; } return g(n); } assert f(4) == 5;`, InterpretOK},
		{"ordinary identifiers", `fun require(x) { assert x; } fun f(ensure) { require(ensure); var old = 4; var result = old; return result; } assert f(true) == 4;`, InterpretOK},
	} {
		t.Run(tc.name, func(t *testing.T) {
			vm := VM{Contracts: true, stressGC: true}
			if got := vm.Interpret(tc.source); got != tc.want {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}
