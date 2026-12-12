package main

import (
	"fmt"
	"os"
)

var builtinExceptions = map[string]bool{
	"KeyError": true, "NameError": true, "IndexError": true, "PropertyError": true, "AssertionError": true, "TypeError": true, "StackOverflowError": true,
}

type exceptionInfo struct {
	message string
	cause   *ObjInstance
	trace   []traceEntry
	fatal   bool
	cleanup []string
}

type traceEntry struct {
	line     int
	function string
}

func (entry traceEntry) String() string {
	name := entry.function
	if name == "" {
		name = "script"
	} else {
		name += "()"
	}
	return fmt.Sprintf("[line %d] in %s", entry.line, name)
}

func diagnosticField(name string) bool {
	switch name {
	case "kind", "message", "cause", "stack", "line", "function":
		return true
	}
	return false
}

func (instance *ObjInstance) diagnostic(name string) Value {
	info := instance.failure
	switch name {
	case "kind":
		return StringValue(instance.class.name.text)
	case "message":
		return StringValue(info.message)
	case "cause":
		if info.cause != nil {
			return Value{kind: instanceKind, instance: info.cause}
		}
	case "stack":
		// Give callers their own list so edits cannot change a later rethrow.
		list := &ObjList{}
		for _, entry := range info.trace {
			list.items = append(list.items, StringValue(entry.String()))
		}
		return Value{kind: listKind, list: list}
	case "line", "function":
		if len(info.trace) > 0 {
			entry := info.trace[0]
			if name == "line" {
				return NumberValue(float64(entry.line))
			}
			if entry.function == "" {
				return StringValue("script")
			}
			return StringValue(entry.function)
		}
	}
	return Value{}
}

func (vm *VM) captureTrace() []traceEntry {
	trace := make([]traceEntry, 0, len(vm.frames))
	for i := len(vm.frames) - 1; i >= 0; i-- {
		frame := vm.frames[i]
		ip := frame.ip
		if i == len(vm.frames)-1 {
			ip = vm.IP
		}
		line, _ := frame.chunk.GetLine(ip - 1)
		entry := traceEntry{line: line}
		if frame.function != nil && frame.function.name != nil {
			entry.function = frame.function.name.text
		}
		trace = append(trace, entry)
	}
	return trace
}

func (vm *VM) propagate(err *ObjInstance) bool {
	if err.failure.trace == nil {
		err.failure.trace = vm.captureTrace()
	}
	for i := len(vm.handlers) - 1; i >= 0; i-- {
		h := vm.handlers[i]
		if h.resuming {
			// A second failure escaped release. Keep the original identity and trace.
			original := vm.Stack[h.stackTop].instance
			if original != err {
				original.failure.cleanup = append(original.failure.cleanup, fmt.Sprintf("%s: %s: %s", err.failure.trace[0], err.class.name.text, err.failure.message))
				original.failure.cleanup = append(original.failure.cleanup, err.failure.cleanup...)
				original.failure.fatal = original.failure.fatal || err.failure.fatal
			}
			err = original
			continue
		}
		if h.managed {
			if h.stackTop > vm.StackTop {
				return false
			}
			// Suspend propagation while an ordinary method frame runs release.
			// Keep a separate stack root in case release reassigns its argument.
			vm.handlers = vm.handlers[:i+1]
			vm.handlers[i].resuming = true
			if len(vm.frames) > h.frames {
				clear(vm.frames[h.frames:])
				vm.frames = vm.frames[:h.frames]
				owner := vm.frames[h.frames-1]
				vm.Chunk, vm.IP = owner.chunk, owner.ip
			}
			vm.truncateStack(h.stackTop)
			reason := Value{kind: instanceKind, instance: err}
			vm.push(reason)
			if message := vm.callRelease(h, reason); message != "" {
				err.failure.cleanup = append(err.failure.cleanup, message)
				continue
			}
			return true
		}
		if err.failure.fatal {
			continue
		}
		for _, clause := range h.clauses {
			matches := len(clause.filters) == 0
			for _, id := range clause.filters {
				if id < 0 || id >= len(vm.globals.bindings) {
					return false
				}
				if vm.globals.bindings[id].value.class == err.class {
					matches = true
					break
				}
			}
			if !matches {
				continue
			}
			if h.stackTop > vm.StackTop || h.frames < 1 || h.frames > len(vm.frames) || clause.target < 0 || clause.target >= len(vm.frames[h.frames-1].chunk.Code) {
				return false
			}
			vm.handlers = vm.handlers[:i]
			clear(vm.frames[h.frames:])
			vm.frames = vm.frames[:h.frames]
			vm.truncateStack(h.stackTop)
			vm.push(Value{kind: instanceKind, instance: err})
			vm.Chunk = vm.frames[h.frames-1].chunk
			vm.IP = clause.target
			return true
		}
	}
	err.failure.report("Runtime error")
	for cause := err.failure.cause; cause != nil; cause = cause.failure.cause {
		cause.failure.report("Caused by " + cause.class.name.text)
	}
	return false
}

func (info *exceptionInfo) report(label string) {
	if len(info.trace) > 0 {
		fmt.Fprintf(os.Stderr, "[line %d] ", info.trace[0].line)
	}
	fmt.Fprintf(os.Stderr, "%s: %s\n", label, info.message)
	if len(info.trace) > 1 {
		for _, entry := range info.trace {
			fmt.Fprintln(os.Stderr, entry)
		}
	}
	for _, message := range info.cleanup {
		fmt.Fprintln(os.Stderr, "Cleanup failed:", message)
	}
}
