package main

import (
	"fmt"
	"os"
)

// compile currently performs Chapter 16's temporary token dump, not bytecode
// generation. Its result reports whether scanning succeeded.
func compile(source string) bool {
	scanner := NewScanner(source)
	fmt.Println("== tokens (scanning only; not executed) ==")
	line := -1
	hadError := false
	for {
		token := scanner.ScanToken()
		if token.Line != line {
			fmt.Printf("%4d ", token.Line)
			line = token.Line
		} else {
			fmt.Print("   | ")
		}
		fmt.Printf("%2d '%s'\n", token.Type, token.Lexeme)
		if token.Type == TokenError {
			fmt.Fprintf(os.Stderr, "[line %d] Error: %s\n", token.Line, token.Lexeme)
			hadError = true
		}
		if token.Type == TokenEOF {
			return !hadError
		}
	}
}
