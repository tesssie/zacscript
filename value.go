package main

import "fmt"

type valueKind uint8

const (
	nilKind    valueKind = 0
	numberKind valueKind = 1
	boolKind   valueKind = 2
)

// Value carries the runtime type alongside its data. The zero value is nil.
type Value struct {
	kind    valueKind
	number  float64
	boolean bool
}

func NumberValue(number float64) Value {
	return Value{kind: numberKind, number: number}
}

func BoolValue(boolean bool) Value {
	return Value{kind: boolKind, boolean: boolean}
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
	}
}
