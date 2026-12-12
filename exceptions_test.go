package main

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestExceptionsCLI(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	dir := t.TempDir()
	binary, script := filepath.Join(dir, "zacscript"), filepath.Join(dir, "exceptions.zac")
	if output, err := exec.CommandContext(ctx, "go", "build", "-o", binary, ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, output)
	}
	run := func(t *testing.T, source string, status int, flags ...string) (string, string) {
		t.Helper()
		if err := os.WriteFile(script, []byte(source), 0600); err != nil {
			t.Fatal(err)
		}
		cmd := exec.CommandContext(ctx, binary, append(flags, script)...)
		var out, stderr bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &stderr
		cmd.Run()
		if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != status {
			t.Fatalf("flags=%v want exit=%d; got state=%v stdout=%q stderr=%q", flags, status, cmd.ProcessState, out.String(), stderr.String())
		}
		return out.String(), stderr.String()
	}

	for _, test := range []struct{ name, source, output string }{
		{"class identity and handler scope", `
			exception Missing { init(key) { this.key=key; } describe() { return this.key; } }
			exception Other { init(key) { this.key=key; } describe() { return this.key; } }
			{ var err="outer";
			  begin { var err="book"; raise Missing(err); }
			  rescue Other { print "wrong"; }
			  rescue Missing (err) { print err.kind; print err.message; print err.describe(); print err.cause; }
			  rescue (err) { print "fallback"; }
			  print err;
			}`, "Missing\nMissing\nbook\nnil\nouter\n"},
		{"named ignore continues once and never swallows another failure", `
			exception Absent;
			begin { raise Absent("gone"); } rescue KeyError, Absent { /* expected */ ignore; }
			print "continued";
			begin { begin { missing; } rescue Absent { ignore; } }
			rescue NameError (err) { print err.kind; }`, "continued\nNameError\n"},
		{"builtins and dynamic raise", `
			fun price(m,k) { return m[k]*2; }
			var m=HashMap(); m["book"]="bad";
			begin { price(m,"missing"); } rescue KeyError (e) { print e.kind; }
			begin { price(m,"book"); } rescue KeyError { print 0; } rescue TypeError (e) { print e.kind; }
			begin { pop([]); } rescue IndexError (e) { print e.kind; }
			begin { assert false; } rescue AssertionError (e) { print e.kind; }
			class Box {}
			begin { Box().missing; } rescue PropertyError (e) { print e.kind; }
			class Owner { delegate box: Box; init() {} }
			begin { Owner(); } rescue TypeError (e) { print e.kind; }
			fun fail(x) { raise x; }
			var fake=Box(); fake.message="not an exception";
			begin { fail(fake); } rescue TypeError (e) { print e.kind; }`,
			"KeyError\nTypeError\nIndexError\nAssertionError\nPropertyError\nTypeError\nTypeError\n"},
		{"rethrow shields outage from fallback and preserves origin", `exception Offline;
fun fetch() { raise Offline("down"); }
fun load() {
    begin { fetch(); } rescue Offline { raise; } rescue (err) { print "rejected"; }
}
var original;
begin {
    begin { load(); } rescue (err) { original=err; print err.message; raise err; }
} rescue Offline (e) { print e==original; print e.function; print e.line; }`, "down\ntrue\nfetch\n2\n"},
		{"nested rescue restores current exception", `
			begin {
			    begin { missing; } rescue (err) {
			        begin { assert false; } rescue AssertionError { ignore; }
			        raise;
			    }
			} rescue NameError (err) { print err.kind; }`, "NameError\n"},
		{"wrapper bypasses siblings and filters never match causes", `exception Failed;
fun fetch() { missing; }
fun load() {
    begin { fetch(); } rescue NameError (err) { raise Failed("row", err); }
    rescue { print "sibling"; }
}
begin { load(); }
rescue NameError { print "cause matched"; }
rescue KeyError, Failed (e) {
    print e.message; print e.function; print e.line;
    print e.cause.kind; print e.cause.function; print e.cause.line;
}`, "row\nload\n4\nNameError\nfetch\n2\n"},
		{"last attempt succeeds and each loop resets the budget", `
			exception Timeout;
			var charges=0; var deliveries=0;
			for (var i=0; i<2; i=i+1) {
			    charges=charges+1; var attempts=0;
			    begin {
			        deliveries=deliveries+1; attempts=attempts+1;
			        if (attempts<4) raise Timeout("wait");
			    } rescue Timeout (err) { retry(3); }
			}
			print charges; print deliveries;`, "2\n8\n"},
		{"shared retry budget propagates last failure past siblings", `
			exception First; exception Last; var attempts=0;
			begin {
			    begin {
			        attempts=attempts+1;
			        if (attempts==1) raise First("first");
			        if (attempts<5) raise Last("last");
			    } rescue First { retry(2); } rescue Last { retry(2); } rescue { print "sibling"; }
			} rescue Last (err) { print err.message; }
			print attempts;`, "last\n3\n"},
	} {
		t.Run(test.name, func(t *testing.T) {
			for _, contracts := range []string{"-contracts=false", "-contracts=true"} {
				out, stderr := run(t, test.source, 0, contracts)
				if out != test.output || stderr != "" {
					t.Errorf("%s want stdout=%q; got stdout=%q stderr=%q", contracts, test.output, out, stderr)
				}
			}
		})
	}

	t.Run("stack is innermost first", func(t *testing.T) {
		out, stderr := run(t, `fun inner() { missing; }
fun outer() { inner(); }
begin { outer(); } rescue (e) { print e.stack[0]; print e.stack[1]; }`, 0)
		lines := strings.Split(strings.TrimSpace(out), "\n")
		if stderr != "" || len(lines) != 2 || !strings.Contains(lines[0], "inner") || !strings.Contains(lines[0], "1") || !strings.Contains(lines[1], "outer") || !strings.Contains(lines[1], "2") {
			t.Fatalf("stdout=%q stderr=%q", out, stderr)
		}
	})
	t.Run("multiline compile error points to opening quote", func(t *testing.T) {
		_, stderr := run(t, "var a = \"abc\n", 65)
		if stderr != "[line 1] Error: Unterminated string.\n  --> "+script+":1:9\n" {
			t.Fatal(stderr)
		}
	})
	t.Run("multiline lookup preserves legacy lines and provides precise frames", func(t *testing.T) {
		out, stderr := run(t, `fun f() {
 return HashMap()[
  "foo"
 ];
}
begin { f(); } rescue (e) {
  print e.line; print e.stack[0]; print e.frames[0].line; print e.frames[0].column;
}`, 0)
		if out != "4\n[line 4] in f()\n2\n9\n" || stderr != "" {
			t.Fatalf("stdout=%q stderr=%q", out, stderr)
		}
	})
	t.Run("unhandled cause chain reported once", func(t *testing.T) {
		out, stderr := run(t, `exception Failed;
fun fetch() { missing; }
begin { fetch(); } rescue (err) { raise Failed("import failed", err); }`, 70)
		want := "Failed: import failed\n  --> " + script + ":3:35\nCaused by:\n" +
			"NameError: Undefined variable 'missing'.\n  --> " + script + ":2:15\nStack trace:\n" +
			"  fetch()  " + script + ":2:15\n  script  " + script + ":3:9\n"
		if out != "" || stderr != want {
			t.Fatalf("stdout=%q stderr=%q, want stderr=%q", out, stderr, want)
		}
	})
	t.Run("automatic cause and fatal cleanup remain visible", func(t *testing.T) {
		const source = `class Tx {
  acquire() {}
  release(e) { require false; }
}
begin {
  begin { raise KeyError("order"); }
  rescue KeyError { use Tx() { raise NameError("log"); } }
} rescue NameError (e) { print e.cause.message; }`
		out, stderr := run(t, source, 70, "-contracts")
		if out != "" || !strings.HasPrefix(stderr, "NameError: log\n") ||
			!strings.Contains(stderr, "While handling:\nKeyError: order\n") ||
			!strings.Contains(stderr, "Cleanup also failed:\nContractViolation:") ||
			strings.Count(stderr, "KeyError: order") != 1 {
			t.Fatalf("stdout=%q stderr=%q", out, stderr)
		}
		out, stderr = run(t, source, 0, "-contracts=false")
		if out != "order\n" || stderr != "" {
			t.Fatalf("stdout=%q stderr=%q", out, stderr)
		}
	})
	t.Run("bare rethrow keeps the failing lookup and original call site", func(t *testing.T) {
		const source = `fun price(m) {
  return m[1] + m[2];
}
var m = HashMap(); m[1] = 10;
begin { price(m); } rescue KeyError (e) { print e.kind; raise; }`
		for _, debug := range []bool{false, true} {
			var flags []string
			want := "KeyError: Undefined map key.\n  --> " + script + ":2:17\n"
			if debug {
				flags = append(flags, "-debug")
				want += "  2 |   return m[1] + m[2];\n    |                 ^^^^\n"
			}
			want += "Stack trace:\n  price()  " + script + ":2:17\n  script  " + script + ":5:9\n"
			out, stderr := run(t, source, 70, flags...)
			if out != "KeyError\n" || stderr != want {
				t.Errorf("debug=%v stdout=%q stderr=%q, want stderr=%q", debug, out, stderr, want)
			}
		}
	})
	t.Run("trace executes recovery", func(t *testing.T) {
		out, stderr := run(t, `exception Lost; begin { raise Lost("gone"); } rescue Lost (e) { print e.message; }`, 0, "-trace")
		if stderr != "" || !strings.Contains(out, "OP_TRY") || !strings.Contains(out, "\ngone\n") || !strings.Contains(out, "OP_HALT") {
			t.Fatalf("stdout=%q stderr=%q", out, stderr)
		}
	})
	t.Run("doc tests load exception declarations without running script", func(t *testing.T) {
		out, stderr := run(t, `exception Offline;
exception Missing { init(key) { this.key=key; } }
exception family LookupFailure { Offline, Missing }
fun lookup() { begin { raise Offline("down"); } rescue Offline (e) { return e.message; } }
raise Offline("must not run");
/// assert lookup()=="down";
/// assert Missing("book").key=="book";
/// begin { raise Missing("book"); } rescue LookupFailure (e) { assert e.key=="book"; }`, 0, "-test")
		if out != "3 passed.\n" || stderr != "" {
			t.Fatalf("stdout=%q stderr=%q", out, stderr)
		}
	})

	for _, test := range []struct{ name, source, code string }{
		{"family covers specific", `exception family Lookup { KeyError, IndexError } begin {} rescue Lookup { print 1; } rescue KeyError { print 2; }`, "rescue Lookup"},
		{"ignore mixed family", `exception family Lookup { KeyError } begin {} rescue TypeError, Lookup { ignore; }`, "EH005"},
		{"unrelated rethrow", `exception family Lookup { KeyError, IndexError } begin {} rescue TypeError { raise; } rescue Lookup { print 1; }`, "EH004"},
		{"empty", `begin {} rescue {}`, "EH001"},
		{"comment only", `begin {} rescue KeyError { /* intentional */ }`, "EH001"},
		{"bare rethrow", `begin {} rescue KeyError { /* unchanged */ raise; }`, "EH004"},
		{"bound rethrow", `begin {} rescue (err) { raise err; }`, "EH004"},
		{"group rethrow", `begin {} rescue KeyError { raise; } rescue (err) { raise err; }`, "EH004"},
		{"ignore catch all", `begin {} rescue { ignore; }`, "EH005"},
		{"ignore bound catch all", `begin {} rescue (err) { ignore; }`, "EH005"},
		{"ignore after work", `begin {} rescue KeyError (err) { print err; ignore; }`, "EH005"},
		{"ignore before work", `begin {} rescue KeyError { ignore; print 1; }`, "EH005"},
		{"nested ignore", `begin {} rescue KeyError { { ignore; } }`, "EH005"},
		{"outside ignore", `ignore;`, "EH005"},
	} {
		t.Run(test.name, func(t *testing.T) {
			for _, flags := range [][]string{{}, {"-lint", "-contracts"}, {"-check", "-lint", "-contracts=false"}} {
				out, stderr := run(t, "print 42;\n"+test.source, 65, flags...)
				checkCompileLocations(t, stderr, script)
				if out != "" || !strings.Contains(stderr, "[line 2] Error") || strings.Count(stderr, test.code) != 1 || strings.Contains(stderr, "Warning:") {
					t.Errorf("flags=%v want one %s; got stdout=%q stderr=%q", flags, test.code, out, stderr)
				}
			}
		})
	}
	t.Run("check and lint are independent", func(t *testing.T) {
		const source = `fun fallback() { begin { return 1; } rescue { return 0; } }
fun worker() { begin { return 2; } rescue KeyError { retry; } }
fun bounded() { begin { return 3; } rescue KeyError { retry(1); } }
fun named() { begin { return 4; } rescue KeyError { return 0; } }
fun log() { begin { return 5; } rescue (err) { print err; raise; } }
print fallback()+worker()+bounded()+named()+log();`
		for _, tc := range []struct {
			flags  []string
			output string
			lint   bool
		}{{nil, "15\n", false}, {[]string{"-lint"}, "15\n", true}, {[]string{"-check"}, "", false}, {[]string{"-check", "-lint"}, "", true}} {
			out, stderr := run(t, source, 0, tc.flags...)
			if out != tc.output || (!tc.lint && stderr != "") || (tc.lint && (strings.Count(stderr, "Warning:") != 2 || !strings.Contains(stderr, "[line 1] Warning: EH002") || !strings.Contains(stderr, "[line 2] Warning: EH003"))) {
				t.Errorf("flags=%v stdout=%q stderr=%q", tc.flags, out, stderr)
			}
			if got, err := os.ReadFile(script); err != nil || string(got) != source {
				t.Fatalf("flags=%v changed input: %v", tc.flags, err)
			}
		}
	})
}

func TestExceptionFamilies(t *testing.T) {
	withCollectors(t, func(t *testing.T, vm *VM) {
		vm.stressGC = true
		for _, source := range []string{
			`exception Lost; exception Offline; exception Other;
			 exception family Delivery { Lost, Offline }
			 exception family Outage { Offline, TypeError }
			 var family="Smith"; class Person { init(family) { this.family=family; } }
			 assert Person(family).family=="Smith";`,
			`fun classify(e) {
			    begin { raise e; }
			    rescue Delivery (err) { assert err==e; return err.kind; }
			    rescue Outage { return "other outage"; }
			    rescue Other { return "unrelated"; }
			 }
			 assert classify(Lost("a"))=="Lost";
			 assert classify(Offline("b"))=="Offline";
			 assert classify(TypeError("c"))=="other outage";
			 assert classify(Other("d"))=="unrelated";`,
			`fun send(e) {
			    begin { raise e; }
			    rescue Lost { raise; }
			    rescue Delivery { return false; }
			 }
			 assert !send(Offline("down"));
			 var cause=KeyError("key"); var original=Lost("lost", cause); var caught=false;
			 begin { send(original); } rescue Delivery (e) {
			    caught=e==original and e.cause==cause and e.function=="send";
			 }
			 assert caught;`,
		} {
			if got := vm.Interpret(source); got != InterpretOK {
				t.Fatalf("Interpret = %v for %s", got, source)
			}
		}
	})
}

func TestExceptionFamilySubmissions(t *testing.T) {
	var vm VM
	for _, tc := range []struct {
		source string
		want   InterpretResult
	}{
		{`begin {} rescue F { print 1; }`, InterpretCompileError},
		{`exception family F { KeyError } print ;`, InterpretCompileError},
		{`exception family F { IndexError }`, InterpretOK},
		{`begin { pop([]); } rescue F (err) { assert err.kind=="IndexError"; }`, InterpretOK},
		{`fun prior() { return Later; }`, InterpretOK},
		{`exception family Later { KeyError }`, InterpretCompileError},
		{`raise KeyError("stop"); exception Missing; exception family G { Missing }`, InterpretRuntimeError},
		{`begin {} rescue G { print 1; }`, InterpretCompileError},
		{`exception family G { KeyError }`, InterpretOK},
		{`exception family; begin { raise family("ok"); } rescue family { ignore; }`, InterpretOK},
	} {
		if got := vm.Interpret(tc.source); got != tc.want {
			t.Fatalf("Interpret = %v, want %v for %s", got, tc.want, tc.source)
		}
	}
}

func TestExceptionValidation(t *testing.T) {
	for _, source := range []string{
		`exception family F {}`,
		`exception family F { Unknown }`,
		`class C {} exception family F { C }`,
		`exception family F { KeyError, KeyError }`,
		`exception family F { KeyError } exception family F { IndexError }`,
		`exception family F { KeyError } exception family G { F }`,
		`{ exception family F { KeyError } }`,
		`const F=1; exception family F { KeyError }`,
		`exception family F { KeyError } var F=1;`,
		`exception family F { KeyError } raise F("bad");`,
		`exception family F { KeyError } print F;`,
		`exception family F { KeyError } fun f(x: F) {}`,
		`exception family F { KeyError } begin {} rescue F, KeyError { print 1; }`,
		`exception family F { KeyError, IndexError } begin {} rescue KeyError { ignore; } rescue F { ignore; }`,
		`exception family F { KeyError } begin {} rescue KeyError { raise; } rescue { print 1; } rescue F { print 2; }`,
		`begin {} rescue KeyErro { ignore; }`,
		`begin {} rescue Late { ignore; } exception Late;`,
		`class Normal {} begin {} rescue Normal { ignore; }`,
		`begin {} rescue KeyError, KeyError { ignore; }`,
		`begin {} rescue KeyError { ignore; } rescue KeyError { ignore; }`,
		`begin {} rescue (e) { print e; } rescue KeyError { ignore; }`,
		`exception Lost; Lost=nil;`,
		`{ exception Local; }`,
		`raise "bad";`,
		`class Normal {} raise Normal();`,
		`raise;`,
		`begin {} rescue { fun nested() { raise; } }`,
		`begin {} rescue { retry(0); }`,
		`begin {} rescue { retry(-1); }`,
		`begin {} rescue { retry(1.5); }`,
		`var n=2; begin {} rescue { retry(n); }`,
	} {
		var vm VM
		if got := vm.Interpret(source); got != InterpretCompileError {
			t.Errorf("expected compile error, got %v for %s", got, source)
		}
	}
}

func TestExceptionGC(t *testing.T) {
	withCollectors(t, func(t *testing.T, vm *VM) {
		vm.stressGC = true
		for _, source := range []string{
			`exception Lost; exception Wrapped; var saved;`,
			`fun fetch() { raise Lost("go"+"ne"); }
			 begin {
			     begin { fetch(); } rescue (e) { raise Wrapped("con"+"text", e); }
			 } rescue Wrapped (e) { saved=e; }
			 var fetch=nil;`,
			``,
			`begin { raise saved; } rescue Wrapped (e) {
			     assert e.message=="context"; assert e.cause.message=="gone";
			     assert e.cause.function=="fetch"; assert len(e.cause.stack)>0;
			 }`,
		} {
			if got := vm.Interpret(source); got != InterpretOK {
				t.Fatalf("Interpret = %v for %s", got, source)
			}
			vm.collectGarbage()
		}
	})
}
