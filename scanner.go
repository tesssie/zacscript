package main

import "strings"

type TokenType int

// Explicit numbers follow the book's token order; these are not VM opcodes.
const TokenLeftParen TokenType = 0
const TokenRightParen TokenType = 1
const TokenLeftBrace TokenType = 2
const TokenRightBrace TokenType = 3
const TokenComma TokenType = 4
const TokenDot TokenType = 5
const TokenMinus TokenType = 6
const TokenPlus TokenType = 7
const TokenSemicolon TokenType = 8
const TokenSlash TokenType = 9
const TokenStar TokenType = 10
const TokenBang TokenType = 11
const TokenBangEqual TokenType = 12
const TokenEqual TokenType = 13
const TokenEqualEqual TokenType = 14
const TokenGreater TokenType = 15
const TokenGreaterEqual TokenType = 16
const TokenLess TokenType = 17
const TokenLessEqual TokenType = 18
const TokenIdentifier TokenType = 19
const TokenString TokenType = 20
const TokenNumber TokenType = 21
const TokenAnd TokenType = 22
const TokenClass TokenType = 23
const TokenElse TokenType = 24
const TokenFalse TokenType = 25
const TokenFor TokenType = 26
const TokenFun TokenType = 27
const TokenIf TokenType = 28
const TokenNil TokenType = 29
const TokenOr TokenType = 30
const TokenPrint TokenType = 31
const TokenReturn TokenType = 32
const TokenDelegate TokenType = 33
const TokenThis TokenType = 34
const TokenTrue TokenType = 35
const TokenVar TokenType = 36
const TokenWhile TokenType = 37
const TokenError TokenType = 38
const TokenEOF TokenType = 39
const TokenStringStart TokenType = 40
const TokenStringText TokenType = 41
const TokenInterpStart TokenType = 42
const TokenInterpEnd TokenType = 43
const TokenStringEnd TokenType = 44
const TokenQuestion TokenType = 45
const TokenColon TokenType = 46
const TokenSwitch TokenType = 47
const TokenCase TokenType = 48
const TokenDefault TokenType = 49
const TokenNext TokenType = 50
const TokenBegin TokenType = 51
const TokenRescue TokenType = 52
const TokenRetry TokenType = 53
const TokenLeftBracket TokenType = 54
const TokenRightBracket TokenType = 55
const TokenConst TokenType = 56
const TokenAssert TokenType = 57
const TokenIn TokenType = 58
const TokenException TokenType = 59
const TokenRaise TokenType = 60
const TokenIgnore TokenType = 61
const TokenUse TokenType = 62

type Token struct {
	Type   TokenType
	Lexeme string // A source substring, or an error message for TokenError.
	Line   int
	sourceSpan
}

type scannerMode struct {
	inExpression bool
	braceDepth   int
}

// Scanner tracks a single pass through source text. Offsets count bytes.
type Scanner struct {
	Source  string
	Start   int // Beginning of the current lexeme.
	Current int // Next byte to examine.
	Line    int // Current source line, starting at 1.
	modes   []scannerMode
	// docComments lists the "///" comments skipped so far, for -test.
	docComments []docComment
}

// docComment is one "///" comment line, with the text after the slashes.
type docComment struct {
	line int
	text string
}

// NewScanner skips a "#!" line at the very start of source, so scripts can
// run directly. The newline stays, keeping later line numbers correct.
func NewScanner(source string) Scanner {
	start := 0
	if strings.HasPrefix(source, "#!") {
		start = len(source)
		if end := strings.IndexByte(source, '\n'); end >= 0 {
			start = end
		}
	}
	return Scanner{Source: source, Current: start, Line: 1}
}

// ScanToken consumes only enough source for the next token, skipping whitespace
// and comments. Repeated calls at the end return EOF without advancing.
func (s *Scanner) ScanToken() Token {
	mode := len(s.modes) - 1
	if mode >= 0 && !s.modes[mode].inExpression {
		s.Start = s.Current
		return s.scanStringPart()
	}
	if line, ok := s.skipWhitespace(); !ok {
		s.modes = nil
		t := s.errorToken("Unterminated block comment.")
		t.Line = line
		return t
	}
	s.Start = s.Current
	if s.isAtEnd() {
		if mode >= 0 {
			s.modes = nil
			return s.errorToken("Unterminated interpolation.")
		}
		return s.makeToken(TokenEOF)
	}
	c := s.advance()
	if isAlpha(c) {
		return s.identifier()
	}
	if isDigit(c) {
		return s.number()
	}
	switch c {
	case '(':
		return s.makeToken(TokenLeftParen)
	case ')':
		return s.makeToken(TokenRightParen)
	case '[':
		return s.makeToken(TokenLeftBracket)
	case ']':
		return s.makeToken(TokenRightBracket)
	case '{':
		if mode >= 0 {
			s.modes[mode].braceDepth++
		}
		return s.makeToken(TokenLeftBrace)
	case '}':
		if mode >= 0 {
			if s.modes[mode].braceDepth == 0 {
				s.modes = s.modes[:mode]
				return s.makeToken(TokenInterpEnd)
			}
			s.modes[mode].braceDepth--
		}
		return s.makeToken(TokenRightBrace)
	case ',':
		return s.makeToken(TokenComma)
	case '.':
		return s.makeToken(TokenDot)
	case '-':
		return s.makeToken(TokenMinus)
	case '?':
		return s.makeToken(TokenQuestion)
	case ':':
		return s.makeToken(TokenColon)
	case '+':
		return s.makeToken(TokenPlus)
	case ';':
		return s.makeToken(TokenSemicolon)
	case '/':
		return s.makeToken(TokenSlash)
	case '*':
		return s.makeToken(TokenStar)
	case '!':
		if s.match('=') {
			return s.makeToken(TokenBangEqual)
		}
		return s.makeToken(TokenBang)
	case '=':
		if s.match('=') {
			return s.makeToken(TokenEqualEqual)
		}
		return s.makeToken(TokenEqual)
	case '>':
		if s.match('=') {
			return s.makeToken(TokenGreaterEqual)
		}
		return s.makeToken(TokenGreater)
	case '<':
		if s.match('=') {
			return s.makeToken(TokenLessEqual)
		}
		return s.makeToken(TokenLess)
	case '"':
		return s.stringToken()
	case '#':
		// Reserved for later syntax; only a first-line "#!" is accepted.
		return s.errorToken("Unexpected '#'. Use // for comments.")
	}
	return s.errorToken("Unexpected character.")
}

func (s *Scanner) isAtEnd() bool {
	return s.Current >= len(s.Source)
}

func (s *Scanner) advance() byte {
	c := s.Source[s.Current]
	s.Current++
	return c
}

func (s *Scanner) peek() byte {
	if s.isAtEnd() {
		return 0
	}
	return s.Source[s.Current]
}

func (s *Scanner) peekNext() byte {
	if s.Current+1 >= len(s.Source) {
		return 0
	}
	return s.Source[s.Current+1]
}

func (s *Scanner) match(expected byte) bool {
	if s.isAtEnd() || s.Source[s.Current] != expected {
		return false
	}
	s.Current++
	return true
}

func (s *Scanner) makeToken(kind TokenType) Token {
	return Token{Type: kind, Lexeme: s.Source[s.Start:s.Current], Line: s.Line, sourceSpan: sourceSpan{s.Start, s.Current}}
}

func (s *Scanner) errorToken(message string) Token {
	t := s.makeToken(TokenError)
	t.Lexeme = message
	return t
}

// skipWhitespace skips whitespace and comments. Block comments do not nest:
// the first "*/" ends one. For an unclosed block comment it consumes the rest
// of the source and returns false with the line where the comment opened.
func (s *Scanner) skipWhitespace() (int, bool) {
	for {
		switch s.peek() {
		case ' ', '\r', '\t':
			s.advance()
		case '\n':
			s.Line++
			s.advance()
		case '/':
			switch s.peekNext() {
			case '/':
				start := s.Current
				for s.peek() != '\n' && !s.isAtEnd() {
					s.advance()
				}
				if text, ok := strings.CutPrefix(s.Source[start:s.Current], "///"); ok {
					s.docComments = append(s.docComments, docComment{line: s.Line, text: strings.TrimSpace(text)})
				}
			case '*':
				s.Start = s.Current
				opening := s.Line
				s.Current += 2
				for !(s.peek() == '*' && s.peekNext() == '/') {
					if s.isAtEnd() {
						return opening, false
					}
					if s.advance() == '\n' {
						s.Line++
					}
				}
				s.Current += 2
			default:
				return 0, true
			}
		default:
			return 0, true
		}
	}
}

func (s *Scanner) stringToken() Token {
	openingLine := s.Line
	s.scanStringText()
	if s.atInterpolation() {
		// Keep ordinary strings as one token. For interpolated strings, replay
		// the text after returning the opening quote.
		s.Current = s.Start + 1
		s.Line = openingLine
		s.modes = append(s.modes, scannerMode{})
		return s.makeToken(TokenStringStart)
	}
	if s.isAtEnd() {
		s.modes = nil
		return s.errorToken("Unterminated string.")
	}
	s.advance() // Closing quote.
	return s.makeToken(TokenString)
}

func (s *Scanner) atInterpolation() bool {
	return s.peek() == '$' && s.peekNext() == '{'
}

func (s *Scanner) scanStringText() {
	for !s.isAtEnd() && s.peek() != '"' && !s.atInterpolation() {
		if s.advance() == '\n' {
			s.Line++
		}
	}
}

func (s *Scanner) scanStringPart() Token {
	switch {
	case s.isAtEnd():
		s.modes = nil
		return s.errorToken("Unterminated string.")
	case s.peek() == '"':
		s.advance()
		s.modes = s.modes[:len(s.modes)-1]
		return s.makeToken(TokenStringEnd)
	case s.atInterpolation():
		s.Current += 2
		s.modes = append(s.modes, scannerMode{inExpression: true})
		return s.makeToken(TokenInterpStart)
	default:
		s.scanStringText()
		return s.makeToken(TokenStringText)
	}
}

func (s *Scanner) number() Token {
	for isDigit(s.peek()) {
		s.advance()
	}
	if s.peek() == '.' && isDigit(s.peekNext()) {
		s.advance()
		for isDigit(s.peek()) {
			s.advance()
		}
	}
	return s.makeToken(TokenNumber)
}

func (s *Scanner) identifier() Token {
	for isAlpha(s.peek()) || isDigit(s.peek()) {
		s.advance()
	}
	return s.makeToken(s.identifierType())
}

func (s *Scanner) checkKeyword(start, length int, rest string, kind TokenType) TokenType {
	if s.Current-s.Start == start+length &&
		s.Source[s.Start+start:s.Start+start+length] == rest {
		return kind
	}
	return TokenIdentifier
}

func (s *Scanner) identifierType() TokenType {
	switch s.Source[s.Start] {
	case 'a':
		if s.Current-s.Start > 1 && s.Source[s.Start+1] == 's' {
			return s.checkKeyword(2, 4, "sert", TokenAssert)
		}
		return s.checkKeyword(1, 2, "nd", TokenAnd)
	case 'b':
		return s.checkKeyword(1, 4, "egin", TokenBegin)
	case 'c':
		if s.Current-s.Start > 1 && s.Source[s.Start+1] == 'a' {
			return s.checkKeyword(2, 2, "se", TokenCase)
		}
		if s.Current-s.Start > 1 && s.Source[s.Start+1] == 'o' {
			return s.checkKeyword(2, 3, "nst", TokenConst)
		}
		return s.checkKeyword(1, 4, "lass", TokenClass)
	case 'd':
		if s.Source[s.Start:s.Current] == "delegate" {
			return TokenDelegate
		}
		return s.checkKeyword(1, 6, "efault", TokenDefault)
	case 'e':
		if s.Source[s.Start:s.Current] == "exception" {
			return TokenException
		}
		return s.checkKeyword(1, 3, "lse", TokenElse)
	case 'f':
		if s.Current-s.Start > 1 {
			switch s.Source[s.Start+1] {
			case 'a':
				return s.checkKeyword(2, 3, "lse", TokenFalse)
			case 'o':
				return s.checkKeyword(2, 1, "r", TokenFor)
			case 'u':
				return s.checkKeyword(2, 1, "n", TokenFun)
			}
		}
	case 'i':
		if s.Source[s.Start:s.Current] == "ignore" {
			return TokenIgnore
		}
		if s.Source[s.Start:s.Current] == "in" {
			return TokenIn
		}
		return s.checkKeyword(1, 1, "f", TokenIf)
	case 'n':
		if s.Current-s.Start > 1 && s.Source[s.Start+1] == 'e' {
			return s.checkKeyword(2, 2, "xt", TokenNext)
		}
		return s.checkKeyword(1, 2, "il", TokenNil)
	case 'o':
		return s.checkKeyword(1, 1, "r", TokenOr)
	case 'p':
		return s.checkKeyword(1, 4, "rint", TokenPrint)
	case 'r':
		switch s.Source[s.Start:s.Current] {
		case "raise":
			return TokenRaise
		case "rescue":
			return TokenRescue
		case "retry":
			return TokenRetry
		case "return":
			return TokenReturn
		}
	case 's':
		return s.checkKeyword(1, 5, "witch", TokenSwitch)
	case 't':
		if s.Current-s.Start > 1 {
			switch s.Source[s.Start+1] {
			case 'h':
				return s.checkKeyword(2, 2, "is", TokenThis)
			case 'r':
				return s.checkKeyword(2, 2, "ue", TokenTrue)
			}
		}
	case 'u':
		return s.checkKeyword(1, 2, "se", TokenUse)
	case 'v':
		return s.checkKeyword(1, 2, "ar", TokenVar)
	case 'w':
		return s.checkKeyword(1, 4, "hile", TokenWhile)
	}
	return TokenIdentifier
}

func isDigit(c byte) bool {
	return c >= '0' && c <= '9'
}

func isAlpha(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == '_'
}
