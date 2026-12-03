package main

import "strings"

type ObjString struct {
	text string
	hash uint32
}

func hashString(text string) uint32 {
	hash := uint32(2166136261)
	for i := 0; i < len(text); i++ {
		hash ^= uint32(text[i])
		hash *= 16777619
	}
	return hash
}

type Entry struct {
	key       *ObjString
	value     Value
	tombstone bool
}

// Table's zero value is ready to use. Keys must be non-nil.
type Table struct {
	count   int // Live entries plus tombstones.
	entries []Entry
}

// findEntry returns a match or the first reusable slot in its probe sequence.
func findEntry(entries []Entry, key ObjString) *Entry {
	index := int(uint64(key.hash) % uint64(len(entries)))
	var tombstone *Entry
	for {
		entry := &entries[index]
		if entry.key == nil {
			if !entry.tombstone {
				if tombstone != nil {
					return tombstone
				}
				return entry
			}
			if tombstone == nil {
				tombstone = entry
			}
		} else if entry.key.hash == key.hash && entry.key.text == key.text {
			return entry
		}
		index = (index + 1) % len(entries)
	}
}

func (t *Table) grow() {
	entries := make([]Entry, max(8, len(t.entries)*2))
	count := 0
	for _, entry := range t.entries {
		if entry.key != nil {
			*findEntry(entries, *entry.key) = entry
			count++
		}
	}
	t.entries = entries
	t.count = count
}

// Set stores a value and reports whether the key was newly inserted.
func (t *Table) Set(key *ObjString, value Value) bool {
	// Keep at least a quarter of the buckets truly empty so probes terminate.
	if t.count+1 > len(t.entries)-len(t.entries)/4 {
		t.grow()
	}
	entry := findEntry(t.entries, *key)
	isNew := entry.key == nil
	if isNew && !entry.tombstone {
		t.count++
	}
	*entry = Entry{key: key, value: value}
	return isNew
}

func (t *Table) Get(key *ObjString) (Value, bool) {
	entry := t.lookup(*key)
	if entry == nil {
		return Value{}, false
	}
	return entry.value, true
}

func (t *Table) Delete(key *ObjString) bool {
	entry := t.lookup(*key)
	if entry == nil {
		return false
	}
	*entry = Entry{tombstone: true}
	return true
}

// AddAll copies the source's live entries, overwriting matching keys.
func (t *Table) AddAll(source *Table) {
	if t == source {
		return
	}
	for _, entry := range source.entries {
		if entry.key != nil {
			t.Set(entry.key, entry.value)
		}
	}
}

func (t *Table) lookup(key ObjString) *Entry {
	if t.count == 0 {
		return nil
	}
	entry := findEntry(t.entries, key)
	if entry.key == nil {
		return nil
	}
	return entry
}

// intern returns this table's canonical object for text. A borrowed string
// (such as a scanner lexeme) is cloned only when first added to the table.
func (t *Table) intern(text string, borrowed bool) Value {
	key := ObjString{text: text, hash: hashString(text)}
	if entry := t.lookup(key); entry != nil {
		return internedStringValue(entry.key)
	}
	if borrowed {
		key.text = strings.Clone(text)
	}
	t.Set(&key, Value{})
	return internedStringValue(&key)
}
