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

func TestVMGCDelegates(t *testing.T) {
	withCollectors(t, func(t *testing.T, vm *VM) {
		vm.stressGC = true
		if vm.Interpret(`
			class Engine { start() { return "original"; } }
			class Electric { start() { return "electric"; } }
			class Car { delegate engine: Engine (start); init(e) { this.engine=e; } }
			var c=Car(Electric()); var saved=c.start;
			var Engine=nil; var Electric=nil; var Car=nil; var c=nil;
		`) != InterpretOK || vm.Interpret("") != InterpretOK {
			t.Fatal("delegate setup failed")
		}
		for range 3 {
			vm.collectGarbage()
			if vm.Interpret(`var result=saved() == ("elec"+"tric");`) != InterpretOK ||
				vm.globals.bindings[vm.globals.ids["result"]].value != BoolValue(true) {
				t.Fatal("saved forwarder lost its part or contract")
			}
		}
		if vm.Interpret(`saved=nil;`) != InterpretOK || vm.Interpret("") != InterpretOK {
			t.Fatal("cleanup failed")
		}
		vm.collectGarbage()
		for _, name := range []string{"Engine", "Electric", "Car", "original", "electric", "start"} {
			if vm.strings.lookup(StringValue(name), hashString(name)) != nil {
				t.Fatalf("dead forwarding graph retained %q", name)
			}
		}
	})
}

func TestVMGCConstants(t *testing.T) {
	withCollectors(t, func(t *testing.T, vm *VM) {
		vm.stressGC = true
		// Folding concatenates under stress collection. The global result is
		// held only by the VM's constant table once this input's chunk is gone.
		if vm.Interpret(`const GREETING = "Hi " + "Te" + "ssy";`) != InterpretOK || vm.Interpret("") != InterpretOK {
			t.Fatal("constant setup failed")
		}
		for _, source := range []string{
			`var result = GREETING == "Hi Te" + "ssy";`,
			`var result = GREETING == "Hi Te" + "ssy";`,
			`fun f() { const SUFFIX = "!" + "?"; return GREETING + SUFFIX; } result = f() == "Hi Tessy!" + "?"; var f = nil;`,
		} {
			vm.collectGarbage()
			// Strings compare by identity, so a released constant string would
			// not equal the freshly interned one.
			if vm.Interpret(source) != InterpretOK || vm.globals.bindings[vm.globals.ids["result"]].value != BoolValue(true) {
				t.Fatal("inlined constant lost its string")
			}
			if vm.Interpret("") != InterpretOK {
				t.Fatal("empty input failed")
			}
		}
		vm.collectGarbage()
		if vm.strings.lookup(StringValue("Hi Tessy"), hashString("Hi Tessy")) == nil {
			t.Fatal("collector released a global constant's string")
		}
	})
}

func TestVMGCLists(t *testing.T) {
	withCollectors(t, func(t *testing.T, vm *VM) {
		vm.stressGC = true
		if vm.Interpret(`
			var root = ["ke" + "pt", ["nest" + "ed"]];
			push(root, root);
			push(root, "gone" + "Item");
			var map = HashMap(); map["list"] = root; push(root, map);
			var map = nil;
		`) != InterpretOK || vm.Interpret("") != InterpretOK {
			t.Fatal("could not create cyclic list graph under stress GC")
		}
		vm.waitForGC()
		for range 2 {
			vm.collectGarbage()
			for _, text := range []string{"kept", "nested", "goneItem", "list"} {
				if _, found := vm.strings.Get(StringValue(text)); !found {
					t.Fatalf("list graph lost %q", text)
				}
			}
		}
		if vm.Interpret(`remove(root, 3); var result = root[1][0] == ("nes" + "ted");`) != InterpretOK ||
			vm.globals.bindings[vm.globals.ids["result"]].value != BoolValue(true) || vm.Interpret("") != InterpretOK {
			t.Fatal("list read or removal failed")
		}
		vm.collectGarbage()
		if _, found := vm.strings.Get(StringValue("goneItem")); found {
			t.Fatal("removed list item retained its string")
		}
		if vm.Interpret(`var root = nil;`) != InterpretOK || vm.Interpret("") != InterpretOK {
			t.Fatal("could not release cyclic list graph")
		}
		vm.collectGarbage()
		if vm.strings.count != 0 {
			t.Fatal("unreachable cyclic lists retained strings")
		}
	})
}

func TestVMGCHashMaps(t *testing.T) {
	withCollectors(t, func(t *testing.T, vm *VM) {
		vm.stressGC = true
		if vm.Interpret(`
			class Holder {
				init(map) { this.map = map; }
				read() { return this.map["ke" + "pt"]; }
			}
			var root = HashMap();
			root["ke" + "pt"] = "va" + "lue";
			root["gone" + "Key"] = "gone" + "Value";
			root["self"] = root;
			root["nested"] = HashMap();
			root["nested"]["holder"] = Holder(root);
			root["read"] = root["nested"]["holder"].read;
			var Holder = nil;
		`) != InterpretOK || vm.Interpret("") != InterpretOK {
			t.Fatal("could not create cyclic map graph under stress GC")
		}
		vm.waitForGC()
		canonical := make(map[string]Value)
		for _, text := range []string{"kept", "value", "goneKey", "goneValue", "Holder", "read", "map"} {
			entry := vm.strings.lookup(StringValue(text), hashString(text))
			if entry == nil {
				t.Fatalf("map publication lost %q", text)
			}
			canonical[text] = entry.key
		}
		for range 2 {
			vm.collectGarbage()
			for text, value := range canonical {
				entry := vm.strings.lookup(value, value.object.hash)
				if entry == nil || entry.key != value {
					t.Fatalf("map graph lost canonical key/value %q", text)
				}
			}
		}
		if vm.Interpret(`var result = root["read"]() == ("val" + "ue"); delete(root, "goneKey");`) != InterpretOK ||
			vm.globals.bindings[vm.globals.ids["result"]].value != BoolValue(true) || vm.Interpret("") != InterpretOK {
			t.Fatal("map-rooted method or deletion failed")
		}
		vm.collectGarbage()
		for _, text := range []string{"goneKey", "goneValue"} {
			if _, found := vm.strings.Get(StringValue(text)); found {
				t.Fatalf("deleted map entry retained %q", text)
			}
		}
		if vm.Interpret(`var root = nil;`) != InterpretOK || vm.Interpret("") != InterpretOK {
			t.Fatal("could not release cyclic map graph")
		}
		vm.collectGarbage()
		if vm.strings.count != 0 {
			t.Fatal("unreachable cyclic maps retained strings")
		}
	})
}

func TestVMGCMethods(t *testing.T) {
	withCollectors(t, func(t *testing.T, vm *VM) {
		vm.stressGC = true
		if vm.Interpret(`
			class Person {
				init() { this.name = "Ad" + "a"; this.self = this; }
				read() { return this.name + "!"; }
			}
			var person = Person();
			var saved = person.read;
			person.cycle = saved;
			var person = nil;
			var Person = nil;
		`) != InterpretOK || vm.Interpret("") != InterpretOK {
			t.Fatal("could not compile methods and retain only a bound receiver")
		}
		vm.waitForGC()
		canonical := make(map[string]Value)
		for _, text := range []string{"Person", "read", "init", "name", "Ad", "a", "Ada", "!"} {
			entry := vm.strings.lookup(StringValue(text), hashString(text))
			if entry == nil {
				t.Fatalf("compilation or construction lost %q", text)
			}
			canonical[text] = entry.key
		}
		for range 2 {
			vm.collectGarbage()
			for text, value := range canonical {
				entry := vm.strings.lookup(value, value.object.hash)
				if entry == nil || entry.key != value {
					t.Fatalf("bound-method graph lost canonical string %q", text)
				}
			}
		}
		if vm.Interpret(`var result = saved() == ("Ada" + "!");`) != InterpretOK ||
			vm.globals.bindings[vm.globals.ids["result"]].value != BoolValue(true) {
			t.Fatal("saved method did not retain its receiver and constants")
		}
		if vm.Interpret(`var saved = nil;`) != InterpretOK || vm.Interpret("") != InterpretOK {
			t.Fatal("could not release bound method")
		}
		vm.collectGarbage()
		if vm.strings.count != 0 {
			t.Fatal("unreachable method/receiver cycle retained strings")
		}
	})
}

func TestVMGCFunctions(t *testing.T) {
	withCollectors(t, func(t *testing.T, vm *VM) {
		vm.stressGC = true
		if vm.Interpret(`
			class Box {}
			var box = Box();
			fun maker() {
				fun saved() { return "kept" + "Value"; }
				return saved;
			}
			box.fn = maker();
			var maker = nil;
			var Box = nil;
		`) != InterpretOK {
			t.Fatal("could not compile and return a nested function under stress GC")
		}
		vm.waitForGC()
		canonical := make(map[string]Value)
		for _, text := range []string{"saved", "kept", "Value"} {
			entry := vm.strings.lookup(StringValue(text), hashString(text))
			if entry == nil {
				t.Fatalf("compiling or calling lost function string %q", text)
			}
			canonical[text] = entry.key
		}
		if vm.Interpret("") != InterpretOK {
			t.Fatal("could not release the script's constants")
		}
		for range 2 {
			vm.collectGarbage()
			for text, value := range canonical {
				entry := vm.strings.lookup(value, value.object.hash)
				if entry == nil || entry.key != value {
					t.Fatalf("field-rooted function lost name or constant %q", text)
				}
			}
		}
		if vm.Interpret(`var result = box.fn() == ("keptV" + "alue");`) != InterpretOK ||
			vm.globals.bindings[vm.globals.ids["result"]].value != BoolValue(true) {
			t.Fatal("function did not survive across submissions and collections")
		}
		if vm.Interpret(`var box = nil;`) != InterpretOK || vm.Interpret("") != InterpretOK {
			t.Fatal("could not release the field-rooted function")
		}
		vm.collectGarbage()
		if vm.strings.count != 0 {
			t.Fatal("unreachable functions retained names or constants")
		}
	})
}

func TestVMGCFunctionFrames(t *testing.T) {
	withCollectors(t, func(t *testing.T, vm *VM) {
		vm.stressGC = true
		if vm.Interpret(`
			fun child(value) {
				var garbage = "gar" + "bage";
				return value == ("argu" + "ment");
			}
			var caller; // Flexible, so the running function can release itself.
			fun caller() {
				caller = nil;
				return child("arg" + "ument") and "future" == ("fu" + "ture");
			}
			var result = caller();
			var script = "after" == ("af" + "ter");
		`) != InterpretOK {
			t.Fatal("could not run function-frame GC workload")
		}
		for _, name := range []string{"result", "script"} {
			if vm.globals.bindings[vm.globals.ids[name]].value != BoolValue(true) {
				t.Fatalf("collection lost an argument, suspended caller, or script constant: %s", name)
			}
		}
	})
}

func TestVMGCClassNames(t *testing.T) {
	for _, root := range []string{"stack", "global", "constant", "compiling"} {
		t.Run(root, func(t *testing.T) {
			withCollectors(t, func(t *testing.T, vm *VM) {
				name := vm.intern("Brioche", false)
				// A caller-owned class name must preserve this VM's canonical
				// string without marking or rewriting the caller's object.
				foreignName := StringValue("Brioche")
				klass := ClassValue(foreignName.object)
				var chunk Chunk
				switch root {
				case "stack":
					vm.push(klass)
				case "global":
					id, _ := vm.globals.intern("kept")
					vm.globals.bindings[id] = globalBinding{name: "kept", value: klass, defined: true}
				case "constant":
					chunk.AddConstant(klass)
					vm.Chunk = &chunk
				case "compiling":
					chunk.AddConstant(klass)
					vm.compiling = &chunk
				}
				vm.intern("discard", false)
				for range 2 {
					vm.collectGarbage()
					if got := vm.intern("Brioche", false); got != name {
						t.Fatal("live class lost its canonical name during collection")
					}
				}
				vm.waitForGC()
				if foreignName.object.marked || klass.class.name != foreignName.object {
					t.Fatal("collector mutated a caller-owned class name")
				}
				if _, found := vm.strings.Get(StringValue("discard")); found {
					t.Fatal("unreachable string survived collection")
				}
				vm.truncateStack(0)
				vm.globals = globalTable{}
				vm.Chunk, vm.compiling = nil, nil
				vm.collectGarbage()
				if _, found := vm.strings.Get(StringValue("Brioche")); found {
					t.Fatal("unreachable class name survived collection")
				}
			})
		})
	}
}

func TestVMGCInstanceGraphs(t *testing.T) {
	withCollectors(t, func(t *testing.T, vm *VM) {
		vm.stressGC = true
		if vm.Interpret(`
			class Node {}
			var head = Node();
			head.self = head;
			head["dynamic" + "Key"] = "kept" + "Value";
			head.removed = "discard" + "Value";
			delete(head, "removed");
			for (var i = 0; i < 4096; i = i + 1) {
				var node = Node();
				node.previous = head;
				head = node;
			}
			var Node = nil;
		`) != InterpretOK {
			t.Fatal("could not construct deep, cyclic instance graph")
		}
		// Release compiler constants so only the instance graph retains these
		// strings. Observing a getter here would re-intern and mask lost identity.
		if vm.Interpret("") != InterpretOK {
			t.Fatal("could not release previous constants")
		}
		vm.waitForGC()
		canonical := make(map[string]Value)
		for _, text := range []string{"Node", "previous", "self", "dynamicKey", "keptValue"} {
			entry := vm.strings.lookup(StringValue(text), hashString(text))
			if entry == nil {
				t.Fatalf("graph already lost %q", text)
			}
			canonical[text] = entry.key
		}
		for range 2 {
			vm.collectGarbage()
			for text, value := range canonical {
				entry := vm.strings.lookup(value, value.object.hash)
				if entry == nil || entry.key != value {
					t.Fatalf("collection lost graph string %q or its canonical identity", text)
				}
			}
			if _, found := vm.strings.Get(StringValue("discardValue")); found {
				t.Fatal("deleted field retained its string")
			}
		}
		if vm.Interpret(`var head = nil;`) != InterpretOK || vm.Interpret("") != InterpretOK {
			t.Fatal("could not release graph")
		}
		vm.collectGarbage()
		if vm.strings.count != 0 || vm.stringBytes != 0 {
			t.Fatal("unreachable instance cycle retained interned strings")
		}
	})
}

func TestVMGCForeignInstanceFields(t *testing.T) {
	instance := Value{kind: instanceKind, instance: &ObjInstance{class: ClassValue(StringValue("Box").object).class}}
	instance.instance.fields.Set(StringValue("text"), StringValue("same"))
	var chunk Chunk
	chunk.WriteConstant(instance, 1)
	index := chunk.AddConstant(StringValue("text"))
	chunk.Write(OpGetProperty, 1)
	chunk.Write(byte(index), 1)
	chunk.WriteConstant(StringValue("same"), 1)
	chunk.Write(OpEqual, 1)
	chunk.Write(OpHalt, 1)
	withCollectors(t, func(t *testing.T, vm *VM) {
		vm.stressGC = true
		for range 2 {
			if vm.InterpretChunk(&chunk) != InterpretOK || len(vm.Stack) != 1 || vm.Stack[0] != BoolValue(true) {
				t.Fatal("foreign instance field did not compare by canonical string identity")
			}
			vm.collectGarbage()
		}
	})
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
		{"function return", `fun gone() { var dead = "dis" + "card"; return; } gone(); var gone = nil;`, InterpretOK},
		{"next", `for (var i = 0; i < 3; i = i + 1) { var dead = "dis" + "card"; next; }`, InterpretOK},
		{"rescue", `begin { var dead = "dis" + "card"; missing; } rescue NameError { ignore; }`, InterpretOK},
		{"retry", `var attempted = false;
		 begin { var dead = "dis" + "card";
		   if (!attempted) { attempted = true; missing; }
		 } rescue { retry; }`, InterpretOK},
		{"runtime error", `{ var dead = "dis" + "card"; missing; }`, InterpretRuntimeError},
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
