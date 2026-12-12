package main

import (
	"fmt"
	"strconv"
)

type rescueClause struct {
	filters []int // Global IDs of immutable exception classes. Empty means catch-all.
	target  int
}

func (p *parser) exceptionName(name string) bool {
	if p.exceptions[name] || builtinExceptions[name] {
		return true
	}
	id, ok := p.vm.globals.ids[name]
	if !ok {
		return false
	}
	binding := p.vm.globals.bindings[id]
	return binding.exception
}

func (p *parser) beginStatement() {
	keyword := p.previous
	p.consume(TokenLeftBrace, "Expect '{' after 'begin'.")
	if p.panicMode {
		return
	}
	// Keep the counter below both the protected locals and the caught error.
	base := len(p.locals)
	p.emitValue(NumberValue(0), keyword.Line)
	p.locals = append(p.locals, local{initialized: true, depth: p.scopeDepth})
	defer func() { p.locals = p.locals[:base] }()
	target := jumpTarget{offset: len(p.chunk.Code), localCount: len(p.locals), handlerDepth: p.handlerDepth}
	index := len(p.chunk.rescues)
	if index > maxLongOperand {
		p.errorAt(keyword, "Too many protected blocks.")
		return
	}
	p.chunk.rescues = append(p.chunk.rescues, nil)
	p.chunk.writeLongInstruction(OpTry, index, keyword.Line)
	p.handlerDepth++
	p.block()
	p.handlerDepth--
	p.chunk.Write(OpEndTry, keyword.Line)
	p.consume(TokenRescue, "Expect 'rescue' after the begin block.")
	if p.panicMode {
		return
	}
	outer := p.rescue
	p.rescue = &target
	defer func() { p.rescue = outer }()
	seen := make(map[string]bool)
	var exits []int
	var redundant []Token
	catchAll := false
	for {
		handler := p.previous
		if catchAll {
			p.ruleError(handler, "Unreachable rescue after catch-all.")
		}
		exits = append(exits, p.emitJump(OpJump, handler.Line))
		clause := rescueClause{target: len(p.chunk.Code)}
		if p.current.Type == TokenIdentifier {
			for {
				p.consume(TokenIdentifier, "Expect exception name.")
				if p.panicMode {
					return
				}
				name := p.previous
				if _, constant := p.resolveConstant(name); constant || !p.exceptionName(name.Lexeme) || p.resolveLocal(name) >= 0 {
					p.ruleError(name, "Expected a declared exception class.")
				}
				if seen[name.Lexeme] {
					p.ruleError(name, "Duplicate exception filter.")
				}
				seen[name.Lexeme] = true
				id, ok := p.vm.globals.intern(name.Lexeme)
				if !ok {
					p.errorAt(name, "Too many global names.")
					return
				}
				clause.filters = append(clause.filters, id)
				if !p.match(TokenComma) {
					break
				}
			}
		}
		catchAll = len(clause.filters) == 0
		p.chunk.rescues[index] = append(p.chunk.rescues[index], clause)
		var binding Token
		if p.match(TokenLeftParen) {
			p.consume(TokenIdentifier, "Expect exception binding.")
			binding = p.previous
			p.consume(TokenRightParen, "Expect ')' after exception binding.")
		}
		p.consume(TokenLeftBrace, "Expect '{' after 'rescue'.")
		if p.panicMode {
			return
		}
		if p.rescueBody(handler, binding, catchAll) {
			redundant = append(redundant, handler)
		} else if catchAll {
			// A real fallback gives every preceding rethrow a purpose.
			redundant = nil
		}
		if !p.match(TokenRescue) {
			break
		}
	}
	for _, exit := range exits {
		p.patchJump(exit, keyword)
	}
	p.chunk.Write(OpPop, keyword.Line)
	if len(redundant) == 0 || p.hadError {
		return
	}
	if len(redundant) == len(exits) {
		p.ruleError(redundant[0], "EH004: All handlers rethrow unchanged. Remove 'begin' and its handlers; keep the braces to preserve scope.")
	} else {
		for _, handler := range redundant {
			p.ruleError(handler, "EH004: This failure already propagates unchanged. Remove this rescue clause.")
		}
	}
}

func (p *parser) rescueBody(handler, binding Token, catchAll bool) bool {
	// Bare raise and exhausted retry need the original even if the binding changes.
	p.scopeDepth++
	defer p.endScope(len(p.locals))
	p.locals = append(p.locals, local{initialized: true, depth: p.scopeDepth})
	if binding.Lexeme != "" && p.declareLocal(binding) {
		p.chunk.Write(OpDup, binding.Line)
		p.defineVariable(binding)
	}
	if p.current.Type == TokenRightBrace {
		p.ruleError(handler, "EH001: Empty rescue. Recover, propagate, or explicitly ignore a named exception.")
	}
	if !catchAll && p.match(TokenIgnore) {
		ignore := p.previous
		p.consume(TokenSemicolon, "Expect ';' after 'ignore'.")
		if p.current.Type != TokenRightBrace {
			p.ruleError(ignore, "EH005: 'ignore;' must stand alone in a named rescue.")
		}
	}
	// Only recognize direct statements, never infer what a call or branch does.
	rethrow := false
	if p.current.Type == TokenRaise {
		s := p.scanner
		next := s.ScanToken()
		if next.Type == TokenIdentifier && next.Lexeme == binding.Lexeme {
			next = s.ScanToken()
		}
		rethrow = next.Type == TokenSemicolon && s.ScanToken().Type == TokenRightBrace
	}
	var warning string
	for p.current.Type != TokenRightBrace && p.current.Type != TokenEOF {
		if p.lint != nil && warning == "" {
			s := p.scanner
			if p.current.Type == TokenRetry && s.ScanToken().Type == TokenSemicolon {
				warning = "EH003: Unconditional retry has no limit. Consider a bounded retry."
			} else if catchAll && p.current.Type == TokenReturn {
				switch s.ScanToken().Type {
				case TokenNumber, TokenString, TokenNil, TokenTrue, TokenFalse:
					if s.ScanToken().Type == TokenSemicolon {
						warning = "EH002: Catch-all returns a literal fallback. Name the exception you can handle."
					}
				}
			}
		}
		p.declaration()
	}
	p.consume(TokenRightBrace, "Expect '}' after rescue block.")
	if p.lint != nil && warning != "" {
		p.lint.warnings = append(p.lint.warnings, fmt.Sprintf("[line %d] Warning: %s", handler.Line, warning))
	}
	return rethrow
}

func (p *parser) raiseStatement() {
	keyword := p.previous
	if p.current.Type == TokenSemicolon {
		if p.rescue == nil {
			p.ruleError(keyword, "Cannot use bare 'raise' outside a rescue block.")
		} else {
			p.chunk.writeLongInstruction(OpGetLocalLong, p.rescue.localCount, keyword.Line)
		}
	} else {
		p.parsePrecedence(precAssignment)
		if p.exprType.known() && (p.exprType.kind != typeInstance || !p.exceptionName(p.exprType.name)) {
			p.ruleError(keyword, "Can only raise an exception instance.")
		}
	}
	p.consume(TokenSemicolon, "Expect ';' after 'raise'.")
	p.chunk.Write(OpRaise, keyword.Line)
}

func (p *parser) retryStatement() {
	keyword := p.previous
	limit := 0
	if p.match(TokenLeftParen) {
		n, err := strconv.ParseUint(p.current.Lexeme, 10, 24)
		if err != nil || n == 0 || p.current.Type != TokenNumber {
			p.errorAt(p.current, "Retry count must be a positive integer literal (1 to 16777215).")
			return
		}
		limit = int(n)
		p.advance()
		p.consume(TokenRightParen, "Expect ')' after retry count.")
	}
	p.consume(TokenSemicolon, "Expect ';' after 'retry'.")
	if p.panicMode {
		return
	}
	if p.rescue == nil {
		p.errorAt(keyword, "Cannot use 'retry' outside a rescue block.")
		return
	}
	p.popLocals(p.rescue.localCount+1, keyword.Line)
	for depth := p.handlerDepth; depth > p.rescue.handlerDepth; depth-- {
		p.chunk.Write(OpEndTry, keyword.Line)
	}
	p.chunk.writeLongInstruction(OpRetry, limit, keyword.Line)
	p.emitLoop(p.rescue.offset, keyword)
}
