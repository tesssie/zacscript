package main

import (
	"strings"
	"testing"
)

func TestRecoveryContext(t *testing.T) {
	var vm VM
	if got := vm.Interpret(`
		exception Timeout; exception LogFull;
		var original = Timeout("order"); var other = Timeout("explicit");
		fun record() { raise LogFull("log"); }
		begin {
		    begin { raise original; } rescue Timeout (e) {
		        e = other;
		        begin { record(); } rescue LogFull (inner) {
		            assert inner.cause == original;
		            begin { print missing; } rescue NameError (n) { assert n.cause == inner; }
		        }
		        begin { raise LogFull("wrapped", other); } rescue LogFull (w) { assert w.cause == other; }
		        record();
		    }
		} rescue LogFull (last) { assert last.cause == original; }
		begin { record(); } rescue LogFull (outside) { assert outside.cause == nil; }
		begin {
		    begin { raise LogFull("wrapped", other); } rescue LogFull { raise other; }
		} rescue Timeout (t) { assert t == other and t.cause == nil; }
	`); got != InterpretOK {
		t.Fatalf("Interpret = %v", got)
	}
}

func TestCancelledRetryDoesNotSpendAttempt(t *testing.T) {
	var vm VM
	if got := vm.Interpret(`
		var attempts = 0; var cancelled = 0;
		class Tx { acquire() {} release(e) { assert e == nil; raise NameError("close"); } }
		begin {
		    attempts = attempts + 1;
		    if (attempts == 1) raise TypeError("body");
		} rescue TypeError {
		    begin { use Tx() { retry(1); } }
		    rescue NameError { cancelled = cancelled + 1; }
		    retry(1);
		}
		assert attempts == 2 and cancelled == 1;
	`); got != InterpretOK {
		t.Fatalf("cancelled cleanup exhausted retry: %v", got)
	}
}

func TestAutomaticCauseThroughCleanup(t *testing.T) {
	var vm VM
	if got := vm.Interpret(`
		var leaf = KeyError("leaf");
		class Tx { acquire() {} release(e) { raise NameError("close", leaf); } }
		begin {
		    begin { use Tx() { raise TypeError("body"); } }
		    rescue TypeError (e) { assert e.cleanupFailures[0].cause == leaf; raise leaf; }
		} rescue KeyError (caught) { assert caught == leaf and caught.cause == nil; }
	`); got != InterpretOK {
		t.Fatalf("automatic link closed a cleanup cycle: %v", got)
	}
}

func TestWrappedContractFailureBypassesRescue(t *testing.T) {
	vm := VM{Contracts: true}
	if got := vm.Interpret(`
		var caught = false; var original = KeyError("body");
		var earlier = NameError("earlier", original);
		fun fail() { require false; }
		class Inner { acquire() {} release(e) { fail(); } }
		class Outer {
		    acquire() {}
		    release(e) {
		        begin { raise TypeError("wrapper", e.cleanupFailures[0]); }
		        rescue TypeError { caught = true; }
		    }
		}
		use Outer() { use Inner() { raise original; } }
	`); got != InterpretRuntimeError {
		t.Fatalf("expected fatal contract failure: %v", got)
	}
	if vm.Interpret(`assert !caught;`) != InterpretOK {
		t.Fatal("caught wrapper during release")
	}
	if vm.Interpret(`begin { raise earlier; } rescue NameError { caught = true; }`) != InterpretRuntimeError {
		t.Fatal("caught wrapper created before fatal cleanup")
	}
	if vm.Interpret(`begin { raise KeyError("ordinary"); } rescue KeyError { ignore; }`) != InterpretOK {
		t.Fatal("unrelated error became fatal")
	}
}

func TestRetryReleasesWithLastFailure(t *testing.T) {
	var vm VM
	if got := vm.Interpret(`
		exception Timeout; exception RollbackFailed;
		var attempts = 0; var releases = []; var caught = false;
		class Tx {
		    acquire() {}
		    release(e) { push(releases, e); if (e != nil) raise RollbackFailed("lost"); }
		}
		begin {
		    begin { attempts = attempts + 1; raise Timeout("order"); }
		    rescue Timeout (e) {
		        e = nil;
		        begin { use Tx() { retry(1); } } rescue Timeout { assert false; }
		    }
		} rescue Timeout (last) {
		    caught = true;
		    assert last.cause == nil and last == releases[1];
		    assert last.cleanupFailures[0].kind == "RollbackFailed";
		}
		assert caught and attempts == 2 and len(releases) == 2 and releases[0] == nil;
	`); got != InterpretOK {
		t.Fatalf("Interpret = %v", got)
	}
}

func TestCleanupFailureGraph(t *testing.T) {
	withCollectors(t, func(t *testing.T, vm *VM) {
		vm.stressGC = true
		if got := vm.Interpret(`
		    exception Failed; exception Close;
		    var saved = nil;
		    class Resource {
		        init(name) { this.name = name; }
		        acquire() {}
		        release(e) {
		            if (this.name == "inner") raise Close("inner", e);
		            if (this.name == "same") raise e;
		            raise Close("outer");
		        }
		    }
		    fun run() {
		        use Resource("outer") { use Resource("same") { use Resource("inner") { raise Failed("write"); } } }
		    }
		    begin { run(); } rescue Failed (e) { saved = e; pop(e.cleanupFailures); }
		`); got != InterpretOK {
			t.Fatalf("setup = %v", got)
		}
		vm.collectGarbage()
		if got := vm.Interpret(`
		    assert len(saved.cleanupFailures) == 2;
		    var first = saved.cleanupFailures[0];
		    assert first == saved.cleanupFailures[0] and first.message == "inner";
		    assert first.cause == saved and first.function == "release";
		    assert saved.cleanupFailures[1].message == "outer" and saved.cleanupFailures[1].cause == nil;
		`); got != InterpretOK {
			t.Fatalf("after GC = %v", got)
		}
		var report strings.Builder
		vm.globals.bindings[vm.globals.ids["saved"]].value.instance.report(&report, false)
		if strings.Count(report.String(), "Cleanup also failed:") != 2 || !strings.Contains(report.String(), "Caused by:\nFailed (already reported)") || !strings.Contains(report.String(), "shared frame") {
			t.Fatal(report.String())
		}
	})
}

func TestStructuredTraceAcrossInputs(t *testing.T) {
	vm := VM{sourcePath: "first.zac"}
	if vm.Interpret(`fun read(m) { return m["key"]; }`) != InterpretOK {
		t.Fatal("definition failed")
	}
	vm.sourcePath = "second.zac"
	if got := vm.Interpret(`var fresh = NameError("never raised");
assert fresh.column == nil and fresh.file == nil and len(fresh.frames) == 0;
begin {
  begin { read(HashMap()); } rescue KeyError (err) { err.frames[0].line = 99; raise; }
} rescue KeyError (e) {
  assert e.file == "first.zac" and e.column == 22 and e.line == 1;
  assert e.frames[0].line == 1 and e.frames[0].function == "read";
  assert e.frames[1].file == "second.zac" and e.frames[1].column == 11;
  assert e.stack[0] == "[line 1] in read()";
}`); got != InterpretOK {
		t.Fatalf("Interpret = %v", got)
	}
}
