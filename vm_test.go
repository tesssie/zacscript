package main

import (
	"fmt"
	"math/rand"
	"strings"
	"testing"
)

func TestVMDelegationAcrossInputs(t *testing.T) {
	var vm VM
	for _, source := range []string{
		`class Engine { start() { return 3; } } class Car { delegate engine: Engine; init(e) { this.engine=e; } } var c=Car(Engine()); var s=c.start;`,
		`class Engine { start() { return 17; } } c.engine=Engine(); var result=s();`,
	} {
		if vm.Interpret(source) != InterpretOK {
			t.Fatal("forwarding failed across REPL inputs")
		}
	}
	if vm.globals.bindings[vm.globals.ids["result"]].value != NumberValue(17) {
		t.Fatal("saved forwarder used old part")
	}
	if vm.Interpret(`class Engine {} c.engine=Engine();`) != InterpretRuntimeError {
		t.Fatal("missing required method accepted")
	}
	if vm.Interpret(`var result=s();`) != InterpretOK || vm.globals.bindings[vm.globals.ids["result"]].value != NumberValue(17) {
		t.Fatal("failed assignment changed the part")
	}
	// Runtime class identities, not their printed names, select method contracts.
	if vm.Interpret(`fun make(Type) { class Local { delegate part: Type (start); init(p) { this.part=p; } } return Local; }
		class Other { start() { return 29; } }
		var Local=make(Other); var result=Local(Other()).start();`) != InterpretOK ||
		vm.globals.bindings[vm.globals.ids["result"]].value != NumberValue(29) {
		t.Fatal("dynamic delegate type failed")
	}
}

func TestVMDelegateOperandWidths(t *testing.T) {
	var source strings.Builder
	source.WriteString(`class Engine { start() { return 23; } }`)
	for i := range 258 {
		fmt.Fprintf(&source, `class C%d { delegate e: Engine (start); init(e) { this.e=e; } }`, i)
	}
	source.WriteString(`var result=C257(Engine()).start()+C255(Engine()).start();`)
	var vm VM
	if vm.Interpret(source.String()) != InterpretOK || vm.globals.bindings[vm.globals.ids["result"]].value != NumberValue(46) {
		t.Fatal("long delegate operand selected the wrong declaration")
	}
}

// TestVMListMatchesGoSlice runs random list operations, including invalid
// indexes, against a Go slice.
func TestVMListMatchesGoSlice(t *testing.T) {
	var vm VM
	if vm.Interpret(`var xs = [];`) != InterpretOK {
		t.Fatal("could not create list")
	}
	var reference []float64
	rng := rand.New(rand.NewSource(1307))
	for step := range 3000 {
		index := rng.Intn(len(reference)+3) - 1 // Includes -1 and past the end.
		valid := index >= 0 && index < len(reference)
		var operation string
		want := BoolValue(false) // What a rescued failure gives.
		switch rng.Intn(6) {
		case 0, 1:
			operation = fmt.Sprintf("push(xs, %d); result = len(xs);", step)
			reference = append(reference, float64(step))
			want = NumberValue(float64(len(reference)))
		case 2:
			operation = "result = pop(xs);"
			if len(reference) > 0 {
				want = NumberValue(reference[len(reference)-1])
				reference = reference[:len(reference)-1]
			}
		case 3:
			operation = fmt.Sprintf("insert(xs, %d, %d); result = xs[%d];", index, step, index)
			if index >= 0 && index <= len(reference) {
				reference = append(reference[:index], append([]float64{float64(step)}, reference[index:]...)...)
				want = NumberValue(float64(step))
			}
		case 4:
			operation = fmt.Sprintf("result = remove(xs, %d);", index)
			if valid {
				want = NumberValue(reference[index])
				reference = append(reference[:index], reference[index+1:]...)
			}
		case 5:
			operation = fmt.Sprintf("result = xs[%d] = %d;", index, step)
			if valid {
				reference[index] = float64(step)
				want = NumberValue(float64(step))
			}
		}
		source := fmt.Sprintf("var result; begin { %s } rescue { result = false; } var size = len(xs);", operation)
		if vm.Interpret(source) != InterpretOK {
			t.Fatalf("step %d failed: %s", step, source)
		}
		for name, expected := range map[string]Value{"result": want, "size": NumberValue(float64(len(reference)))} {
			if got := vm.globals.bindings[vm.globals.ids[name]].value; got != expected {
				t.Fatalf("step %d (%s): %s = %v, want %v", step, operation, name, got, expected)
			}
		}
	}
	list := vm.globals.bindings[vm.globals.ids["xs"]].value.list
	if len(list.items) != len(reference) {
		t.Fatalf("final length %d, want %d", len(list.items), len(reference))
	}
	for i, want := range reference {
		if list.items[i] != NumberValue(want) {
			t.Fatalf("item %d = %v, want %v", i, list.items[i], want)
		}
	}
}

func TestVMHashMapMatchesGoMap(t *testing.T) {
	var vm VM
	if vm.Interpret(`var m = HashMap();`) != InterpretOK {
		t.Fatal("could not create HashMap")
	}
	keys := []struct {
		source string
		goKey  any
	}{{"nil", nil}, {"true", true}, {"false", false}, {"0", float64(0)}, {"-0", float64(0)}, {`""`, ""}, {`"ab"`, "ab"}, {`("a" + "b")`, "ab"}}
	for i := range 500 {
		keys = append(keys, struct {
			source string
			goKey  any
		}{fmt.Sprint(i + 1), float64(i + 1)})
		keys = append(keys, struct {
			source string
			goKey  any
		}{fmt.Sprintf("%q", fmt.Sprint(i+1)), fmt.Sprint(i + 1)})
	}
	reference := make(map[any]Value)
	rng := rand.New(rand.NewSource(2807))
	for step := range 5000 {
		key := keys[rng.Intn(len(keys))]
		want, exists := reference[key.goKey]
		var operation string
		switch rng.Intn(5) {
		case 0, 1:
			literal := fmt.Sprint(step)
			want = NumberValue(float64(step))
			if step%7 == 0 {
				literal, want = "nil", Value{}
			}
			operation = fmt.Sprintf("var result = m[%s] = %s;", key.source, literal)
			reference[key.goKey] = want
		case 2:
			operation = fmt.Sprintf("var result = delete(m, %s);", key.source)
			want = BoolValue(exists)
			delete(reference, key.goKey)
		case 3:
			operation = fmt.Sprintf("var result = has(m, %s);", key.source)
			want = BoolValue(exists)
		case 4:
			operation = fmt.Sprintf("var result; begin { result = m[%s]; } rescue { result = false; }", key.source)
			if !exists {
				want = BoolValue(false)
			}
		}
		_, present := reference[key.goKey]
		operation += fmt.Sprintf("var present = has(m, %s); var size = len(m);", key.source)
		if vm.Interpret(operation) != InterpretOK {
			t.Fatalf("step %d failed: %s", step, operation)
		}
		for name, expected := range map[string]Value{"result": want, "present": BoolValue(present), "size": NumberValue(float64(len(reference)))} {
			if got := vm.globals.bindings[vm.globals.ids[name]].value; got != expected {
				t.Fatalf("step %d (%s): %s = %v, want %v", step, operation, name, got, expected)
			}
		}
	}
	for _, key := range keys {
		want, present := reference[key.goKey]
		if vm.Interpret(fmt.Sprintf("var present = has(m, %s); var result; if (present) result = m[%s];", key.source, key.source)) != InterpretOK ||
			vm.globals.bindings[vm.globals.ids["present"]].value != BoolValue(present) || vm.globals.bindings[vm.globals.ids["result"]].value != want {
			t.Fatalf("final contents differ from Go map for %s", key.source)
		}
	}
}

func TestVMClassPropertyConstantWidths(t *testing.T) {
	for _, padding := range []int{254, 255, 256, 0x010203} {
		t.Run(fmt.Sprint(padding), func(t *testing.T) {
			var vm VM
			source := strings.Repeat("0;", padding) + `class Box { init(n) { this.field = n; } method(n) { return this.field * 10 + n; } } var b = Box(9); var answer = b.method(3); var bound = b.method; var indirect = bound(7);`
			if vm.Interpret(source) != InterpretOK || vm.globals.bindings[vm.globals.ids["answer"]].value != NumberValue(93) || vm.globals.bindings[vm.globals.ids["indirect"]].value != NumberValue(97) {
				t.Fatal("class, field or method instruction decoded the wrong constant index")
			}
		})
	}
}

func TestVMFunctionConstantWidths(t *testing.T) {
	for _, padding := range []int{255, 256, 0x010203} {
		t.Run(fmt.Sprint(padding), func(t *testing.T) {
			var vm VM
			source := strings.Repeat("0;", padding) + `fun answer() { return 42; } var result = answer();`
			if vm.Interpret(source) != InterpretOK || vm.globals.bindings[vm.globals.ids["result"]].value != NumberValue(42) {
				t.Fatal("function constant decoded the wrong index")
			}
		})
	}
}

func TestVMCollectsDiscardedStrings(t *testing.T) {
	var vm VM
	if vm.Interpret(`{ var s = ""; for (var i = 0; i < 4000; i = i + 1) s = s + "x"; }`) != InterpretOK {
		t.Fatal("string-building loop failed")
	}
	objects, payload := 0, 0
	for _, entry := range vm.strings.entries {
		if entry.state == bucketOccupied {
			objects++
			payload += len(entry.key.object.text)
		}
	}
	t.Logf("after 4000 concatenations: %d interned strings, %d payload bytes", objects, payload)
	if payload >= 1024*1024 {
		t.Fatal("discarded intermediate strings accumulated beyond the initial collection threshold")
	}
}

func TestVMInterpretChunk(t *testing.T) {
	for _, test := range []struct {
		name string
		code []byte
		want InterpretResult
	}{
		{"empty return", []byte{OpReturn}, InterpretRuntimeError},
		{"truncated class", []byte{OpClass}, InterpretRuntimeError},
		{"truncated long class", []byte{OpClassLong, 0, 0}, InterpretRuntimeError},
		{"class name must be a string", []byte{OpClass, 0, OpHalt}, InterpretRuntimeError},
		{"invalid class name index", []byte{OpClass, 1, OpHalt}, InterpretRuntimeError},
		{"truncated method", []byte{OpMethod}, InterpretRuntimeError},
		{"truncated long method", []byte{OpMethodLong, 0, 0}, InterpretRuntimeError},
		{"method underflow", []byte{OpMethod, 0}, InterpretRuntimeError},
		{"method name must be string", []byte{OpNil, OpNil, OpMethod, 0}, InterpretRuntimeError},
		{"truncated invoke", []byte{OpInvoke}, InterpretRuntimeError},
		{"invoke missing argument count", []byte{OpInvoke, 0}, InterpretRuntimeError},
		{"truncated long invoke", []byte{OpInvokeLong, 0, 0}, InterpretRuntimeError},
		{"long invoke missing argument count", []byte{OpInvokeLong, 0, 0, 0}, InterpretRuntimeError},
		{"invoke name must be string", []byte{OpNil, OpInvoke, 0, 0}, InterpretRuntimeError},
		{"invoke invalid name index", []byte{OpNil, OpInvoke, 1, 0}, InterpretRuntimeError},
		{"truncated indexed invoke", []byte{OpInvokeIndex}, InterpretRuntimeError},
		{"indexed invoke underflow", []byte{OpNil, OpInvokeIndex, 0}, InterpretRuntimeError},
		{"indexed invoke missing argument", []byte{OpNil, OpNil, OpInvokeIndex, 1}, InterpretRuntimeError},
		{"truncated call", []byte{OpCall}, InterpretRuntimeError},
		{"call without callee", []byte{OpCall, 0, OpHalt}, InterpretRuntimeError},
		{"call missing argument", []byte{OpNil, OpCall, 1, OpHalt}, InterpretRuntimeError},
		{"property get underflow", []byte{OpGetProperty, 0, OpHalt}, InterpretRuntimeError},
		{"property set underflow", []byte{OpNil, OpSetProperty, 0, OpHalt}, InterpretRuntimeError},
		{"truncated property", []byte{OpNil, OpGetProperty}, InterpretRuntimeError},
		{"truncated long property", []byte{OpNil, OpGetPropertyLong, 0, 0}, InterpretRuntimeError},
		{"property name must be a string", []byte{OpNil, OpGetProperty, 0, OpHalt}, InterpretRuntimeError},
		{"invalid property index", []byte{OpNil, OpNil, OpSetPropertyLong, 0, 0, 1, OpHalt}, InterpretRuntimeError},
		{"index get underflow", []byte{OpNil, OpGetIndex, OpHalt}, InterpretRuntimeError},
		{"index set underflow", []byte{OpNil, OpNil, OpSetIndex, OpHalt}, InterpretRuntimeError},
		{"end try without a handler", []byte{OpEndTry, OpHalt}, InterpretRuntimeError},
		{"try with target outside chunk", []byte{OpTry, 0, 1, OpHalt}, InterpretRuntimeError},
		{"halt with an active handler", []byte{OpTry, 0, 0, OpHalt}, InterpretRuntimeError},
		{"duplicate without a value", []byte{OpDup, OpHalt}, InterpretRuntimeError},
		{"truncated jump", []byte{OpJump, 0}, InterpretRuntimeError},
		{"loop target before chunk", []byte{OpLoop, 0, 4}, InterpretRuntimeError},
		{"jump beyond chunk", []byte{OpJump, 0, 2, OpHalt}, InterpretRuntimeError},
		{"conditional jump without a condition", []byte{OpJumpIfFalse, 0, 0, OpHalt}, InterpretRuntimeError},
		{"truncated long local read", []byte{OpGetLocalLong, 0, 1}, InterpretRuntimeError},
		{"out-of-range long local write", []byte{OpNil, OpSetLocalLong, 0, 1, 0, OpHalt}, InterpretRuntimeError},
		{"stop at return", []byte{OpConstant, 0, OpReturn, 255}, InterpretOK},
		{"unsupported opcode", []byte{255, OpReturn}, InterpretRuntimeError},
		{"no return", nil, InterpretRuntimeError},
		{"missing return after value", []byte{OpConstant, 0}, InterpretRuntimeError},
		{"missing constant index", []byte{OpConstant}, InterpretRuntimeError},
		{"invalid constant index", []byte{OpConstant, 1, OpReturn}, InterpretRuntimeError},
		{"missing long index", []byte{OpConstantLong}, InterpretRuntimeError},
		{"one-byte long index", []byte{OpConstantLong, 0}, InterpretRuntimeError},
		{"two-byte long index", []byte{OpConstantLong, 0, 0}, InterpretRuntimeError},
		{"invalid long index", []byte{OpConstantLong, 0, 0, 1}, InterpretRuntimeError},
		{"negate underflow", []byte{OpNegate}, InterpretRuntimeError},
		{"add underflow", []byte{OpConstant, 0, OpAdd}, InterpretRuntimeError},
		{"subtract underflow", []byte{OpConstant, 0, OpSubtract}, InterpretRuntimeError},
		{"multiply underflow", []byte{OpConstant, 0, OpMultiply}, InterpretRuntimeError},
		{"divide underflow", []byte{OpConstant, 0, OpDivide}, InterpretRuntimeError},
	} {
		t.Run(test.name, func(t *testing.T) {
			var chunk Chunk
			chunk.AddConstant(NumberValue(9.5))
			for _, b := range test.code {
				chunk.Write(b, 123)
			}
			for _, trace := range []bool{false, true} {
				vm := VM{TraceExecution: trace}
				if got := vm.InterpretChunk(&chunk); got != test.want {
					t.Fatalf("trace=%v: InterpretChunk() = %v, want %v", trace, got, test.want)
				}
			}
		})
	}
}

func TestVMInterpretChunkReuse(t *testing.T) {
	var valid Chunk
	if err := valid.WriteConstant(NumberValue(1.25), 7); err != nil {
		t.Fatal(err)
	}
	valid.Write(OpReturn, 7)
	var invalid Chunk
	if err := invalid.WriteConstant(NumberValue(99), 19); err != nil {
		t.Fatal(err)
	}
	invalid.Write(OpTry, 19)
	invalid.Write(0, 19)
	invalid.Write(1, 19)
	invalid.Write(255, 19)
	invalid.Write(OpHalt, 19)
	var emptyReturn Chunk
	emptyReturn.Write(OpReturn, 30)

	var vm VM
	if got := vm.InterpretChunk(&valid); got != InterpretOK {
		t.Fatalf("first interpretation = %v, want success", got)
	}
	if got := vm.InterpretChunk(&invalid); got != InterpretRuntimeError {
		t.Fatalf("second interpretation = %v, want runtime error", got)
	}
	// A value or handler left by the failed call must not leak into a new interpretation.
	if got := vm.InterpretChunk(&emptyReturn); got != InterpretRuntimeError {
		t.Fatalf("return without a new value = %v, want runtime error", got)
	}
	if got := vm.InterpretChunk(&valid); got != InterpretOK {
		t.Fatalf("interpretation after failure = %v, want success", got)
	}
}

func TestVMFunctionChunks(t *testing.T) {
	for _, test := range []struct {
		name string
		body []byte
		want InterpretResult
	}{
		{"return argument", []byte{OpGetLocal, 1, OpReturn}, InterpretOK},
		{"missing return value", []byte{OpReturn}, InterpretRuntimeError},
		{"cannot pop a parameter", []byte{OpPop, OpNil, OpReturn}, InterpretRuntimeError},
		{"cannot use caller values as operands", []byte{OpAdd, OpReturn}, InterpretRuntimeError},
		{"cannot halt the caller", []byte{OpHalt}, InterpretRuntimeError},
		{"cannot access beyond local frame", []byte{OpGetLocal, 2, OpReturn}, InterpretRuntimeError},
		{"truncated local operand", []byte{OpGetLocalLong, 0}, InterpretRuntimeError},
		{"cannot remove caller handler", []byte{OpEndTry, OpNil, OpReturn}, InterpretRuntimeError},
		{"missing function terminator", []byte{OpNil}, InterpretRuntimeError},
	} {
		t.Run(test.name, func(t *testing.T) {
			function := &ObjFunction{arity: 1, name: StringValue("foreign").object}
			for _, opcode := range test.body {
				function.chunk.Write(opcode, 9)
			}
			var script Chunk
			script.WriteConstant(NumberValue(99), 1) // A caller-owned temporary must survive.
			script.WriteConstant(Value{kind: functionKind, function: function}, 1)
			script.WriteConstant(NumberValue(7), 1)
			script.Write(OpCall, 1)
			script.Write(1, 1)
			script.Write(OpHalt, 1)
			for _, trace := range []bool{false, true} {
				vm := VM{TraceExecution: trace}
				if got := vm.InterpretChunk(&script); got != test.want {
					t.Fatalf("trace=%t: result=%v, want %v", trace, got, test.want)
				}
				if test.want == InterpretOK && (len(vm.Stack) != 2 || vm.Stack[0] != NumberValue(99) || vm.Stack[1] != NumberValue(7)) {
					t.Fatal("return corrupted the caller temporary or argument result")
				}
				if vm.Interpret(`var recovered = 42;`) != InterpretOK || vm.globals.bindings[vm.globals.ids["recovered"]].value != NumberValue(42) {
					t.Fatal("VM could not be reused after function execution")
				}
			}
		})
	}
}

func ExampleVM_InterpretChunk_constants() {
	var chunk Chunk
	chunk.AddConstant(NumberValue(99)) // Unused: execution must read the specified index.
	if err := chunk.WriteConstant(NumberValue(-42.5), 7); err != nil {
		panic(err)
	}
	if err := chunk.WriteConstant(NumberValue(1.25), 19); err != nil {
		panic(err)
	}
	chunk.Write(OpReturn, 19)

	var vm VM
	result := vm.InterpretChunk(&chunk)
	fmt.Println("Success:", result == InterpretOK)
	// Output:
	// 1.25
	// Success: true
}

func ExampleVM_InterpretChunk_arithmetic() {
	for _, test := range []struct {
		name string
		a, b float64
		op   byte
	}{
		{"add", 1.25, 2.5, OpAdd},
		{"subtract", 9, 2, OpSubtract},
		{"multiply", -3, 2.5, OpMultiply},
		{"divide", 7, 2, OpDivide},
	} {
		var chunk Chunk
		for _, value := range []Value{NumberValue(test.a), NumberValue(test.b)} {
			if err := chunk.WriteConstant(value, 7); err != nil {
				panic(err)
			}
		}
		chunk.Write(test.op, 7)
		chunk.Write(OpReturn, 7)
		fmt.Print(test.name, ": ")
		var vm VM
		if vm.InterpretChunk(&chunk) != InterpretOK {
			panic("arithmetic failed")
		}
	}
	// Output:
	// add: 3.75
	// subtract: 7
	// multiply: -7.5
	// divide: 3.5
}

func ExampleVM_InterpretChunk_trace() {
	var chunk Chunk
	for _, value := range []Value{NumberValue(6), NumberValue(2)} {
		if err := chunk.WriteConstant(value, 7); err != nil {
			panic(err)
		}
	}
	chunk.Write(OpSubtract, 7)
	chunk.Write(OpNegate, 7)
	chunk.Write(OpReturn, 7)
	chunk.Write(OpAdd, 7) // Unreachable: it must not appear in the trace.
	vm := VM{TraceExecution: true}
	if vm.InterpretChunk(&chunk) != InterpretOK {
		panic("traced execution failed")
	}
	// Output:
	// stack:
	// 0000    7 OP_CONSTANT         0 '6'
	// stack: [ 6 ]
	// 0002    | OP_CONSTANT         1 '2'
	// stack: [ 6 ] [ 2 ]
	// 0004    | OP_SUBTRACT
	// stack: [ 4 ]
	// 0005    | OP_NEGATE
	// stack: [ -4 ]
	// 0006    | OP_RETURN
	// -4
}

func ExampleVM_InterpretChunk_stackGrowth() {
	var vm VM
	for _, count := range []int{256, 257} {
		var chunk Chunk
		for i := 0; i < count; i++ {
			if err := chunk.WriteConstant(NumberValue(float64(i+1)), 7); err != nil {
				panic(err)
			}
		}
		chunk.Write(OpReturn, 7)
		fmt.Printf("%d values:\n", count)
		result := vm.InterpretChunk(&chunk)
		fmt.Println("Success:", result == InterpretOK)
	}
	// Output:
	// 256 values:
	// 256
	// Success: true
	// 257 values:
	// 257
	// Success: true
}

func ExampleVM_InterpretChunk_constantLong() {
	var chunk Chunk
	// The next index is 0x010203: each of its three bytes matters.
	chunk.Constants.Values = make([]Value, 0x010203)
	if err := chunk.WriteConstant(NumberValue(-42.5), 7); err != nil {
		panic(err)
	}
	chunk.Write(OpNegate, 7)
	chunk.Write(OpReturn, 7)
	var vm VM
	if vm.InterpretChunk(&chunk) != InterpretOK {
		panic("long constant execution failed")
	}
	// Output:
	// 42.5
}

// Global IDs stay stable across chunks and do not occupy constant slots.
func TestGlobalBytecodeUsesVMIDs(t *testing.T) {
	var vm VM
	if vm.Interpret("var first; var score = 10;") != InterpretOK {
		t.Fatal("could not initialize globals")
	}
	var chunk Chunk
	if !compile("score = score;", &chunk, &vm, nil) {
		t.Fatal("could not compile assignment")
	}
	if len(chunk.Constants.Values) != 0 {
		t.Fatal("global references used constant slots")
	}
	for _, offset := range []int{0, 4} {
		id, ok := chunk.readOperand(offset+1, 3)
		if !ok || id != 1 {
			t.Fatalf("global operand at offset %d = (%d, %t), want (1, true)", offset, id, ok)
		}
	}
	if vm.InterpretChunk(&chunk) != InterpretOK {
		t.Fatal("could not execute a chunk using an existing global ID")
	}
}
