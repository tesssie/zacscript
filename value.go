package main

import "fmt"

type valueKind uint8

const (
	nilKind      valueKind = 0
	numberKind   valueKind = 1
	boolKind     valueKind = 2
	stringKind   valueKind = 3
	classKind    valueKind = 4
	instanceKind valueKind = 5
	nativeKind   valueKind = 6
	functionKind valueKind = 7
)

type nativeFunction uint8

const (
	hasFieldNative nativeFunction = 0
	deleteNative   nativeFunction = 1
	clockNative    nativeFunction = 2
)

// Value carries the runtime type alongside its data. The zero value is nil.
type Value struct {
	object   *ObjString
	class    *ObjClass
	instance *ObjInstance
	function *ObjFunction
	number   float64
	kind     valueKind
	boolean  bool
	native   nativeFunction
}

// Each function owns its bytecode. Go reclaims the object and chunk;
// Zacscript traces the name and constants for its string collector.
type ObjFunction struct {
	arity int
	chunk Chunk
	name  *ObjString
}

// ObjClass has only an immutable name until methods are introduced.
// Go reclaims the class itself; Zacscript traces its name during string GC.
type ObjClass struct {
	name *ObjString
}

// Go owns instances and their field-table storage, including unreachable cycles.
// Zacscript's string collector traces fields to preserve interned identities.
type ObjInstance struct {
	class  *ObjClass
	fields Table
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
	case functionKind:
		if value.function == nil || value.function.name == nil {
			fmt.Print("<script>")
		} else {
			fmt.Printf("<fn %s>", value.function.name.text)
		}
	case nativeKind:
		fmt.Print("<native fn>")
	}
}
