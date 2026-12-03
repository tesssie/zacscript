package main

import (
	"fmt"
	"strings"
	"testing"
)

func withCollectors(t *testing.T, check func(*testing.T, *VM)) {
	t.Helper()
	for _, mode := range []string{"synchronous", "concurrent"} {
		t.Run(mode, func(t *testing.T) {
			vm := VM{}
			if mode == "concurrent" {
				vm.concurrent = &concurrentCollector{}
			}
			defer vm.waitForGC()
			check(t, &vm)
		})
	}
}

func TestVMGCStressRoots(t *testing.T) {
	withCollectors(t, func(t *testing.T, vm *VM) {
		vm.stressGC = true
		for _, source := range []string{
			`var kept = "glo" + "bal";`,
			`var compilerOK = "alpha" == ("beta" and "alpha");
		 { var garbage = "unused" + "result"; }
		 var constantsOK = "constant" == ("con" + "stant");
		 var localsOK = false;
		 { var local = "lo" + "cal";
		   var garbage = "other" + "garbage";
		   localsOK = local == ("l" + "ocal"); }
		 var globalsOK = kept == ("g" + "lobal");
		 var temporaryOK = ("te" + "mp") == (("more" + "garbage") and ("t" + "emp"));`,
			`{ var garbage = "another" + "allocation"; }
		 var reuseOK = kept == ("glob" + "al");`,
		} {
			if vm.Interpret(source) != InterpretOK {
				t.Fatal("stress script failed")
			}
		}
		for _, name := range []string{"compilerOK", "constantsOK", "localsOK", "globalsOK", "temporaryOK", "reuseOK"} {
			if got := vm.globals.bindings[vm.globals.ids[name]].value; got != BoolValue(true) {
				t.Errorf("%s = %v, want true", name, got)
			}
		}
		if vm.Interpret(`"failed"; var invalid = ;`) != InterpretCompileError {
			t.Fatal("expected a compile error")
		}
		// Collection must also retain the mark invariant across consecutive cycles.
		vm.collectGarbage()
		vm.collectGarbage()
		if vm.Interpret(`var afterCollectionOK = kept == ("gl" + "obal");`) != InterpretOK ||
			vm.globals.bindings[vm.globals.ids["afterCollectionOK"]].value != BoolValue(true) {
			t.Fatal("collection lost a surviving global's canonical identity")
		}
	})
}

func TestVMGCReleasesExitedScopes(t *testing.T) {
	for _, test := range []struct {
		name, source string
		want         InterpretResult
	}{
		{"block", `{ var dead = "dis" + "card"; }`, InterpretOK},
		{"next", `for (var i = 0; i < 3; i = i + 1) { var dead = "dis" + "card"; next; }`, InterpretOK},
		{"rescue", `begin { var dead = "dis" + "card"; nil + true; } rescue {}`, InterpretOK},
		{"retry", `var attempted = false;
		 begin { var dead = "dis" + "card";
		   if (!attempted) { attempted = true; nil + true; }
		 } rescue { retry; }`, InterpretOK},
		{"runtime error", `{ var dead = "dis" + "card"; nil + true; }`, InterpretRuntimeError},
		{"compile error", `"discard"; var bad = ;`, InterpretCompileError},
	} {
		t.Run(test.name, func(t *testing.T) {
			withCollectors(t, func(t *testing.T, vm *VM) {
				vm.stressGC = true
				if got := vm.Interpret(test.source); got != test.want {
					t.Fatalf("Interpret = %v, want %v", got, test.want)
				}
				if vm.compiling != nil {
					t.Fatal("compilation root was not released")
				}
				if test.want == InterpretOK {
					vm.collectGarbage()
					if _, found := vm.strings.Get(StringValue("discard")); found {
						t.Fatal("exited scope retained its runtime string")
					}
				}
				// Starting another submission also discards failed execution state
				// and the previous chunk's constants, without clearing globals.
				if vm.Interpret("") != InterpretOK {
					t.Fatal("VM reuse failed")
				}
				vm.collectGarbage()
				if vm.stringBytes != 0 || len(vm.strings.entries) != 0 {
					t.Fatal("unreachable strings or bucket storage survived collection")
				}
			})
		})
	}
}

func TestVMGCCompactsInternTable(t *testing.T) {
	withCollectors(t, func(t *testing.T, vm *VM) {
		if vm.Interpret(`var kept = "sur" + "vivor";`) != InterpretOK {
			t.Fatal("could not initialize global")
		}
		for cycle := range 3 {
			var source strings.Builder
			for i := range 500 {
				fmt.Fprintf(&source, "\"discard-%d-%d\";\n", cycle, i)
			}
			if vm.Interpret(source.String()) != InterpretOK {
				t.Fatal("could not allocate strings")
			}
			vm.waitForGC()
			if len(vm.strings.entries) < 512 {
				t.Fatal("test did not grow the intern table")
			}
			if vm.Interpret("") != InterpretOK {
				t.Fatal("could not release old constants")
			}
			vm.collectGarbage()
			if vm.strings.count != 1 || len(vm.strings.entries) != 8 {
				t.Fatalf("after cycle %d: %d entries in %d buckets, want one survivor in 8 buckets", cycle, vm.strings.count, len(vm.strings.entries))
			}
			if _, found := vm.strings.Get(StringValue("survivor")); !found {
				t.Fatal("compaction lost the surviving global")
			}
		}
	})
}

func TestVMGCForeignChunks(t *testing.T) {
	var owner VM
	var foreign Chunk
	if !compile(`("a" + "b") == ("ab" + ("" + ""))`, &foreign, &owner, nil) {
		t.Fatal("could not compile foreign chunk")
	}
	// OpHalt leaves the expression result available for inspection.
	foreign.Code[len(foreign.Code)-1] = OpHalt
	var handBuilt Chunk
	handBuilt.WriteConstant(StringValue("same"), 1)
	handBuilt.WriteConstant(StringValue("different"), 1)
	handBuilt.Write(OpPop, 1)
	handBuilt.WriteConstant(StringValue("same"), 1)
	handBuilt.Write(OpEqual, 1)
	handBuilt.Write(OpHalt, 1)
	withCollectors(t, func(t *testing.T, vm *VM) {
		vm.stressGC = true
		for range 3 {
			for _, chunk := range []*Chunk{&foreign, &handBuilt} {
				before := append([]Value(nil), chunk.Constants.Values...)
				if vm.InterpretChunk(chunk) != InterpretOK || len(vm.Stack) != 1 || vm.Stack[0] != BoolValue(true) {
					t.Fatal("caller-supplied strings lost equality during stress collection")
				}
				for i, value := range before {
					if value != chunk.Constants.Values[i] || value.object.marked {
						t.Fatal("collector mutated a caller-owned constant")
					}
				}
				vm.collectGarbage()
			}
			if vm.Interpret("") != InterpretOK {
				t.Fatal("could not reset VM")
			}
			vm.collectGarbage()
			if vm.strings.count != 0 {
				t.Fatal("inactive caller-owned chunk kept VM strings alive")
			}
		}
	})
}
