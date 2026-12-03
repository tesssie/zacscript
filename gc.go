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

// visitRoots runs only on the VM thread, including while compiling.
func (vm *VM) visitRoots(visit func(Value)) {
	for _, value := range vm.Stack {
		visit(value)
	}
	for _, binding := range vm.globals.bindings {
		if binding.defined {
			visit(binding.value)
		}
	}
	for _, chunk := range []*Chunk{vm.Chunk, vm.compiling} {
		if chunk != nil {
			for _, value := range chunk.Constants.Values {
				visit(value)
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
