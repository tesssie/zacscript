package main

import (
	"math"
	"unsafe"
)

const initialGCThreshold = 1024 * 1024

// intern is the only VM-owned string allocation point. Table growth and
// constant-array growth use Go's allocator and cannot invoke this collector.
func (vm *VM) intern(text string, borrowed bool) Value {
	if vm.concurrent != nil {
		return vm.internConcurrent(text, borrowed)
	}
	key := ObjString{text: text, hash: hashString(text)}
	if entry := vm.strings.lookup(internedStringValue(&key), key.hash); entry != nil {
		return entry.key
	}
	size := uint64(len(text)) + uint64(unsafe.Sizeof(ObjString{}))
	if vm.nextGC == 0 {
		vm.nextGC = initialGCThreshold
	}
	// Subtract instead of adding to avoid overflow in the threshold check.
	if vm.stressGC || vm.stringBytes >= vm.nextGC || size > vm.nextGC-vm.stringBytes {
		vm.collectGarbage()
	}
	value := vm.strings.intern(text, borrowed)
	vm.stringBytes += size
	return value
}

// markValue marks the VM's canonical string, not a possibly foreign object in
// a caller-owned chunk. Strings have no outgoing language-object references.
func (vm *VM) markValue(value Value) {
	if value.kind == stringKind {
		if entry := vm.strings.lookup(value, value.object.hash); entry != nil {
			entry.key.object.marked = true
		}
	}
}

// visitRoots traverses the reachable object graph only on the VM thread,
// including while compiling. The concurrent worker receives string pointers,
// never mutable instances or their field tables. Its snapshot cost therefore
// includes this traversal. Go reclaims functions, chunks, classes and instances.
func (vm *VM) visitRoots(visit func(Value)) {
	var pending []Value
	var seenInstances map[*ObjInstance]bool
	var seenFunctions map[*ObjFunction]bool
	var seenClasses map[*ObjClass]bool
	var seenMaps map[*ObjHashMap]bool
	var seenLists map[*ObjList]bool
	visitRoot := func(value Value) {
		visit(value)
		switch value.kind {
		case listKind:
			if seenLists == nil {
				seenLists = make(map[*ObjList]bool)
			}
			if value.list != nil && !seenLists[value.list] {
				seenLists[value.list] = true
				pending = append(pending, value)
			}
		case hashMapKind:
			if seenMaps == nil {
				seenMaps = make(map[*ObjHashMap]bool)
			}
			if value.hashMap != nil && !seenMaps[value.hashMap] {
				seenMaps[value.hashMap] = true
				pending = append(pending, value)
			}
		case classKind:
			if seenClasses == nil {
				seenClasses = make(map[*ObjClass]bool)
			}
			if value.class != nil && !seenClasses[value.class] {
				seenClasses[value.class] = true
				pending = append(pending, value)
			}
		case boundMethodKind:
			if value.boundMethod != nil {
				pending = append(pending, value)
			}
		case instanceKind:
			if seenInstances == nil {
				seenInstances = make(map[*ObjInstance]bool)
			}
			if !seenInstances[value.instance] {
				seenInstances[value.instance] = true
				pending = append(pending, value)
			}
		case functionKind:
			if seenFunctions == nil {
				seenFunctions = make(map[*ObjFunction]bool)
			}
			if value.function != nil && !seenFunctions[value.function] {
				seenFunctions[value.function] = true
				pending = append(pending, value)
			}
		}
	}
	for _, value := range vm.Stack {
		visitRoot(value)
	}
	for _, binding := range vm.globals.bindings {
		if binding.defined {
			visitRoot(binding.value)
		}
	}
	for _, value := range vm.constants { // Later inputs still inline these.
		visitRoot(value)
	}
	for _, chunk := range []*Chunk{vm.Chunk, vm.compiling} {
		if chunk != nil {
			for _, value := range chunk.Constants.Values {
				visitRoot(value)
			}
		}
	}
	for _, frame := range vm.frames {
		if frame.function != nil {
			visitRoot(Value{kind: functionKind, function: frame.function})
		} else {
			for _, value := range frame.chunk.Constants.Values {
				visitRoot(value)
			}
		}
	}
	// Use a worklist rather than recursion: user graphs may be deep or cyclic.
	for len(pending) > 0 {
		last := len(pending) - 1
		value := pending[last]
		pending[last] = Value{}
		pending = pending[:last]
		if value.kind == boundMethodKind {
			visitRoot(Value{kind: instanceKind, instance: value.boundMethod.receiver})
			visitRoot(Value{kind: functionKind, function: value.boundMethod.method})
			continue
		}
		if value.kind == listKind {
			for _, item := range value.list.items {
				visitRoot(item)
			}
			continue
		}
		if value.kind == functionKind {
			function := value.function
			if function.name != nil {
				visit(internedStringValue(function.name))
			}
			for _, constant := range function.chunk.Constants.Values {
				visitRoot(constant)
			}
			continue
		}
		var table *Table
		if value.kind == hashMapKind {
			table = &value.hashMap.entries
		} else if value.kind == classKind {
			visit(internedStringValue(value.class.name))
			for _, d := range value.class.delegates {
				visitRoot(Value{kind: classKind, class: d.class})
				for class := range d.checked {
					visitRoot(Value{kind: classKind, class: class})
				}
			}
			table = &value.class.methods
		} else {
			instance := value.instance
			visitRoot(Value{kind: classKind, class: instance.class})
			if info := instance.failure; info != nil {
				if info.cause != nil {
					visitRoot(Value{kind: instanceKind, instance: info.cause})
				}
				for _, failure := range info.cleanup {
					visitRoot(Value{kind: instanceKind, instance: failure})
				}
			}
			table = &instance.fields
		}
		for _, entry := range table.entries {
			if entry.state == bucketOccupied {
				visitRoot(entry.key)
				visitRoot(entry.value)
			}
		}
	}
}

func (vm *VM) collectGarbage() {
	if vm.concurrent != nil {
		vm.waitForGC()
		vm.startConcurrentGC()
		vm.waitForGC()
		return
	}
	vm.visitRoots(vm.markValue)

	// The intern table is an allocation inventory, not a root. Remove dead
	// references before letting Go reclaim their physical storage.
	live, removed := 0, false
	vm.stringBytes = 0
	for i := range vm.strings.entries {
		entry := &vm.strings.entries[i]
		if entry.state != bucketOccupied {
			continue
		}
		object := entry.key.object
		if !object.marked {
			*entry = Entry{state: bucketDeleted}
			removed = true
			continue
		}
		object.marked = false
		live++
		vm.stringBytes += uint64(len(object.text)) + uint64(unsafe.Sizeof(ObjString{}))
	}
	if live == 0 {
		vm.strings = Table{}
	} else if removed {
		capacity := 8
		for live > capacity-capacity/4 {
			capacity *= 2
		}
		vm.strings.resize(capacity)
	}
	vm.nextGC = nextGCThreshold(vm.stringBytes)
}

func nextGCThreshold(liveBytes uint64) uint64 {
	if liveBytes > math.MaxUint64/2 {
		return math.MaxUint64
	}
	return max(initialGCThreshold, liveBytes*2)
}
