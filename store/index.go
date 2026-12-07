package store

import (
	"fmt"

	"github.com/karitham/thrift-ls/syntax"
)

// RefKind classifies a name reference by the grammar slot it sits in. The
// slot decides what the reference can legally point at: an exception is
// only referenced from signatures, an enum value only from value positions.
type RefKind uint8

const (
	// RefFieldType is a type reference in a field-ish position: struct,
	// union, and exception fields, typedef targets, and const types.
	RefFieldType RefKind = iota + 1
	// RefSignatureType is a type reference in a service signature: a
	// function return type, argument, or throws member.
	RefSignatureType
	// RefConstValue is an identifier in a constant value position: a field
	// default or a const value, possibly qualified ("Color.RED").
	RefConstValue
	// RefServiceExtends is a service extends reference.
	RefServiceExtends
	// RefAnnotationType is a structured annotation's type reference: the
	// name in "@Name <value>", which must resolve to a declared type,
	// like the upfluence compiler's get_type call.
	RefAnnotationType
)

// Reference is one name occurrence that resolves to a definition in this file
// or an included one. Name is the text as written; qualifier parsing and
// definition matching belong to the source layer, which knows the include
// graph.
type Reference struct {
	Kind RefKind

	// Name is the reference text as written, including an invalid
	// dotted-filename spelling, which resolves nowhere.
	Name string

	// Node carries the reference's position: *syntax.Identifier for type
	// and service references, *syntax.ConstValue for value references.
	// Ranges come from the owning file's AST and mapper.
	Node syntax.Node
}

// FileIndex is the per-file semantic index: the file's definitions, enum
// values, name references, and annotation names, extracted in a single AST
// walk and cached with the parse. A re-parse replaces the whole
// ParsedFile, so the index never goes stale.
//
// The index answers "what does this file contain". Cross-file questions —
// "where is this name defined", "who references it" — belong to
// source.Index, which composes FileIndexes over the include graph.
type FileIndex struct {
	defs        map[string]syntax.Node
	enumValues  map[string]*syntax.Identifier
	refs        []Reference
	annotations map[string]struct{}
}

// Defs returns the file's top-level definitions indexed by name: structs,
// unions, exceptions, enums, services, consts, and typedefs. The node's
// concrete type identifies the definition kind.
func (x *FileIndex) Defs() map[string]syntax.Node {
	return x.defs
}

// EnumValues returns the file's enum value names indexed by name.
func (x *FileIndex) EnumValues() map[string]*syntax.Identifier {
	return x.enumValues
}

// References returns every name reference in the file, in document order:
// field and signature type references, constant value identifiers, service
// extends references, and structured annotation type references.
func (x *FileIndex) References() []Reference {
	return x.refs
}

// EachAnnotationKey visits legacy annotation names used anywhere in the file.
func (x *FileIndex) EachAnnotationKey(fn func(string)) {
	for key := range x.annotations {
		fn(key)
	}
}

// buildIndex extracts the FileIndex of ast in document order.
func buildIndex(ast *syntax.Document) *FileIndex {
	x := &FileIndex{
		defs:        make(map[string]syntax.Node),
		enumValues:  make(map[string]*syntax.Identifier),
		annotations: make(map[string]struct{}),
	}
	if ast == nil {
		return x
	}

	collect := &indexWalker{x: x}
	for _, n := range ast.Nodes {
		collect.visit(n)
	}

	return x
}

// indexWalker accumulates definitions and references in source order. Every
// annotation-bearing node delegates shape discovery to syntax.AnnotationSiteOf.
type indexWalker struct {
	x *FileIndex
}

func (w *indexWalker) visit(n syntax.Node) {
	w.site(n)

	switch v := n.(type) {
	case *syntax.Struct:
		w.x.defs[v.Name.Text] = v
		for _, f := range v.Fields {
			w.field(f, RefFieldType)
		}
	case *syntax.Enum:
		w.x.defs[v.Name.Text] = v
		for _, ev := range v.Values {
			w.site(ev)
			w.x.enumValues[ev.Name.Text] = ev.Name
		}
	case *syntax.Service:
		w.x.defs[v.Name.Text] = v

		if v.Extends != nil {
			w.x.refs = append(w.x.refs, Reference{
				Kind: RefServiceExtends,
				Name: v.Extends.Text,
				Node: v.Extends,
			})
		}

		for _, fn := range v.Functions {
			w.site(fn)
			w.typ(fn.Type, RefSignatureType)

			for _, a := range fn.Args {
				w.field(a, RefSignatureType)
			}

			if fn.Throws != nil {
				for _, f := range fn.Throws.Fields {
					w.field(f, RefSignatureType)
				}
			}
		}
	case *syntax.Const:
		w.x.defs[v.Name.Text] = v
		w.typ(v.Type, RefFieldType)
		syntax.WalkConstValue(v.Value, true, w.valueLeaf)
	case *syntax.Typedef:
		w.x.defs[v.Name.Text] = v
		w.typ(v.Type, RefFieldType)
	case *syntax.Namespace, *syntax.Include, *syntax.CPPInclude:
		// Headers bind no ordinary names.
	default:
		panic(fmt.Sprintf("store: indexWalker missing case for %T", n))
	}
}

func (w *indexWalker) site(n syntax.Node) {
	site, ok := syntax.AnnotationSiteOf(n)
	if !ok {
		return
	}

	w.note(site.Legacy)
	for _, sa := range site.Structured {
		w.structured(sa)
	}
}

// structured records a structured annotation's type and value references.
func (w *indexWalker) structured(sa *syntax.StructuredAnnotation) {
	if sa == nil {
		return
	}

	if sa.Name != nil {
		w.x.refs = append(w.x.refs, Reference{
			Kind: RefAnnotationType,
			Name: sa.Name.Text,
			Node: sa.Name,
		})
	}

	// Annotation maps use identifier keys as field names. The values obey
	// ordinary constant-reference rules, so index only those leaves.
	syntax.WalkConstValue(sa.Value, false, w.valueLeaf)
}

// field records a field's annotations, type and default-value references.
func (w *indexWalker) field(f *syntax.Field, kind RefKind) {
	w.site(f)
	w.typ(f.Type, kind)
	syntax.WalkConstValue(f.Value, true, w.valueLeaf)
}

// typ records a type reference: the type name itself and any container
// element types, all in the same slot kind. Annotations on container
// types and the type name itself are also collected.
func (w *indexWalker) typ(ft *syntax.FieldType, kind RefKind) {
	if ft == nil {
		return
	}

	w.site(ft)
	if ft.Kind == syntax.TypeIdent && ft.Ident != nil {
		w.x.refs = append(w.x.refs, Reference{Kind: kind, Name: ft.Ident.Text, Node: ft.Ident})
	}

	w.typ(ft.KeyType, kind)
	w.typ(ft.ValueType, kind)
}

// valueLeaf records v itself when it is a constant reference: an identifier
// in a value position other than true/false, including qualified forms like
// "Color.RED". Const walks pass it with keys; annotation walks pass it
// without, since annotation map keys are field names.
func (w *indexWalker) valueLeaf(v *syntax.ConstValue) {
	if v != nil && v.Kind == syntax.ValueIdent && v.Text != "true" && v.Text != "false" {
		w.x.refs = append(w.x.refs, Reference{Kind: RefConstValue, Name: v.Text, Node: v})
	}
}

// note records every annotation name of the annotations node.
func (w *indexWalker) note(a *syntax.Annotations) {
	if a == nil {
		return
	}

	for _, item := range a.Items {
		w.x.annotations[item.Name.Text] = struct{}{}
	}
}
