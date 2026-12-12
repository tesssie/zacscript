package main

import (
	"slices"
	"strings"
	"testing"
)

func TestCompilerSourceSpans(t *testing.T) {
	const source = `fun lookup(m) {
  require len(m) > 0;
  ensure result == old(m[0]) + m[1];
  assert m[2] != m[3];
  return -m.f()[k](x) / g(
    m.a);
}`
	var script Chunk
	vm := VM{Contracts: true, sourcePath: "lookup.zac"}
	if !compile(source, &script, &vm, nil) {
		t.Fatal("compile failed")
	}
	c := &script.Constants.Values[0].function.chunk
	if c.source != script.source {
		t.Fatal("function lost its defining source")
	}
	// Check bytecode order, including old() at entry and ensure at exit.
	var got []string
	for _, entry := range c.Lines {
		switch c.Code[entry.Offset] {
		case OpCall, OpGetIndex, OpInvoke, OpInvokeIndex, OpGetProperty, OpCheckContract, OpAssert, OpDivide, OpNegate:
			loc := c.source.resolve(entry.span, entry.Line)
			got = append(got, source[loc.start:loc.end])
			if c.Code[entry.Offset] == OpCall && source[loc.start] == 'g' {
				if loc.file != "lookup.zac" || loc.line != 5 || loc.column != 25 || c.traceSite(entry.Offset+1) != c.traceSite(entry.Offset) {
					t.Fatalf("multiline call site: %+v", loc)
				}
			}
		}
	}
	want := []string{"len(m)", "require len(m) > 0", "m[0]", "m[2]", "m[3]", "assert", "m.f()", "m.f()[k](x)", "-", "m.a", "g(\n    m.a)", "/", "m[1]", "ensure result == old(m[0]) + m[1]"}
	if !slices.Equal(got, want) {
		t.Fatalf("sites = %q, want %q", got, want)
	}
}

func TestCompilerTruncatedSourceSpans(t *testing.T) {
	var script Chunk
	vm := VM{declarationsOnly: true}
	if !compile("print foo[0];\nconst n = 2+3;\nfun keep() {}", &script, &vm, nil) {
		t.Fatal("compile failed")
	}
	for _, entry := range script.Lines {
		if loc := script.source.resolve(entry.span, entry.Line); loc.line != 3 || loc.file != "<script>" {
			t.Fatalf("retained discarded site at byte %d: %+v", entry.Offset, loc)
		}
	}
}

func TestColumnsWithoutRetainingSourceText(t *testing.T) {
	var vm VM
	if vm.Interpret("// é茶\n/*🐈*/ begin { print missing; } rescue NameError(e) { assert e.column == 21 and e.frames[0].column == 21; }") != InterpretOK {
		t.Fatal("wrong column after Unicode input")
	}
	if vm.Chunk.source.text != "" {
		t.Fatal("source retained despite excerpts being disabled")
	}
}

func TestSourceExcerpt(t *testing.T) {
	const text = "\t/*茶*/ m[\"é\"];\r\n"
	f := newSourceFile("test.zac", text)
	loc := f.location(sourceSpan{strings.Index(text, "m"), strings.Index(text, ";")})
	var out strings.Builder
	loc.writeLocation(&out, true)
	if want := "  --> test.zac:1:8\n  1 |     /*茶*/ m[\"é\"];\n    |            ^^^^^^\n"; out.String() != want {
		t.Fatalf("got %q, want %q", out.String(), want)
	}
}
