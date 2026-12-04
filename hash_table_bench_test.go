package main

import (
	"fmt"
	"testing"
)

// This measures complete VM execution separately from the table-only tests
// below. Compilation is excluded; VM dispatch and dynamic checks are included.
func BenchmarkHashMapPrograms(b *testing.B) {
	b.Run("Zacscript", func(b *testing.B) {
		var vm VM
		var chunk Chunk
		if !compile(`
			var m = HashMap();
			for (var i = 0; i < 256; i = i + 1) m[i] = 0;
			for (var pass = 0; pass < 16; pass = pass + 1)
				for (var i = 0; i < 256; i = i + 1) m[i] = m[i] + 1;
			var checksum = len(m) + m[0] + m[255];
		`, &chunk, &vm, nil) {
			b.Fatal("could not compile map program")
		}
		for b.Loop() {
			if vm.interpretChunk(&chunk, true) != InterpretOK {
				b.Fatal("map program failed")
			}
		}
		if vm.globals.bindings[vm.globals.ids["checksum"]].value != NumberValue(288) {
			b.Fatal("incorrect map-program checksum")
		}
	})
	b.Run("Go", func(b *testing.B) {
		var checksum float64
		for b.Loop() {
			m := make(map[float64]float64)
			for i := 0; i < 256; i++ {
				m[float64(i)] = 0
			}
			for pass := 0; pass < 16; pass++ {
				for i := 0; i < 256; i++ {
					m[float64(i)] = m[float64(i)] + 1
				}
			}
			checksum = float64(len(m)) + m[0] + m[255]
		}
		if checksum != 288 {
			b.Fatal("incorrect Go-program checksum")
		}
	})
}

func BenchmarkHashTables(b *testing.B) {
	for _, size := range []int{8, 8192} {
		keys, other := benchmarkKeys(size)
		for _, workload := range []string{"hit", "miss", "build", "churn"} {
			name := fmt.Sprintf("%s/%d", workload, size)
			b.Run("Zacscript/"+name, func(b *testing.B) {
				value := NumberValue(1)
				var table Table
				if workload != "build" {
					for _, key := range keys {
						table.Set(internedStringValue(key), value)
					}
				}
				switch workload {
				case "build":
					for b.Loop() {
						var fresh Table
						for _, key := range keys {
							fresh.Set(internedStringValue(key), value)
						}
					}
				case "churn":
					for i := 0; b.Loop(); i++ {
						index := i % size
						remove, insert := keys[index], other[index]
						if i/size%2 != 0 {
							remove, insert = insert, remove
						}
						table.Delete(internedStringValue(remove))
						table.Set(internedStringValue(insert), value)
					}
				default:
					probes := keys
					if workload == "miss" {
						probes = other
					}
					for i := 0; b.Loop(); i++ {
						table.Get(internedStringValue(probes[i%size]))
					}
				}
			})
			b.Run("Go/"+name, func(b *testing.B) {
				value := NumberValue(1)
				table := make(map[string]Value)
				if workload != "build" {
					for _, key := range keys {
						table[key.text] = value
					}
				}
				switch workload {
				case "build":
					for b.Loop() {
						fresh := make(map[string]Value)
						for _, key := range keys {
							fresh[key.text] = value
						}
					}
				case "churn":
					for i := 0; b.Loop(); i++ {
						index := i % size
						remove, insert := keys[index], other[index]
						if i/size%2 != 0 {
							remove, insert = insert, remove
						}
						delete(table, remove.text)
						table[insert.text] = value
					}
				default:
					probes := keys
					if workload == "miss" {
						probes = other
					}
					for i := 0; b.Loop(); i++ {
						_ = table[probes[i%size].text]
					}
				}
			})
		}
	}

	b.Run("Zacscript/collision-miss/8192", func(b *testing.B) {
		keys, other := benchmarkKeys(8192)
		var table Table
		for _, key := range keys {
			key.hash &= 7 // Restrict the starting buckets to stress probing.
			table.Set(internedStringValue(key), NumberValue(1))
		}
		for _, key := range other {
			key.hash &= 7
		}
		for i := 0; b.Loop(); i++ {
			table.Get(internedStringValue(other[i%len(other)]))
		}
	})
}

func benchmarkKeys(size int) (present, other []*ObjString) {
	present = make([]*ObjString, size)
	other = make([]*ObjString, size)
	for i := range present {
		for prefix, keys := range [2][]*ObjString{present, other} {
			text := fmt.Sprintf("key-%d-%08d", prefix, i)
			keys[i] = &ObjString{text: text, hash: hashString(text)}
		}
	}
	return present, other
}

// BenchmarkHashTableBuildCapacity isolates the cost of growing and rehashing.
func BenchmarkHashTableBuildCapacity(b *testing.B) {
	const size = 8192
	keys, _ := benchmarkKeys(size)
	value := NumberValue(1)

	b.Run("grow", func(b *testing.B) {
		for b.Loop() {
			var table Table
			for _, key := range keys {
				table.Set(internedStringValue(key), value)
			}
		}
	})

	b.Run("reserve", func(b *testing.B) {
		buckets := 8
		for size > buckets-buckets/4 {
			buckets *= 2
		}
		for b.Loop() {
			table := Table{entries: make([]Entry, buckets)}
			for _, key := range keys {
				table.Set(internedStringValue(key), value)
			}
		}
	})
}
