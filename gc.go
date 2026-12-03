package main

import (
	"math"
	"unsafe"
)

const initialGCThreshold = 1024 * 1024

// intern is the only VM-owned string allocation point. Table growth and
// constant-array growth use Go's allocator and cannot invoke this collector.
func (vm *VM) intern(text string, borrowed bool) Value {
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

func (vm *VM) collectGarbage() {
	for _, value := range vm.Stack {
		vm.markValue(value)
	}
	for _, binding := range vm.globals.bindings {
		if binding.defined {
			vm.markValue(binding.value)
		}
	}
	for _, chunk := range []*Chunk{vm.Chunk, vm.compiling} {
		if chunk != nil {
			for _, value := range chunk.Constants.Values {
				vm.markValue(value)
			}
		}
	}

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
	vm.nextGC = math.MaxUint64
	if vm.stringBytes <= math.MaxUint64/2 {
		vm.nextGC = max(initialGCThreshold, vm.stringBytes*2)
	}
}
