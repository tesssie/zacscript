package main

import (
	"fmt"
	"os"
	"strconv"
)

type precedence int

const (
	precNone        precedence = 0
	precConditional precedence = 1
	precEquality    precedence = 2
	precComparison  precedence = 3
	precTerm        precedence = 4
	precFactor      precedence = 5
	precUnary       precedence = 6
)

type parser struct {
	scanner          Scanner
	current          Token
	previous         Token
	chunk            *Chunk
	strings          *Table
	hadError         bool
	firstConditional Token
}

type parseRule struct {
	prefix     func(*parser)
	infix      func(*parser)
	precedence precedence
}

var expressionRules [TokenColon + 1]parseRule

// Initialize at startup because the parser methods also read the rule table.
func init() {
	expressionRules[TokenFalse] = parseRule{prefix: (*parser).literal}
	expressionRules[TokenTrue] = parseRule{prefix: (*parser).literal}
	expressionRules[TokenNil] = parseRule{prefix: (*parser).literal}
	expressionRules[TokenBang] = parseRule{prefix: (*parser).unary}
	expressionRules[TokenEqualEqual] = parseRule{infix: (*parser).binary, precedence: precEquality}
	expressionRules[TokenBangEqual] = parseRule{infix: (*parser).binary, precedence: precEquality}
	expressionRules[TokenLess] = parseRule{infix: (*parser).binary, precedence: precComparison}
	expressionRules[TokenLessEqual] = parseRule{infix: (*parser).binary, precedence: precComparison}
	expressionRules[TokenGreater] = parseRule{infix: (*parser).binary, precedence: precComparison}
	expressionRules[TokenGreaterEqual] = parseRule{infix: (*parser).binary, precedence: precComparison}
	expressionRules[TokenQuestion] = parseRule{infix: (*parser).conditional, precedence: precConditional}
	expressionRules[TokenNumber] = parseRule{prefix: (*parser).number}
	expressionRules[TokenString] = parseRule{prefix: (*parser).stringLiteral}
	expressionRules[TokenLeftParen] = parseRule{prefix: (*parser).grouping}
	expressionRules[TokenMinus] = parseRule{prefix: (*parser).unary, infix: (*parser).binary, precedence: precTerm}
	expressionRules[TokenPlus] = parseRule{infix: (*parser).binary, precedence: precTerm}
	expressionRules[TokenSlash] = parseRule{infix: (*parser).binary, precedence: precFactor}
	expressionRules[TokenStar] = parseRule{infix: (*parser).binary, precedence: precFactor}
}

func ruleFor(kind TokenType) parseRule {
	if kind >= TokenType(len(expressionRules)) {
		return parseRule{}
	}
	return expressionRules[kind]
}

func compile(source string, chunk *Chunk, strings *Table) bool {
	p := parser{scanner: NewScanner(source), chunk: chunk, strings: strings}
	p.advance()
	p.parsePrecedence(precConditional)
	p.consume(TokenEOF, "Expect end of expression.")
	if p.hadError {
		return false
	}
	if p.firstConditional.Type == TokenQuestion {
		p.errorAt(p.firstConditional, "Conditional expressions cannot be executed yet.")
		return false
	}
	chunk.Write(OpReturn, p.previous.Line)
	return true
}

func (p *parser) advance() {
	p.previous = p.current
	p.current = p.scanner.ScanToken()
	if p.current.Type == TokenError {
		p.errorAt(p.current, p.current.Lexeme)
	}
}

func (p *parser) consume(kind TokenType, message string) {
	if p.current.Type == kind {
		p.advance()
		return
	}
	p.errorAt(p.current, message)
}

func (p *parser) errorAt(token Token, message string) {
	if p.hadError {
		return
	}
	p.hadError = true
	location := ""
	switch token.Type {
	case TokenEOF:
		location = " at end"
	case TokenError:
	default:
		location = fmt.Sprintf(" at '%s'", token.Lexeme)
	}
	fmt.Fprintf(os.Stderr, "[line %d] Error%s: %s\n", token.Line, location, message)
}

func (p *parser) parsePrecedence(minimum precedence) {
	if p.hadError {
		return
	}
	p.advance()
	prefix := ruleFor(p.previous.Type).prefix
	if prefix == nil {
		p.errorAt(p.previous, "Expect expression.")
		return
	}
	prefix(p)

	for !p.hadError {
		rule := ruleFor(p.current.Type)
		if rule.precedence < minimum {
			return
		}
		p.advance()
		rule.infix(p)
	}
}

func (p *parser) number() {
	token := p.previous
	value, err := strconv.ParseFloat(token.Lexeme, 64)
	if err != nil {
		p.errorAt(token, "Invalid number literal.")
		return
	}
	if err := p.chunk.WriteConstant(NumberValue(value), token.Line); err != nil {
		p.errorAt(token, err.Error())
	}
}

func (p *parser) stringLiteral() {
	token := p.previous
	// Leave out the surrounding quotes. The table copies a new lexeme.
	text := token.Lexeme[1 : len(token.Lexeme)-1]
	if err := p.chunk.WriteConstant(p.strings.intern(text, true), token.Line); err != nil {
		p.errorAt(token, err.Error())
	}
}

func (p *parser) literal() {
	token := p.previous
	switch token.Type {
	case TokenNil:
		p.chunk.Write(OpNil, token.Line)
	case TokenTrue:
		p.chunk.Write(OpTrue, token.Line)
	case TokenFalse:
		p.chunk.Write(OpFalse, token.Line)
	}
}

func (p *parser) grouping() {
	p.parsePrecedence(precConditional)
	p.consume(TokenRightParen, "Expect ')' after expression.")
}

func (p *parser) unary() {
	operator := p.previous
	p.parsePrecedence(precUnary)
	if p.hadError {
		return
	}
	switch operator.Type {
	case TokenMinus:
		p.chunk.Write(OpNegate, operator.Line)
	case TokenBang:
		p.chunk.Write(OpNot, operator.Line)
	}
}

func (p *parser) binary() {
	operator := p.previous
	// A higher minimum leaves operators of equal precedence for the caller,
	// so subtraction and division associate to the left.
	p.parsePrecedence(ruleFor(operator.Type).precedence + 1)
	if p.hadError {
		return
	}
	var opcode byte
	switch operator.Type {
	case TokenPlus:
		opcode = OpAdd
	case TokenMinus:
		opcode = OpSubtract
	case TokenStar:
		opcode = OpMultiply
	case TokenSlash:
		opcode = OpDivide
	case TokenEqualEqual:
		opcode = OpEqual
	case TokenBangEqual:
		opcode = OpNotEqual
	case TokenLess:
		opcode = OpLess
	case TokenGreater:
		opcode = OpGreater
	case TokenLessEqual:
		opcode = OpLessEqual
	case TokenGreaterEqual:
		opcode = OpGreaterEqual
	}
	p.chunk.Write(opcode, operator.Line)
}

func (p *parser) conditional() {
	if p.firstConditional.Type != TokenQuestion {
		p.firstConditional = p.previous
	}

	// The Pratt loop has already parsed the condition and consumed '?'.
	p.parsePrecedence(precConditional)
	p.consume(TokenColon, "Expect ':' after the middle operand.")
	// Allow another conditional in the final operand for right associativity.
	p.parsePrecedence(precConditional)
}
