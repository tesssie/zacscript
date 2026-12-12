package main

import (
	"strings"
	"testing"
)

type expectedToken struct {
	kind   TokenType
	lexeme string
	line   int
}

func (e expectedToken) matches(t Token) bool {
	return e == (expectedToken{t.Type, t.Lexeme, t.Line})
}

func checkTokens(t *testing.T, source string, want []expectedToken) {
	t.Helper()
	scanner := NewScanner(source)
	for i, expected := range want {
		got := scanner.ScanToken()
		if !expected.matches(got) {
			t.Fatalf("token %d = %+v, want %+v", i, got, expected)
		}
		if got.Type != TokenError && source[got.start:got.end] != got.Lexeme {
			t.Fatalf("token %d has incorrect offsets: %+v", i, got)
		}
	}
	if got := scanner.ScanToken(); !want[len(want)-1].matches(got) || got.start != len(source) || got.end != len(source) {
		t.Fatalf("repeated EOF = %+v, want %+v", got, want[len(want)-1])
	}
}

func TestScannerTokens(t *testing.T) {
	for _, test := range []struct {
		name   string
		source string
		want   []expectedToken
	}{
		{"empty", "", []expectedToken{{TokenEOF, "", 1}}},
		{"brackets", "[\n]", []expectedToken{{TokenLeftBracket, "[", 1}, {TokenRightBracket, "]", 2}, {TokenEOF, "", 2}}},
		{"punctuation and lookahead", "(){},.-+;/ * ! != = == > >= < <= !x", []expectedToken{
			{TokenLeftParen, "(", 1}, {TokenRightParen, ")", 1},
			{TokenLeftBrace, "{", 1}, {TokenRightBrace, "}", 1},
			{TokenComma, ",", 1}, {TokenDot, ".", 1},
			{TokenMinus, "-", 1}, {TokenPlus, "+", 1},
			{TokenSemicolon, ";", 1}, {TokenSlash, "/", 1}, {TokenStar, "*", 1},
			{TokenBang, "!", 1}, {TokenBangEqual, "!=", 1},
			{TokenEqual, "=", 1}, {TokenEqualEqual, "==", 1},
			{TokenGreater, ">", 1}, {TokenGreaterEqual, ">=", 1},
			{TokenLess, "<", 1}, {TokenLessEqual, "<=", 1},
			{TokenBang, "!", 1}, {TokenIdentifier, "x", 1}, {TokenEOF, "", 1},
		}},
		{"whitespace and comments", " \t\r// ignore @\r\n / // final comment", []expectedToken{
			{TokenSlash, "/", 2}, {TokenEOF, "", 2},
		}},
		{"number boundaries", "0 12.34 123. .5 -5 1e2", []expectedToken{
			{TokenNumber, "0", 1}, {TokenNumber, "12.34", 1},
			{TokenNumber, "123", 1}, {TokenDot, ".", 1},
			{TokenDot, ".", 1}, {TokenNumber, "5", 1},
			{TokenMinus, "-", 1}, {TokenNumber, "5", 1},
			{TokenNumber, "1", 1}, {TokenIdentifier, "e2", 1}, {TokenEOF, "", 1},
		}},
		{"strings and line tracking", "\"bacon\" \"café\n茶\"", []expectedToken{
			{TokenString, "\"bacon\"", 1}, {TokenString, "\"café\n茶\"", 2}, {TokenEOF, "", 2},
		}},
		{"unterminated string", "\"a\nb", []expectedToken{
			{TokenError, "Unterminated string.", 2}, {TokenEOF, "", 2},
		}},
		{"errors consume input including NUL", "@\x00# name2 _", []expectedToken{
			{TokenError, "Unexpected character.", 1},
			{TokenError, "Unexpected character.", 1},
			{TokenError, "Unexpected '#'. Use // for comments.", 1},
			{TokenIdentifier, "name2", 1}, {TokenIdentifier, "_", 1}, {TokenEOF, "", 1},
		}},
		{"block comments span lines and do not nest", "a /* one\ntwo /* three */ b\n/**/c/***/d */", []expectedToken{
			{TokenIdentifier, "a", 1}, {TokenIdentifier, "b", 2},
			{TokenIdentifier, "c", 3}, {TokenIdentifier, "d", 3},
			{TokenStar, "*", 3}, {TokenSlash, "/", 3}, {TokenEOF, "", 3},
		}},
		{"block comment inside an expression", "1 +/* two */2", []expectedToken{
			{TokenNumber, "1", 1}, {TokenPlus, "+", 1}, {TokenNumber, "2", 1}, {TokenEOF, "", 1},
		}},
		{"comment markers inside strings are text", "\"/* not */ // a comment\"", []expectedToken{
			{TokenString, "\"/* not */ // a comment\"", 1}, {TokenEOF, "", 1},
		}},
		{"unterminated block comment reports its opening line", "x\n/* a\n*\n/", []expectedToken{
			{TokenIdentifier, "x", 1}, {TokenError, "Unterminated block comment.", 2}, {TokenEOF, "", 4},
		}},
		{"comment opener needs its own closer", "/*/", []expectedToken{
			{TokenError, "Unterminated block comment.", 1}, {TokenEOF, "", 1},
		}},
		{"first-line shebang is skipped", "#!/usr/bin/env zacscript\nx", []expectedToken{
			{TokenIdentifier, "x", 2}, {TokenEOF, "", 2},
		}},
		{"shebang-only source", "#!/usr/bin/env zacscript", []expectedToken{{TokenEOF, "", 1}}},
		{"shebang must start the source", " #!x\n#!y", []expectedToken{
			{TokenError, "Unexpected '#'. Use // for comments.", 1}, {TokenBang, "!", 1}, {TokenIdentifier, "x", 1},
			{TokenError, "Unexpected '#'. Use // for comments.", 2}, {TokenBang, "!", 2}, {TokenIdentifier, "y", 2},
			{TokenEOF, "", 2},
		}},
		{"keyword trie boundaries", "f t fa fo fu th tr sup superb supar forest funny true2", []expectedToken{
			{TokenIdentifier, "f", 1}, {TokenIdentifier, "t", 1},
			{TokenIdentifier, "fa", 1}, {TokenIdentifier, "fo", 1}, {TokenIdentifier, "fu", 1},
			{TokenIdentifier, "th", 1}, {TokenIdentifier, "tr", 1},
			{TokenIdentifier, "sup", 1}, {TokenIdentifier, "superb", 1}, {TokenIdentifier, "supar", 1},
			{TokenIdentifier, "forest", 1}, {TokenIdentifier, "funny", 1},
			{TokenIdentifier, "true2", 1}, {TokenEOF, "", 1},
		}},
		{"operator at EOF", "<", []expectedToken{{TokenLess, "<", 1}, {TokenEOF, "", 1}}},
	} {
		t.Run(test.name, func(t *testing.T) { checkTokens(t, test.source, test.want) })
	}
}

func TestScannerInterpolation(t *testing.T) {
	t.Run("multiple expressions", func(t *testing.T) {
		checkTokens(t, `"${drink} will be ready in ${steep + cool} minutes."`, []expectedToken{
			{TokenStringStart, `"`, 1}, {TokenInterpStart, "${", 1},
			{TokenIdentifier, "drink", 1}, {TokenInterpEnd, "}", 1},
			{TokenStringText, " will be ready in ", 1}, {TokenInterpStart, "${", 1},
			{TokenIdentifier, "steep", 1}, {TokenPlus, "+", 1}, {TokenIdentifier, "cool", 1},
			{TokenInterpEnd, "}", 1}, {TokenStringText, " minutes.", 1},
			{TokenStringEnd, `"`, 1}, {TokenEOF, "", 1},
		})
	})
	t.Run("nested strings and braces", func(t *testing.T) {
		checkTokens(t, `"Nested ${"interpolation?! Are you ${"mad?!"}"}" "${{x}}"`, []expectedToken{
			{TokenStringStart, `"`, 1}, {TokenStringText, "Nested ", 1},
			{TokenInterpStart, "${", 1}, {TokenStringStart, `"`, 1},
			{TokenStringText, "interpolation?! Are you ", 1}, {TokenInterpStart, "${", 1},
			{TokenString, `"mad?!"`, 1}, {TokenInterpEnd, "}", 1}, {TokenStringEnd, `"`, 1},
			{TokenInterpEnd, "}", 1}, {TokenStringEnd, `"`, 1},
			{TokenStringStart, `"`, 1}, {TokenInterpStart, "${", 1},
			{TokenLeftBrace, "{", 1}, {TokenIdentifier, "x", 1}, {TokenRightBrace, "}", 1},
			{TokenInterpEnd, "}", 1}, {TokenStringEnd, `"`, 1}, {TokenEOF, "", 1},
		})
	})
	t.Run("line tracking and unterminated interpolation", func(t *testing.T) {
		checkTokens(t, "\"a\n${x // }\n", []expectedToken{
			{TokenStringStart, `"`, 1}, {TokenStringText, "a\n", 2},
			{TokenInterpStart, "${", 2}, {TokenIdentifier, "x", 2},
			{TokenError, "Unterminated interpolation.", 3}, {TokenEOF, "", 3},
		})
	})
	t.Run("block comments inside interpolation", func(t *testing.T) {
		checkTokens(t, "\"${x /* } */}\" \"${/* }", []expectedToken{
			{TokenStringStart, `"`, 1}, {TokenInterpStart, "${", 1},
			{TokenIdentifier, "x", 1}, {TokenInterpEnd, "}", 1}, {TokenStringEnd, `"`, 1},
			{TokenStringStart, `"`, 1}, {TokenInterpStart, "${", 1},
			{TokenError, "Unterminated block comment.", 1}, {TokenEOF, "", 1},
		})
	})
	t.Run("unterminated interpolated string", func(t *testing.T) {
		checkTokens(t, `"${x} tail`, []expectedToken{
			{TokenStringStart, `"`, 1}, {TokenInterpStart, "${", 1},
			{TokenIdentifier, "x", 1}, {TokenInterpEnd, "}", 1},
			{TokenStringText, " tail", 1}, {TokenError, "Unterminated string.", 1},
			{TokenEOF, "", 1},
		})
	})
}

func TestScannerKeywords(t *testing.T) {
	for _, test := range []struct {
		word string
		kind TokenType
	}{
		{"and", TokenAnd}, {"class", TokenClass}, {"else", TokenElse}, {"false", TokenFalse},
		{"for", TokenFor}, {"fun", TokenFun}, {"if", TokenIf}, {"nil", TokenNil},
		{"or", TokenOr}, {"print", TokenPrint}, {"return", TokenReturn}, {"super", TokenIdentifier},
		{"delegate", TokenDelegate}, {"const", TokenConst}, {"assert", TokenAssert}, {"in", TokenIn},
		{"this", TokenThis}, {"true", TokenTrue}, {"var", TokenVar}, {"while", TokenWhile},
	} {
		t.Run(test.word, func(t *testing.T) {
			prefix := test.word[:len(test.word)-1]
			words := []string{test.word, test.word + "2", "_" + test.word, strings.ToUpper(test.word), prefix}
			checkTokens(t, "bacon "+strings.Join(words, " "), []expectedToken{
				{TokenIdentifier, "bacon", 1},
				{test.kind, test.word, 1},
				{TokenIdentifier, words[1], 1}, {TokenIdentifier, words[2], 1},
				{TokenIdentifier, words[3], 1}, {TokenIdentifier, prefix, 1}, {TokenEOF, "", 1},
			})
		})
	}
}

func TestScannersAreIndependent(t *testing.T) {
	left := NewScanner("var a")
	right := NewScanner("42\n")
	for _, step := range []struct {
		scanner *Scanner
		want    expectedToken
	}{
		{&left, expectedToken{TokenVar, "var", 1}},
		{&right, expectedToken{TokenNumber, "42", 1}},
		{&left, expectedToken{TokenIdentifier, "a", 1}},
		{&right, expectedToken{TokenEOF, "", 2}},
		{&left, expectedToken{TokenEOF, "", 1}},
	} {
		if got := step.scanner.ScanToken(); !step.want.matches(got) {
			t.Fatalf("token = %+v, want %+v", got, step.want)
		}
	}
}
