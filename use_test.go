package main

import "testing"

func TestUseScopes(t *testing.T) {
	const managers = `
		exception Failed;
		exception Cleanup;
		var events = "";
		var seen;
		class Scope {
		    init(name) { this.name = name; }
		    acquire() {
		        events = events + "+" + this.name;
		        return [this.name];
		    }
		    release(error) {
		        seen = error;
		        events = events + (error == nil ? "-" : "!") + this.name;
		        return true;
		    }
		}
	`
	for _, tc := range []struct{ name, source string }{
		{"release stays bound even after replacing the delegate", `
		    class Wrapper {
		        delegate part: Scope;
		        init(part) { this.part = part; }
		    }
		    var owner = Wrapper(Scope("A"));
		    use owner as result {
		        assert result[0] == "A";
		        owner.part = Scope("B");
		    }
		    assert events == "+A-A";
		`},
		{"release runs before return reaches surrounding handler", `
		    class Broken {
		        acquire() {}
		        release(error) { raise Cleanup("close"); }
		    }
		    fun run() {
		        use Scope("A") {
		            begin { use Broken() { return 1; } }
		            rescue Cleanup { assert events == "+A"; return 2; }
		        }
		    }
		    assert run() == 2 and events == "+A-A";
		`},
		{"release can handle its own failures and reassign the argument", `
		    class Guard {
		        acquire() {}
		        release(error) {
		            seen = error; error = nil;
		            begin { raise Cleanup("local"); } rescue Cleanup { events = "handled"; }
		            use Scope("B") { assert true; }
		        }
		    }
		    begin { use Guard() { raise Failed("body"); } }
		    rescue Failed (e) { events = events + e.message; }
		    assert events == "handled+B-Bbody";
		`},
		{"nested scopes and contextual as", `
		    var as = "outside";
		    var calls = 0;
		    fun make() { calls = calls + 1; return Scope("A"); }
		    use make() as as {
		        assert as[0] == "A";
		        as = nil;
		        use Scope("B") { assert events == "+A+B"; }
		        assert events == "+A+B-B";
		    }
		    assert as == "outside" and calls == 1 and events == "+A+B-B-A";
		`},
		{"validate release before acquisition", `
		    class Invalid {
		        acquire() { events = "acquired"; }
		        release() { events = "released"; }
		    }
		    fun run(manager) { use manager { events = "body"; } }
		    begin { run(Invalid()); } rescue TypeError { events = events + "caught"; }
		    assert events == "caught";
		`},
		{"failed acquire releases only outer scope", `
		    class Unavailable {
		        acquire() { events = events + "+B"; raise Failed("entry"); }
		        release(error) { events = events + "-B"; }
		    }
		    begin {
		        use Scope("A") { use Unavailable() { assert false; } }
		    } rescue Failed (err) {
		        assert seen == err and events == "+A+B!A";
		        events = events + "caught";
		    }
		    assert events == "+A+B!Acaught";
		`},
		{"next crosses only the iteration scope", `
		    use Scope("A") {
		        for (var i = 0; i < 2; i = i + 1) {
		            use Scope("B") as item { assert item[0] == "B"; next; }
		            assert false;
		        }
		        assert events == "+A+B-B+B-B";
		    }
		    assert events == "+A+B-B+B-B-A";
		`},
		{"retry reenters body scope and exits rescue scope", `
		    var attempts = 0;
		    begin {
		        use Scope("A") {
		            attempts = attempts + 1;
		            if (attempts < 3) raise Failed("again");
		        }
		    } rescue Failed {
		        use Scope("B") { retry(2); }
		    }
		    assert attempts == 3 and events == "+A!A+B-B+A!A+B-B+A-A";
		`},
		{"inner retry keeps enclosing scope active", `
		    var attempts = 0;
		    use Scope("A") {
		        begin {
		            attempts = attempts + 1;
		            if (attempts < 3) raise Failed("again");
		        } rescue Failed { retry(2); }
		        assert events == "+A";
		    }
		    assert attempts == 3 and events == "+A-A";
		`},
		{"rescue inside and outside", `
		    fun fail() { raise Failed("body"); }
		    begin {
		        use Scope("A") {
		            begin { fail(); } rescue Failed { assert events == "+A"; }
		            fail();
		        }
		    } rescue Failed (err) {
		        assert events == "+A!A" and seen == err and err.function == "fail";
		        events = events + "caught";
		    }
		    assert events == "+A!Acaught";
		`},
		{"release failure cancels return", `
		    class Broken {
		        acquire() { events = events + "+B"; }
		        release(error) {
		            assert error == nil;
		            events = events + "-B";
		            raise Cleanup("close");
		        }
		    }
		    fun run() { use Scope("A") { use Broken() { return 42; } } }
		    begin { run(); } rescue Cleanup (err) {
		        assert seen == err;
		        events = events + "caught";
		    }
		    assert events == "+A+B-B!Acaught";
		`},
		{"nested release failures preserve body exception", `
		    class Broken {
		        init(name) { this.name = name; }
		        acquire() {}
		        release(error) {
		            if (seen == nil) seen = error;
		            if (error == seen) events = events + this.name;
		            raise Cleanup(this.name);
		        }
		    }
		    fun fail() { raise Failed("bo" + "dy"); }
		    begin {
		        use Broken("A") { use Broken("B") { fail(); } }
		    } rescue Failed (err) {
		        assert err == seen and err.function == "fail" and len(err.stack) > 0;
		        events = events + "caught";
		    }
		    assert events == "BAcaught";
		`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			withCollectors(t, func(t *testing.T, vm *VM) {
				vm.stressGC = true
				if got := vm.Interpret(managers + tc.source); got != InterpretOK {
					t.Fatalf("Interpret = %v, want success", got)
				}
			})
		})
	}
}

func TestUseValidation(t *testing.T) {
	for _, source := range []string{
		`use 42 {}`,
		`use nil {}`,
		`use manager as {}`,
		`use manager as name { var name = nil; }`,
		`use manager print 1;`,
		`var use = 1;`,
	} {
		var vm VM
		if result := vm.Interpret(source); result != InterpretCompileError {
			t.Errorf("expected compile error for %s, got %v", source, result)
		}
	}
}

func TestUseReturnBeforePostcondition(t *testing.T) {
	withCollectors(t, func(t *testing.T, vm *VM) {
		vm.Contracts, vm.stressGC = true, true
		if got := vm.Interpret(`
		    class Temporary {
		        init(state) { this.state = state; }
		        acquire() { this.state[0] = true; return this.state; }
		        release(error) {
		            assert error == nil and this.state[0];
		            this.state[0] = false;
		            this.state[1] = ["allocated" + " during cleanup"];
		        }
		    }
		    var calls = 0;
		    fun snapshot(active) { calls = calls + 1; return [active[0]]; }
		    fun run(state) {
		        ensure state[0] == old(state[0]);
		        ensure result[0];
		        use Temporary(state) as active { return snapshot(active); }
		    }
		    var state = [false, nil];
		    assert run(state)[0] and calls == 1 and !state[0];
		    assert state[1][0] == "allocated during cleanup";
		`); got != InterpretOK {
			t.Fatalf("Interpret = %v, want success", got)
		}
	})
}

func TestUseContractViolation(t *testing.T) {
	withCollectors(t, func(t *testing.T, vm *VM) {
		vm.Contracts, vm.stressGC = true, true
		if got := vm.Interpret(`
		    var releases = 0; var failed = false; var caught = false;
		    class Guard {
		        acquire() {}
		        release(error) { releases = releases + 1; failed = error != nil; }
		    }
		    fun check() { require false; }
		    begin { use Guard() { check(); } } rescue { caught = true; }
		`); got != InterpretRuntimeError {
			t.Fatalf("Interpret = %v, want unrescuable contract violation", got)
		}
		if got := vm.Interpret(`assert releases == 1 and failed and !caught;`); got != InterpretOK {
			t.Fatal("contract violation must bypass rescue and release once with a failure")
		}
	})
}
