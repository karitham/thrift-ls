package syntax

import "fmt"

// SearchNodePathByPosition returns the path of nodes containing pos, from
// the document root to the innermost node. The LSP uses the deepest node to
// decide what the cursor is on and its ancestors for context.
func (d *Document) SearchNodePathByPosition(pos Position) []Node {
	var path []Node
	d.searchNodePath(d, pos, &path)

	return path
}

func (d *Document) searchNodePath(root Node, pos Position, path *[]Node) {
	if !d.Contains(root, pos) {
		return
	}

	*path = append(*path, root)
	for _, child := range nodeChildren(root) {
		d.searchNodePath(child, pos, path)
	}

	// A structured annotation value is semantically opaque to the general
	// AST walk: its map keys name annotation fields rather than global
	// values. Position search still needs the value side of the tree for
	// completion and navigation, so append only that path here.
	if sa, ok := root.(*StructuredAnnotation); ok {
		valuePath, isKey := d.SearchAnnotationValuePath(sa, pos)
		if len(valuePath) > 0 && !isKey {
			*path = append(*path, valuePath...)
		}
	}
}

// constChild is one child of a constant value: a list element, or a map key
// or value. key reports a map key.
type constChild struct {
	value *ConstValue
	key   bool
}

// constValueChildren returns v's children in source order. keys reports
// whether map keys are included: in a const map a key is a constant value,
// in an annotation object it is a field name.
func constValueChildren(v *ConstValue, keys bool) []constChild {
	out := make([]constChild, 0, len(v.List)+2*len(v.Map))

	for _, item := range v.List {
		out = append(out, constChild{value: item})
	}

	for _, entry := range v.Map {
		if keys {
			out = append(out, constChild{value: entry.Key, key: true})
		}

		out = append(out, constChild{value: entry.Value})
	}

	return out
}

// WalkConstValue visits v and its descendants in source order, preorder.
// Pass keys=false for annotation values, whose map keys name fields rather
// than constants.
func WalkConstValue(v *ConstValue, keys bool, visit func(*ConstValue)) {
	if v == nil {
		return
	}

	visit(v)

	for _, child := range constValueChildren(v, keys) {
		WalkConstValue(child.value, keys, visit)
	}
}

// SearchAnnotationValuePath returns the value nodes containing pos inside sa.
// isKey reports a position in a map-key subtree; callers must not classify
// those keys as global constants.
func (d *Document) SearchAnnotationValuePath(sa *StructuredAnnotation, pos Position) (path []Node, isKey bool) {
	if sa == nil || sa.Value == nil || !d.Contains(sa.Value, pos) {
		return nil, false
	}

	return d.searchAnnotationValuePath(sa.Value, pos, nil)
}

// searchAnnotationValuePath returns the path from v down to the deepest node
// containing pos, and whether that node sits in a map-key subtree. A node
// that does not contain pos yields a nil path.
func (d *Document) searchAnnotationValuePath(v *ConstValue, pos Position, path []Node) ([]Node, bool) {
	if v == nil || !d.Contains(v, pos) {
		return nil, false
	}

	path = append(path, v)

	for _, child := range constValueChildren(v, true) {
		if deeper, _ := d.searchAnnotationValuePath(child.value, pos, path); len(deeper) > 0 {
			return deeper, child.key
		}
	}

	return path, false
}

// nodeChildren enumerates the child nodes of n. Identifiers appear as leaf
// nodes, so the deepest node on a name is the identifier itself; the parent
// path element identifies its role (a field name, a type reference, a
// definition name, and so on).
//
// The switch must stay exhaustive over the Node set: position search and
// Walk route every traversal through here, so an unhandled node type would
// silently truncate traversals. The default case panics instead, because a
// missed case is a bug in this package, not bad input.
func nodeChildren(n Node) []Node {
	switch v := n.(type) {
	case *Document:
		return v.Nodes
	case *Const:
		out := structuredChildren(v.Structured)
		out = append(out, v.Type, v.Name, v.Value)

		return out
	case *Typedef:
		out := structuredChildren(v.Structured)
		out = append(out, v.Type, v.Name)

		return out
	case *Enum:
		out := structuredChildren(v.Structured)
		out = append(out, v.Name)
		for _, value := range v.Values {
			out = append(out, value)
		}

		return out
	case *EnumValue:
		return []Node{v.Name}
	case *Struct:
		out := structuredChildren(v.Structured)
		out = append(out, v.Name)
		for _, field := range v.Fields {
			out = append(out, field)
		}

		return out
	case *Service:
		out := structuredChildren(v.Structured)
		out = append(out, v.Name)
		if v.Extends != nil {
			out = append(out, v.Extends)
		}

		for _, fn := range v.Functions {
			out = append(out, fn)
		}

		return out
	case *Function:
		out := structuredChildren(v.Structured)
		out = append(out, v.Name)
		if v.Type != nil {
			out = append(out, v.Type)
		}

		for _, arg := range v.Args {
			out = append(out, arg)
		}

		if v.Throws != nil {
			out = append(out, v.Throws)
		}

		return out
	case *Throws:
		out := make([]Node, 0, len(v.Fields))
		for _, field := range v.Fields {
			out = append(out, field)
		}

		return out
	case *Field:
		out := structuredChildren(v.Structured)
		out = append(out, v.Type, v.Name)
		if v.Value != nil {
			out = append(out, v.Value)
		}

		return out
	case *FieldType:
		var out []Node
		if v.Ident != nil {
			out = append(out, v.Ident)
		}

		if v.KeyType != nil {
			out = append(out, v.KeyType)
		}

		if v.ValueType != nil {
			out = append(out, v.ValueType)
		}

		return out
	case *ConstValue:
		out := make([]Node, 0, len(v.List)+2*len(v.Map))
		for _, child := range constValueChildren(v, true) {
			out = append(out, child.value)
		}

		return out
	case *Namespace:
		out := structuredChildren(v.Structured)
		out = append(out, v.Name)

		return out
	case *Include, *CPPInclude, *Identifier:
		return nil
	case *Annotation, *Annotations:
		// Annotations stay opaque: their names and values are not part of
		// any node path.
		return nil
	case *StructuredAnnotation:
		// The name is a type reference, so it joins the path (the LSP
		// resolves it and can navigate to the annotation's definition).
		// The value is not a general Walk child. Position search appends its
		// value path separately, while map keys stay opaque.
		return []Node{v.Name}
	default:
		panic(fmt.Sprintf("syntax: nodeChildren missing case for %T", n))
	}
}

// structuredChildren returns the leading structured annotations of a
// node as children, in source order.
func structuredChildren(annos []*StructuredAnnotation) []Node {
	out := make([]Node, 0, len(annos))
	for _, sa := range annos {
		out = append(out, sa)
	}

	return out
}

// Walk visits n and its descendants depth-first in source order, preorder:
// n first, then each child's subtree. visit receives every node and returns
// whether to descend into that node's children. Use it to collect facts
// across a document instead of writing another hand-rolled recursion; it
// inherits nodeChildren's exhaustiveness, so new node kinds cannot be
// silently skipped.
func Walk(n Node, visit func(Node) bool) {
	if !visit(n) {
		return
	}

	for _, child := range nodeChildren(n) {
		Walk(child, visit)
	}
}
