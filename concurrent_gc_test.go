package main

import (
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
	"unsafe"
)

func TestConcurrentGCPublicationAndExecution(t *testing.T) {
	for _, phase := range []string{"mark", "sweep", "sweep-batch", "finish"} {
		t.Run(phase, func(t *testing.T) {
			reached, resume := make(chan struct{}), make(chan struct{})
			var once sync.Once
			c := &concurrentCollector{phaseHook: func(p string) {
				if p == phase {
					once.Do(func() { close(reached); <-resume })
				}
			}}
			vm := VM{concurrent: c}
			release := sync.OnceFunc(func() { close(resume) })
			t.Cleanup(func() { release(); vm.waitForGC() })
			snapshotOnly := vm.intern("snapshot-only", false)
			vm.push(snapshotOnly)
			for i := range 130 {
				vm.intern(fmt.Sprintf("discard-%d", i), false)
			}
			// Last allocation is the first sweep candidate, so later hooks
			// exercise lookup after deletion as well as before deletion.
			original := vm.intern("revived", false)
			vm.startConcurrentGC()
			select {
			case <-reached:
			case <-time.After(5 * time.Second):
				t.Fatal("worker did not reach scheduling hook")
			}
			vm.pop()
			if vm.Interpret(`var progress = 41 + 1;`) != InterpretOK || vm.globals.bindings[vm.globals.ids["progress"]].value != NumberValue(42) {
				t.Fatal("VM did not execute while the worker was paused")
			}
			revived := vm.intern("revived", false)
			if (phase == "mark" || phase == "sweep") != (original == revived) {
				t.Fatal("lookup did not observe the expected side of deletion")
			}
			vm.push(revived)
			born := vm.intern("born-during-cycle", false)
			vm.push(born)
			// Force a rehash while the worker retains its candidate cursor.
			for i := range 1000 {
				vm.intern(fmt.Sprintf("growth-%d", i), false)
			}
			release()
			vm.waitForGC()
			if vm.intern("revived", false) != revived || vm.intern("born-during-cycle", false) != born {
				t.Fatal("publication lost canonical identity")
			}
			if entry := vm.strings.lookup(snapshotOnly, snapshotOnly.object.hash); entry == nil || entry.key != snapshotOnly {
				t.Fatal("snapshot failed to preserve a subsequently discarded root")
			}
			vm.collectGarbage()
			if _, ok := vm.strings.Get(snapshotOnly); ok {
				t.Fatal("floating garbage survived a later cycle")
			}
			if c.objects != 2 || vm.strings.count != 2 || len(vm.strings.entries) != 8 {
				t.Fatalf("after compaction: %d objects, %d entries, %d buckets", c.objects, vm.strings.count, len(vm.strings.entries))
			}
			// Check inventory ownership and accounting independently of sweep.
			var bytes uint64
			count := 0
			for node := c.head; node != nil; node = node.next {
				count++
				if count > c.objects {
					t.Fatal("allocation inventory contains a cycle or duplicate")
				}
				bytes += uint64(len(node.object.text)) + uint64(unsafe.Sizeof(ObjString{}))
			}
			if count != c.objects || bytes != vm.stringBytes || c.snapshotBytes != 0 || c.done != nil {
				t.Fatal("cycle did not reconcile inventory, roots, accounting, or completion")
			}
		})
	}
}

func TestConcurrentGCInstanceMutation(t *testing.T) {
	for _, phase := range []string{"mark", "sweep", "sweep-batch", "finish"} {
		t.Run(phase, func(t *testing.T) {
			reached, resume := make(chan struct{}), make(chan struct{})
			var once sync.Once
			vm := VM{concurrent: &concurrentCollector{phaseHook: func(p string) {
				if p == phase {
					once.Do(func() { close(reached); <-resume })
				}
			}}}
			release := sync.OnceFunc(func() { close(resume) })
			t.Cleanup(func() { release(); vm.waitForGC() })
			if vm.Interpret(`class Node {} var head = Node(); head.self = head; head.text = "old" + "Value";`) != InterpretOK {
				t.Fatal("could not initialize graph")
			}
			// Ensure the sweep-batch hook is reached, even with a small graph.
			for i := range 130 {
				vm.intern(fmt.Sprintf("discard-%d", i), false)
			}
			vm.startConcurrentGC()
			select {
			case <-reached:
			case <-time.After(5 * time.Second):
				t.Fatal("worker did not reach scheduling hook")
			}
			if vm.Interpret(`
				head.child = Node();
				head.child.text = "new" + "Value";
				head.text = "over" + "written";
				delete(head, "text");
				head.self = head.child;
				head.child.parent = head;
				head["dynamic" + "Key"] = "field" + "Value";
				fun make() {
					fun saved() { return "new" + "Function"; }
					return saved;
				}
				head.fn = make();
				var make = nil;
				class Visitor {
					init(target) { this.target = target; }
					visit() { return this.target.dynamicKey; }
				}
				head.method = Visitor(head).visit;
				var Visitor = nil;
				if (head.method() != "fieldValue") missing;
				head.map = HashMap();
				head.map["computed" + "Key"] = "map" + "Value";
				head.map["self"] = head.map;
				head.map["parent"] = head;
				head.map["discarded" + "Key"] = "discarded" + "Value";
				delete(head.map, "discardedKey");
			`) != InterpretOK {
				t.Fatal("VM could not mutate fields while worker was paused")
			}
			canonical := make(map[string]Value)
			for _, text := range []string{"Node", "child", "text", "parent", "self", "dynamicKey", "newValue", "fieldValue", "fn", "saved", "new", "Function", "Visitor", "init", "target", "visit", "method", "map", "computedKey", "mapValue"} {
				canonical[text] = vm.intern(text, false)
			}
			release()
			vm.waitForGC()
			if vm.Interpret("") != InterpretOK {
				t.Fatal("could not release previous constants")
			}
			for range 2 {
				vm.collectGarbage()
				for text, value := range canonical {
					entry := vm.strings.lookup(value, value.object.hash)
					if entry == nil || entry.key != value {
						t.Fatalf("mutation lost canonical field string %q", text)
					}
				}
			}
			for _, text := range []string{"oldValue", "overwritten", "discardedKey", "discardedValue"} {
				if _, found := vm.strings.Get(StringValue(text)); found {
					t.Fatalf("discarded field value %q survived later collections", text)
				}
			}
			if vm.Interpret(`var head = nil; var Node = nil;`) != InterpretOK || vm.Interpret("") != InterpretOK {
				t.Fatal("could not release cyclic graph")
			}
			vm.collectGarbage()
			if vm.strings.count != 0 {
				t.Fatal("unreachable mutated graph retained strings")
			}
		})
	}
}

func TestConcurrentGCBackpressure(t *testing.T) {
	for _, oversized := range []bool{false, true} {
		t.Run(fmt.Sprintf("oversized=%v", oversized), func(t *testing.T) {
			marking, waiting, resume := make(chan struct{}), make(chan struct{}), make(chan struct{})
			var markOnce, waitOnce sync.Once
			c := &concurrentCollector{phaseHook: func(phase string) {
				switch phase {
				case "mark":
					markOnce.Do(func() { close(marking); <-resume })
				case "wait":
					waitOnce.Do(func() { close(waiting) })
				}
			}}
			vm := VM{concurrent: c}
			release := sync.OnceFunc(func() { close(resume) })
			t.Cleanup(func() { release(); vm.waitForGC() })
			vm.intern("discard", false)
			vm.startConcurrentGC()
			<-marking
			size := initialGCThreshold * 2
			if !oversized {
				// Each allocation fits the budget; together their debt exceeds it.
				size = initialGCThreshold / 8
				vm.intern(strings.Repeat("y", size), false)
			}
			result := make(chan Value, 1)
			go func() { result <- vm.intern(strings.Repeat("x", size), false) }()
			select {
			case <-waiting:
			case <-time.After(5 * time.Second):
				t.Fatal("allocation did not wait for the delayed collector")
			}
			select {
			case <-result:
				t.Fatal("allocation exceeded the active cycle's debt budget")
			default:
			}
			release()
			select {
			case value := <-result:
				if value.kind != stringKind || len(value.object.text) != size {
					t.Fatal("allocation changed value")
				}
			case <-time.After(5 * time.Second):
				t.Fatal("backpressure failed to resume after collection")
			}
			vm.collectGarbage()
			if c.objects != 0 || vm.stringBytes != 0 || c.waits == 0 {
				t.Fatal("allocations were not reclaimed after backpressure")
			}
		})
	}
}

func TestConcurrentGCAutomaticReclamation(t *testing.T) {
	vm := VM{concurrent: &concurrentCollector{}}
	defer vm.waitForGC()
	if vm.Interpret(`{ var s = ""; for (var i = 0; i < 6000; i = i + 1) s = s + "x"; }`) != InterpretOK {
		t.Fatal("allocation workload failed")
	}
	vm.waitForGC()
	if vm.concurrent.cycles == 0 || vm.stringBytes > initialGCThreshold*2 {
		t.Fatalf("automatic collection failed: %d cycles, %d retained bytes", vm.concurrent.cycles, vm.stringBytes)
	}
	if vm.Interpret("") != InterpretOK {
		t.Fatal("VM reuse failed")
	}
	vm.collectGarbage()
	if vm.concurrent.objects != 0 || len(vm.strings.entries) != 0 {
		t.Fatal("idle worker did not finish and release unreachable strings")
	}
}
