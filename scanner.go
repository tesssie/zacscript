package main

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
const TokenSuper TokenType = 33
const TokenThis TokenType = 34
const TokenTrue TokenType = 35
const TokenVar TokenType = 36
const TokenWhile TokenType = 37
const TokenError TokenType = 38
const TokenEOF TokenType = 39

type Token struct {
	Type   TokenType
	Lexeme string // A source substring, or an error message for TokenError.
	Line   int
}

// Scanner tracks a single pass through source text. Offsets count bytes.
type Scanner struct {
	Source  string
	Start   int // Beginning of the current lexeme.
	Current int // Next byte to examine.
	Line    int // Current source line, starting at 1.
}

func NewScanner(source string) Scanner {
	return Scanner{Source: source, Line: 1}
}

// ScanToken consumes only enough source for the next token, skipping whitespace
// and comments. Repeated calls at the end return EOF without advancing.
func (s *Scanner) ScanToken() Token {
	s.skipWhitespace()
	s.Start = s.Current
	if s.isAtEnd() {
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
	case '{':
		return s.makeToken(TokenLeftBrace)
	case '}':
		return s.makeToken(TokenRightBrace)
	case ',':
		return s.makeToken(TokenComma)
	case '.':
		return s.makeToken(TokenDot)
	case '-':
		return s.makeToken(TokenMinus)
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
	return Token{Type: kind, Lexeme: s.Source[s.Start:s.Current], Line: s.Line}
}

func (s *Scanner) errorToken(message string) Token {
	return Token{Type: TokenError, Lexeme: message, Line: s.Line}
}

func (s *Scanner) skipWhitespace() {
	for {
		switch s.peek() {
		case ' ', '\r', '\t':
			s.advance()
		case '\n':
			s.Line++
			s.advance()
		case '/':
			if s.peekNext() != '/' {
				return
			}
			for s.peek() != '\n' && !s.isAtEnd() {
				s.advance()
			}
		default:
			return
		}
	}
}

func (s *Scanner) stringToken() Token {
	for s.peek() != '"' && !s.isAtEnd() {
		if s.peek() == '\n' {
			s.Line++
		}
		s.advance()
	}
	if s.isAtEnd() {
		return s.errorToken("Unterminated string.")
	}
	s.advance() // Closing quote.
	return s.makeToken(TokenString)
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
		return s.checkKeyword(1, 2, "nd", TokenAnd)
	case 'c':
		return s.checkKeyword(1, 4, "lass", TokenClass)
	case 'e':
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
		return s.checkKeyword(1, 1, "f", TokenIf)
	case 'n':
		return s.checkKeyword(1, 2, "il", TokenNil)
	case 'o':
		return s.checkKeyword(1, 1, "r", TokenOr)
	case 'p':
		return s.checkKeyword(1, 4, "rint", TokenPrint)
	case 'r':
		return s.checkKeyword(1, 5, "eturn", TokenReturn)
	case 's':
		return s.checkKeyword(1, 4, "uper", TokenSuper)
	case 't':
		if s.Current-s.Start > 1 {
			switch s.Source[s.Start+1] {
			case 'h':
				return s.checkKeyword(2, 2, "is", TokenThis)
			case 'r':
				return s.checkKeyword(2, 2, "ue", TokenTrue)
			}
		}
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
