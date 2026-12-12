package main

import (
	"fmt"
	"strconv"
	"strings"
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

func (p *parser) family(name string) []int {
	if members := p.pendingFamilies[name]; members != nil {
		return members
	}
	return p.vm.families[name]
}

func (p *parser) familyDeclaration() {
	p.advance()
	name := p.previous
	if p.scopeDepth != 0 {
		p.ruleError(name, "Declare exception families at top level.")
	}
	// A family has no global value slot, even when a declaration fails.
	id, interned := p.vm.globals.ids[name.Lexeme]
	used := p.globalUses[name.Lexeme] || initialBinding(name.Lexeme).defined
	if interned {
		binding := p.vm.globals.bindings[id]
		used = used || binding.defined || binding.referenced
	}
	if _, constant := p.globalConstant(name.Lexeme); constant || used || p.family(name.Lexeme) != nil {
		p.ruleError(name, "Declare the exception family before use and only once, with an unused name.")
	}
	p.consume(TokenLeftBrace, "Expect '{' before exception family members.")
	members, _ := p.exceptionFilters(false)
	p.consume(TokenRightBrace, "Expect '}' after exception family members.")
	if p.hadError {
		return
	}
	if p.pendingFamilies == nil {
		p.pendingFamilies = make(map[string][]int)
	}
	p.pendingFamilies[strings.Clone(name.Lexeme)] = members
}

// Keep the source name of each expanded ID for overlap diagnostics.
func (p *parser) exceptionFilters(allowFamilies bool) ([]int, map[int]Token) {
	var filters []int
	seen := make(map[int]Token)
	for {
		p.consume(TokenIdentifier, "Expect an exception name.")
		if p.panicMode {
			return nil, nil
		}
		name := p.previous
		members := p.family(name.Lexeme)
		_, constant := p.resolveConstant(name)
		switch {
		case constant || p.resolveLocal(name) >= 0:
			p.ruleError(name, "Expected a declared exception class or family.")
		case members != nil:
			if !allowFamilies {
				p.ruleError(name, "An exception family cannot contain another family.")
			}
		case p.exceptionName(name.Lexeme):
			id, ok := p.vm.globals.intern(name.Lexeme)
			if !ok {
				p.errorAt(name, "Too many global names.")
				return nil, nil
			}
			members = []int{id}
		default:
			p.ruleError(name, "Expected a declared exception class.")
		}
		for _, id := range members {
			if _, duplicate := seen[id]; duplicate {
				p.ruleError(name, "Duplicate exception filter '"+p.vm.globals.bindings[id].name+"'.")
				continue
			}
			seen[id] = name
			filters = append(filters, id)
		}
		if !p.match(TokenComma) {
			return filters, seen
		}
	}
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
	target := jumpTarget{offset: len(p.chunk.Code), localCount: len(p.locals), handlerDepth: len(p.exits)}
	index := len(p.chunk.rescues)
	if index > maxLongOperand {
		p.errorAt(keyword, "Too many protected blocks.")
		return
	}
	p.chunk.rescues = append(p.chunk.rescues, nil)
	p.chunk.writeLongInstruction(OpTry, index, keyword.Line)
	p.exits = append(p.exits, OpEndTry)
	p.block()
	p.exits = p.exits[:target.handlerDepth]
	p.chunk.Write(OpEndTry, keyword.Line)
	p.consume(TokenRescue, "Expect 'rescue' after the begin block.")
	if p.panicMode {
		return
	}
	outer := p.rescue
	p.rescue = &target
	defer func() { p.rescue = outer }()
	covered := make(map[int]Token)
	rethrows := make(map[int]int)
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
		catchAll = p.current.Type != TokenIdentifier
		var sources map[int]Token
		var hasFamily bool
		if !catchAll {
			first := p.current
			var expanded []int
			expanded, sources = p.exceptionFilters(true)
			for _, id := range expanded {
				name := sources[id]
				hasFamily = hasFamily || p.family(name.Lexeme) != nil
				if prior, ok := covered[id]; !ok {
					covered[id] = name
					clause.filters = append(clause.filters, id)
				} else if prior.Lexeme == name.Lexeme && p.family(name.Lexeme) == nil {
					p.ruleError(name, "Duplicate exception filter.")
				}
			}
			if len(expanded) > 0 && len(clause.filters) == 0 && !p.hadError {
				prior := covered[expanded[0]]
				p.ruleError(first, fmt.Sprintf("Unreachable rescue. Earlier handlers already cover every exception, including rescue %s on line %d.", prior.Lexeme, prior.Line))
			}
		}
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
		if p.rescueBody(handler, binding, catchAll, hasFamily) {
			for _, id := range clause.filters {
				rethrows[id] = len(redundant)
			}
			redundant = append(redundant, handler)
		} else if catchAll {
			// A real fallback gives every preceding rethrow a purpose.
			redundant = nil
			clear(rethrows)
		} else {
			// Removing an earlier rethrow would let this family catch its members.
			for id := range sources {
				if i, ok := rethrows[id]; ok {
					redundant[i] = Token{}
				}
			}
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
			if handler.Type != TokenRescue {
				continue
			}
			p.ruleError(handler, "EH004: This failure already propagates unchanged. Remove this rescue clause.")
		}
	}
}

func (p *parser) rescueBody(handler, binding Token, catchAll, hasFamily bool) bool {
	// Bare raise and exhausted retry need the original even if the binding changes.
	p.scopeDepth++
	defer p.endScope(len(p.locals))
	p.exits = append(p.exits, OpEndTry)
	p.locals = append(p.locals, local{initialized: true, depth: p.scopeDepth})
	if binding.Lexeme != "" && p.declareLocal(binding) {
		p.chunk.Write(OpDup, binding.Line)
		p.defineVariable(binding)
	}
	if p.current.Type == TokenRightBrace {
		p.ruleError(handler, "EH001: Empty rescue. Recover, propagate, or explicitly ignore a named exception.")
	}
	if !catchAll && !hasFamily && p.match(TokenIgnore) {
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
	p.exits = p.exits[:len(p.exits)-1]
	p.chunk.Write(OpEndTry, handler.Line)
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
	p.chunk.span = keyword.sourceSpan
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
	p.chunk.span = keyword.sourceSpan
	p.chunk.writeLongInstruction(OpRetry, limit, keyword.Line)
	p.emitExits(p.rescue.handlerDepth, keyword.Line)
	p.popLocals(p.rescue.localCount, keyword.Line)
	// A failed release cancels the jump without consuming an attempt.
	p.chunk.Write(OpCommitRetry, keyword.Line)
	p.emitLoop(p.rescue.offset, keyword)
}
