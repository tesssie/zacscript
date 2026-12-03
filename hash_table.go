package main

import (
	"errors"
	"math"
	"strings"
)

type ObjString struct {
	text   string
	hash   uint32
	marked bool
}

func hashString(text string) uint32 {
	hash := uint32(2166136261)
	for i := 0; i < len(text); i++ {
		hash ^= uint32(text[i])
		hash *= 16777619
	}
	return hash
}

type bucketState uint8

const (
	bucketEmpty bucketState = iota
	bucketOccupied
	bucketDeleted
)

type Entry struct {
	key   Value
	value Value
	hash  uint32
	state bucketState
}

// Table's zero value is ready to use.
type Table struct {
	count   int // Live entries plus tombstones.
	entries []Entry
}

var errNaNKey = errors.New("NaN cannot be used as a table key")

func hashKey(key Value) uint32 {
	switch key.kind {
	case stringKind:
		return key.object.hash
	case numberKind:
		if key.number == 0 {
			return 0 // Positive and negative zero are equal.
		}
		hash := uint32(2166136261)
		word := math.Float64bits(key.number)
		for range 8 {
			hash ^= uint32(byte(word))
			word >>= 8
			hash *= 16777619
		}
		// Fold upper bits down for tables that index with the low hash bits.
		return hash ^ (hash >> 16)
	case boolKind:
		if key.boolean {
			return 2
		}
		return 1
	default:
		return 3 // nil
	}
}

func keysEqual(left, right Value) bool {
	if left.kind == stringKind && right.kind == stringKind {
		return left.object.text == right.object.text
	}
	return left == right
}

// findEntry returns a match or the first reusable slot in its probe sequence.
func findEntry(entries []Entry, key Value, hash uint32) *Entry {
	index := int(uint64(hash) % uint64(len(entries)))
	var tombstone *Entry
	for {
		entry := &entries[index]
		switch entry.state {
		case bucketEmpty:
			if tombstone != nil {
				return tombstone
			}
			return entry
		case bucketDeleted:
			if tombstone == nil {
				tombstone = entry
			}
		case bucketOccupied:
			if entry.hash == hash && keysEqual(entry.key, key) {
				return entry
			}
		}
		index = (index + 1) % len(entries)
	}
}

func (t *Table) grow() {
	t.resize(max(8, len(t.entries)*2))
}

// resize rehashes live entries and discards tombstones.
func (t *Table) resize(capacity int) {
	entries := make([]Entry, capacity)
	count := 0
	for _, entry := range t.entries {
		if entry.state == bucketOccupied {
			*findEntry(entries, entry.key, entry.hash) = entry
			count++
		}
	}
	t.entries = entries
	t.count = count
}

// Set stores a value and reports whether the key was newly inserted.
// NaN is rejected because it cannot compare equal to itself.
func (t *Table) Set(key, value Value) (bool, error) {
	if key.kind == numberKind && math.IsNaN(key.number) {
		return false, errNaNKey
	}
	return t.set(key, value, hashKey(key)), nil
}

func (t *Table) set(key, value Value, hash uint32) bool {
	// Keep at least a quarter of the buckets truly empty so probes terminate.
	if t.count+1 > len(t.entries)-len(t.entries)/4 {
		t.grow()
	}
	entry := findEntry(t.entries, key, hash)
	isNew := entry.state != bucketOccupied
	if entry.state == bucketEmpty {
		t.count++
	}
	*entry = Entry{key: key, value: value, hash: hash, state: bucketOccupied}
	return isNew
}

func (t *Table) Get(key Value) (Value, bool) {
	entry := t.lookup(key, hashKey(key))
	if entry == nil {
		return Value{}, false
	}
	return entry.value, true
}

func (t *Table) Delete(key Value) bool {
	entry := t.lookup(key, hashKey(key))
	if entry == nil {
		return false
	}
	*entry = Entry{state: bucketDeleted}
	return true
}

// AddAll copies the source's live entries, overwriting matching keys.
func (t *Table) AddAll(source *Table) {
	if t == source {
		return
	}
	for _, entry := range source.entries {
		if entry.state == bucketOccupied {
			t.set(entry.key, entry.value, entry.hash)
		}
	}
}

func (t *Table) lookup(key Value, hash uint32) *Entry {
	if t.count == 0 {
		return nil
	}
	entry := findEntry(t.entries, key, hash)
	if entry.state != bucketOccupied {
		return nil
	}
	return entry
}

// intern returns this table's canonical object for text. A borrowed string
// (such as a scanner lexeme) is cloned only when first added to the table.
func (t *Table) intern(text string, borrowed bool) Value {
	object := ObjString{text: text, hash: hashString(text)}
	key := internedStringValue(&object)
	if entry := t.lookup(key, object.hash); entry != nil {
		return entry.key
	}
	if borrowed {
		object.text = strings.Clone(text)
	}
	t.set(key, Value{}, object.hash)
	return key
}
