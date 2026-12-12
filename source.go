package main

import (
	"fmt"
	"io"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Half-open byte offsets in the immutable input shared by all its functions.
type sourceSpan struct{ start, end int }

// Compiled ranges use the source size limit checked at compile entry.
type byteRange struct{ start, end uint32 }

type sourceFile struct {
	path, text    string
	starts        []int
	continuations []uint32 // Extra UTF-8 bytes, absent for ASCII input.
}

func newSourceFile(path, text string) *sourceFile {
	if path == "" {
		path = "<script>"
	}
	f := &sourceFile{path: path, text: text, starts: []int{0}}
	for i, r := range text {
		if r == '\n' {
			f.starts = append(f.starts, i+1)
		} else if r >= utf8.RuneSelf {
			_, size := utf8.DecodeRuneInString(text[i:])
			for j := 1; j < size; j++ {
				f.continuations = append(f.continuations, uint32(i+j))
			}
		}
	}
	return f
}

type sourceLocation struct {
	file         string
	line, column int
	source       *sourceFile
	sourceSpan
}

func (f *sourceFile) resolve(span byteRange, fallback int) sourceLocation {
	if f == nil || span == (byteRange{}) {
		return sourceLocation{line: fallback}
	}
	return f.location(sourceSpan{int(span.start), int(span.end)})
}

func (f *sourceFile) location(span sourceSpan) sourceLocation {
	line := sort.SearchInts(f.starts, span.start+1)
	start := f.starts[line-1]
	column := 1 + span.start - start
	if len(f.continuations) > 0 {
		before, _ := slices.BinarySearch(f.continuations, uint32(start))
		through, _ := slices.BinarySearch(f.continuations, uint32(span.start))
		column -= through - before
	}
	return sourceLocation{file: f.path, line: line, column: column, source: f, sourceSpan: span}
}

func (loc sourceLocation) writeLocation(w io.Writer, excerpts bool) {
	if loc.file == "" || loc.line == 0 || loc.column == 0 {
		return
	}
	fmt.Fprintf(w, "  --> %s:%d:%d\n", loc.file, loc.line, loc.column)
	if !excerpts || loc.source == nil || loc.source.text == "" {
		return
	}
	// For a multiline operation underline only its first line.
	start := loc.source.starts[loc.line-1]
	line, _, _ := strings.Cut(loc.source.text[start:], "\n")
	line = strings.TrimSuffix(line, "\r")
	var text strings.Builder
	width, before, through := 0, 0, 0
	for i, r := range line {
		switch {
		case r == '\t':
			n := 4 - width%4
			text.WriteString("    "[:n])
			width += n
		case unicode.IsControl(r):
			text.WriteRune(utf8.RuneError)
			width++
		default:
			text.WriteRune(r)
			width += runeWidth(r)
		}
		if start+i < loc.start {
			before = width
		}
		if start+i < loc.end {
			through = width
		}
	}
	number := strconv.Itoa(loc.line)
	fmt.Fprintf(w, "  %s | %s\n  %*s | %s%s\n", number, text.String(), len(number), "",
		strings.Repeat(" ", before), strings.Repeat("^", max(1, through-before)))
}

// Approximate terminal cells, not the code point count exposed to programs.
func runeWidth(r rune) int {
	switch {
	case unicode.In(r, unicode.Mn, unicode.Me, unicode.Cf):
		return 0
	case r >= 0x1100 && r <= 0x115f, r == 0x2329, r == 0x232a,
		r >= 0x2e80 && r <= 0xa4cf && r != 0x303f, r >= 0xac00 && r <= 0xd7a3,
		r >= 0xf900 && r <= 0xfaff, r >= 0xfe10 && r <= 0xfe19,
		r >= 0xfe30 && r <= 0xfe6f, r >= 0xff01 && r <= 0xff60,
		r >= 0xffe0 && r <= 0xffe6, r >= 0x1f300 && r <= 0x1faff,
		r >= 0x20000 && r <= 0x3fffd:
		return 2
	}
	return 1
}
