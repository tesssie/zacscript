package main

import (
	"fmt"
	"math/bits"
	"strings"
	"testing"
)

// groupedBenchTable is an append-only experiment for the string interner.
// It retains linear placement and screens eight slots at a time with tags.
type groupedBenchEntry struct {
	key   *ObjString
	value Value
}

type groupedBenchTable struct {
	entries  []groupedBenchEntry
	controls []uint64
	count    int
}

const byteHighBits = 0x8080808080808080
const byteLowBits = 0x7f7f7f7f7f7f7f7f

// matchingBytes sets each matching byte's high bit independently.
func matchingBytes(word uint64, tag uint8) uint64 {
	x := word ^ (uint64(tag) * 0x0101010101010101)
	return ^(((x & byteLowBits) + byteLowBits) | x) & byteHighBits
}

func (t *groupedBenchTable) resize(size int) {
	old := t.entries
	t.entries = make([]groupedBenchEntry, size)
	t.controls = make([]uint64, size/8)
	for _, entry := range old {
		if entry.key != nil {
			index, _ := t.find(*entry.key)
			t.store(index, entry)
		}
	}
}

func (t *groupedBenchTable) find(key ObjString) (int, bool) {
	if len(t.entries) == 0 {
		return 0, false
	}
	index := int(uint64(key.hash) % uint64(len(t.entries)))
	group, lane := index/8, index%8
	tag := uint8(key.hash>>25) | 0x80
	for {
		word := t.controls[group]
		candidates := (matchingBytes(word, tag) | matchingBytes(word, 0)) &
			(^uint64(0) << (8 * lane))
		for candidates != 0 {
			offset := bits.TrailingZeros64(candidates) / 8
			entry := &t.entries[group*8+offset]
			if entry.key == nil {
				return group*8 + offset, false
			}
			if entry.key.hash == key.hash && entry.key.text == key.text {
				return group*8 + offset, true
			}
			candidates &= candidates - 1
		}
		group = (group + 1) % len(t.controls)
		lane = 0
	}
}

func (t *groupedBenchTable) store(index int, entry groupedBenchEntry) {
	t.entries[index] = entry
	tag := uint64(uint8(entry.key.hash>>25) | 0x80)
	t.controls[index/8] |= tag << (8 * (index % 8))
}

func (t *groupedBenchTable) add(key *ObjString, value Value) {
	size := len(t.entries)
	if t.count+1 > size-size/4 {
		t.resize(max(8, size*2))
	}
	index, found := t.find(*key)
	if !found {
		t.store(index, groupedBenchEntry{key: key, value: value})
		t.count++
	}
}

func (t *groupedBenchTable) intern(text string, borrowed bool) Value {
	key := ObjString{text: text, hash: hashString(text)}
	if index, found := t.find(key); found {
		return internedStringValue(t.entries[index].key)
	}
	if borrowed {
		key.text = strings.Clone(text)
	}
	t.add(&key, Value{})
	return internedStringValue(&key)
}

func TestGroupedTableExperiment(t *testing.T) {
	keys, missing := benchmarkKeys(8192)
	for _, clustered := range []bool{false, true} {
		var grouped groupedBenchTable
		var current Table
		for _, key := range keys {
			if clustered {
				key.hash &^= 255 // Same low bits, while retaining upper hash tags.
			}
			grouped.add(key, NumberValue(1))
			current.Set(internedStringValue(key), NumberValue(1))
		}
		for i, entry := range current.entries {
			if grouped.entries[i].key != entry.key.object || grouped.entries[i].value != entry.value {
				t.Fatalf("bucket %d differs with clustered=%v", i, clustered)
			}
		}
		for i, key := range keys {
			index, found := grouped.find(*key)
			if !found || grouped.entries[index].key != key {
				t.Fatalf("missing existing key %q", key.text)
			}
			probe := *missing[i]
			if clustered {
				probe.hash &^= 255
			}
			if _, found := grouped.find(probe); found {
				t.Fatalf("found missing key %q", probe.text)
			}
		}
	}
	var grouped groupedBenchTable
	if first, second := grouped.intern("café", true), grouped.intern("café", false); first != second {
		t.Fatal("grouped interning did not reuse the string object")
	}
}

func BenchmarkGroupedProbing(b *testing.B) {
	for _, size := range []int{8, 8192} {
		for _, workload := range []string{"hit", "miss", "clustered-miss", "intern-hit", "intern-build"} {
			keys, missing := benchmarkKeys(size)
			if workload == "clustered-miss" {
				for i := range keys {
					keys[i].hash &^= 255
					missing[i].hash &^= 255
				}
			}
			for _, grouped := range []bool{false, true} {
				name := "current"
				if grouped {
					name = "grouped"
				}
				b.Run(fmt.Sprintf("%s/%s/%d", name, workload, size), func(b *testing.B) {
					if workload == "intern-build" {
						for b.Loop() {
							var current Table
							var experiment groupedBenchTable
							for _, key := range keys {
								if grouped {
									experiment.intern(key.text, true)
								} else {
									current.intern(key.text, true)
								}
							}
						}
						return
					}

					var current Table
					var experiment groupedBenchTable
					for _, key := range keys {
						current.Set(internedStringValue(key), Value{})
						experiment.add(key, Value{})
					}
					probes := keys
					if workload == "miss" || workload == "clustered-miss" {
						probes = missing
					}
					for i := 0; b.Loop(); i++ {
						key := probes[i%size]
						switch {
						case grouped && workload == "intern-hit":
							experiment.intern(key.text, true)
						case workload == "intern-hit":
							current.intern(key.text, true)
						case grouped:
							experiment.find(*key)
						default:
							current.Get(internedStringValue(key))
						}
					}
				})
			}
		}
	}
}
