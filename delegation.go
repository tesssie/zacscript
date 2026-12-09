package main

import (
	"fmt"
	"slices"
	"sort"
	"strings"
)

// Specs and cache keys are Go strings, not entries in the VM's intern table.
// Only class pointers in classDelegate need the string collector's traversal.
type delegateSpec struct {
	field, typeName string
	methods         []string // nil means all methods; an empty explicit list is invalid.
}

type classDelegate struct {
	delegateSpec
	class   *ObjClass
	checked map[*ObjClass]string
}

type methodResolution struct {
	depth    int // -1: missing; 0: own method; otherwise depth in the declared graph.
	delegate int
	paths    []string // Multiple paths at the winning depth mean ambiguity.
}

func (d delegateSpec) allows(name string) bool {
	return name != "init" && (d.methods == nil || slices.Contains(d.methods, name))
}

// resolve uses only declared class contracts. It preserves distinct paths even
// when they end at the same class: the corresponding objects may be different.
func (c *ObjClass) resolve(name string) methodResolution {
	if _, ok := c.methods.Get(StringValue(name)); ok {
		return methodResolution{depth: 0}
	}
	if result, ok := c.resolutions[name]; ok {
		return result
	}
	result := methodResolution{depth: -1}
	listed := false
	for i, d := range c.delegates {
		if !d.allows(name) {
			continue
		}
		child := d.class.resolve(name)
		if child.depth < 0 {
			continue
		}
		depth, explicit := child.depth+1, d.methods != nil
		if result.depth >= 0 && (depth > result.depth || (depth == result.depth && listed && !explicit)) {
			continue
		}
		if result.depth < 0 || depth < result.depth || (depth == result.depth && explicit && !listed) {
			result = methodResolution{depth: depth, delegate: i}
			listed = explicit
		}
		if child.depth == 0 {
			result.paths = append(result.paths, d.field)
		} else {
			for _, path := range child.paths {
				result.paths = append(result.paths, d.field+"."+path)
			}
		}
	}
	// The map is enabled only once the class body finishes executing.
	if c.resolutions != nil {
		c.resolutions[name] = result
	}
	return result
}

func (c *ObjClass) methodNames() []string {
	names := make(map[string]bool)
	pending := []*ObjClass{c}
	seen := make(map[*ObjClass]bool)
	for len(pending) > 0 {
		class := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		if seen[class] {
			continue
		}
		seen[class] = true
		for _, entry := range class.methods.entries {
			if entry.state == bucketOccupied && entry.key.object.text != "init" {
				names[entry.key.object.text] = true
			}
		}
		for _, d := range class.delegates {
			pending = append(pending, d.class)
		}
	}
	result := make([]string, 0, len(names))
	for name := range names {
		if r := c.resolve(name); r.depth >= 0 {
			result = append(result, name)
		}
	}
	sort.Strings(result)
	return result
}

func (c *ObjClass) delegateField(name string) *classDelegate {
	for i := range c.delegates {
		if c.delegates[i].field == name {
			return &c.delegates[i]
		}
	}
	return nil
}

func (d *classDelegate) check(value Value) string {
	if value.kind != instanceKind {
		kind := map[valueKind]string{nilKind: "nil", numberKind: "num", boolKind: "bool", stringKind: "str", classKind: "class", functionKind: "fun", boundMethodKind: "fun", nativeKind: "fun", hashMapKind: "map"}[value.kind]
		return fmt.Sprintf("Field '%s' expects %s, got %s.", d.field, d.typeName, kind)
	}
	class := value.instance.class
	if message, ok := d.checked[class]; ok {
		return message
	}
	required := d.methods
	if required == nil {
		required = d.class.methodNames()
	}
	message := ""
	for _, name := range required {
		// An ambiguous name is not a callable promise of the declared class.
		// Keep its ambiguity for lookup, without rejecting unrelated methods.
		if len(d.class.resolve(name).paths) > 1 {
			continue
		}
		r := class.resolve(name)
		if r.depth < 0 || len(r.paths) > 1 {
			message = fmt.Sprintf("Field '%s' expects %s, but %s has no method %s.", d.field, d.typeName, class.name.text, name)
			if len(r.paths) > 1 {
				message = fmt.Sprintf("Field '%s' expects %s, but %s has an ambiguous method %s.", d.field, d.typeName, class.name.text, name)
			}
			break
		}
	}
	if d.checked == nil {
		d.checked = make(map[*ObjClass]string)
	}
	d.checked[class] = message
	return message
}

// Only delegate edges participate: an ordinary back-reference is legal.
func (instance *ObjInstance) setField(name, value Value) string {
	if d := instance.class.delegateField(name.object.text); d != nil {
		if message := d.check(value); message != "" {
			return message
		}
		pending := []*ObjInstance{value.instance}
		seen := make(map[*ObjInstance]bool)
		for len(pending) > 0 {
			part := pending[len(pending)-1]
			pending = pending[:len(pending)-1]
			if part == instance {
				return fmt.Sprintf("Field '%s' would make this %s forward to itself.", d.field, instance.class.name.text)
			}
			if seen[part] {
				continue
			}
			seen[part] = true
			for _, nested := range part.class.delegates {
				if v, ok := part.fields.Get(StringValue(nested.field)); ok && v.kind == instanceKind {
					pending = append(pending, v.instance)
				}
			}
		}
	}
	instance.fields.set(name, value, name.object.hash)
	return ""
}

func (instance *ObjInstance) checkInitialized() string {
	for _, d := range instance.class.delegates {
		if _, ok := instance.fields.Get(StringValue(d.field)); !ok {
			return fmt.Sprintf("%s() must set %s before returning.", instance.class.name.text, d.field)
		}
	}
	return ""
}

func (c *ObjClass) ambiguity(name string, paths []string) string {
	calls := make([]string, len(paths))
	for i, path := range paths {
		calls[i] = path + "." + name + "()"
	}
	parts := strings.Join(paths, " and ")
	if len(paths) == 2 {
		parts = "both " + parts
	}
	return fmt.Sprintf("%s delegates %s to %s. Define %s in %s, or call %s directly.", c.name.text, name, parts, name, c.name.text, strings.Join(calls, " or "))
}

func (instance *ObjInstance) forwardingTarget(name Value) (*ObjInstance, string) {
	c, text := instance.class, name.object.text
	r := c.resolve(text)
	if len(r.paths) > 1 {
		return nil, c.ambiguity(text, r.paths)
	}
	if r.depth > 0 {
		d := c.delegates[r.delegate]
		part, ok := instance.fields.Get(StringValue(d.field))
		if !ok {
			return nil, fmt.Sprintf("%s's %s is not set yet.", c.name.text, d.field)
		}
		return part.instance, ""
	}
	// Hints inspect only direct parts and do not broaden the forwarding surface.
	for _, d := range c.delegates {
		if !d.allows(text) && text != "init" && d.class.resolve(text).depth >= 0 {
			return nil, fmt.Sprintf("Undefined property '%s'. %s does not forward %s to %s; add it to the list or use %s.%s().", text, c.name.text, text, d.field, d.field, text)
		}
		if part, ok := instance.fields.Get(StringValue(d.field)); ok {
			if _, exists := part.instance.fields.Get(name); exists {
				return nil, fmt.Sprintf("Undefined property '%s'. %s forwards only methods to %s; use %s.%s.", text, c.name.text, d.field, d.field, text)
			}
		}
	}
	if len(c.delegates) == 1 && text != "init" {
		d := c.delegates[0]
		return nil, fmt.Sprintf("%s delegates %s to %s, but %s has no method %s.", c.name.text, text, d.field, d.typeName, text)
	}
	if len(c.delegates) > 1 && text != "init" {
		fields := make([]string, len(c.delegates))
		for i, d := range c.delegates {
			fields[i] = d.field
		}
		return nil, fmt.Sprintf("%s delegates %s to %s, but none has method %s.", c.name.text, text, strings.Join(fields, " and "), text)
	}
	return nil, fmt.Sprintf("Undefined property '%s'.", text)
}

func (instance *ObjInstance) getProperty(name Value) (Value, string) {
	if value, ok := instance.fields.Get(name); ok {
		return value, ""
	}
	if method, ok := instance.class.methods.Get(name); ok {
		if method.kind != functionKind || method.function == nil {
			return Value{}, "Invalid method."
		}
		return Value{kind: boundMethodKind, boundMethod: &ObjBoundMethod{receiver: instance, method: method.function}}, ""
	}
	if _, message := instance.forwardingTarget(name); message != "" {
		return Value{}, message
	}
	return Value{kind: boundMethodKind, boundMethod: &ObjBoundMethod{receiver: instance, forwardName: name.object.text}}, ""
}
