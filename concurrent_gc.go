package main

import (
	"runtime"
	"sync"
	"unsafe"
)

const concurrentGCBatch = 64

// stringNode is allocated only by the opt-in collector. Keeping links outside
// ObjString leaves the default collector's object size and ownership unchanged.
type stringNode struct {
	object *ObjString
	next   *stringNode
}

// concurrentCollector.mu protects the interner, marks, inventories, counters,
// and VM.stringBytes/nextGC. The worker never reads live VM roots. A VM still
// has only one interpreting caller; opt-in must precede its first allocation.
type concurrentCollector struct {
	mu            sync.Mutex
	head, tail    *stringNode // Idle inventory, or new allocations during a cycle.
	polarity      bool
	done          chan struct{}
	objects       int
	debt, budget  uint64
	snapshotBytes uint64
	cycles, waits uint64
	// Optional deterministic worker scheduling hook, installed before use.
	// Always invoked without mu held; nil outside tests.
	phaseHook func(string)
}

func (vm *VM) internConcurrent(text string, borrowed bool) Value {
	c := vm.concurrent
	key := ObjString{text: text, hash: hashString(text)}
	size := uint64(len(text)) + uint64(unsafe.Sizeof(ObjString{}))
	allocation := size + uint64(unsafe.Sizeof(stringNode{}))
	collected := false
	for {
		c.mu.Lock()
		if entry := vm.strings.lookup(internedStringValue(&key), key.hash); entry != nil {
			// Publication barrier: protect hits even while sweep is in progress.
			entry.key.object.marked = c.polarity
			value := entry.key
			c.mu.Unlock()
			return value
		}
		if vm.nextGC == 0 {
			vm.nextGC = initialGCThreshold
		}
		if c.done != nil && (vm.stressGC || c.debt >= c.budget || allocation > c.budget-c.debt) {
			// Bound floating garbage. Never wait while holding the lock needed
			// by the worker. A single oversized object is allowed after joining.
			done := c.done
			c.waits++
			c.mu.Unlock()
			c.atPhase("wait")
			<-done
			collected = true
			continue
		}
		if c.done == nil && !collected && (vm.stressGC || vm.stringBytes >= vm.nextGC || size > vm.nextGC-vm.stringBytes) {
			c.mu.Unlock()
			vm.startConcurrentGC()
			collected = true
			continue
		}
		value := vm.strings.intern(text, borrowed)
		value.object.marked = c.polarity
		node := &stringNode{object: value.object, next: c.head}
		c.head = node
		if c.tail == nil {
			c.tail = node
		}
		c.objects++
		vm.stringBytes += size
		if c.done != nil {
			c.debt += allocation
		}
		c.mu.Unlock()
		return value
	}
}

// startConcurrentGC is a VM/compiler safe point. Only the interpreting caller
// starts cycles. Native Go references keep the copied immutable roots readable;
// marking below protects their canonical identities before any sweep begins.
func (vm *VM) startConcurrentGC() {
	var roots []*ObjString
	vm.visitRoots(func(value Value) {
		if value.kind == stringKind {
			roots = append(roots, value.object)
		}
	})
	c := vm.concurrent
	c.mu.Lock()
	c.polarity = !c.polarity
	candidates := c.head
	c.head, c.tail = nil, nil
	c.debt = 0
	c.budget = max(initialGCThreshold/4, vm.nextGC/4)
	c.snapshotBytes = uint64(cap(roots)) * uint64(unsafe.Sizeof((*ObjString)(nil)))
	done := make(chan struct{})
	c.done = done
	c.mu.Unlock()
	go vm.runConcurrentGC(roots, candidates, done)
}

// waitForGC joins a finite cycle without reading mutable roots or holding mu.
// It is also used by tests and diagnostics before inspecting private counters.
func (vm *VM) waitForGC() {
	if c := vm.concurrent; c != nil {
		c.mu.Lock()
		done := c.done
		c.mu.Unlock()
		if done != nil {
			<-done
		}
	}
}

func (c *concurrentCollector) atPhase(phase string) {
	if c.phaseHook != nil {
		c.phaseHook(phase)
	}
}

func (vm *VM) runConcurrentGC(roots []*ObjString, candidates *stringNode, done chan struct{}) {
	c := vm.concurrent
	c.atPhase("mark")
	for first := 0; first < len(roots); first += concurrentGCBatch {
		c.mu.Lock()
		for _, object := range roots[first:min(first+concurrentGCBatch, len(roots))] {
			if entry := vm.strings.lookup(internedStringValue(object), object.hash); entry != nil {
				entry.key.object.marked = c.polarity
			}
		}
		c.mu.Unlock()
		runtime.Gosched()
	}
	clear(roots)
	roots = nil
	c.mu.Lock()
	c.snapshotBytes = 0
	c.mu.Unlock()
	c.atPhase("sweep")
	var survivors, tail *stringNode
	removed := false
	for candidates != nil {
		c.mu.Lock()
		for batch := 0; batch < concurrentGCBatch && candidates != nil; batch++ {
			node := candidates
			candidates = node.next
			node.next = nil
			object := node.object
			if object.marked == c.polarity {
				if tail == nil {
					survivors = node
				} else {
					tail.next = node
				}
				tail = node
				continue
			}
			// A stable object cursor is independent of bucket rehashing. Check
			// identity as well as text before removing its canonical entry.
			if entry := vm.strings.lookup(internedStringValue(object), object.hash); entry != nil && entry.key.object == object {
				*entry = Entry{state: bucketDeleted}
				vm.stringBytes -= uint64(len(object.text)) + uint64(unsafe.Sizeof(ObjString{}))
				c.objects--
				removed = true
			}
		}
		c.mu.Unlock()
		c.atPhase("sweep-batch")
		runtime.Gosched()
	}
	c.atPhase("finish")
	c.mu.Lock()
	if tail != nil {
		tail.next = c.head
		c.head = survivors
		if c.tail == nil {
			c.tail = tail
		}
	}
	// Rehash under the same lock as lookup. This is intentionally not called
	// low-latency resizing: its contention must be included in measurements.
	if c.objects == 0 {
		vm.strings = Table{}
	} else if removed {
		capacity := 8
		for c.objects > capacity-capacity/4 {
			capacity *= 2
		}
		vm.strings.resize(capacity)
	}
	vm.nextGC = nextGCThreshold(vm.stringBytes)
	c.debt = 0
	c.cycles++
	c.done = nil
	close(done)
	c.mu.Unlock()
}
