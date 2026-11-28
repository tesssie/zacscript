package main

import "fmt"

type Value = float64

type ValueArray struct {
	Values []Value
}

func (a *ValueArray) Write(value Value) {
	a.Values = append(a.Values, value)
}

func PrintValue(value Value) {
	fmt.Printf("%g", value)
}
