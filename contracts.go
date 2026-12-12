package main

import (
	"slices"
	"strings"
)

// Entry code and the shared postcondition block use the same constant pool
// and type checks. Only their instruction streams need to be kept apart.
type functionContracts struct {
	code       []byte
	lines      []LineEntry
	returns    []int
	diagnostic int
}

func (c *functionContracts) swap(chunk *Chunk) {
	c.code, chunk.Code = chunk.Code, c.code
	c.lines, chunk.Lines = chunk.Lines, c.lines
}

// Keep ordinary identifiers such as require(x), ensure = x and obj.require.
func (p *parser) startsContract() bool {
	if p.current.Type != TokenIdentifier || (p.current.Lexeme != "require" && p.current.Lexeme != "ensure") {
		return false
	}
	look := p.scanner
	switch look.ScanToken().Type {
	case TokenLeftParen, TokenLeftBracket, TokenMinus:
		return look.Start > p.scanner.Current
	case TokenIdentifier, TokenThis, TokenTrue, TokenFalse, TokenNil, TokenBang, TokenNumber, TokenString, TokenSemicolon:
		return true
	}
	return false
}

func (p *parser) contractSection() {
	if !p.startsContract() {
		return
	}
	// Validate disabled clauses with the same expression compiler, without
	// adding even unused constants or hidden slots to the compiled function.
	body, locals := p.chunk, p.locals
	if !p.vm.Contracts {
		p.chunk = &Chunk{source: body.source}
		defer func() { p.chunk, p.locals, p.contracts = body, locals, nil }()
	}
	for p.startsContract() && !p.panicMode {
		keyword, start := p.current, p.scanner.Start
		p.advance()
		p.clause = keyword.Lexeme
		post := p.clause == "ensure"
		if post && p.contracts == nil {
			p.contracts = &functionContracts{}
			p.chunk.Write(OpNil, keyword.Line) // result, immediately after the parameters
			p.locals = append(p.locals, local{depth: p.scopeDepth, initialized: true})
		} else if !post && p.contracts != nil {
			p.ruleError(keyword, "Write require before ensure.")
		}
		index, err := p.chunk.addBytecodeConstant(Value{})
		if err != nil {
			p.errorAt(keyword, err.Error())
			p.clause = ""
			return
		}
		if post {
			p.contracts.diagnostic = index
			p.contracts.swap(p.chunk)
		}
		p.chunk.writeLongInstruction(OpContract, index, keyword.Line)
		p.parsePrecedence(precAssignment)
		if accepts(staticType{kind: typeBool}, p.exprType) == verdictNo {
			p.ruleError(keyword, "Contract condition must be a bool.")
		}
		if p.vm.Contracts && !p.panicMode {
			text := strings.TrimSpace(p.scanner.Source[start:p.scanner.Start])
			p.chunk.Constants.Values[index] = p.vm.intern(text, true)
		}
		clause := sourceSpan{keyword.start, p.previous.end}
		p.consume(TokenSemicolon, "Expect ';' after contract condition.")
		p.chunk.span = clause
		p.chunk.Write(OpCheckContract, keyword.Line)
		if post {
			p.contracts.swap(p.chunk)
		}
		p.clause = ""
	}
}

func (p *parser) contractVariable(name Token) bool {
	if name.Lexeme == "result" {
		if p.clause != "ensure" {
			p.errorAt(name, "Use result only in ensure, outside old().")
			return true
		}
		p.chunk.writeLongInstruction(OpGetLocalLong, p.function.arity+1, name.Line)
		p.exprType = p.function.result
		return true
	}
	if name.Lexeme == "old" && p.match(TokenLeftParen) {
		if p.clause != "ensure" {
			p.errorAt(name, "Use old() only directly inside ensure.")
			return true
		}
		// Emit the operand at entry, even if its use at exit short-circuits.
		p.clause = "old"
		p.contracts.swap(p.chunk)
		p.chunk.span = name.sourceSpan
		p.chunk.writeLongInstruction(OpContract, p.contracts.diagnostic, name.Line)
		p.parsePrecedence(precAssignment)
		p.consume(TokenRightParen, "Expect ')' after old expression.")
		p.chunk.span = sourceSpan{name.start, p.previous.end}
		p.chunk.Write(OpEndCapture, name.Line)
		p.contracts.swap(p.chunk)
		p.clause = "ensure"
		p.chunk.writeLongInstruction(OpGetLocalLong, len(p.locals), name.Line)
		p.locals = append(p.locals, local{depth: p.scopeDepth, initialized: true})
		return true
	}
	_, constant := p.resolveConstant(name)
	if constant || p.resolveLocal(name) >= 0 {
		return false
	}
	if (name.Lexeme != "len" && name.Lexeme != "has") || !p.match(TokenLeftParen) {
		p.errorAt(name, "Contracts can read only parameters, this, constants and built-in queries.")
		return true
	}
	// Bind the native itself, never a mutable global that could be replaced
	// by a later REPL submission. Check later declarations at end of input.
	query := queryBinding(name.Lexeme)
	if id, ok := p.vm.globals.ids[name.Lexeme]; ok {
		v := p.vm.globals.bindings[id].value
		if v.kind != nativeKind || v.native != query.value.native {
			p.errorAt(name, "Contract query must be the built-in function.")
			return true
		}
	}
	if p.contractQueries == nil {
		p.contractQueries = make(map[string]Token)
	}
	p.contractQueries[name.Lexeme] = name
	p.chunk.span = name.sourceSpan
	p.emitValue(query.value, name.Line)
	p.exprType = query.static
	p.call(name.start)
	return true
}

func (p *parser) returnValue(line int) {
	if p.contracts == nil && !slices.Contains(p.exits, OpExitUse) {
		p.chunk.Write(OpReturn, line)
		return
	}
	p.chunk.Write(OpCheckReturn, line)
	p.emitExits(0, line)
	if p.contracts == nil {
		p.chunk.Write(OpFinishReturn, line)
		return
	}
	p.contracts.returns = append(p.contracts.returns, p.emitJump(OpJump, line))
}

func (p *parser) finishContracts() {
	c := p.contracts
	for _, operand := range c.returns {
		p.patchJump(operand, p.previous)
	}
	// Leave the original value on top, independent of how many body locals
	// were live at the return. The checks read its copy in the result slot.
	p.chunk.writeLongInstruction(OpSetLocalLong, p.function.arity+1, p.previous.Line)
	base := len(p.chunk.Code)
	p.chunk.Code = append(p.chunk.Code, c.code...)
	for _, line := range c.lines {
		line.Offset += base
		p.chunk.Lines = append(p.chunk.Lines, line)
	}
	p.chunk.Write(OpFinishReturn, p.previous.Line)
}
