package main

import (
	"fmt"
	"os"
	"strings"
	"testing"
)

// Time VM execution without compilation or construction of the cause chain.
func BenchmarkExceptions(b *testing.B) {
	const setup = `
		var count = 0;
		fun inc(n) { return n + 1; }
		fun fail(n) {
			if (n > 0) return fail(n - 1);
			raise KeyError("missing");
		}
		class Tx {
			acquire() {}
			release(e) { if (e != nil) raise NameError("rollback"); }
		}
		var tx = Tx();
	`
	run := func(b *testing.B, init, body string) {
		var vm VM
		var chunk Chunk
		if vm.Interpret(setup+init) != InterpretOK || !compile(body, &chunk, &vm, nil) {
			b.Fatal("could not prepare exception program")
		}
		for b.Loop() {
			if vm.interpretChunk(&chunk, true) != InterpretOK {
				b.Fatal("exception program failed")
			}
		}
		if vm.Interpret(fmt.Sprintf(`if (count != %d) raise KeyError("incorrect count");`, b.N)) != InterpretOK {
			b.Fatal("incorrect exception-program count")
		}
	}

	const caught = `begin { raise KeyError("missing"); } rescue KeyError { count = count + 1; }`
	for _, tc := range []struct{ name, body string }{
		{"Plain", `count = inc(count);`},
		{"Protected", `begin { count = inc(count); } rescue KeyError { ignore; }`},
		{"Use", `use tx { count = inc(count); }`},
		{"Catch", caught},
		{"LongLine", strings.Repeat(" ", 65536) + caught},
		{"Depth32", `begin { fail(30); } rescue KeyError { count = count + 1; }`},
		{"Retry", `
			var n = 0;
			begin {
				n = n + 1;
				if (n < 2) raise KeyError("missing");
				count = count + 1;
			} rescue KeyError { retry(1); }
		`},
		{"Recovery", `
			begin {
				begin { fail(0); } rescue KeyError { raise NameError("log"); }
			} rescue NameError { count = count + 1; }
		`},
		{"Cleanup", `begin { use tx { fail(0); } } rescue KeyError { count = count + 1; }`},
	} {
		b.Run(tc.name, func(b *testing.B) { run(b, "", tc.body) })
	}
	for _, depth := range []int{1, 100, 1000, 10000} {
		b.Run(fmt.Sprintf("CauseChain/%d", depth), func(b *testing.B) {
			run(b, fmt.Sprintf(`
				var root = KeyError("start");
				for (var i = 1; i < %d; i = i + 1) root = KeyError("wrapped", root);
			`, depth), `
				begin {
					begin { raise root; } rescue KeyError { raise NameError("log"); }
				} rescue NameError { count = count + 1; }
			`)
		})
	}
}

func BenchmarkCompileSmoke(b *testing.B) {
	data, err := os.ReadFile("testdata/smoke.zac")
	if err != nil {
		b.Fatal(err)
	}
	source := string(data)
	for b.Loop() {
		if !compile(source, &Chunk{}, &VM{}, nil) {
			b.Fatal("could not compile smoke program")
		}
	}
}
