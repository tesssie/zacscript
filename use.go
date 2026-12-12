package main

import "fmt"

func (p *parser) useStatement() {
	keyword := p.previous
	p.parsePrecedence(precAssignment)
	if p.exprType.known() && p.exprType.kind != typeInstance {
		p.ruleError(keyword, "'use' requires a manager with acquire() and release(error).")
	}
	var binding Token
	if p.current.Type == TokenIdentifier && p.current.Lexeme == "as" {
		p.advance()
		p.consume(TokenIdentifier, "Expect a local name after 'as'.")
		binding = p.previous
	}
	p.consume(TokenLeftBrace, "Expect '{' after the use manager.")
	if p.panicMode {
		return
	}
	clear(p.knownClasses) // Both lifecycle methods can change global bindings.
	p.chunk.span = keyword.sourceSpan
	p.chunk.Write(OpEnterUse, keyword.Line)
	p.chunk.Write(OpRegisterUse, keyword.Line)
	p.scopeDepth++
	base := len(p.locals)
	// The saved release method is independent of the optional acquire result.
	p.locals = append(p.locals, local{depth: p.scopeDepth, initialized: true})
	if binding.Lexeme == "" {
		p.chunk.Write(OpPop, keyword.Line)
	} else if p.declareLocal(binding) {
		p.defineVariable(binding)
	}
	p.exits = append(p.exits, OpExitUse)
	p.blockContents()
	p.chunk.span = keyword.sourceSpan
	p.emitExits(len(p.exits)-1, p.previous.Line)
	p.exits = p.exits[:len(p.exits)-1]
	p.endScope(base)
	clear(p.knownClasses)
}

// Keep locals and any pending return value live until all crossed scopes close.
func (p *parser) emitExits(depth, line int) {
	for i := len(p.exits) - 1; i >= depth; i-- {
		p.chunk.Write(p.exits[i], line)
		if p.exits[i] == OpExitUse {
			p.chunk.Write(OpPop, line) // A release result cannot suppress an error.
		}
	}
}

// Pin the actual method and receiver before entry, even for a forwarded method.
// Replacing a delegate inside the block must not redirect cleanup.
func lifecycleMethod(manager *ObjInstance, name string, arity int) (Value, string) {
	key := StringValue(name)
	for {
		method, message := manager.getProperty(key)
		if message != "" || method.kind != boundMethodKind {
			return Value{}, "'use' requires a method named '" + name + "'."
		}
		bound := method.boundMethod
		if bound.forwardName == "" {
			if bound.method.arity != arity {
				return Value{}, fmt.Sprintf("'use' expects %s to take %d arguments.", name, arity)
			}
			if arity == 1 && len(bound.method.params) != 0 && bound.method.params[0].typ.known() {
				return Value{}, "release(error) must accept both nil and any failure. Leave its parameter untyped."
			}
			return method, ""
		}
		// Only follow class delegation, never a cyclic chain of saved forwarders.
		if bound.receiver != manager || bound.forwardName != name {
			return Value{}, "Invalid forwarded lifecycle method."
		}
		manager, message = manager.forwardingTarget(key)
		if message != "" {
			return Value{}, message
		}
	}
}

func (vm *VM) enterUse(slot int) string {
	manager := vm.Stack[slot]
	if manager.kind != instanceKind || manager.instance == nil {
		return "'use' requires a manager instance."
	}
	acquire, message := lifecycleMethod(manager.instance, "acquire", 0)
	if message != "" {
		return message
	}
	release, message := lifecycleMethod(manager.instance, "release", 1)
	if message != "" {
		return message
	}
	vm.Stack[slot] = release
	vm.push(acquire)
	return vm.callValue(acquire, 0, slot+1)
}

func (vm *VM) callRelease(h errorHandler, reason Value) string {
	release := vm.Stack[h.stackTop-1]
	vm.push(release)
	vm.push(reason)
	return vm.callValue(release, 1, vm.StackTop-2)
}
