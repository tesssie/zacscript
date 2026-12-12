package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// Keep multi-error compiler snapshots readable, but check that each error
// is immediately followed by its own location, on the reported line.
func checkCompileLocations(t *testing.T, stderr, path string) string {
	t.Helper()
	if !strings.Contains(stderr, "] Error") {
		return stderr
	}
	source := regexp.QuoteMeta(path)
	if path == "" {
		source = `<repl:[1-9][0-9]*>`
	}
	location := regexp.MustCompile(`^  --> ` + source + `:([1-9][0-9]*):[1-9][0-9]*$`)
	lines := strings.Split(stderr, "\n")
	var result []string
	for i := 0; i < len(lines); i++ {
		line := lines[i]
		result = append(result, line)
		if strings.HasPrefix(line, "[line ") && strings.Contains(line, "] Error") {
			i++
			if i >= len(lines) {
				t.Fatalf("missing location after %q", line)
			}
			match := location.FindStringSubmatch(lines[i])
			if match == nil || !strings.HasPrefix(line, "[line "+match[1]+"] Error") {
				t.Fatalf("bad location after %q: %q", line, lines[i])
			}
		}
	}
	return strings.Join(result, "\n")
}

func TestDelegationCLI(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	dir := t.TempDir()
	binary, script := filepath.Join(dir, "zacscript"), filepath.Join(dir, "forward.zac")
	if output, err := exec.CommandContext(ctx, "go", "build", "-o", binary, ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, output)
	}
	const engine = `class Engine {
		init(n) { this.speed = n; }
		start() { return this.speed; }
		setSpeed(n) { this.speed = n; return this; }
	}`
	const car = `class Car {
		delegate engine: Engine;
		init(e) { this.engine = e; }
		honk() { return "Beep"; }
	}`
	for _, test := range []struct {
		name, source, output, errorPart string
		status                          int
	}{
		{"forwarding return identity and separate calls", engine + car + `
			var car = Car(Engine(3));
			print car.setSpeed(5) == car.engine;
			car.setSpeed(7); print car.honk(); print car.start();
			begin { car.setSpeed(9).honk(); } rescue { print "engine has no honk"; }
			class Wrapped { delegate engine: Engine; init(e) { this.engine = e; }
				setSpeed(n) { this.engine.setSpeed(n); return this; } honk() { return "wrapped"; } }
			print Wrapped(Engine(1)).setSpeed(8).honk();`, "true\nBeep\n7\nengine has no honk\nwrapped\n", "", 0},
		{"saved calls follow replacement and own fields", engine + car + `
			var c = Car(Engine(3)); var saved = c.start; var indexed = c["st" + "art"];
			class Electric { start() { return 17; } setSpeed(n) { return this; } extra() { return 99; } }
			c.engine = Electric(); print saved(); print indexed(); print c["start"](); print saved;
			fun fake() { return 23; } c.engine.start = fake; print c.start(); print c.engine.start(); print saved();
			c.engine.start = nil; begin { c.start(); } rescue { print "not callable"; }
			delete(c.engine, "start"); print c.start();
			c.start = fake; print c.start(); delete(c, "start"); print c.start();
			begin { c.extra(); } rescue { print "not promised"; }
		`, "17\n17\n17\n<fn start>\n23\n23\n23\nnot callable\n17\n23\n17\nnot promised\n", "", 0},
		{"method lists and structural replacements", engine + `
			class Radio { start() { return 29; } play() { return 31; } }
			class Car { delegate radio: Radio; delegate engine: Engine (start);
				init(e, r) { this.engine = e; this.radio = r; } }
			class Fake { start() { return 41; } }
			var c = Car(Fake(), Radio()); print c.start(); print c.play();
			begin { c.setSpeed(3); } rescue { print "filtered"; }
			c.engine = Radio(); print c.start();
		`, "41\n31\nfiltered\n29\n", "", 0},
		{"nested lookup nearest wins and shared paths stay ambiguous", `
			class Battery { charge() { return 7; } owner() { return this; } }
			class Engine { delegate battery: Battery; init(b) { this.battery = b; } start() { return 11; } }
			class Radio { charge() { return 13; } }
			class Car { delegate engine: Engine (charge, owner); delegate radio: Radio; init(e,r) { this.engine=e; this.radio=r; } }
			var b = Battery(); var e = Engine(b); var c=Car(e, Radio()); print c.charge(); print c.owner() == b;
			class Shared { delegate left: Engine; delegate right: Engine; init(e) { this.left=e; this.right=e; } }
			var shared = Shared(e); begin { shared.charge(); } rescue { print "two paths"; }
			class Listed { delegate left: Engine (charge); delegate right: Engine; init(e) { this.left=e; this.right=e; } }
			var listed = Listed(e); print listed.charge();
			begin { listed.start(); } rescue { print "unexpected"; } // right still forwards start
			class Filtered { delegate engine: Engine (start); init(e) { this.engine=e; } }
			begin { Filtered(e).charge(); } rescue { print "deep filtered"; }
		`, "13\ntrue\ntwo paths\n7\ndeep filtered\n", "", 0},
		{"ambiguity stays local to the requested name", `
			class Engine { start() { return 3; } rev() { return 5; } }
			class Motor { start() { return 7; } }
			class Car { delegate engine: Engine; delegate motor: Motor; init(e,m) { this.engine=e; this.motor=m; } }
			var c=Car(Engine(),Motor()); print c.rev();
			begin { c.start(); } rescue { print "ambiguous"; }
			begin { c["st"+"art"](); } rescue { print "computed ambiguous"; }
			print c.motor.start(); c.start=c.engine.start; print c.start(); delete(c,"start");
			class Fleet { delegate car: Car; init(c) { this.car=c; } }
			var fleet=Fleet(c); print fleet.rev();
			begin { fleet.start(); } rescue { print "deep ambiguous"; }
			class Override { delegate engine: Engine; delegate motor: Motor; init(e,m) { this.engine=e; this.motor=m; }
				start() { return this.motor.start()+11; } }
			print Override(Engine(),Motor()).start();
		`, "5\nambiguous\ncomputed ambiguous\n7\n3\n5\ndeep ambiguous\n18\n", "", 0},
		{"failed assignments preserve delegates and forbid loops", engine + car + `
			var c = Car(Engine(3)); var n = 0; var none;
			begin { c.engine = none; } rescue { n=n+1; }
			begin { c["engine"] = "V8"; } rescue { n=n+1; }
			begin { delete(c, "engine"); } rescue { n=n+1; }
			class Wrong { start() {} }
			begin { c.engine = Wrong(); } rescue { n=n+1; }
			begin { c.engine = c; } rescue { n=n+1; }
			class Loop { delegate car: Car; init(c) { this.car=c; } }
			var loop = Loop(c); begin { c.engine = loop; } rescue { n=n+1; }
			c.engine.owner = c; print n; print c.start();
			var saved = c.start; c.engine.start = saved;
			begin { saved(); } rescue { print "recursive field"; }
		`, "6\n3\nrecursive field\n", "", 0},
		{"half-built objects and recovery", engine + `
			var leaked;
			class Car { delegate engine: Engine;
				init(e) { leaked=this; this.start(); this.engine=e; } }
			begin { Car(Engine(2)); } rescue { print "early call"; }
			begin { leaked.start(); } rescue { print "escaped"; }
			leaked.engine=Engine(47); print leaked.start();
			class Empty { delegate engine: Engine; init() { return; } }
			begin { Empty(); } rescue { print "unset at return"; }
			class Leaked { delegate engine: Engine; init(fail) { leaked=this; if (fail) missing; } }
			begin { Leaked(true); } rescue NameError { ignore; }
			begin { leaked.init(false); } rescue { print "direct init checks"; }
			var init=leaked.init; begin { init(false); } rescue { print "saved init checks"; }
			class Repair { delegate engine: Engine; init() {
				begin { this.start(); } rescue { this.engine=Engine(53); retry; } } }
			print Repair().start();
		`, "early call\nescaped\n47\nunset at return\ndirect init checks\nsaved init checks\n53\n", "", 0},
		{"field reads are not promoted", engine + car + `var c=Car(Engine(3)); print c.speed;`, "", "forwards only methods to engine", 70},
		{"wrong type diagnostic", engine + car + `var c=Car(Engine(3)); c.engine=1;`, "", "Error at 'engine': Field 'engine' expects Engine, got num.", 65},
		{"wrong type diagnostic while running", engine + car + `var c=Car(Engine(3)); var m=HashMap(); m["v"]=1; c.engine=m["v"];`, "", "TypeError: Field 'engine' expects Engine, got num.", 70},
		{"missing method diagnostic", engine + car + `Car(Engine(3)).fly();`, "", "Engine has no method fly.", 70},
		{"missing listed method", engine + `class Car { delegate engine: Engine (fly); init(e) { this.engine=e; } }`, "", "Engine has no method fly.", 65},
		{"dynamic missing listed method", engine + `var Type=Engine; class Car { delegate engine: Type (fly); init(e) { this.engine=e; } }`, "", "Type has no method fly.", 70},
		{"rebound class contracts", `
			class Engine {}
			class Flying { fly() { return 61; } }
			fun replace() { Engine=Flying; }
			replace();
			class Car { delegate engine: Engine (fly); init(e) { this.engine=e; } }
			print Car(Engine()).fly();
			Engine=Flying;
			class Plane { delegate engine: Engine (fly); init(e) { this.engine=e; } }
			print Plane(Engine()).fly();
		`, "61\n61\n", "", 0},
		{"nested replacement uses ordinary calls", `
			class Battery { charge() { return 3; } }
			class Engine { delegate battery: Battery; init(b) { this.battery=b; } }
			class Car { delegate engine: Engine; init(e) { this.engine=e; } }
			class Fake { charge() { return 67; } }
			var c=Car(Fake()); print c.charge();
			fun charge() { return 71; } c.engine.charge=charge; print c.charge();
			c.engine=Engine(Battery()); c.engine.battery.charge=charge; print c.charge();
		`, "67\n71\n71\n", "", 0},
		{"non-class type", `var Engine=5; class Car { delegate engine: Engine; init(e) { this.engine=e; } }`, "", "Delegate type 'Engine' must be a class.", 70},
		{"no initializer", engine + `class Car { delegate engine: Engine; }`, "", "Car must define init to set engine.", 65},
		{"self type", `class Car { delegate engine: Car; init(e) { this.engine=e; } }`, "", "Car cannot delegate to itself.", 65},
		{"type required", `class Car { delegate engine; init() {} }`, "", "Expect ':' and a class name", 65},
		{"empty list", engine + `class Car { delegate engine: Engine (); init() {} }`, "", "Expect a method name in delegate list.", 65},
		{"initializer list", engine + `class Car { delegate engine: Engine (init); init() {} }`, "", "init cannot be forwarded.", 65},
		{"duplicate field", engine + `class Car { delegate engine: Engine; delegate engine: Engine; init() {} }`, "", "Duplicate delegate field", 65},
		{"duplicate list name", engine + `class Car { delegate engine: Engine (start,start); init() {} }`, "", "Duplicate method in delegate list.", 65},
		{"two lists", engine + `class Car { delegate a: Engine (start); delegate b: Engine (start); init() {} }`, "", "Car lists start for both a and b.", 65},
		{"class method after list", engine + `class Car { delegate e: Engine (start); init() {} start() {} }`, "", "Car defines start itself", 65},
		{"class method before list", engine + `class Car { start() {} init() {} delegate e: Engine (start); }`, "", "Car defines start itself", 65},
		{"reserved delegate", `var delegate=1;`, "", "Expect variable name.", 65},
		{"super is ordinary", `var super=7; class Box { super() { return 11; } } print super; print Box().super();`, "7\n11\n", "", 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			if err := os.WriteFile(script, []byte(test.source), 0600); err != nil {
				t.Fatal(err)
			}
			cmd := exec.CommandContext(ctx, binary, script)
			var out, stderr bytes.Buffer
			cmd.Stdout, cmd.Stderr = &out, &stderr
			cmd.Run()
			diagnostics := checkCompileLocations(t, stderr.String(), script)
			if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != test.status || out.String() != test.output ||
				(test.errorPart == "" && stderr.Len() != 0) || !strings.Contains(diagnostics, test.errorPart) ||
				(test.status == 70 && !strings.Contains(diagnostics, "\n  --> "+script+":")) ||
				// Each compile-error case has one mistake, so follow-on errors mean the parser lost its place.
				(test.status == 65 && strings.Count(diagnostics, "\n") != 1) {
				t.Fatalf("want exit=%d stdout=%q error=%q; got state=%v stdout=%q stderr=%q", test.status, test.output, test.errorPart, cmd.ProcessState, out.String(), stderr.String())
			}
		})
	}
	// A conflict is advisory until a call reaches it, and lint stays opt-in.
	source := `class Engine { start() {} }
class Car { delegate engine: Engine; delegate motor: Engine; init(e,m) { this.engine=e; this.motor=m; } }
print "declared";`
	if err := os.WriteFile(script, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	for _, lint := range []bool{false, true} {
		args := []string{script}
		if lint {
			args = append([]string{"-lint"}, args...)
		}
		cmd := exec.CommandContext(ctx, binary, args...)
		var out, stderr bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &stderr
		err := cmd.Run()
		if err != nil || out.String() != "declared\n" || (lint && !strings.Contains(stderr.String(), "Warning: Car delegates start to both engine and motor.")) || (!lint && stderr.Len() != 0) {
			t.Fatalf("lint=%v: err=%v stdout=%q stderr=%q", lint, err, out.String(), stderr.String())
		}
	}
}

func TestCLI(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	dir := t.TempDir()
	binary := filepath.Join(dir, "zacscript")
	if output, err := exec.CommandContext(ctx, "go", "build", "-o", binary, ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, output)
	}
	script := filepath.Join(dir, "example script.zac")
	if err := os.WriteFile(script, []byte("-(1 + 2) * 4 / 2 - 1\n"), 0600); err != nil {
		t.Fatal(err)
	}
	broken := filepath.Join(dir, "broken.zac")
	if err := os.WriteFile(broken, []byte("@"), 0600); err != nil {
		t.Fatal(err)
	}
	conditionalScript := filepath.Join(dir, "conditional.zac")
	if err := os.WriteFile(conditionalScript, []byte("false ? 1 : 2"), 0600); err != nil {
		t.Fatal(err)
	}
	empty := filepath.Join(dir, "empty.zac")
	if err := os.WriteFile(empty, nil, 0600); err != nil {
		t.Fatal(err)
	}
	whitespace := filepath.Join(dir, "whitespace.zac")
	if err := os.WriteFile(whitespace, []byte(" \t\r\n\n"), 0600); err != nil {
		t.Fatal(err)
	}
	comments := filepath.Join(dir, "comments.zac")
	if err := os.WriteFile(comments, []byte("// first comment\n \t// final comment"), 0600); err != nil {
		t.Fatal(err)
	}
	blockComments := filepath.Join(dir, "block-comments.zac")
	if err := os.WriteFile(blockComments, []byte("#!/usr/bin/env zacscript\n/* header\n   spans lines */\nprint 1 +/* inline */2;\nprint \"/* not */ // text\";\n/* outer /* inner */ print 3;\n"), 0600); err != nil {
		t.Fatal(err)
	}
	commentLines := filepath.Join(dir, "comment-lines.zac")
	if err := os.WriteFile(commentLines, []byte("/* one\ntwo\nthree */\nprint 1 + ;\n"), 0600); err != nil {
		t.Fatal(err)
	}
	unterminatedComment := filepath.Join(dir, "unterminated-comment.zac")
	if err := os.WriteFile(unterminatedComment, []byte("print 1;\n/* never\nclosed\n"), 0600); err != nil {
		t.Fatal(err)
	}
	lateShebang := filepath.Join(dir, "late-shebang.zac")
	if err := os.WriteFile(lateShebang, []byte("print 1;\n#!/usr/bin/env zacscript\n"), 0600); err != nil {
		t.Fatal(err)
	}
	recovery := filepath.Join(dir, "recovery.zac")
	if err := os.WriteFile(recovery, []byte("print 1 + ;\nprint 2\nprint 3 + ;\n"), 0600); err != nil {
		t.Fatal(err)
	}
	typo := filepath.Join(dir, "typo.zac")
	if err := os.WriteFile(typo, []byte("var ooops;\nprint oops;\n"), 0600); err != nil {
		t.Fatal(err)
	}
	functions := filepath.Join(dir, "functions.zac")
	if err := os.WriteFile(functions, []byte("fun fib(n) { if (n < 2) return n; return fib(n - 2) + fib(n - 1); }\nprint fib(10);\nprint clock() >= 0;\n"), 0600); err != nil {
		t.Fatal(err)
	}
	functionError := filepath.Join(dir, "function-error.zac")
	if err := os.WriteFile(functionError, []byte("fun outer() { inner(); }\nfun inner() {\n  return missing + 1;\n}\nouter();\n"), 0600); err != nil {
		t.Fatal(err)
	}
	lateConstant := filepath.Join(dir, "late-constant.zac")
	if err := os.WriteFile(lateConstant, []byte("fun reset() { LIMIT = 0; }\nconst LIMIT = 3;\n"), 0600); err != nil {
		t.Fatal(err)
	}
	foldedConstant := filepath.Join(dir, "folded-constant.zac")
	if err := os.WriteFile(foldedConstant, []byte("const HOUR = 60 * 60;\nprint HOUR;\n"), 0600); err != nil {
		t.Fatal(err)
	}
	failedAssert := filepath.Join(dir, "failed-assert.zac")
	brokenContract := filepath.Join(dir, "broken-contract.zac")
	if err := os.WriteFile(brokenContract, []byte(`/// assert wrong(3) == 3;
fun wrong(n) { ensure result > n; return n; }
print wrong(3);`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(failedAssert, []byte("var balance = 5;\nassert balance >=\n  10;\nprint 99;\n"), 0600); err != nil {
		t.Fatal(err)
	}
	docTests := filepath.Join(dir, "doc-tests.zac")
	if err := os.WriteFile(docTests, []byte(`/// Returns the 2% fee.
/// assert fee(100) == 2;
fun fee(amount) { return amount * 0.02; }
const LIMIT = 10 * 100;
class Account {
  init(owner) { this.balance = 0; }
  /// assert Account("Zac").balance == 0;
  deposit(amount) { this.balance = this.balance + amount; }
}
/// var a = Account("Zac"); a.deposit(50); assert a.balance == 50;
/// assert LIMIT == 1000, "constants are visible";
/// assertion examples like this line are documentation.
var price = 250;
print "/// assert false;";
/* /// assert false; */
print fee(price);
`), 0600); err != nil {
		t.Fatal(err)
	}
	failingDocTests := filepath.Join(dir, "failing-doc-tests.zac")
	if err := os.WriteFile(failingDocTests, []byte(`/// assert fee(100) == 2;
/// assert fee(50) == 2;
fun fee(amount) { return amount * 0.02; }
var price = 250;
fun total() { return price + fee(price); }
/// assert total() == 255;
/// var shared = 1; assert shared == 1;
/// assert shared == 1, "each test starts fresh";
/// assert nosuch(;
`), 0600); err != nil {
		t.Fatal(err)
	}
	brokenDocTests := filepath.Join(dir, "broken-doc-tests.zac")
	if err := os.WriteFile(brokenDocTests, []byte("/// assert true;\nvar x = 1\nprint x;\n"), 0600); err != nil {
		t.Fatal(err)
	}
	typeErrors := filepath.Join(dir, "type-errors.zac")
	if err := os.WriteFile(typeErrors, []byte(`fun fee(amount: num): num { return amount * 0.02; }
var count = 5;
count = "five";
fee("ten");
fee(1, 2);
print "Score: " + 95;
var total: num;
class Engine { start() { return "vroom"; } }
class Car { delegate engine: Engine; init() { this.engine = Engine(); } reset() { this.engine = nil; } }
var car = Car();
car.engine = "V8";
car = "a car";
fun bad(): str { return 1; }
class Account { init(): num { this.balance = 0; } }
fee = 3;
{ var local = true; local = 1; }
var flexible; flexible = 1; flexible = "ok";
var str = 1;
`), 0600); err != nil {
		t.Fatal(err)
	}
	typeChecks := filepath.Join(dir, "type-checks.zac")
	if err := os.WriteFile(typeChecks, []byte(`var m = HashMap(); m["s"] = "text"; m["n"] = 3;
fun fee(amount: num): num { return amount * 0.02; }
print fee(m["n"]);
begin { fee(m["s"]); } rescue { print "argument"; }
fun half(n): num { if (n > 0) return n / 2; }
begin { half(-1); } rescue { print "implicit nil return"; }
fun echo(v): num? { return v; }
print echo(nil);
begin { echo("x"); } rescue { print "return"; }
{ var local = 1; begin { local = m["s"]; } rescue { print "fixed local"; } }
var g = 1;
fun setG(v) { g = v; }
begin { setG("x"); } rescue { print "fixed global"; }
class Engine { start() { return "vroom"; } }
class Car { delegate engine: Engine; init() { this.engine = Engine(); } }
class Toy { squeak() { return 1; } }
fun service(e: Engine) { return e.start(); }
print service(Car());
m["toy"] = Toy();
begin { service(m["toy"]); } rescue { print "class type"; }
class Account { init(owner: str) { this.owner = owner; } }
Account(m["n"]);
`), 0600); err != nil {
		t.Fatal(err)
	}
	lists := filepath.Join(dir, "lists.zac")
	if err := os.WriteFile(lists, []byte(`var cart = ["tea", "milk"];
push(cart, "bread");
cart[1] = "oat milk";
print len(cart);
print cart;
print pop(cart);
insert(cart, 0, "coffee");
insert(cart, 2, "jam");
print remove(cart, 1);
print cart;
var shared = cart; push(shared, "cake"); print cart[3];
print [1, [2, 3]] == [1, [2, 3]];
print [1, 2] == [2, 1];
print [1, "a", nil, true, HashMap(), [], ];
var self = []; push(self, self); print self; print self == self;
var grow = [1]; var seen = 0;
for (var x in grow) { seen = seen + 1; if (len(grow) < 4) push(grow, x + 1); }
print seen;
for (var i in [1, 2, 3]) { if (i == 2) next; print i; }
fun total(prices: [num]): num { var sum = 0; for (var p in prices) { sum = sum + p; } return sum; }
print total([1.5, 2.5]) + total([]);
var calls = [clock, len]; print calls[1]([1, 2, 3]);
class Engine { start() { return "vroom"; } }
class Car { delegate engine: Engine; init() { this.engine = Engine(); } }
var engines: [Engine] = []; push(engines, Car()); print engines[0].start();
`), 0600); err != nil {
		t.Fatal(err)
	}
	listErrors := filepath.Join(dir, "list-errors.zac")
	if err := os.WriteFile(listErrors, []byte(`var prices = [1.5, 2.0];
push(prices, "tea");
prices[0] = "free";
var first = prices[0]; first = "x";
var cart: [str] = [1];
prices["a"];
insert(prices, "0", 1);
push(5, 1);
for (var x in 5) {}
const L = [1];
fun names(): [str] { return [1]; }
pop(prices, 1);
`), 0600); err != nil {
		t.Fatal(err)
	}
	listChecks := filepath.Join(dir, "list-checks.zac")
	if err := os.WriteFile(listChecks, []byte(`var xs = [10, 20, 30];
var m = HashMap(); m["s"] = "x"; m["i"] = 3; m["half"] = 0.5;
begin { xs[m["i"]]; } rescue { print "past the end"; }
begin { xs[m["half"]]; } rescue { print "fraction"; }
begin { xs[m["i"]] = 1; } rescue { print "cannot grow by index"; }
begin { pop([]); } rescue { print "empty pop"; }
fun addAnything(list, v) { push(list, v); }
begin { addAnything(xs, "tea"); } rescue { print "typed list keeps its type"; }
var loose = [1, "a"]; addAnything(loose, nil); print loose;
fun total(prices: [num]): num { return 0; }
begin { total(loose); } rescue { print "flexible list is not [num]"; }
begin { for (var v in m["s"]) {} } rescue { print "loop over a non-list"; }
xs[-1];
`), 0600); err != nil {
		t.Fatal(err)
	}
	invalidReturn := filepath.Join(dir, "invalid-return.zac")
	if err := os.WriteFile(invalidReturn, []byte("return 42;"), 0600); err != nil {
		t.Fatal(err)
	}
	const traceOutput = "" +
		"stack:\n0000    1 OP_CONSTANT         0 '2'\n" +
		"stack: [ 2 ]\n0002    2 OP_RETURN\n2\n"
	const notEqualTrace = "" +
		"stack:\n0000    1 OP_CONSTANT         0 '2'\n" +
		"stack: [ 2 ]\n0002    | OP_CONSTANT         1 '3'\n" +
		"stack: [ 2 ] [ 3 ]\n0004    | OP_NOT_EQUAL\n" +
		"stack: [ true ]\n0005    2 OP_RETURN\ntrue\n"
	var manyLocals strings.Builder
	manyLocals.WriteString("{ ")
	for i := range 257 {
		fmt.Fprintf(&manyLocals, "var v%d = %d; ", i, i)
	}
	manyLocals.WriteString("print v255 = v256 + 1; print v256 = v255 + 1; print v256; } { var v0 = 42; print v0; }\n")
	var wideFunction strings.Builder
	wideFunction.WriteString("fun wide(a, b) { ")
	for i := range 257 {
		fmt.Fprintf(&wideFunction, "var v%d = %d; ", i, i)
	}
	wideFunction.WriteString("v255 = v256 + 1; return a * 1000 + b * 100 + v255 + v256; } print 10 + wide(2, 3);\n")
	parameters, arguments := make([]string, 256), make([]string, 256)
	for i := range parameters {
		parameters[i], arguments[i] = fmt.Sprintf("p%d", i), fmt.Sprint(i+1)
	}
	for _, test := range []struct {
		name       string
		args       []string
		input      string
		status     int
		stdout     string
		stderrPart string
	}{
		{"REPL EOF", nil, "", 0, "> \n", ""},
		{"REPL ignores blank and comment-only lines", nil, "\n \t\r\n// comment\n2\n", 0, "> > > > 2\n> \n", ""},
		{"REPL final comment without newline", nil, "// comment", 0, "> \n", ""},
		{"trace empty input preserves EOF line", []string{"-trace"}, "\n", 0, "> stack:\n0000    2 OP_HALT\n> \n", ""},
		{"REPL continues after errors", nil, "@\n1\n", 0, "> > 1\n> \n", "[line 1] Error: Unexpected character.\n"},
		{"REPL rejects incomplete expressions", nil, "1 + // missing operand\n2\n", 0, "> > 2\n> \n", "[line 2] Error at end: Expect expression.\n"},
		{"REPL final unterminated line", nil, "1", 0, "> 1\n\n", ""},
		{"REPL long line", nil, strings.Repeat(" ", 70*1024) + "1\n", 0, "> 1\n> \n", ""},
		{"arithmetic script", []string{script}, "", 0, "-7\n", ""},
		{"standalone conditional script", []string{conditionalScript}, "", 0, "2\n", ""},
		{"end-to-end Zacscript smoke script", []string{filepath.Join("testdata", "smoke.zac")}, "", 0,
			"PASS values, scopes and control flow\n" +
				"PASS functions and returns\n" +
				"PASS classes, methods and fields\n" +
				"PASS method forwarding\n" +
				"PASS HashMaps\n" +
				"PASS errors, rescue and retry\n" +
				"PASS types\n" +
				"PASS lists\n" +
				"PASS allocation pressure and retained graphs\n" +
				"70\nALL CHECKS PASSED\n", ""},
		{"operator precedence and associativity", nil, "-2 * 3 + 24 / 4 / 2 - 1\n", 0, "> -4\n> \n", ""},
		{"long constant instruction", nil, strings.Repeat("1 + ", 256) + "1\n", 0, "> 257\n> \n", ""},
		{"trace executes source", []string{"-trace"}, "2\n", 0, "> " + traceOutput + "> \n", ""},
		{"Boolean and nil literals", nil, "true\nfalse\nnil\n", 0, "> true\n> false\n> nil\n> \n", ""},
		{"truthiness", nil, "!nil\n!false\n!true\n!0\n!!42\n", 0, "> true\n> true\n> false\n> false\n> true\n> \n", ""},
		{"logical operators short-circuit and preserve operand values", nil, "var x = 0; print nil and (x = 1); print \"ready\" or (x = 2); print x; print true and (x = 3); print false or (x = 4); print x;\n", 0, "> nil\nready\n0\n3\n4\n4\n> \n", ""},
		{"logical precedence and expression result", nil, "true or false and missing\nfalse or 2 == 2 and 3 + 4\nvar x; x = false or nil or 0; print x;\n", 0, "> true\n> 7\n> 0\n> \n", ""},
		{"logical operators in loop and branch conditions", nil, "for (var i = 0; i < 3 and true; i = i + 1) { if (i == 1 or i == 2) print i; }\n", 0, "> 1\n2\n> \n", ""},
		{"comparison and equality precedence", nil, "1 + 2 * 3 >= 7 == true\n2 <= 2\n3 < 2\n4 > 3\n", 0, "> true\n> true\n> false\n> true\n> \n", ""},
		{"equality across types", nil, "nil == nil\ntrue == true\ntrue == false\n0 == false\n1 != true\n2 != 2\n", 0, "> true\n> true\n> false\n> false\n> true\n> false\n> \n", ""},
		{"NaN ordered comparisons", nil, "0 / 0 <= 1\n0 / 0 >= 1\n", 0, "> false\n> false\n> \n", ""},
		{"arithmetic type error and recovery", nil, "1 + true\n2 + 2\n", 0, "> > 4\n> \n", "[line 1] Error at '+': Operands must be two numbers or two strings.\n"},
		{"negation type error", nil, "-nil\n", 0, "> > \n", "[line 1] Error at '-': Operand must be a number.\n"},
		{"comparison type error", nil, "false < 1\n", 0, "> > \n", "[line 1] Error at '<': Operands must be numbers.\n"},
		{"operator type errors on unknown values happen while running", nil, "var m = HashMap(); m[\"t\"] = true; m[\"s\"] = \"hi\";\nm[\"t\"] + 1\n-m[\"t\"]\nm[\"t\"] < 1\nm[\"s\"] - 1\n", 0, "> > > > > > \n", "" +
			"TypeError: Operands must be two numbers or two strings.\n  --> <repl:2>:1:8\n" +
			"TypeError: Operand must be a number.\n  --> <repl:3>:1:1\n" +
			"TypeError: Operands must be numbers.\n  --> <repl:4>:1:8\n" +
			"TypeError: Operands must be numbers.\n  --> <repl:5>:1:8\n"},
		{"inequality uses a single instruction", []string{"-trace"}, "2 != 3\n", 0, "> " + notEqualTrace + "> \n", ""},
		{"strings and concatenation", nil, "\"hi\" + \"!\"\n\"\" + \"café\"\n", 0, "> hi!\n> café\n> \n", ""},
		{"functions in scripts", []string{functions}, "", 0, "55\ntrue\n", ""},
		{"function errors include the call stack", []string{functionError}, "", 70, "", fmt.Sprintf(
			"NameError: Undefined variable 'missing'.\n  --> %[1]s:3:10\nStack trace:\n"+
				"  inner()  %[1]s:3:10\n  outer()  %[1]s:1:15\n  script  %[1]s:5:1\n", functionError)},
		{"REPL call retains the defining submission", nil, "fun lookup(m) { return m[1]; }\nlookup(HashMap())\n", 0, "> > > \n",
			"KeyError: Undefined map key.\n  --> <repl:1>:1:24\nStack trace:\n  lookup()  <repl:1>:1:24\n  script  <repl:2>:1:1\n"},
		{"top-level return fails compilation", []string{invalidReturn}, "", 65, "", "Error at 'return': Cannot return from top-level code."},
		{"functions return values without printing them implicitly", nil, "fun subtract(a, b) { var result = a - b; return result; } print 100 + subtract(9, 2) * 3; print subtract; var alias = subtract; print alias(3, 10); subtract(1, 2);\n", 0, "> 121\n<fn subtract>\n-7\n> \n", ""},
		{"bare and implicit returns produce nil", nil, "fun bare() { return; print 99; } fun empty() {} print bare(); print empty();\n", 0, "> nil\nnil\n> \n", ""},
		{"functions persist across REPL submissions and survive errors", nil, "fun double(n) { return n * 2; }\ndouble(4)\ndouble()\ndouble(5)\n", 0, "> > 8\n> > 10\n> \n", "[line 1] Error at ')': Expected 1 arguments but got 0."},
		{"calls through flexible variables check arity while running", nil, "fun double(n) { return n * 2; } var f; f = double;\nf()\n", 0, "> > > \n", "TypeError: Expected 1 arguments but got 0."},
		{"mutual recursion and separate call-local storage", nil, "fun even(n) { if (n == 0) return true; return odd(n - 1); } fun odd(n) { if (n == 0) return false; return even(n - 1); } print even(7); fun pair(a, b) { return a * 10 + b; } fun first() { var a = pair(2, 3); var b = pair(4, 5); return a * 100 + b; } print first();\n", 0, "> false\n2345\n> \n", ""},
		{"first-class functions in returns, arguments and fields", nil, "fun make() { fun inner(x) { return x + 1; } return inner; } fun apply(f, x) { return f(x); } print make()(4); class Box {} var b = Box(); b.fn = make(); print apply(b.fn, 8); print b.fn == b.fn; print b.fn == make;\n", 0, "> 5\n9\ntrue\nfalse\n> \n", ""},
		{"function arguments evaluate left to right before arity checks", nil, "var n = 0; fun pair(a, b) { return a * 10 + b; } print pair(n = n + 1, n = n + 1); var p; p = pair; begin { p(n = 7); } rescue { print n; }\n", 0, "> 12\n7\n> \n", ""},
		{"function return unwinds scopes and protected regions", nil, "fun early(n) { begin { for (var i = 0; i < 3; i = i + 1) { switch (i) { case 1: { var x = n + i; return x; } } } } rescue { return 99; } } print early(5); begin { missing; } rescue { print 7; }\n", 0, "> 6\n7\n> \n", ""},
		{"rescue unwinds failed callees and preserves caller locals", nil, "fun fail() { return missing; } fun outer() { var kept = 7; begin { fail(); } rescue { return kept; } } print outer(); begin { fail(); } rescue { print 8; } print outer();\n", 0, "> 7\n8\n7\n> \n", ""},
		{"retry reinstalls handlers across function calls", nil, "var attempts = 0; fun work() { attempts = attempts + 1; if (attempts < 3) return missing; return 9; } fun wrapper() { begin { return work(); } rescue { retry; } } print wrapper(); print attempts;\n", 0, "> 9\n3\n> \n", ""},
		{"recursive overflow is recoverable", nil, "fun recurse() { recurse(); } begin { recurse(); } rescue { print \"caught\"; } print 4;\n", 0, "> caught\n4\n> \n", ""},
		{"unhandled recursive overflow survives in the REPL", nil, "fun recurse() { recurse(); } recurse();\nprint 4;\n", 0, "> > 4\n> \n", "StackOverflowError: Stack overflow."},
		{"function-local slots use the caller-relative base", nil, wideFunction.String(), 0, "> 2823\n> \n", ""},
		{"255 parameters and arguments", nil, "fun maximum(" + strings.Join(parameters[:255], ",") + ") { return p0 * 1000 + p254; } print maximum(" + strings.Join(arguments[:255], ",") + ");\n", 0, "> 1255\n> \n", ""},
		{"255 method parameters leave room for this", nil, "class Maximum { init(value) { this.value = value; } method(" + strings.Join(parameters[:255], ",") + ") { return this.value + p0 * 1000 + p254; } } var m = Maximum(8); print m.method(" + strings.Join(arguments[:255], ",") + "); var bound = m.method; print bound(" + strings.Join(arguments[:255], ",") + ");\n", 0, "> 1263\n1263\n> \n", ""},
		{"256 parameters are rejected", nil, "fun excessive(" + strings.Join(parameters, ",") + ") {}\n", 0, "> > \n", "Cannot have more than 255 parameters."},
		{"256 arguments are rejected", nil, "fun excessive() {} excessive(" + strings.Join(arguments, ",") + ");\n", 0, "> > \n", "Cannot have more than 255 arguments."},
		{"clock is a first-class monotonic native", nil, "var now = clock; var start = now(); print now() >= start; { var clock = 7; print clock; } print clock;\n", 0, "> true\n7\n<native fn>\n> \n", ""},
		{"clock validates arity", nil, "clock(1);\n", 0, "> > \n", "[line 1] Error at ')': Expected 0 arguments but got 1."},
		{"built-in arity is checked while running through a flexible variable", nil, "var c; c = clock; c(1);\n", 0, "> > \n", "TypeError: Expected 0 arguments but got 1."},
		{"parameters and body locals share a scope", nil, "fun duplicate(a) { var a; }\n", 0, "> > \n", "Already a variable with this name in this scope."},
		{"duplicate parameters", nil, "fun duplicate(a, a) {}\n", 0, "> > \n", "Already a variable with this name in this scope."},
		{"nested functions cannot capture locals before closures", nil, "var captured = 99; fun outer() { var captured = 1; fun inner() { return captured; } }\n", 0, "> > \n", "Cannot capture an enclosing local variable before closures are supported."},
		{"function cannot jump to an enclosing loop", nil, "while (false) { fun invalid() { next; } }\n", 0, "> > \n", "Cannot use 'next' outside a loop."},
		{"function cannot retry an enclosing rescue", nil, "begin {} rescue { fun invalid() { retry; } }\n", 0, "> > \n", "Cannot use 'retry' outside a rescue block."},
		{"return requires a semicolon", nil, "fun invalid() { return 1 }\n", 0, "> > \n", "Expect ';' after return value."},
		{"HashMap keys, nil entries and live length", nil, `var m = HashMap(); print len(m); m["x"] = nil; print has(m, "x"); print m["x"]; print len(m); m["x"] = 7; print len(m); m[1] = 3; m["1"] = 5; m[true] = 11; m[nil] = 13; print m[1] + m["1"] + m[true] + m[nil]; m[-0] = 17; print m[0]; print delete(m, "x"); print delete(m, "x"); print len(m); m["x"] = 9; print len(m);` + "\n", 0, "> 0\ntrue\nnil\n1\n1\n32\n17\ntrue\nfalse\n5\n6\n> \n", ""},
		{"HashMap aliases, cycles and callable entries", nil, `class Person { greet() { return "hello"; } } var m = HashMap(); var alias = m; m["self"] = m; m["child"] = HashMap(); m["child"]["n"] = 4; m["fn"] = Person().greet; print alias == m; print m == HashMap(); print m["self"] == m; print m["child"]["n"] = 8; print m["fn"](); var fn = m["fn"]; print fn(); print m;` + "\n", 0, "> true\nfalse\ntrue\n8\nhello\nhello\n<HashMap>\n> \n", ""},
		{"HashMap missing key rescue and retry", nil, `var m = HashMap(); begin { print m["answer"]; } rescue { m["answer"] = 42; retry; } print delete(m, "answer"); print has(m, "answer");` + "\n", 0, "> 42\ntrue\nfalse\n> \n", ""},
		{"HashMap missing key diagnostic and REPL reuse", nil, "var m = HashMap(); print m[1];\nprint len(m);\n", 0, "> > 0\n> \n", "KeyError: Undefined map key."},
		{"HashMap rejects NaN in all key operations", nil, `var m = HashMap(); var n = 0 / 0; var caught = 0; begin { m[n] = 1; } rescue { caught = caught + 1; } begin { m[n]; } rescue { caught = caught + 1; } begin { has(m, n); } rescue { caught = caught + 1; } begin { delete(m, n); } rescue { caught = caught + 1; } begin { m[n](); } rescue { caught = caught + 1; } print caught; print len(m);` + "\n", 0, "> 5\n0\n> \n", ""},
		{"HashMap rejects object keys", nil, "var m = HashMap(); m[HashMap()] = 1;\n", 0, "> > \n", "TypeError: Map keys must be strings, numbers, booleans, or nil."},
		{"HashMap constructor arity", nil, "HashMap(1);\n", 0, "> > \n", "[line 1] Error at ')': Expected 0 arguments but got 1."},
		{"HashMap helper types", nil, "len(nil);\n", 0, "> > \n", "TypeError: Argument to len must be a list or a HashMap."},
		{"HashMap has helper types", nil, "has(nil, 1);\n", 0, "> > \n", "TypeError: First argument to has must be a HashMap."},
		{"HashMap has helper arity", nil, "has(HashMap());\n", 0, "> > \n", "[line 1] Error at ')': Expected 2 arguments but got 1."},
		{"HashMap keeps fields separate", nil, "var m = HashMap(); print m.name;\n", 0, "> > \n", "TypeError: Only instances have properties."},
		{"HashMap builtins can be aliased and shadowed", nil, `var make = HashMap; var size = len; var contains = has; { var HashMap = 7; var has = 8; var len = 9; print HashMap + has + len; } var m = make(); print size(m); print contains(m, nil);` + "\n", 0, "> 24\n0\nfalse\n> \n", ""},
		{"classes, instances, aliasing and local class identity", nil, "class Pair {} print Pair; var p = Pair(); print p; var alias = p; alias.first = 3; p.second = 5; print p.first + p.second; print alias == p; print p == Pair(); var Original = Pair; { class Pair {} print Original == Pair; } print Original == Pair;\n", 0, "> Pair\nPair instance\n8\ntrue\nfalse\nfalse\ntrue\n> \n", ""},
		{"property chaining, setter results and precedence", nil, "class Box {} var b = Box(); b.child = Box(); print b.first = b.second = 7; print b.first + b.second; b.child.value = 3; print -b.child.value * 2; print (b.child.value = 4) + 1;\n", 0, "> 7\n14\n-6\n5\n> \n", ""},
		{"dynamic fields, existence and actual deletion", nil, "class Box {} var b = Box(); var n = 0; b[(n = n + 1) and \"slot\"] = 7; print n; print b[\"sl\" + \"ot\"]; var has = hasField; print has(b, \"slot\"); b.slot = nil; print has(b, \"slot\"); print delete(b, \"slot\"); print has(b, \"slot\"); print delete(b, \"slot\"); b[\"\"] = false; print b[\"\"]; b[\"class\"] = 9; print b[\"class\"];\n", 0, "> 1\n7\ntrue\ntrue\ntrue\nfalse\nfalse\nfalse\n9\n> \n", ""},
		{"missing properties can be rescued and retried", nil, "class Box {} var b = Box(); begin { print b.answer; } rescue { b.answer = 42; retry; } print delete(b, \"answer\"); begin { print b[\"answer\"]; } rescue { print \"missing\"; }\n", 0, "> 42\ntrue\nmissing\n> \n", ""},
		{"calls evaluate arguments before arity failure", nil, "class Box {} var n = 0; begin { Box(n = n + 1); } rescue { print n; } print Box();\n", 0, "> 1\nBox instance\n> \n", ""},
		{"field helpers are ordinary shadowable values", nil, "var check = hasField; { var hasField = 7; print hasField; } class Box {} var b = Box(); b.check = check; print b.check(b, \"check\"); print delete == hasField;\n", 0, "> 7\ntrue\nfalse\n> \n", ""},
		{"class constructor arity", nil, "class Box {} Box(1);\n", 0, "> > \n", "TypeError: Expected 0 arguments but got 1."},
		{"native helper arity", nil, "hasField(nil);\n", 0, "> > \n", "[line 1] Error at ')': Expected 2 arguments but got 1."},
		{"noncallable value", nil, "123();\n", 0, "> > \n", "TypeError: Can only call functions and classes."},
		{"missing field diagnostic", nil, "class Box {} print Box().absent;\n", 0, "> > \n", "PropertyError: Undefined property 'absent'.\n  --> <repl:1>:1:"},
		{"property get rejects noninstances", nil, "print 123.field;\n", 0, "> > \n", "TypeError: Only instances have properties."},
		{"property set rejects classes", nil, "class Box {} Box.field = 1;\n", 0, "> > \n", "TypeError: Only instances have fields."},
		{"dynamic fields require string names", nil, "class Box {} var b = Box(); b[1] = 2;\n", 0, "> > \n", "TypeError: Field name must be a string."},
		{"delete requires an instance or map", nil, "delete(nil, \"x\");\n", 0, "> > \n", "TypeError: First argument to delete must be an instance or HashMap."},
		{"native helpers require string names", nil, "class Box {} print hasField(Box(), 1);\n", 0, "> > \n", "TypeError: Field name must be a string."},
		{"property assignment respects surrounding precedence", nil, "class Box {} var b = Box(); 1 + b.field = 3;\n", 0, "> > \n", "Invalid assignment target."},
		{"indexed assignment respects surrounding precedence", nil, "class Box {} var b = Box(); 1 + b[\"field\"] = 3;\n", 0, "> > \n", "Invalid assignment target."},
		{"duplicate local class", nil, "{ class Box {} class Box {} }\n", 0, "> > \n", "Already a variable with this name in this scope."},
		{"methods and initializers use the correct receiver", nil, `class Person { init(name) { this.name = name; } greet(prefix) { return prefix + this.name; } } var a = Person("Ada"); var b = Person("Bea"); var greet = a.greet; var a = nil; print b.greet("Hi "); print greet("Hello "); b.other = greet; print b.other("Dear "); print greet;` + "\n", 0, "> Hi Bea\nHello Ada\nDear Ada\n<fn greet>\n> \n", ""},
		{"initializer bare and implicit returns preserve identity", nil, "class Box { init(value) { this.value = value; if (value == 1) return; } } var box = Box(1); print box.value; print box.init(2) == box; var init = box.init; print init(1) == box; print box.value; fun init() { return 7; } print init();\n", 0, "> 1\ntrue\ntrue\n1\n7\n> \n", ""},
		{"initializer cannot return a value", nil, "class Box { init() { return 1; } }\n", 0, "> > \n", "Cannot return a value from an initializer."},
		{"initializer validates argument count", nil, "class Box { init(value) {} } Box();\n", 0, "> > \n", "TypeError: Expected 1 arguments but got 0."},
		{"bound method validates argument count", nil, "class Box { method(a) {} } var method = Box().method; method();\n", 0, "> > \n", "TypeError: Expected 1 arguments but got 0."},
		{"dynamic method keys and field shadowing", nil, "class Box { method(a) { return a + 1; } } var b = Box(); var name = \"meth\" + \"od\"; print b[name](4); var method = b[name]; print method(8); b.method = clock; print b.method() >= 0; b.method = nil; begin { b.method(); } rescue { print \"shadowed\"; } print hasField(b, name); print delete(b, name); print hasField(b, name); print delete(b, name); print b.method(11);\n", 0, "> 5\n9\ntrue\nshadowed\ntrue\ntrue\nfalse\nfalse\n12\n> \n", ""},
		{"invocation and explicit retrieval evaluation order", nil, "class Box { method(value) { return 1; } } fun replacement(value) { return 2; } var b = Box(); print b.method(b.method = replacement); delete(b, \"method\"); print (b.method)(b.method = replacement); delete(b, \"method\"); print b[\"method\"](b.method = replacement);\n", 0, "> 2\n1\n2\n> \n", ""},
		{"methods can recurse and return methods", nil, "class Math { sum(n) { if (n == 0) return 0; return n + this.sum(n - 1); } get() { return this.sum; } empty() {} } var m = Math(); print m.get()(4); print m.empty();\n", 0, "> 10\nnil\n> \n", ""},
		{"nested classes restore this context", nil, "class Outer { method() { class Inner { method() { return this; } } print Inner().method(); return this; } } print Outer().method();\n", 0, "> Inner instance\nOuter instance\n> \n", ""},
		{"this cannot be assigned", nil, "class Box { method() { this = 1; } }\n", 0, "> > \n", "Invalid assignment target."},
		{"this requires class context", nil, "class Box {} print this;\n", 0, "> > \n", "Cannot use 'this' outside of a class."},
		{"nested function cannot capture this", nil, "class Box { method() { fun inner() { return this; } } }\n", 0, "> > \n", "Cannot capture an enclosing local variable before closures are supported."},
		{"nested function inside initializer can return values", nil, "class Box { init() { fun value() { return 7; } this.value = value(); } } print Box().value;\n", 0, "> 7\n> \n", ""},
		{"method failure can retry and survive REPL reuse", nil, "class Box { get() { return this.value; } } var box = Box(); begin { print box.get(); } rescue { box.value = 19; retry; }\nbox.absent();\nprint box.get();\n", 0, "> 19\n> > 19\n> \n", "PropertyError: Undefined property 'absent'."},
		{"method declarations require a name", nil, "class Box { () {} }\n", 0, "> > \n", "Expect method name."},
		{"class methods require a receiver instance", nil, "class Box { method() {} } Box.method();\n", 0, "> > \n", "TypeError: Only instances have methods."},
		{"class declaration requires a name", nil, "class {}\n", 0, "> > \n", "Expect class name."},
		{"indexed access requires a closing bracket", nil, "class Box {} var b = Box(); print b[\"x\";\n", 0, "> > \n", "Expect ']' after field name."},
		{"call requires a closing parenthesis", nil, "class Box {} print Box(;\n", 0, "> > \n", "Expect expression."},
		{"string equality by text", nil, "(\"h\" + \"i\") == \"hi\"\n\"hi\" != \"Hi\"\n\"1\" == 1\n!\"\"\n", 0, "> true\n> true\n> false\n> false\n> \n", ""},
		{"mixed string addition", nil, "\"hi\" + 1\n", 0, "> > \n", "[line 1] Error at '+': Operands must be two numbers or two strings.\n"},
		{"non-additive string arithmetic", nil, "\"hi\" - \"h\"\n", 0, "> > \n", "[line 1] Error at '-': Operands must be numbers.\n"},
		{"empty script", []string{empty}, "", 0, "", ""},
		{"whitespace-only script", []string{whitespace}, "", 0, "", ""},
		{"comment-only script", []string{comments}, "", 0, "", ""},
		{"shebang, block, inline and unnested comments", []string{blockComments}, "", 0, "3\n/* not */ // text\n3\n", ""},
		{"block comments keep later line numbers", []string{commentLines}, "", 65, "", "[line 4] Error at ';': Expect expression.\n"},
		{"unterminated block comment", []string{unterminatedComment}, "", 65, "", "[line 2] Error: Unterminated block comment.\n"},
		{"shebang only on the first line", []string{lateShebang}, "", 65, "", "[line 2] Error: Unexpected '#'. Use // for comments.\n"},
		{"REPL ignores a shebang line", nil, "#!/usr/bin/env zacscript\n1 /* inline */ + 2\n", 0, "> > 3\n> \n", ""},
		{"block comments do not nest", nil, "/* a /* b */ c */\n", 0, "> > \n", "[line 1] Error at '/': Expect expression.\n"},
		{"hash is not a comment", nil, "print 1; # note\n", 0, "> > \n", "[line 1] Error: Unexpected '#'. Use // for comments.\n"},
		{"lexical errors fail scripts", []string{broken}, "", 65, "", "[line 1] Error: Unexpected character.\n"},
		{"recover at semicolon and print keyword", []string{recovery}, "", 65, "", "[line 1] Error at ';': Expect expression.\n[line 3] Error at 'print': Expect ';' after value.\n[line 3] Error at ';': Expect expression.\n"},
		{"lint suggests a declared global and still executes", []string{"-lint", typo}, "", 70, "", "[line 2] Warning: Undefined global 'oops'. Did you mean 'ooops'?\nNameError: Undefined variable 'oops'.\n  --> " + typo + ":2:7\n"},
		{"script lint is opt-in", []string{typo}, "", 70, "", "NameError: Undefined variable 'oops'.\n  --> " + typo + ":2:7\n"},
		{"lint skips REPL input", []string{"-lint"}, "var ooops;\nprint oops;\n", 0, "> > > \n", "NameError: Undefined variable 'oops'.\n  --> <repl:2>:1:7\n"},
		{"globals persist and can be redeclared", nil, "var greeting = \"Yess\";\ngreeting = greeting + \"f\";\nprint greeting;\nvar greeting; print greeting;\n", 0, "> > > Yessf\n> nil\n> \n", ""},
		{"global assignment produces a value", nil, "var a; var b; print a = b = 5; print b;\n", 0, "> 5\n5\n> \n", ""},
		{"local shadowing, assignment, and slot reuse", nil, "var a = 1; { var a = 2; { var b; print b = a = 3; } { var b; print b; } print a; } print a;\n", 0, "> 3\nnil\n3\n1\n> \n", ""},
		{"local slots across the byte boundary", nil, manyLocals.String(), 0, "> 257\n258\n258\n42\n> \n", ""},
		{"if executes one branch and cleans up before block locals", nil, "if (0) { var x = 1; print x; } else print 99; if (nil) print 99; else { var x = 2; print x; } if (false) print 99; { var x = 3; print x; }\n", 0, "> 1\n2\n3\n> \n", ""},
		{"else binds to the nearest if", nil, "if (true) if (false) print 99; else print 4;\n", 0, "> 4\n> \n", ""},
		{"while repeats and releases nested locals", nil, "{ var i = 0; while (i < 2) { var outer = i; i = i + 1; { var inner = i; print outer + inner; } } var done = 9; print done; }\n", 0, "> 1\n3\n9\n> \n", ""},
		{"for runs increment and scopes initializer local", nil, "{ var i = 99; for (var i = 0; i < 2; i = i + 1) { var x = i + 10; print x; } print i; }\n", 0, "> 10\n11\n99\n> \n", ""},
		{"nested loops work without a for increment", nil, "for (var i = 0; i < 2; i = i + 1) { var j = 0; for (; j < 2;) { j = j + 1; print i + j; } }\n", 0, "> 1\n2\n2\n3\n> \n", ""},
		{"for expression initializer and single statement body", nil, "var i; for (i = 0; i < 2; i = i + 1) print i;\n", 0, "> 0\n1\n> \n", ""},
		{"continue can be an identifier", nil, "{ var continue = 6; print continue; }\n", 0, "> 6\n> \n", ""},
		{"next runs for increment and releases nested locals", nil, "for (var i = 0; i < 3; i = i + 1) { var x = i + 10; { var y = x + 1; if (i == 1) next; print y; } }\n", 0, "> 11\n13\n> \n", ""},
		{"next targets the innermost loop through switch", nil, "for (var i = 0; i < 2; i = i + 1) { var j = 0; while (j < 2) { j = j + 1; switch (j) { case 1: next; } print i + j; } print i; }\n", 0, "> 2\n0\n3\n1\n> \n", ""},
		{"next in for without increment targets condition", nil, "var i = 0; for (; i < 2;) { i = i + 1; if (i == 1) next; print i; }\n", 0, "> 2\n> \n", ""},
		{"next requires a loop", nil, "next;\n", 0, "> > \n", "Cannot use 'next' outside a loop."},
		{"next requires a semicolon", nil, "while (false) { next }\n", 0, "> > \n", "Expect ';' after 'next'."},
		{"begin success skips rescue", nil, "begin { print 4; } rescue { print 99; } print 5;\n", 0, "> 4\n5\n> \n", ""},
		{"retry reinstalls handler and unwinds body and rescue locals", nil, "{ var x = 0; begin { var attempt = x; print attempt; if (x < 2) print missing; } rescue { { var increment = 1; x = x + increment; retry; } } var end = 7; print end; }\n", 0, "> 0\n1\n2\n7\n> \n", ""},
		{"inner rescue failure reaches outer rescue", nil, "begin { begin { print missing; } rescue { print missing; } print 99; } rescue { print 4; }\n", 0, "> 4\n> \n", ""},
		{"retry targets the nearest rescue inside a for loop", nil, "for (var i = 0; i < 2; i = i + 1) { var fixed = false; begin { print i; begin { if (!fixed) print missing; } rescue { fixed = true; retry; } } rescue { print 99; } }\n", 0, "> 0\n1\n> \n", ""},
		{"next removes exited handlers and keeps enclosing handlers", nil, "begin { for (var i = 0; i < 2; i = i + 1) { begin { var x = i; next; } rescue { print 99; } } print missing; } rescue { print 4; }\n", 0, "> 4\n> \n", ""},
		{"retry exits a nested protected region", nil, "var fixed = false; begin { if (!fixed) print missing; } rescue { begin { fixed = true; retry; } rescue { print 99; } }\nprint missing;\n", 0, "> > > \n", "NameError: Undefined variable 'missing'.\n  --> <repl:2>:1:7\n"},
		{"retry requires a rescue block", nil, "begin { retry; } rescue NameError { ignore; }\n", 0, "> > \n", "Cannot use 'retry' outside a rescue block."},
		{"switch evaluates its value once and stops at the first match", nil, "var n = 0; switch (n = n + 1) { case n = 2: print 99; case 1: print n; case n = 3: print 99; default: print 99; } print n;\n", 0, "> 2\n2\n> \n", ""},
		{"switch default, no match, and empty case", nil, "switch (nil) { case false: print 99; default: print 1; } switch (2) { case 1: print 99; } switch (3) { case 3: default: print 99; } switch (4) {} print 2;\n", 0, "> 1\n2\n> \n", ""},
		{"nested switches preserve local slots", nil, "{ var x = 7; switch (x) { case 7: { var y = 8; switch (y) { case 8: { var z = 9; print x + y + z; } } print y; } } var y = 10; print y; }\n", 0, "> 24\n8\n10\n> \n", ""},
		{"switch default must be last", nil, "switch (1) { default: print 1; case 1: print 2; }\n", 0, "> > \n", "The default clause must be last."},
		{"switch case requires a colon", nil, "switch (1) { case 1 print 1; }\n", 0, "> > \n", "Expect ':' after case value."},
		{"if jumps across more than 255 bytes", nil, "if (false) { " + strings.Repeat("nil; ", 128) + " } else print 5;\n", 0, "> 5\n> \n", ""},
		{"oversized if jump", nil, "if (false) { " + strings.Repeat("nil; ", 32768) + " }\n", 0, "> > \n", "Too much code to jump over."},
		{"if requires a closing parenthesis", nil, "if (true print 99;\n", 0, "> > \n", "Expect ')' after condition."},
		{"local self-initialization", nil, "var a = 1; { var a = a; }\n", 0, "> > \n", "Cannot access a local variable in its own initializer."},
		{"duplicate local", nil, "{ var a; var a; }\n", 0, "> > \n", "Already a variable with this name in this scope."},
		{"missing closing brace", nil, "{ var a;\n", 0, "> > \n", "Expect '}' after block."},
		{"undefined assignment does not create a global", nil, "missing = 1;\nprint missing;\n", 0, "> > > \n", "NameError: Undefined variable 'missing'.\n  --> <repl:1>:1:1\nNameError: Undefined variable 'missing'.\n  --> <repl:2>:1:7\n"},
		{"invalid global assignment target", nil, "var a; a + 1 = 2;\n", 0, "> > \n", "Error at '=': Invalid assignment target."},
		{"global operand after 255 constants", nil, strings.Repeat("0; ", 256) + "var a = 7; print a;\n", 0, "> 7\n> \n", ""},
		{"missing closing parenthesis", nil, "(1 + 2\n", 0, "> > \n", "[line 2] Error at end: Expect ')' after expression.\n"},
		{"nested conditionals execute", nil, "1 + 2 ? 3 ? 4 : 5 : 6 ? 7 : 8\n", 0, "> 4\n> \n", ""},
		{"conditional truthiness", nil, "class A {} print false ? 1 : 2; print nil ? 1 : 2; print 0 ? 1 : 2; print \"\" ? 1 : 2; print A() ? 1 : 2;\n", 0, "> 2\n2\n1\n1\n1\n> \n", ""},
		{"conditional evaluates only the chosen operand", nil, "var n = 0; fun bump() { n = n + 1; return n; } print false ? bump() : 0; print true ? bump() : bump() + 100; print n;\n", 0, "> 0\n1\n1\n> \n", ""},
		{"conditional grouping", nil, "var x = 0; x = false ? 1 : 2; print x; print 1 or false ? \"yes\" : \"no\"; print true ? nil : false or \"tail\"; print true ? 1 : false ? 2 : 3; print true ? false ? 1 : 2 : 3;\n", 0, "> 2\nyes\nnil\n1\n2\n> \n", ""},
		{"conditional middle operand assigns", nil, "var y = 0; true ? y = 5 : 0; print y;\n", 0, "> 5\n> \n", ""},
		{"conditional final operand cannot assign", nil, "var c = true; var a = 1; var b = 2; c ? a : b = 1;\n", 0, "> > \n", "Error at '=': Invalid assignment target."},
		{"conditional in return, arguments and switch", nil, "fun pick(c) { return c ? \"R1\" : \"R2\"; } print pick(nil); print pick(true ? 1 : nil); switch (true ? 2 : 3) { case 1 ? 2 : 9: print \"case\"; default: print \"default\"; }\n", 0, "> R2\nR1\ncase\n> \n", ""},
		{"conditional runtime error is rescued", nil, "begin { print true ? missing : 0; } rescue { print \"rescued\"; } print \"after\";\n", 0, "> rescued\nafter\n> \n", ""},
		{"oversized conditional middle operand", nil, "false ? nil" + strings.Repeat(" == nil", 32768) + " : 0\n", 0, "> > \n", "Error at '?': Too much code to jump over."},
		{"oversized conditional final operand", nil, "false ? 0 : nil" + strings.Repeat(" == nil", 32768) + "\n", 0, "> > \n", "Error at ':': Too much code to jump over."},
		{"conditional missing colon", nil, "1 ? 2\n", 0, "> > \n", "[line 2] Error at end: Expect ':' after the middle operand.\n"},
		{"conditional missing final operand", nil, "1 ? 2 :\n", 0, "> > \n", "[line 2] Error at end: Expect expression.\n"},
		{"constants fold before the program runs", nil, "const MINUTE = 60; const HOUR = 60 * MINUTE; const NAME = \"Hi \" + \"Tessy\"; const BIG = (HOUR > 100) and \"big\" or \"small\"; const PICK = false ? 1 : -2; const INF = 1 / 0; print HOUR; print NAME == \"Hi Tessy\"; print BIG; print PICK; print INF == 1 / 0; print !NAME;\n", 0, "> 3600\ntrue\nbig\n-2\ntrue\nfalse\n> \n", ""},
		{"constants are block scoped and can be shadowed", nil, "const N = 1; { const N = 2; print N; { var N = 3; print N; } print N; } fun f(N) { return N; } print f(4); print N; { const LOCAL = 5; } print LOCAL;\n", 0, "> 2\n3\n2\n4\n1\n> \n", "NameError: Undefined variable 'LOCAL'.\n  --> <repl:1>:1:144\n"},
		{"nested functions and case labels use constants", nil, "const TEN = 10; fun outer() { const STEP = 2; fun inner(n) { return n * STEP; } return inner(5); } switch (outer()) { case TEN: print \"ten\"; default: print \"other\"; }\n", 0, "> ten\n> \n", ""},
		{"assigning a constant is a compile error", nil, "const LIMIT = 3; fun reset() { LIMIT = 4; }\n", 0, "> > \n", "[line 1] Error at 'LIMIT': Cannot assign to constant 'LIMIT'.\n"},
		{"constants cannot be redeclared across inputs", nil, "const LIMIT = 3;\nvar LIMIT = 4;\nfun LIMIT() {}\nclass LIMIT {}\nconst LIMIT = 5;\nLIMIT = 6;\nprint LIMIT;\n", 0, "> > > > > > > 3\n> \n", "" +
			"[line 1] Error at 'LIMIT': Cannot redeclare constant 'LIMIT'.\n" +
			"[line 1] Error at 'LIMIT': Cannot redeclare constant 'LIMIT'.\n" +
			"[line 1] Error at 'LIMIT': Cannot redeclare constant 'LIMIT'.\n" +
			"[line 1] Error at 'LIMIT': Cannot redeclare constant 'LIMIT'.\n" +
			"[line 1] Error at 'LIMIT': Cannot assign to constant 'LIMIT'.\n"},
		{"names used earlier cannot become constants", nil, "var A = 1;\nconst A = 2;\nfun f() { B = 1; }\nconst B = 2;\nprint C + ;\nconst C = 3;\n{ const A = 4; print A; }\n", 0, "> > > > > > > 4\n> \n", "" +
			"[line 1] Error at 'A': Cannot redeclare variable 'A' as a constant.\n" +
			"[line 1] Error at 'B': Constant 'B' must be declared before any code that uses its name.\n" +
			"[line 1] Error at ';': Expect expression.\n" +
			"[line 1] Error at 'C': Constant 'C' must be declared before any code that uses its name.\n"},
		{"constants commit when their input compiles", nil, "const W = 5; print missing;\nprint W;\nconst V = 1; print 1 +;\nprint V;\n", 0, "> > 5\n> > > \n", "NameError: Undefined variable 'missing'.\n  --> <repl:1>:1:20\n[line 1] Error at ';': Expect expression.\nNameError: Undefined variable 'V'.\n  --> <repl:4>:1:7\n"},
		{"constant expressions reject runtime work", nil, "const T = HashMap();\nvar rate = 2; const R = rate * 2;\nconst S = \"key\".size;\nconst F = (1)();\nconst BAD = 1 + \"a\";\nconst LIMIT;\nfor (const i = 0; i < 3; i = i + 1) print i;\nif (true) const A = 1;\n{ const D = 1; const D = 2; }\n", 0, "> > > > > > > > > > \n", "" +
			"[line 1] Error at 'HashMap': Constant expression cannot call 'HashMap'.\n" +
			"[line 1] Error at 'rate': Constant expression cannot read variable 'rate'.\n" +
			"[line 1] Error at '.': Constant expression cannot access fields or map entries.\n" +
			"[line 1] Error at '(': Constant expression cannot call a value.\n" +
			"[line 1] Error at 'BAD': Operands must be two numbers or two strings.\n" +
			"[line 1] Error at ';': Expect '=' after constant name.\n" +
			"[line 1] Error at 'const': Use 'var' in a for loop initializer, not 'const'.\n" +
			"[line 1] Error at 'const': Expect expression.\n" +
			"[line 1] Error at 'D': Already a variable with this name in this scope.\n"},
		{"constant used before its declaration", []string{lateConstant}, "", 65, "", "[line 2] Error at 'LIMIT': Constant 'LIMIT' must be declared before any code that uses its name.\n"},
		{"trace shows the folded constant", []string{"-trace", foldedConstant}, "", 0, "stack:\n0000    2 OP_CONSTANT         2 '3600'\nstack: [ 3600 ]\n0002    | OP_PRINT\n3600\nstack:\n0003    | OP_HALT\n", ""},
		{"passing assertions do nothing", nil, "assert 1 < 2; assert 0; assert \"\"; print \"ok\";\n", 0, "> ok\n> \n", ""},
		{"failed assertion uses its message and call frames", nil, "fun withdraw(amount) { assert amount > 0, \"amount must be positive\"; } withdraw(0);\n", 0, "> > \n",
			"AssertionError: Assertion failed: amount must be positive.\n  --> <repl:1>:1:24\nStack trace:\n  withdraw()  <repl:1>:1:24\n  script  <repl:1>:1:72\n"},
		{"failed assertion without a message repeats its condition", nil, "assert nil;\nassert false, \"Stop!\";\n", 0, "> > > \n", "AssertionError: Assertion failed: nil.\n  --> <repl:1>:1:1\nAssertionError: Assertion failed: Stop!\n  --> <repl:2>:1:1\n"},
		{"failed assertion ends a script at its line", []string{failedAssert}, "", 70, "", "AssertionError: Assertion failed: balance >= 10.\n  --> " + failedAssert + ":2:1\n"},
		{"a normal run ignores doc tests", []string{docTests}, "", 0, "/// assert false;\n5\n", ""},
		{"-test runs doc tests with only declarations", []string{"-test", docTests}, "", 0, "4 passed.\n", ""},
		{"-test reports failing doc tests at their file lines", []string{"-test", failingDocTests}, "", 1, "2 passed, 4 failed.\n", "" +
			"AssertionError: Assertion failed: fee(50) == 2.\n  --> " + failingDocTests + ":2:5\nFAIL line 2: assert fee(50) == 2;\n" +
			"NameError: Undefined variable 'price'.\n  --> " + failingDocTests + ":5:22\nStack trace:\n" +
			"  total()  " + failingDocTests + ":5:22\n  script  " + failingDocTests + ":6:12\nFAIL line 6: assert total() == 255;\n" +
			"NameError: Undefined variable 'shared'.\n  --> " + failingDocTests + ":8:12\nFAIL line 8: assert shared == 1, \"each test starts fresh\";\n" +
			"[line 9] Error at ';': Expect expression.\nFAIL line 9: assert nosuch(;\n"},
		{"-test reports compile errors in skipped lines", []string{"-test", brokenDocTests}, "", 65, "", "[line 3] Error at 'print': Expect ';' after variable declaration.\n"},
		{"-test on a file without tests", []string{"-test", comments}, "", 0, "0 passed.\n", ""},
		{"-test needs a file", []string{"-test"}, "", 64, "", "zacscript -test [-trace] [-contracts=true|false] path\n"},
		{"contracts default off", []string{brokenContract}, "", 0, "3\n", ""},
		{"contracts enabled", []string{"-contracts", brokenContract}, "", 70, "", fmt.Sprintf(
			"ContractViolation: Contract violation: ensure result > n. Condition was false.\n  --> %[1]s:2:16\nStack trace:\n"+
				"  wrong()  %[1]s:2:16\n  script  %[1]s:3:7\n", brokenContract)},
		{"debug checks contracts", []string{"-debug", brokenContract}, "", 70, "", "ContractViolation: Contract violation: ensure result > n"},
		{"debug override", []string{"-contracts=false", "-debug", brokenContract}, "", 0, "3\n", ""},
		{"doc tests check contracts", []string{"-test", brokenContract}, "", 1, "0 passed, 1 failed.\n", "ContractViolation: Contract violation: ensure result > n"},
		{"doc tests override", []string{"-test", "-contracts=false", brokenContract}, "", 0, "1 passed.\n", ""},
		{"contract examples", []string{"-test", "testdata/contracts.zac"}, "", 0, "7 passed.\n", ""},
		{"require before old", []string{"-contracts"}, "fun f(xs) { require len(xs) > 0; ensure result == old(xs[0]); print 99; } begin { f([]); } rescue { print 42; }\nprint 7;\n", 0, "> > 7\n> \n", "ContractViolation: Contract violation: require len(xs) > 0"},
		{"old error cannot be rescued", []string{"-contracts"}, "fun f(xs) { ensure result == old(xs[0]); } begin { f([]); } rescue { print 42; }\n", 0, "> > \n", "ContractViolation: Contract violation: ensure result == old(xs[0]). List index 0 is out of range"},
		{"types: mismatches between known types are compile errors", []string{typeErrors}, "", 65, "", "" +
			"[line 3] Error at 'count': count is num, so it cannot hold str.\n" +
			"[line 4] Error at '\"ten\"': fee expects amount to be num, got str.\n" +
			"[line 5] Error at ')': Expected 1 arguments but got 2.\n" +
			"[line 6] Error at '+': Operands must be two numbers or two strings.\n" +
			"[line 7] Error at 'total': total needs a starting value, because num does not allow nil.\n" +
			"[line 9] Error at 'engine': Field 'engine' expects Engine, got nil.\n" +
			"[line 11] Error at 'engine': Field 'engine' expects Engine, got str.\n" +
			"[line 12] Error at 'car': car is Car, so it cannot hold str.\n" +
			"[line 13] Error at 'return': bad must return str, got num.\n" +
			"[line 14] Error at ':': An initializer cannot declare a return type.\n" +
			"[line 15] Error at 'fee': fee is fun, so it cannot hold num.\n" +
			"[line 16] Error at 'local': local is bool, so it cannot hold num.\n"},
		{"types: values of unknown type are checked while running", []string{typeChecks}, "", 70,
			"0.06\nargument\nimplicit nil return\nnil\nreturn\nfixed local\nfixed global\nvroom\nclass type\n",
			"TypeError: Account expects owner to be str, got num.\n  --> " + typeChecks + ":22:1\n"},
		{"lists: literals, built-ins, equality, printing and loops", []string{lists}, "", 0,
			"3\n[\"tea\", \"oat milk\", \"bread\"]\nbread\ntea\n[\"coffee\", \"jam\", \"oat milk\"]\ncake\ntrue\nfalse\n" +
				"[1, \"a\", nil, true, <HashMap>, []]\n[[...]]\ntrue\n4\n1\n3\n4\n3\nvroom\n", ""},
		{"lists: mismatches between known types are compile errors", []string{listErrors}, "", 65, "", "" +
			"[line 2] Error at '\"tea\"': List holds num, so it cannot hold str.\n" +
			"[line 3] Error at '\"free\"': List holds num, so it cannot hold str.\n" +
			"[line 4] Error at 'first': first is num, so it cannot hold str.\n" +
			"[line 5] Error at '1': List holds str, so it cannot hold num.\n" +
			"[line 6] Error at '\"a\"': List index must be a whole number.\n" +
			"[line 7] Error at '\"0\"': List index must be a whole number.\n" +
			"[line 8] Error at '5': First argument to push must be a list.\n" +
			"[line 9] Error at 'for': Can only loop over a list.\n" +
			"[line 10] Error at '[': Constant expression cannot create a list.\n" +
			"[line 11] Error at '1': List holds str, so it cannot hold num.\n" +
			"[line 12] Error at ')': Expected 1 arguments but got 2.\n"},
		{"lists: indexes and item types are checked while running", []string{listChecks}, "", 70,
			"past the end\nfraction\ncannot grow by index\nempty pop\ntyped list keeps its type\n[1, \"a\", nil]\nflexible list is not [num]\nloop over a non-list\n",
			"IndexError: List index -1 is out of range for a list of length 3.\n  --> " + listChecks + ":13:1\n"},
		{"lists: a global list keeps its item type across prompt inputs", nil, "var xs = [1];\npush(xs, \"a\");\npush(xs, 2); print xs;\n", 0, "> > > [1, 2]\n> \n", "[line 1] Error at '\"a\"': List holds num, so it cannot hold str.\n"},
		{"types: assigning another function drops the old signature", nil, "fun one(a) { return a; } fun two(a, b) { return b; } { var flag = true; one = two; flag = false; } print one(1, 2);\n", 0, "> 2\n> \n", ""},
		{"types: a global keeps its type across prompt inputs until redeclared", nil, "var x = 1;\nx = \"a\";\nfun f(v) { x = v; }\nf(\"a\");\nvar x = \"text\";\nf(2);\n", 0, "> > > > > > > \n", "" +
			"[line 1] Error at 'x': x is num, so it cannot hold str.\n" +
			"TypeError: x is num, so it cannot hold str.\n  --> <repl:3>:1:12\nStack trace:\n  f()  <repl:3>:1:12\n  script  <repl:4>:1:1\n" +
			"TypeError: x is str, so it cannot hold num.\n  --> <repl:3>:1:12\nStack trace:\n  f()  <repl:3>:1:12\n  script  <repl:6>:1:1\n"},
		{"rescue handles a failed assertion", nil, "begin { assert false, \"nope\"; } rescue { print \"rescued\"; } print \"after\";\n", 0, "> rescued\nafter\n> \n", ""},
		{"assertion syntax errors", nil, "assert;\nassert true, 42;\nvar ok = assert true;\nassert true\n", 0, "> > > > > \n", "" +
			"[line 1] Error at ';': Expect expression.\n" +
			"[line 1] Error at '42': Expect a string message after ','.\n" +
			"[line 1] Error at 'assert': Expect expression.\n" +
			"[line 2] Error at end: Expect ';' after assertion.\n"},
		{"trailing input", nil, "1 2\n", 0, "> > \n", "[line 1] Error at '2': Expect end of expression.\n"},
		{"missing file", []string{filepath.Join(dir, "missing.zac")}, "", 74, "", "Could not read file"},
		{"directory is not a script", []string{dir}, "", 74, "", "Could not read file"},
		{"too many paths", []string{script, script}, "", 64, "", "Usage: zacscript [-trace] [-lint] [-debug] [-contracts=true|false] [path]\n"},
		{"unknown flag", []string{"-unknown"}, "", 64, "", "flag provided but not defined"},
	} {
		t.Run(test.name, func(t *testing.T) {
			cmd := exec.CommandContext(ctx, binary, test.args...)
			cmd.Stdin = strings.NewReader(test.input)
			var stdout, stderr bytes.Buffer
			cmd.Stdout, cmd.Stderr = &stdout, &stderr
			err := cmd.Run()
			if err != nil {
				if _, ok := err.(*exec.ExitError); !ok {
					t.Fatal(err)
				}
			}
			if got := cmd.ProcessState.ExitCode(); got != test.status {
				t.Fatalf("exit = %d, want %d; stderr: %s", got, test.status, &stderr)
			}
			if stdout.String() != test.stdout {
				t.Errorf("stdout = %q, want %q", &stdout, test.stdout)
			}
			var path string
			if n := len(test.args); n > 0 && !strings.HasPrefix(test.args[n-1], "-") {
				path = test.args[n-1]
			}
			diagnostics := checkCompileLocations(t, stderr.String(), path)
			// Complete snapshots must not hide duplicate reports or extra frames.
			complete := test.stderrPart == "" || (test.status != 64 && strings.HasSuffix(test.stderrPart, "\n"))
			if complete && diagnostics != test.stderrPart || !strings.Contains(diagnostics, test.stderrPart) {
				t.Errorf("stderr = %q, want %q", &stderr, test.stderrPart)
			}
			if got, want := strings.Contains(stderr.String(), "Warning:"), strings.Contains(test.stderrPart, "Warning:"); got != want {
				t.Errorf("lint warning present = %t, want %t", got, want)
			}
			if strings.Contains(stderr.String(), "Runtime error while executing source.") {
				t.Errorf("unexpected runtime error footer: %q", &stderr)
			}
		})
	}
}
