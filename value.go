package main

import (
	"fmt"
	"math"
)

type valueKind uint8

const (
	nilKind         valueKind = 0
	numberKind      valueKind = 1
	boolKind        valueKind = 2
	stringKind      valueKind = 3
	classKind       valueKind = 4
	instanceKind    valueKind = 5
	nativeKind      valueKind = 6
	functionKind    valueKind = 7
	boundMethodKind valueKind = 8
	hashMapKind     valueKind = 9
)

type nativeFunction uint8

const (
	hasFieldNative nativeFunction = 0
	deleteNative   nativeFunction = 1
	clockNative    nativeFunction = 2
	hashMapNative  nativeFunction = 3
	hasNative      nativeFunction = 4
	lenNative      nativeFunction = 5
)

// Value carries the runtime type alongside its data. The zero value is nil.
type Value struct {
	object      *ObjString
	class       *ObjClass
	instance    *ObjInstance
	function    *ObjFunction
	boundMethod *ObjBoundMethod
	hashMap     *ObjHashMap
	number      float64
	kind        valueKind
	boolean     bool
	native      nativeFunction
}

// Each function owns its bytecode. Go reclaims the object and chunk;
// Zacscript traces the name and constants for its string collector.
type ObjFunction struct {
	arity       int
	chunk       Chunk
	name        *ObjString
	initializer bool
	params      []typedName // Checked on entry; untyped parameters are unknown.
	result      staticType  // Checked on return.
}

// Go reclaims classes and methods; Zacscript traces their reachable strings.
type ObjClass struct {
	name        *ObjString
	methods     Table
	delegates   []classDelegate
	resolutions map[string]methodResolution
}

// Go owns instances and their field-table storage, including unreachable cycles.
// Zacscript's string collector traces fields to preserve interned identities.
type ObjInstance struct {
	class  *ObjClass
	fields Table
}

// A method value preserves its original receiver even if stored on another
// instance. It is not a closure and does not capture enclosing local variables.
type ObjBoundMethod struct {
	receiver *ObjInstance
	method   *ObjFunction
	// Forwarders retain the outer receiver and resolve its current part on call.
	forwardName string
}

// HashMaps reuse Table without treating its tombstones as live entries.
// Go owns storage; Zacscript traces keys and values for its string collector.
type ObjHashMap struct {
	entries Table
	size    int
}

func (key Value) mapKeyError() string {
	switch key.kind {
	case nilKind, boolKind, stringKind:
		return ""
	case numberKind:
		if math.IsNaN(key.number) {
			return "NaN cannot be used as a map key."
		}
		return ""
	default:
		return "Map keys must be strings, numbers, booleans, or nil."
	}
}

func (m *ObjHashMap) get(key Value) (Value, string) {
	if message := key.mapKeyError(); message != "" {
		return Value{}, message
	}
	value, found := m.entries.Get(key)
	if !found {
		return Value{}, "Undefined map key."
	}
	return value, ""
}

func NumberValue(number float64) Value {
	return Value{kind: numberKind, number: number}
}

func BoolValue(boolean bool) Value {
	return Value{kind: boolKind, boolean: boolean}
}

func StringValue(text string) Value {
	return internedStringValue(&ObjString{text: text, hash: hashString(text)})
}

func internedStringValue(object *ObjString) Value {
	return Value{kind: stringKind, object: object}
}

// ClassValue creates a distinct class, even if another class has the same name.
func ClassValue(name *ObjString) Value {
	return Value{kind: classKind, class: &ObjClass{name: name}}
}

func (v Value) isFalsey() bool {
	return v.kind == nilKind || (v.kind == boolKind && !v.boolean)
}

type ValueArray struct {
	Values []Value
}

func (a *ValueArray) Write(value Value) {
	a.Values = append(a.Values, value)
}

func PrintValue(value Value) {
	switch value.kind {
	case nilKind:
		fmt.Print("nil")
	case numberKind:
		fmt.Printf("%g", value.number)
	case boolKind:
		fmt.Print(value.boolean)
	case stringKind:
		fmt.Print(value.object.text)
	case classKind:
		fmt.Print(value.class.name.text)
	case instanceKind:
		fmt.Print(value.instance.class.name.text, " instance")
	case functionKind, boundMethodKind:
		function := value.function
		if value.kind == boundMethodKind {
			if value.boundMethod.forwardName != "" {
				fmt.Printf("<fn %s>", value.boundMethod.forwardName)
				return
			}
			function = value.boundMethod.method
		}
		if function == nil || function.name == nil {
			fmt.Print("<script>")
		} else {
			fmt.Printf("<fn %s>", function.name.text)
		}
	case nativeKind:
		fmt.Print("<native fn>")
	case hashMapKind:
		// Do not recursively print entries: maps can contain themselves.
		fmt.Print("<HashMap>")
	}
}
