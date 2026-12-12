package main

import (
	"fmt"
	"os"
	"strings"
	"time"
)

// InterpretResult describes the outcome of interpreting a chunk, not an OS exit code.
type InterpretResult int

const InterpretOK InterpretResult = 0
const InterpretCompileError InterpretResult = 1
const InterpretRuntimeError InterpretResult = 2

const maxCallFrames = 64

var clockStart = time.Now()

// VM holds the state needed to execute a chunk of bytecode.
type VM struct {
	Chunk          *Chunk
	IP             int // Byte offset of the next byte to read.
	Stack          []Value
	StackTop       int // Index of the next unused stack slot.
	TraceExecution bool
	Contracts      bool // Used only when compiling source.
	sourcePath     string
	excerpts       bool
	reported       bool
	hadViolation   bool // A saved exception can outlive the failing REPL submission.
	strings        Table
	globals        globalTable
	constants      map[string]Value // Global constants; the compiler inlines them, so no instruction reads them.
	families       map[string][]int // Rescue filters available to later REPL compilations.
	handlers       []errorHandler
	frames         []callFrame
	compiling      *Chunk
	stringBytes    uint64 // Estimated managed object and payload bytes, not Go heap usage.
	nextGC         uint64
	stressGC       bool
	lintDelegates  bool
	// For -test: run only top-level fun, class, exception and const declarations.
	declarationsOnly bool
	dispatchDepth    int
	failureKind      string // Set by the failing operation, never inferred from its message.
	// Internal opt-in experiment. Set before the VM's first allocation;
	// nil retains the synchronous collector and its allocation layout.
	concurrent *concurrentCollector
}

type errorHandler struct {
	clauses  []rescueClause
	stackTop int
	frames   int
	managed  bool
	rescuing bool // The hidden original exception lives at stackTop.
	resuming bool // release is running with the original failure saved at stackTop.
}

// VM.Chunk and VM.IP cache the active frame's instruction stream. A caller's
// IP is saved here before entering a callee. Indices survive stack growth.
type callFrame struct {
	function          *ObjFunction // nil for the script/legacy chunk frame.
	chunk             *Chunk
	ip                int
	base              int
	handlerBase       int
	constantsInterned bool
}

type globalBinding struct {
	referenced bool // Successful compilation, unlike interning during a failed submission.
	exception  bool
	name       string
	value      Value
	defined    bool
	// The compiler's type for the name. A fixed type is also checked on
	// every store, so code compiled earlier cannot change it.
	static staticType
}

type globalTable struct {
	ids      map[string]int
	bindings []globalBinding
}

// Only these two built-ins are also available in contract expressions.
func queryBinding(name string) globalBinding {
	binding := globalBinding{name: name, defined: true}
	switch name {
	case "has":
		binding.value = Value{kind: nativeKind, native: hasNative}
		binding.static = nativeType(name, 2, staticType{kind: typeBool})
	case "len":
		binding.value = Value{kind: nativeKind, native: lenNative}
		binding.static = nativeType(name, 1, staticType{kind: typeNum})
	}
	return binding
}

func (g *globalTable) intern(name string) (int, bool) {
	if id, ok := g.ids[name]; ok {
		return id, true
	}
	id := len(g.bindings)
	if id > maxLongOperand {
		return 0, false
	}
	if g.ids == nil {
		g.ids = make(map[string]int)
	}
	name = strings.Clone(name)
	g.ids[name] = id
	g.bindings = append(g.bindings, initialBinding(name))
	return id, true
}

func initialBinding(name string) globalBinding {
	binding := globalBinding{name: name}
	// Bind field helpers lazily so existing global IDs stay unchanged. Like
	// ordinary globals, these names can be redeclared or shadowed by locals.
	switch name {
	case "hasField":
		binding.value = Value{kind: nativeKind, native: hasFieldNative}
		binding.defined = true
		binding.static = nativeType(name, 2, staticType{kind: typeBool})
	case "delete":
		binding.value = Value{kind: nativeKind, native: deleteNative}
		binding.defined = true
		binding.static = nativeType(name, 2, staticType{})
	case "clock":
		binding.value = Value{kind: nativeKind, native: clockNative}
		binding.defined = true
		binding.static = nativeType(name, 0, staticType{kind: typeNum})
	case "HashMap":
		binding.value = Value{kind: nativeKind, native: hashMapNative}
		binding.defined = true
		binding.static = nativeType(name, 0, staticType{kind: typeMap})
	case "has", "len":
		binding = queryBinding(name)
	case "push", "pop", "insert", "remove":
		native := map[string]nativeFunction{"push": pushNative, "pop": popNative, "insert": insertNative, "remove": removeNative}[name]
		binding.value = Value{kind: nativeKind, native: native}
		binding.defined = true
		binding.static = listNativeTypes[native]
	default:
		if builtinExceptions[name] {
			binding.defined, binding.exception = true, true
			binding.value = ClassValue(StringValue(name).object)
			binding.value.class.exception, binding.value.class.shortException = true, true
			binding.static = staticType{kind: typeClass, name: name}
		}
	}
	return binding
}

// Interpret compiles and executes a script or a standalone expression.
func (vm *VM) Interpret(source string) InterpretResult {
	return vm.interpretSource(source, nil)
}

func (vm *VM) interpretSource(source string, lint *globalLint) InterpretResult {
	vm.lintDelegates = lint != nil
	// The previous execution is no longer active, including after an error.
	vm.Chunk = nil
	vm.truncateStack(0)
	vm.handlers = vm.handlers[:0]
	var chunk Chunk
	if !compile(source, &chunk, vm, lint) {
		return InterpretCompileError
	}
	if lint != nil {
		lint.warn(os.Stderr, &vm.globals)
	}
	result := vm.interpretChunk(&chunk, true)
	if result != InterpretOK {
		// Execution may have stopped before defining a family's exception classes.
		for name, members := range vm.families {
			for _, id := range members {
				if !vm.globals.bindings[id].exception {
					delete(vm.families, name)
					break
				}
			}
		}
	}
	return result
}

// InterpretChunk executes a non-nil chunk, starting at its first byte.
// Each call starts with an empty stack. OpHalt ends a script quietly, and
// OpReturn prints and pops the result of a standalone expression before stopping.
// Global operands refer to the VM that compiled the chunk. Invalid bytecode,
// stack underflow, or a missing terminator produce InterpretRuntimeError.
func (vm *VM) InterpretChunk(chunk *Chunk) InterpretResult {
	return vm.interpretChunk(chunk, false)
}

func (vm *VM) interpretChunk(chunk *Chunk, constantsInterned bool) InterpretResult {
	vm.reported = false
	vm.Chunk = chunk
	vm.IP = 0
	vm.truncateStack(0)
	vm.handlers = vm.handlers[:0]
	vm.frames = append(vm.frames[:0], callFrame{chunk: chunk, constantsInterned: constantsInterned})
	defer func() {
		clear(vm.frames)
		vm.frames = vm.frames[:0]
	}()
	return vm.run()
}

func (vm *VM) truncateStack(top int) {
	clear(vm.Stack[top:])
	vm.Stack = vm.Stack[:top]
	vm.StackTop = top
}

func (vm *VM) push(value Value) {
	vm.Stack = append(vm.Stack, value)
	vm.StackTop = len(vm.Stack)
}

// Callers check that the stack contains a value before popping.
func (vm *VM) pop() Value {
	vm.StackTop--
	value := vm.Stack[vm.StackTop]
	vm.Stack[vm.StackTop] = Value{}
	vm.Stack = vm.Stack[:vm.StackTop]
	return value
}

func (vm *VM) run() InterpretResult {
	// Clauses cannot call user code, so observations never nest.
	var contract string
	for vm.IP < len(vm.Chunk.Code) {
		frame := &vm.frames[len(vm.frames)-1]
		floor := frame.base
		if frame.function != nil {
			floor += frame.function.arity + 1 // Protect the callee and parameters.
		}
		available := vm.StackTop - floor
		if vm.TraceExecution {
			fmt.Print("stack:")
			for i := 0; i < vm.StackTop; i++ {
				fmt.Print(" [ ")
				PrintValue(vm.Stack[i])
				fmt.Print(" ]")
			}
			fmt.Println()
			DisassembleInstruction(vm.Chunk, vm.IP)
		}

		instruction := vm.Chunk.Code[vm.IP]
		vm.IP++
		var errorMessage string
		vm.failureKind = "TypeError"

		switch instruction {
		case OpException:
			short, ok := vm.Chunk.readOperand(vm.IP, 1)
			if !ok || short > 1 || available < 1 || vm.Stack[vm.StackTop-1].kind != classKind {
				return InterpretRuntimeError
			}
			vm.IP++
			class := vm.Stack[vm.StackTop-1].class
			if class == nil {
				return InterpretRuntimeError
			}
			class.exception, class.shortException = true, short == 1
		case OpRetry:
			limit, ok := vm.Chunk.readOperand(vm.IP, 3)
			i := len(vm.handlers) - 1
			for i >= frame.handlerBase && !vm.handlers[i].rescuing {
				i--
			}
			if !ok || i < frame.handlerBase {
				return InterpretRuntimeError
			}
			vm.IP += 3
			slot := vm.handlers[i].stackTop
			if slot <= floor || slot >= vm.StackTop || vm.Stack[slot-1].kind != numberKind {
				return InterpretRuntimeError
			}
			if limit == 0 || vm.Stack[slot-1].number < float64(limit) {
				continue
			}
			// Exhaustion exits intervening tries but still owes every release(error).
			kept := vm.handlers[:i]
			for _, h := range vm.handlers[i+1:] {
				if h.managed {
					kept = append(kept, h)
				}
			}
			vm.handlers = kept
			if !vm.propagate(vm.Stack[slot].instance) {
				return InterpretRuntimeError
			}
		case OpCommitRetry:
			if available < 1 || vm.Stack[vm.StackTop-1].kind != numberKind {
				return InterpretRuntimeError
			}
			vm.Stack[vm.StackTop-1].number++
		case OpRaise:
			if available < 1 {
				return InterpretRuntimeError
			}
			value := vm.pop()
			if value.kind != instanceKind || value.instance == nil || value.instance.failure == nil {
				errorMessage = "Can only raise an exception instance."
			} else if !vm.propagate(value.instance) {
				return InterpretRuntimeError
			}
		case OpConstant, OpConstantLong:
			operandBytes := 1
			if instruction != OpConstant {
				operandBytes = 3
			}
			index, ok := vm.Chunk.readOperand(vm.IP, operandBytes)
			if !ok || index >= len(vm.Chunk.Constants.Values) {
				return InterpretRuntimeError
			}
			vm.IP += operandBytes
			constant := vm.Chunk.Constants.Values[index]
			if !frame.constantsInterned && constant.kind == stringKind {
				constant = vm.intern(constant.object.text, false)
			}
			vm.push(constant)
		case OpClass, OpClassLong:
			width := 1
			if instruction == OpClassLong {
				width = 3
			}
			index, ok := vm.Chunk.readOperand(vm.IP, width)
			if !ok || index >= len(vm.Chunk.Constants.Values) {
				return InterpretRuntimeError
			}
			vm.IP += width
			name := vm.Chunk.Constants.Values[index]
			if name.kind != stringKind || name.object == nil {
				return InterpretRuntimeError
			}
			if !frame.constantsInterned {
				name = vm.intern(name.object.text, false)
			}
			vm.push(ClassValue(name.object))
		case OpDelegate, OpDelegateLong:
			width := 1
			if instruction == OpDelegateLong {
				width = 3
			}
			index, ok := vm.Chunk.readOperand(vm.IP, width)
			if !ok || index >= len(vm.Chunk.delegates) || available < 2 {
				return InterpretRuntimeError
			}
			vm.IP += width
			spec := vm.Chunk.delegates[index]
			target := vm.pop()
			outer := vm.Stack[vm.StackTop-1]
			if outer.kind != classKind || outer.class == nil {
				return InterpretRuntimeError
			}
			if target.kind != classKind || target.class == nil {
				errorMessage = fmt.Sprintf("Delegate type '%s' must be a class.", spec.typeName)
				break
			}
			if target.class == outer.class {
				errorMessage = outer.class.name.text + " cannot delegate to itself."
				break
			}
			for _, name := range spec.methods {
				r := target.class.resolve(name)
				if r.depth < 0 {
					errorMessage = fmt.Sprintf("%s forwards %s to %s, but %s has no method %s.", outer.class.name.text, name, spec.field, spec.typeName, name)
					break
				}
			}
			if errorMessage == "" {
				outer.class.delegates = append(outer.class.delegates, classDelegate{delegateSpec: spec, class: target.class})
			}
		case OpEndClass:
			if available < 1 || vm.Stack[vm.StackTop-1].kind != classKind {
				return InterpretRuntimeError
			}
			class := vm.Stack[vm.StackTop-1].class
			class.resolutions = make(map[string]methodResolution)
			if vm.lintDelegates && len(class.delegates) > 0 {
				for _, name := range class.methodNames() {
					if r := class.resolve(name); len(r.paths) > 1 {
						line, _ := vm.Chunk.GetLine(vm.IP - 1)
						fmt.Fprintf(os.Stderr, "[line %d] Warning: %s\n", line, class.ambiguity(name, r.paths))
					}
				}
			}
		case OpMethod, OpMethodLong, OpInvoke, OpInvokeLong, OpInvokeIndex:
			var name Value
			indexed := instruction == OpInvokeIndex
			if !indexed {
				width := 1
				if instruction == OpMethodLong || instruction == OpInvokeLong {
					width = 3
				}
				index, ok := vm.Chunk.readOperand(vm.IP, width)
				if !ok || index >= len(vm.Chunk.Constants.Values) {
					return InterpretRuntimeError
				}
				vm.IP += width
				name = vm.Chunk.Constants.Values[index]
				if name.kind != stringKind || name.object == nil {
					return InterpretRuntimeError
				}
				if !frame.constantsInterned {
					name = vm.intern(name.object.text, false)
				}
			}
			if instruction == OpMethod || instruction == OpMethodLong {
				if available < 2 {
					return InterpretRuntimeError
				}
				class, method := vm.Stack[vm.StackTop-2], vm.Stack[vm.StackTop-1]
				if class.kind != classKind || class.class == nil || method.kind != functionKind || method.function == nil {
					return InterpretRuntimeError
				}
				class.class.methods.set(name, method, name.object.hash)
				vm.pop()
				break
			}
			count, ok := vm.Chunk.readOperand(vm.IP, 1)
			operands := count + 1
			if indexed {
				operands++
			}
			if !ok || available < operands {
				return InterpretRuntimeError
			}
			vm.IP++
			slot := vm.StackTop - operands
			if indexed {
				name = vm.Stack[slot+1]
				// Remove the key, leaving the receiver followed by arguments.
				copy(vm.Stack[slot+1:], vm.Stack[slot+2:])
				vm.pop()
			}
			if indexed && vm.Stack[slot].kind == hashMapKind {
				var callee Value
				callee, errorMessage = vm.Stack[slot].hashMap.get(name)
				if errorMessage != "" && name.mapKeyError() == "" {
					vm.failureKind = "KeyError"
				}
				if errorMessage == "" {
					vm.Stack[slot] = callee
					errorMessage = vm.callValue(callee, count, slot)
				}
			} else if indexed && vm.Stack[slot].kind == listKind {
				list := vm.Stack[slot].list
				var index int
				if index, errorMessage = list.index(name, false); errorMessage == "" {
					vm.Stack[slot] = list.items[index]
					errorMessage = vm.callValue(list.items[index], count, slot)
				} else {
					vm.failureKind = "IndexError"
				}
			} else {
				errorMessage = vm.invoke(name, count, slot)
			}
		case OpCall:
			count, ok := vm.Chunk.readOperand(vm.IP, 1)
			if !ok || available < count+1 {
				return InterpretRuntimeError
			}
			vm.IP++
			slot := vm.StackTop - count - 1
			errorMessage = vm.callValue(vm.Stack[slot], count, slot)
		case OpGetProperty, OpGetPropertyLong, OpSetProperty, OpSetPropertyLong, OpGetIndex, OpSetIndex:
			set := instruction == OpSetProperty || instruction == OpSetPropertyLong || instruction == OpSetIndex
			indexed := instruction == OpGetIndex || instruction == OpSetIndex
			operands := 1
			if set {
				operands++
			}
			if indexed {
				operands++
			}
			if available < operands {
				return InterpretRuntimeError
			}
			slot := vm.StackTop - operands
			receiver := vm.Stack[slot]
			var name Value
			if indexed {
				name = vm.Stack[slot+1]
			} else {
				width := 1
				if instruction == OpGetPropertyLong || instruction == OpSetPropertyLong {
					width = 3
				}
				index, ok := vm.Chunk.readOperand(vm.IP, width)
				if !ok || index >= len(vm.Chunk.Constants.Values) {
					return InterpretRuntimeError
				}
				vm.IP += width
				name = vm.Chunk.Constants.Values[index]
				if name.kind != stringKind || name.object == nil {
					return InterpretRuntimeError
				}
				if !frame.constantsInterned {
					name = vm.intern(name.object.text, false)
				}
			}
			if indexed && receiver.kind == listKind {
				list := receiver.list
				var index int
				if index, errorMessage = list.index(name, false); errorMessage != "" {
					vm.failureKind = "IndexError"
					break
				}
				result := vm.Stack[vm.StackTop-1]
				if set {
					if !vm.matches(list.item, result) {
						errorMessage = listItemMessage(list.item, valueTypeName(result))
						break
					}
					list.items[index] = result
				} else {
					result = list.items[index]
					if result.kind == stringKind {
						result = vm.intern(result.object.text, false)
					}
				}
				vm.truncateStack(slot)
				vm.push(result)
				break
			}
			if indexed && receiver.kind == hashMapKind {
				var result Value
				if set {
					if errorMessage = name.mapKeyError(); errorMessage != "" {
						break
					}
					result = vm.Stack[vm.StackTop-1]
					if receiver.hashMap.entries.set(name, result, hashKey(name)) {
						receiver.hashMap.size++
					}
				} else {
					result, errorMessage = receiver.hashMap.get(name)
					if errorMessage != "" {
						if name.mapKeyError() == "" {
							vm.failureKind = "KeyError"
						}
						break
					}
					if result.kind == stringKind {
						result = vm.intern(result.object.text, false)
					}
				}
				vm.truncateStack(slot)
				vm.push(result)
				break
			}
			if receiver.kind != instanceKind {
				errorMessage = "Only instances have properties."
				if set {
					errorMessage = "Only instances have fields."
				}
				break
			}
			if name.kind != stringKind {
				errorMessage = "Field name must be a string."
				break
			}
			var result Value
			if set {
				result = vm.Stack[vm.StackTop-1]
				errorMessage = receiver.instance.setField(name, result)
				if errorMessage != "" {
					break
				}
			} else {
				result, errorMessage = receiver.instance.getProperty(name)
				if errorMessage != "" {
					vm.failureKind = "PropertyError"
					break
				}
				if result.kind == stringKind {
					// Caller-owned instances may contain noncanonical strings.
					// Intern before publication, keeping the receiver rooted.
					result = vm.intern(result.object.text, false)
				}
			}
			vm.truncateStack(slot)
			vm.push(result)
		case OpGetGlobal, OpSetGlobal, OpDefineGlobal:
			id, ok := vm.Chunk.readOperand(vm.IP, 3)
			if !ok || vm.Chunk.globals != &vm.globals || id >= len(vm.globals.bindings) {
				return InterpretRuntimeError
			}
			vm.IP += 3
			binding := &vm.globals.bindings[id]
			if instruction != OpDefineGlobal && !binding.defined {
				vm.failureKind = "NameError"
				errorMessage = fmt.Sprintf("Undefined variable '%s'.", binding.name)
				break
			}
			if instruction == OpGetGlobal {
				vm.push(binding.value)
			} else {
				if available == 0 {
					return InterpretRuntimeError
				}
				if binding.exception {
					errorMessage = "Cannot rebind exception '" + binding.name + "'."
					break
				}
				if instruction == OpDefineGlobal {
					binding.value = vm.pop()
					binding.exception = binding.value.kind == classKind && binding.value.class.exception && binding.name == binding.value.class.name.text
					binding.defined = true
				} else {
					value := vm.Stack[vm.StackTop-1]
					if !vm.matches(binding.static, value) {
						errorMessage = holdMessage(binding.name, binding.static, valueTypeName(value))
						break
					}
					binding.value = value
				}
			}
		case OpGetLocal, OpSetLocal, OpGetLocalLong, OpSetLocalLong:
			operandBytes := 1
			if instruction == OpGetLocalLong || instruction == OpSetLocalLong {
				operandBytes = 3
			}
			slot, ok := vm.Chunk.readOperand(vm.IP, operandBytes)
			slot += frame.base
			if !ok || slot >= vm.StackTop {
				return InterpretRuntimeError
			}
			vm.IP += operandBytes
			if instruction == OpGetLocal || instruction == OpGetLocalLong {
				vm.push(vm.Stack[slot])
			} else {
				if available == 0 {
					return InterpretRuntimeError
				}
				vm.Stack[slot] = vm.Stack[vm.StackTop-1]
			}
		case OpDup:
			if available == 0 {
				return InterpretRuntimeError
			}
			vm.push(vm.Stack[vm.StackTop-1])
		case OpEnterUse:
			if available < 1 {
				return InterpretRuntimeError
			}
			errorMessage = vm.enterUse(vm.StackTop - 1)
		case OpRegisterUse:
			if available < 2 || vm.Stack[vm.StackTop-2].kind != boundMethodKind {
				return InterpretRuntimeError
			}
			vm.handlers = append(vm.handlers, errorHandler{managed: true, stackTop: vm.StackTop - 1, frames: len(vm.frames)})
		case OpExitUse:
			last := len(vm.handlers) - 1
			if last < frame.handlerBase {
				return InterpretRuntimeError
			}
			h := vm.handlers[last]
			if !h.managed || h.resuming || h.stackTop > vm.StackTop {
				return InterpretRuntimeError
			}
			vm.handlers = vm.handlers[:last]
			errorMessage = vm.callRelease(h, Value{})
		case OpEndTry:
			if len(vm.handlers) == frame.handlerBase || vm.handlers[len(vm.handlers)-1].managed {
				return InterpretRuntimeError
			}
			vm.handlers = vm.handlers[:len(vm.handlers)-1]
		case OpTry:
			index, ok := vm.Chunk.readOperand(vm.IP, 3)
			if !ok || index >= len(vm.Chunk.rescues) {
				return InterpretRuntimeError
			}
			vm.IP += 3
			vm.handlers = append(vm.handlers, errorHandler{clauses: vm.Chunk.rescues[index], stackTop: vm.StackTop, frames: len(vm.frames)})
		case OpJump, OpJumpIfFalse, OpLoop:
			distance, ok := vm.Chunk.readOperand(vm.IP, 2)
			if !ok {
				return InterpretRuntimeError
			}
			vm.IP += 2
			if instruction == OpLoop {
				if distance < 3 || distance > vm.IP {
					return InterpretRuntimeError
				}
				vm.IP -= distance
				continue
			}
			if distance >= len(vm.Chunk.Code)-vm.IP {
				return InterpretRuntimeError
			}
			if instruction == OpJumpIfFalse {
				if available == 0 {
					return InterpretRuntimeError
				}
				if !vm.Stack[vm.StackTop-1].isFalsey() {
					continue
				}
			}
			vm.IP += distance
		case OpList:
			count, ok := vm.Chunk.readOperand(vm.IP, 1)
			index, typeOK := vm.Chunk.readOperand(vm.IP+1, 3)
			if !ok || !typeOK || index >= len(vm.Chunk.typeChecks) || available < count {
				return InterpretRuntimeError
			}
			vm.IP += 4
			list := &ObjList{items: make([]Value, count), item: vm.Chunk.typeChecks[index].typ}
			copy(list.items, vm.Stack[vm.StackTop-count:])
			for _, item := range list.items {
				if !vm.matches(list.item, item) {
					errorMessage = listItemMessage(list.item, valueTypeName(item))
					break
				}
			}
			if errorMessage != "" {
				break
			}
			vm.truncateStack(vm.StackTop - count)
			vm.push(Value{kind: listKind, list: list})
		case OpForEach:
			// The loop keeps the list, the next position and the item in three
			// adjacent locals.
			slot, ok := vm.Chunk.readOperand(vm.IP, 3)
			distance, jumpOK := vm.Chunk.readOperand(vm.IP+3, 2)
			slot += frame.base
			if !ok || !jumpOK || slot+2 >= vm.StackTop {
				return InterpretRuntimeError
			}
			vm.IP += 5
			if vm.Stack[slot].kind != listKind {
				errorMessage = "Can only loop over a list."
				break
			}
			items := vm.Stack[slot].list.items
			position := int(vm.Stack[slot+1].number)
			if position >= len(items) {
				vm.IP += distance
				break
			}
			vm.Stack[slot+1] = NumberValue(float64(position + 1))
			vm.Stack[slot+2] = items[position]
		case OpCheckType:
			index, ok := vm.Chunk.readOperand(vm.IP, 3)
			if !ok || index >= len(vm.Chunk.typeChecks) || available < 1 {
				return InterpretRuntimeError
			}
			vm.IP += 3
			check := vm.Chunk.typeChecks[index]
			if value := vm.Stack[vm.StackTop-1]; !vm.matches(check.typ, value) {
				errorMessage = holdMessage(check.name, check.typ, valueTypeName(value))
			}
		case OpContract, OpAssert:
			index, ok := vm.Chunk.readOperand(vm.IP, 3)
			if !ok || index >= len(vm.Chunk.Constants.Values) {
				return InterpretRuntimeError
			}
			vm.IP += 3
			message := vm.Chunk.Constants.Values[index]
			if message.kind != stringKind || message.object == nil {
				return InterpretRuntimeError
			}
			if instruction == OpContract {
				contract = message.object.text
				continue
			}
			if available < 1 {
				return InterpretRuntimeError
			}
			if vm.pop().isFalsey() {
				vm.failureKind = "AssertionError"
				errorMessage = message.object.text
			}
		case OpEndCapture:
			contract = ""
		case OpCheckContract:
			if available < 1 || contract == "" {
				return InterpretRuntimeError
			}
			condition := vm.pop()
			if condition.kind != boolKind {
				errorMessage = "Contract condition must be a bool."
			} else if !condition.boolean {
				errorMessage = "Condition was false."
			} else {
				contract = ""
			}
		case OpNil, OpTrue, OpFalse:
			if instruction == OpNil {
				vm.push(Value{})
			} else {
				vm.push(BoolValue(instruction == OpTrue))
			}
		case OpNegate, OpNot:
			if available < 1 {
				return InterpretRuntimeError
			}
			result, message := unaryOperation(instruction, vm.pop())
			if message != "" {
				errorMessage = message
				break
			}
			vm.push(result)
		case OpEqual, OpNotEqual, OpAdd, OpSubtract, OpMultiply, OpDivide, OpLess, OpGreater, OpLessEqual, OpGreaterEqual:
			if available < 2 {
				return InterpretRuntimeError
			}
			// Keep both operands rooted while concatenation can collect.
			right := vm.Stack[vm.StackTop-1]
			left := vm.Stack[vm.StackTop-2]
			if instruction == OpAdd && left.kind == stringKind && right.kind == stringKind {
				result := vm.intern(left.object.text+right.object.text, false)
				vm.pop()
				vm.pop()
				vm.push(result)
				continue
			}
			vm.pop()
			vm.pop()
			result, message := binaryOperation(instruction, left, right)
			if message != "" {
				errorMessage = message
				break
			}
			vm.push(result)
		case OpCheckReturn, OpReturn:
			if available < 1 {
				return InterpretRuntimeError
			}
			if frame.function != nil {
				if frame.function.initializer {
					errorMessage = vm.Stack[frame.base].instance.checkInitialized()
					if errorMessage != "" {
						break
					}
				}
				if result := vm.Stack[vm.StackTop-1]; !vm.matches(frame.function.result, result) {
					errorMessage = returnMessage(frame.function.name.text, frame.function.result, valueTypeName(result))
					break
				}
				if instruction == OpCheckReturn {
					continue
				}
			} else {
				if instruction != OpReturn || len(vm.handlers) != 0 {
					return InterpretRuntimeError
				}
				PrintValue(vm.pop())
				fmt.Println()
				return InterpretOK
			}
			fallthrough
		case OpFinishReturn:
			if frame.function == nil || available < 1 {
				return InterpretRuntimeError
			}
			value := vm.pop()
			vm.handlers = vm.handlers[:frame.handlerBase]
			vm.truncateStack(frame.base)
			vm.frames[len(vm.frames)-1] = callFrame{}
			vm.frames = vm.frames[:len(vm.frames)-1]
			caller := vm.frames[len(vm.frames)-1]
			vm.Chunk, vm.IP = caller.chunk, caller.ip
			if last := len(vm.handlers) - 1; last >= 0 && vm.handlers[last].resuming && vm.handlers[last].frames == len(vm.frames) {
				vm.handlers = vm.handlers[:last]
				if !vm.propagate(vm.pop().instance) {
					return InterpretRuntimeError
				}
				continue
			}
			vm.push(value)
			continue
		case OpPrint, OpPop:
			if available < 1 {
				return InterpretRuntimeError
			}
			value := vm.pop()
			if instruction != OpPop {
				PrintValue(value)
				fmt.Println()
			}
		case OpHalt:
			if frame.function != nil || len(vm.handlers) != 0 {
				return InterpretRuntimeError
			}
			return InterpretOK
		default:
			return InterpretRuntimeError
		}
		if errorMessage != "" {
			if contract != "" {
				vm.hadViolation = true
				info := &exceptionInfo{fatal: true, message: "Contract violation: " + contract + ". " + errorMessage}
				contract = ""
				if !vm.propagate(&ObjInstance{class: ClassValue(StringValue("ContractViolation").object).class, failure: info}) {
					return InterpretRuntimeError
				}
				continue
			}
			id, ok := vm.globals.intern(vm.failureKind)
			if !ok || !vm.propagate(&ObjInstance{class: vm.globals.bindings[id].value.class, failure: &exceptionInfo{message: errorMessage}}) {
				return InterpretRuntimeError
			}
		}
	}
	return InterpretRuntimeError
}

// unaryOperation and binaryOperation are shared by the VM and constant
// folding, so a constant gets the same value or error it would at runtime.
// The caller handles string concatenation, which allocates.
func unaryOperation(instruction byte, operand Value) (Value, string) {
	if instruction == OpNot {
		return BoolValue(operand.isFalsey()), ""
	}
	if operand.kind != numberKind {
		return Value{}, "Operand must be a number."
	}
	return NumberValue(-operand.number), ""
}

func binaryOperation(instruction byte, left, right Value) (Value, string) {
	switch instruction {
	case OpEqual:
		return BoolValue(valuesEqual(left, right, nil)), ""
	case OpNotEqual:
		return BoolValue(!valuesEqual(left, right, nil)), ""
	}
	if left.kind != numberKind || right.kind != numberKind {
		if instruction == OpAdd {
			return Value{}, "Operands must be two numbers or two strings."
		}
		return Value{}, "Operands must be numbers."
	}
	a, b := left.number, right.number
	switch instruction {
	case OpAdd:
		return NumberValue(a + b), ""
	case OpSubtract:
		return NumberValue(a - b), ""
	case OpMultiply:
		return NumberValue(a * b), ""
	case OpDivide:
		return NumberValue(a / b), ""
	case OpLess:
		return BoolValue(a < b), ""
	case OpGreater:
		return BoolValue(a > b), ""
	case OpLessEqual:
		return BoolValue(a <= b), ""
	default:
		return BoolValue(a >= b), ""
	}
}

// All calls share frame/arity checks. Methods differ only in slot zero: it
// contains the receiver instead of the function being called.
func (vm *VM) callFunction(function *ObjFunction, count, slot int) string {
	if function == nil || function.arity < 0 || function.arity > 255 {
		return "Invalid function."
	}
	if count != function.arity {
		return fmt.Sprintf("Expected %d arguments but got %d.", function.arity, count)
	}
	for i, param := range function.params {
		if argument := vm.Stack[slot+1+i]; !vm.matches(param.typ, argument) {
			name := function.name.text
			if function.initializer {
				name = vm.Stack[slot].instance.class.name.text
			}
			return argumentMessage(name, param, valueTypeName(argument))
		}
	}
	if len(vm.frames) == maxCallFrames {
		vm.failureKind = "StackOverflowError"
		return "Stack overflow."
	}
	vm.frames[len(vm.frames)-1].ip = vm.IP
	vm.frames = append(vm.frames, callFrame{
		function: function, chunk: &function.chunk, base: slot,
		handlerBase: len(vm.handlers), constantsInterned: function.chunk.globals == &vm.globals,
	})
	vm.Chunk, vm.IP = &function.chunk, 0
	return ""
}

func (vm *VM) callValue(callee Value, count, slot int) string {
	// A field may hold a saved forwarder back to itself. Bound this dispatch
	// recursion too; it can occur without entering a bytecode call frame.
	if vm.dispatchDepth >= maxCallFrames {
		vm.failureKind = "StackOverflowError"
		return "Stack overflow."
	}
	vm.dispatchDepth++
	defer func() { vm.dispatchDepth-- }()
	var result Value
	switch callee.kind {
	case functionKind:
		return vm.callFunction(callee.function, count, slot)
	case boundMethodKind:
		if callee.boundMethod == nil || callee.boundMethod.receiver == nil {
			return "Invalid bound method."
		}
		vm.Stack[slot] = Value{kind: instanceKind, instance: callee.boundMethod.receiver}
		if callee.boundMethod.forwardName != "" {
			return vm.invoke(StringValue(callee.boundMethod.forwardName), count, slot)
		}
		return vm.callFunction(callee.boundMethod.method, count, slot)
	case classKind:
		if callee.class == nil {
			return "Invalid class."
		}
		result = Value{kind: instanceKind, instance: &ObjInstance{class: callee.class}}
		vm.Stack[slot] = result
		if callee.class.exception {
			info := &exceptionInfo{message: callee.class.name.text}
			result.instance.failure = info
			if callee.class.shortException {
				if count < 1 || count > 2 || vm.Stack[slot+1].kind != stringKind {
					return "Expected an exception message and optional cause."
				}
				info.message = vm.Stack[slot+1].object.text
				if count == 2 {
					cause := vm.Stack[slot+2]
					if cause.kind != instanceKind || cause.instance.failure == nil {
						return "Cause must be an exception."
					}
					info.cause = cause.instance
					cause.instance.failure.usedAsCause = true
				}
				break
			}
		}
		// Table keys compare string contents, so this lookup needs neither a
		// VM allocation nor a permanently rooted canonical "init" string.
		if initializer, ok := callee.class.methods.Get(StringValue("init")); ok {
			if initializer.kind != functionKind {
				return "Invalid initializer."
			}
			return vm.callFunction(initializer.function, count, slot)
		}
		if count != 0 {
			return fmt.Sprintf("Expected 0 arguments but got %d.", count)
		}
		if message := result.instance.checkInitialized(); message != "" {
			return message
		}
	case nativeKind:
		if callee.native == hashMapNative || callee.native == lenNative {
			expected := 0
			if callee.native == lenNative {
				expected = 1
			}
			if count != expected {
				return fmt.Sprintf("Expected %d arguments but got %d.", expected, count)
			}
			if callee.native == hashMapNative {
				result = Value{kind: hashMapKind, hashMap: &ObjHashMap{}}
			} else {
				value := vm.Stack[slot+1]
				switch value.kind {
				case hashMapKind:
					result = NumberValue(float64(value.hashMap.size))
				case listKind:
					result = NumberValue(float64(len(value.list.items)))
				default:
					return "Argument to len must be a list or a HashMap."
				}
			}
			break
		}
		if callee.native == clockNative {
			if count != 0 {
				return fmt.Sprintf("Expected 0 arguments but got %d.", count)
			}
			result = NumberValue(time.Since(clockStart).Seconds())
			break
		}
		switch callee.native {
		case pushNative, popNative, insertNative, removeNative:
			var message string
			if result, message = vm.callListNative(callee.native, count, slot); message != "" {
				return message
			}
			vm.truncateStack(slot)
			vm.push(result)
			return ""
		}
		if callee.native != hasFieldNative && callee.native != deleteNative && callee.native != hasNative {
			return "Invalid native function."
		}
		if count != 2 {
			return fmt.Sprintf("Expected 2 arguments but got %d.", count)
		}
		receiver, name := vm.Stack[slot+1], vm.Stack[slot+2]
		if callee.native == hasNative || (callee.native == deleteNative && receiver.kind == hashMapKind) {
			if receiver.kind != hashMapKind {
				return "First argument to has must be a HashMap."
			}
			if message := name.mapKeyError(); message != "" {
				return message
			}
			found := false
			if callee.native == hasNative {
				_, found = receiver.hashMap.entries.Get(name)
			} else {
				found = receiver.hashMap.entries.Delete(name)
				if found {
					receiver.hashMap.size--
				}
			}
			result = BoolValue(found)
			break
		}
		if receiver.kind != instanceKind {
			if callee.native == deleteNative {
				return "First argument to delete must be an instance or HashMap."
			}
			return "First argument must be an instance."
		}
		if name.kind != stringKind {
			return "Field name must be a string."
		}
		found := false
		if receiver.instance.failure != nil && diagnosticField(name.object.text) {
			if callee.native == deleteNative {
				return "Exception properties are read-only."
			}
			found = true
		} else if callee.native == hasFieldNative {
			_, found = receiver.instance.fields.Get(name)
		} else {
			if receiver.instance.class.delegateField(name.object.text) != nil {
				return fmt.Sprintf("Cannot delete delegate field '%s'.", name.object.text)
			}
			found = receiver.instance.fields.Delete(name)
		}
		result = BoolValue(found)
	default:
		return "Can only call functions and classes."
	}
	vm.truncateStack(slot)
	vm.push(result)
	return ""
}

// callListNative runs push, pop, insert or remove on the list argument.
func (vm *VM) callListNative(native nativeFunction, count, slot int) (Value, string) {
	name := [...]string{pushNative: "push", popNative: "pop", insertNative: "insert", removeNative: "remove"}[native]
	arity := [...]int{pushNative: 2, popNative: 1, insertNative: 3, removeNative: 2}[native]
	if count != arity {
		return Value{}, fmt.Sprintf("Expected %d arguments but got %d.", arity, count)
	}
	if vm.Stack[slot+1].kind != listKind {
		return Value{}, "First argument to " + name + " must be a list."
	}
	list := vm.Stack[slot+1].list
	switch native {
	case pushNative:
		value := vm.Stack[slot+2]
		if !vm.matches(list.item, value) {
			return Value{}, listItemMessage(list.item, valueTypeName(value))
		}
		list.items = append(list.items, value)
	case popNative:
		if len(list.items) == 0 {
			vm.failureKind = "IndexError"
			return Value{}, "Cannot pop from an empty list."
		}
		last := list.items[len(list.items)-1]
		list.items[len(list.items)-1] = Value{}
		list.items = list.items[:len(list.items)-1]
		return last, ""
	case insertNative:
		index, message := list.index(vm.Stack[slot+2], true)
		if message != "" {
			vm.failureKind = "IndexError"
			return Value{}, message
		}
		value := vm.Stack[slot+3]
		if !vm.matches(list.item, value) {
			return Value{}, listItemMessage(list.item, valueTypeName(value))
		}
		list.items = append(list.items, Value{})
		copy(list.items[index+1:], list.items[index:])
		list.items[index] = value
	case removeNative:
		index, message := list.index(vm.Stack[slot+2], false)
		if message != "" {
			vm.failureKind = "IndexError"
			return Value{}, message
		}
		removed := list.items[index]
		copy(list.items[index:], list.items[index+1:])
		list.items[len(list.items)-1] = Value{}
		list.items = list.items[:len(list.items)-1]
		return removed, ""
	}
	return Value{}, ""
}

func (vm *VM) invoke(name Value, count, slot int) string {
	receiver := vm.Stack[slot]
	if receiver.kind != instanceKind {
		return "Only instances have methods."
	}
	if name.kind != stringKind {
		return "Field name must be a string."
	}
	for {
		// Fields shadow methods, including nil and other noncallable fields.
		if field, found := receiver.instance.fields.Get(name); found {
			vm.Stack[slot] = field
			return vm.callValue(field, count, slot)
		}
		if method, found := receiver.instance.class.methods.Get(name); found {
			if method.kind != functionKind {
				return "Invalid method."
			}
			return vm.callFunction(method.function, count, slot)
		}
		part, message := receiver.instance.forwardingTarget(name)
		if message != "" {
			vm.failureKind = "PropertyError"
			return message
		}
		receiver = Value{kind: instanceKind, instance: part}
		vm.Stack[slot] = receiver
	}
}
