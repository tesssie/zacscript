package main

import (
	"fmt"
	"io"
)

type globalLint struct {
	warnings     []string
	declarations map[string]struct{}
	references   []Token
}

func (lint *globalLint) warn(output io.Writer, globals *globalTable) {
	for _, warning := range lint.warnings {
		fmt.Fprintln(output, warning)
	}
	known := lint.declarations
	for _, binding := range globals.bindings {
		if binding.defined {
			known[binding.name] = struct{}{}
		}
	}
	warned := make(map[string]struct{})
	for _, reference := range lint.references {
		name := reference.Lexeme
		if _, declared := known[name]; declared {
			continue
		}
		if _, alreadyWarned := warned[name]; alreadyWarned {
			continue
		}
		warned[name] = struct{}{}
		fmt.Fprintf(output, "[line %d] Warning: Undefined global '%s'.", reference.Line, name)
		if suggestion := closestGlobal(name, known); suggestion != "" {
			fmt.Fprintf(output, " Did you mean '%s'?", suggestion)
		}
		fmt.Fprintln(output)
	}
}

func closestGlobal(name string, candidates map[string]struct{}) string {
	const cutoff = 0.90
	const tolerance = 1e-9
	bestScore := 0.0
	best := ""
	for candidate := range candidates {
		score := jaroWinkler(name, candidate)
		if score < cutoff {
			continue
		}
		switch {
		case score > bestScore+tolerance:
			bestScore = score
			best = candidate
		case score >= bestScore-tolerance:
			best = ""
		}
	}
	return best
}

// ZacScript identifiers are ASCII, so positions and lengths count bytes.
func jaroWinkler(left, right string) float64 {
	if left == right {
		return 1
	}
	window := max(0, max(len(left), len(right))/2-1)
	leftMatched := make([]bool, len(left))
	rightMatched := make([]bool, len(right))
	matches := 0
	for i := 0; i < len(left); i++ {
		start := max(0, i-window)
		end := min(len(right), i+window+1)
		for j := start; j < end; j++ {
			if !rightMatched[j] && left[i] == right[j] {
				leftMatched[i] = true
				rightMatched[j] = true
				matches++
				break
			}
		}
	}
	if matches == 0 {
		return 0
	}

	outOfOrder := 0
	rightIndex := 0
	for i, matched := range leftMatched {
		if !matched {
			continue
		}
		for !rightMatched[rightIndex] {
			rightIndex++
		}
		if left[i] != right[rightIndex] {
			outOfOrder++
		}
		rightIndex++
	}
	m := float64(matches)
	jaro := (m/float64(len(left)) + m/float64(len(right)) + (m-float64(outOfOrder)/2)/m) / 3
	if jaro <= 0.7 {
		return jaro
	}
	prefix := 0
	for prefix < min(4, len(left), len(right)) && left[prefix] == right[prefix] {
		prefix++
	}
	return jaro + float64(prefix)*0.1*(1-jaro)
}
