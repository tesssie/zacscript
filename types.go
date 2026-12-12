package main

// Types from ADR 0011. The compiler tracks a staticType for each expression
// it compiles and for each variable with a fixed type. The VM checks values
// against the same descriptions where the compiler could not prove them.

type typeKind uint8

const (
	typeUnknown  typeKind = iota // Flexible: any value, checked only by operations.
	typeNil                      // The type of the nil literal.
	typeNum                      // num
	typeStr                      // str
	typeBool                     // bool
	typeMap                      // map
	typeFun                      // fun: anything callable
	typeClass                    // a class value itself
	typeInstance                 // an instance answering every method of the named class
	typeList                     // list, or [T] when item is set (ADR 0013)
)

type staticType struct {
	kind    typeKind
	name    string // Class name for typeClass and typeInstance.
	nilable bool   // Written with a trailing "?".
	// The signature of a function declared with fun, when known while compiling.
	signature *signature
	// The item type of a typed list, [T]. Nil for a flexible list.
	item *staticType
}

type signature struct {
	name   string
	params []typedName
	result staticType
}

// typedName is a parameter, or the subject of an OP_CHECK_TYPE message.
type typedName struct {
	name string
	typ  staticType
}

var builtinTypes = map[string]typeKind{"num": typeNum, "str": typeStr, "bool": typeBool, "map": typeMap, "fun": typeFun, "list": typeList}

func (t staticType) known() bool { return t.kind != typeUnknown }

func (t staticType) String() string {
	name := map[typeKind]string{typeNil: "nil", typeNum: "num", typeStr: "str", typeBool: "bool", typeMap: "map", typeFun: "fun", typeClass: "class", typeList: "list"}[t.kind]
	if t.kind == typeInstance {
		name = t.name
	}
	if t.kind == typeList && t.item != nil {
		name = "[" + t.item.String() + "]"
	}
	if t.nilable {
		name += "?"
	}
	return name
}

// sameAs reports identical types. Typed lists match only the same item
// type, so a [Car] is never a [Engine]: one could later receive a Truck.
func (t staticType) sameAs(other staticType) bool {
	if t.kind != other.kind || t.name != other.name || t.nilable != other.nilable || (t.item == nil) != (other.item == nil) {
		return false
	}
	return t.item == nil || t.item.sameAs(*other.item)
}

// fixed returns the type a variable takes from its first value. A nil first
// value, like an unknown one, gives a flexible variable.
func (t staticType) fixed() staticType {
	if t.kind == typeNil {
		return staticType{}
	}
	return t
}

type verdict uint8

const (
	verdictYes   verdict = iota
	verdictNo            // A compile error.
	verdictMaybe         // Checked while running.
)

// accepts compares a place of type want with a value of type got.
func accepts(want, got staticType) verdict {
	switch {
	case !want.known():
		return verdictYes
	case !got.known():
		return verdictMaybe
	case got.kind == typeNil:
		if want.nilable {
			return verdictYes
		}
		return verdictNo
	}
	result := verdictNo
	switch want.kind {
	case typeFun:
		if got.kind == typeFun || got.kind == typeClass {
			result = verdictYes
		}
	case typeInstance:
		if got.kind == typeInstance {
			result = verdictYes
			if got.name != want.name {
				// Another class may still answer every method; decide while running.
				result = verdictMaybe
			}
		}
	case typeList:
		switch {
		case got.kind != typeList:
		case want.item == nil:
			result = verdictYes
		case got.item == nil:
			result = verdictMaybe // A flexible list's item type is checked while running.
		case want.item.sameAs(*got.item):
			result = verdictYes
		}
	default:
		if got.kind == want.kind {
			result = verdictYes
		}
	}
	if result == verdictYes && got.nilable && !want.nilable {
		return verdictMaybe
	}
	return result
}

// valueTypeName names a runtime value's type in messages.
func valueTypeName(value Value) string {
	switch value.kind {
	case instanceKind:
		return value.instance.class.name.text
	case numberKind:
		return "num"
	case stringKind:
		return "str"
	case boolKind:
		return "bool"
	case classKind:
		return "class"
	case functionKind, boundMethodKind, nativeKind:
		return "fun"
	case hashMapKind:
		return "map"
	case listKind:
		if value.list.item.known() {
			return "[" + value.list.item.String() + "]"
		}
		return "list"
	}
	return "nil"
}

// matches reports whether value fits t while the program runs. A class type
// accepts an instance of that class, or, like a delegate field, an instance
// whose class answers every method of the class the name refers to now.
func (vm *VM) matches(t staticType, value Value) bool {
	if value.kind == nilKind {
		return !t.known() || t.nilable
	}
	switch t.kind {
	case typeUnknown:
		return true
	case typeNum:
		return value.kind == numberKind
	case typeStr:
		return value.kind == stringKind
	case typeBool:
		return value.kind == boolKind
	case typeMap:
		return value.kind == hashMapKind
	case typeFun:
		switch value.kind {
		case functionKind, boundMethodKind, nativeKind, classKind:
			return true
		}
		return false
	case typeClass:
		return value.kind == classKind
	case typeList:
		return value.kind == listKind && (t.item == nil || t.item.sameAs(value.list.item))
	case typeInstance:
		if value.kind != instanceKind {
			return false
		}
		got := value.instance.class
		if got.name.text == t.name {
			return true
		}
		id, ok := vm.globals.ids[t.name]
		if !ok || !vm.globals.bindings[id].defined || vm.globals.bindings[id].value.kind != classKind {
			return false
		}
		want := vm.globals.bindings[id].value.class
		missing, _ := missingMethod(want, got, want.methodNames())
		return missing == ""
	}
	return false
}

// missingMethod returns the first required method that got does not answer
// unambiguously. Names that are ambiguous on want itself promise nothing.
func missingMethod(want, got *ObjClass, required []string) (string, bool) {
	for _, name := range required {
		if len(want.resolve(name).paths) > 1 {
			continue
		}
		if r := got.resolve(name); r.depth < 0 || len(r.paths) > 1 {
			return name, len(r.paths) > 1
		}
	}
	return "", false
}

// The list built-ins work on lists of any item type, so call checks them
// specially (see listCallType); these give their names and arities.
var listNativeTypes = map[nativeFunction]staticType{
	pushNative:   nativeType("push", 2, staticType{kind: typeNil}),
	popNative:    nativeType("pop", 1, staticType{}),
	insertNative: nativeType("insert", 3, staticType{kind: typeNil}),
	removeNative: nativeType("remove", 2, staticType{}),
}

func nativeType(name string, arity int, result staticType) staticType {
	return staticType{kind: typeFun, signature: &signature{name: name, params: make([]typedName, arity), result: result}}
}

func holdMessage(name string, t staticType, got string) string {
	return name + " is " + t.String() + ", so it cannot hold " + got + "."
}

func argumentMessage(function string, param typedName, got string) string {
	return function + " expects " + param.name + " to be " + param.typ.String() + ", got " + got + "."
}

func listItemMessage(t staticType, got string) string {
	return "List holds " + t.String() + ", so it cannot hold " + got + "."
}

func returnMessage(function string, t staticType, got string) string {
	return function + " must return " + t.String() + ", got " + got + "."
}
