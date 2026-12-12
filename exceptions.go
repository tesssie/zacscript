package main

import (
	"fmt"
	"io"
	"os"
)

var builtinExceptions = map[string]bool{
	"KeyError": true, "NameError": true, "IndexError": true, "PropertyError": true, "AssertionError": true, "TypeError": true, "StackOverflowError": true,
}

type exceptionInfo struct {
	message     string
	cause       *ObjInstance
	automatic   bool
	usedAsCause bool
	fatal       bool
	trace       []traceEntry
	cleanup     []*ObjInstance
}

type traceEntry struct {
	source   *sourceFile
	span     byteRange
	line     int // Original bytecode line for err.line and err.stack.
	function string
}

func (c *Chunk) traceSite(offset int) traceEntry {
	site, _ := c.lineEntry(offset)
	return traceEntry{source: c.source, span: site.span, line: site.Line}
}

func (entry traceEntry) label() string {
	if entry.function == "" {
		return "script"
	}
	return entry.function + "()"
}

func (entry sourceLocation) property(name, function string) Value {
	switch name {
	case "file":
		if entry.file != "" {
			return StringValue(entry.file)
		}
	case "line":
		if entry.line > 0 {
			return NumberValue(float64(entry.line))
		}
	case "column":
		if entry.column > 0 {
			return NumberValue(float64(entry.column))
		}
	case "function":
		if function == "" {
			return StringValue("script")
		}
		return StringValue(function)
	}
	return Value{}
}

func diagnosticField(name string) bool {
	switch name {
	case "kind", "message", "cause", "cleanupFailures", "stack", "frames", "file", "line", "column", "function":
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
	case "cleanupFailures":
		list := &ObjList{}
		for _, failure := range info.cleanup {
			list.items = append(list.items, Value{kind: instanceKind, instance: failure})
		}
		return Value{kind: listKind, list: list}
	case "stack", "frames":
		// Give callers their own list so edits cannot change a later rethrow.
		list := &ObjList{}
		for _, entry := range info.trace {
			if name == "stack" {
				list.items = append(list.items, StringValue(fmt.Sprintf("[line %d] in %s", entry.line, entry.label())))
				continue
			}
			frame := &ObjInstance{class: ClassValue(StringValue("StackFrame").object).class}
			loc := entry.source.resolve(entry.span, entry.line)
			for _, field := range []string{"file", "line", "column", "function"} {
				frame.fields.Set(StringValue(field), loc.property(field, entry.function))
			}
			list.items = append(list.items, Value{kind: instanceKind, instance: frame})
		}
		return Value{kind: listKind, list: list}
	case "file", "line", "column", "function":
		if len(info.trace) > 0 {
			entry := info.trace[0]
			loc := sourceLocation{line: entry.line}
			if name == "file" || name == "column" {
				loc = entry.source.resolve(entry.span, entry.line)
			}
			return loc.property(name, entry.function)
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
		entry := frame.chunk.traceSite(ip - 1)
		if frame.function != nil && frame.function.name != nil {
			entry.function = frame.function.name.text
		}
		trace = append(trace, entry)
	}
	return trace
}

// Explicit causes may point back into cleanup. Walk both kinds of edge once.
func (err *ObjInstance) anyFailure(match func(*ObjInstance) bool) bool {
	seen := make(map[*ObjInstance]bool)
	pending := []*ObjInstance{err}
	for len(pending) > 0 {
		last := len(pending) - 1
		e := pending[last]
		pending = pending[:last]
		if seen[e] {
			continue
		}
		if match(e) {
			return true
		}
		seen[e] = true
		if cause := e.failure.cause; cause != nil {
			pending = append(pending, cause)
		}
		pending = append(pending, e.failure.cleanup...)
	}
	return false
}

func (vm *VM) linkRescue(err *ObjInstance) {
	for i := len(vm.handlers) - 1; i >= 0; i-- {
		h := vm.handlers[i]
		// Cleanup failures already belong to the suspended error.
		if h.resuming {
			return
		}
		if !h.rescuing {
			continue
		}
		original := vm.Stack[h.stackTop].instance
		// An unraised exception can only be reachable as an explicit cause.
		if err.failure.usedAsCause && original.anyFailure(func(e *ObjInstance) bool { return e == err }) {
			return
		}
		err.failure.cause, err.failure.automatic = original, true
		return
	}
}

func (vm *VM) propagate(err *ObjInstance) bool {
	if err.failure.trace == nil {
		if err.failure.cause == nil {
			vm.linkRescue(err)
		}
		err.failure.trace = vm.captureTrace()
	}
	// A cause may have acquired a fatal cleanup since the wrapper was created.
	if vm.hadViolation && !err.failure.fatal && (err.failure.cause != nil || len(err.failure.cleanup) != 0) {
		err.failure.fatal = err.anyFailure(func(e *ObjInstance) bool { return e.failure.fatal })
	}
	for i := len(vm.handlers) - 1; i >= 0; i-- {
		h := vm.handlers[i]
		if h.resuming {
			// A second failure escaped release. Keep the original identity and trace.
			original := vm.Stack[h.stackTop].instance
			if original != err {
				original.failure.cleanup = append(original.failure.cleanup, err)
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
				secondary := &ObjInstance{class: ClassValue(StringValue(vm.failureKind).object).class, failure: &exceptionInfo{message: message, trace: vm.captureTrace()}}
				err.failure.cleanup = append(err.failure.cleanup, secondary)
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
			vm.handlers = vm.handlers[:i+1]
			vm.handlers[i] = errorHandler{rescuing: true, frames: h.frames, stackTop: h.stackTop}
			clear(vm.frames[h.frames:])
			vm.frames = vm.frames[:h.frames]
			vm.truncateStack(h.stackTop)
			vm.push(Value{kind: instanceKind, instance: err})
			vm.Chunk = vm.frames[h.frames-1].chunk
			vm.IP = clause.target
			return true
		}
	}
	err.report(os.Stderr, vm.excerpts)
	vm.reported = true
	return false
}

func (err *ObjInstance) report(w io.Writer, excerpts bool) {
	seen := make(map[*ObjInstance]bool)
	var write func(*ObjInstance, []traceEntry, int)
	write = func(e *ObjInstance, parent []traceEntry, depth int) {
		if seen[e] {
			fmt.Fprintf(w, "%s (already reported)\n", e.class.name.text)
			return
		}
		seen[e] = true
		info := e.failure
		fmt.Fprintf(w, "%s: %s\n", e.class.name.text, info.message)
		trace := info.trace
		if len(trace) > 0 {
			e := trace[0]
			e.source.resolve(e.span, e.line).writeLocation(w, excerpts)
		}
		shared := 0
		for shared < len(trace) && shared < len(parent) && trace[len(trace)-1-shared] == parent[len(parent)-1-shared] {
			shared++
		}
		if len(trace) > 1 || shared > 0 {
			fmt.Fprintln(w, "Stack trace:")
			for _, entry := range trace[:len(trace)-shared] {
				loc := entry.source.resolve(entry.span, entry.line)
				switch {
				case loc.file != "":
					fmt.Fprintf(w, "  %s  %s:%d:%d\n", entry.label(), loc.file, loc.line, loc.column)
				case entry.line > 0:
					fmt.Fprintf(w, "  %s  [line %d]\n", entry.label(), entry.line)
				default:
					fmt.Fprintf(w, "  %s\n", entry.label())
				}
			}
			if shared > 0 {
				fmt.Fprintf(w, "  ... %d shared frame(s)\n", shared)
			}
		}
		if depth >= 16 {
			n := len(info.cleanup)
			if info.cause != nil {
				n++
			}
			if n > 0 {
				fmt.Fprintf(w, "... %d related failure(s) omitted\n", n)
			}
			return
		}
		if info.cause != nil {
			if info.automatic {
				fmt.Fprintln(w, "While handling:")
			} else {
				fmt.Fprintln(w, "Caused by:")
			}
			write(info.cause, trace, depth+1)
		}
		for _, secondary := range info.cleanup {
			fmt.Fprintln(w, "Cleanup also failed:")
			write(secondary, trace, depth+1)
		}
	}
	write(err, nil, 0)
}
