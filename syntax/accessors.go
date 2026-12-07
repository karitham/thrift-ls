package syntax

// Typed accessors over the document's ordered node list. The LSP consumes
// these heavily; the lists are rebuilt on each call, which is cheap for
// typical thrift files.

// Includes returns the thrift include headers in source order.
func (d *Document) Includes() []*Include {
	var out []*Include

	for _, n := range d.Nodes {
		if v, ok := n.(*Include); ok {
			out = append(out, v)
		}
	}

	return out
}

// CPPIncludes returns the cpp_include headers in source order.
func (d *Document) CPPIncludes() []*CPPInclude {
	var out []*CPPInclude

	for _, n := range d.Nodes {
		if v, ok := n.(*CPPInclude); ok {
			out = append(out, v)
		}
	}

	return out
}

// Namespaces returns the namespace headers in source order.
func (d *Document) Namespaces() []*Namespace {
	var out []*Namespace

	for _, n := range d.Nodes {
		if v, ok := n.(*Namespace); ok {
			out = append(out, v)
		}
	}

	return out
}

// Structs returns the struct declarations in source order.
func (d *Document) Structs() []*Struct {
	var out []*Struct

	for _, n := range d.Nodes {
		if v, ok := n.(*Struct); ok && v.Kind == StructDecl {
			out = append(out, v)
		}
	}

	return out
}

// Unions returns the union declarations in source order.
func (d *Document) Unions() []*Struct {
	var out []*Struct

	for _, n := range d.Nodes {
		if v, ok := n.(*Struct); ok && v.Kind == UnionDecl {
			out = append(out, v)
		}
	}

	return out
}

// Exceptions returns the exception declarations in source order.
func (d *Document) Exceptions() []*Struct {
	var out []*Struct

	for _, n := range d.Nodes {
		if v, ok := n.(*Struct); ok && v.Kind == ExceptionDecl {
			out = append(out, v)
		}
	}

	return out
}

// Enums returns the enum declarations in source order.
func (d *Document) Enums() []*Enum {
	var out []*Enum

	for _, n := range d.Nodes {
		if v, ok := n.(*Enum); ok {
			out = append(out, v)
		}
	}

	return out
}

// Services returns the service declarations in source order.
func (d *Document) Services() []*Service {
	var out []*Service

	for _, n := range d.Nodes {
		if v, ok := n.(*Service); ok {
			out = append(out, v)
		}
	}

	return out
}

// Consts returns the const declarations in source order.
func (d *Document) Consts() []*Const {
	var out []*Const

	for _, n := range d.Nodes {
		if v, ok := n.(*Const); ok {
			out = append(out, v)
		}
	}

	return out
}

// Typedefs returns the typedef declarations in source order.
func (d *Document) Typedefs() []*Typedef {
	var out []*Typedef

	for _, n := range d.Nodes {
		if v, ok := n.(*Typedef); ok {
			out = append(out, v)
		}
	}

	return out
}

// FieldListKind identifies the declaration a field list belongs to.
type FieldListKind uint8

const (
	StructFields FieldListKind = iota
	UnionFields
	ExceptionFields
	FunctionArgs // service function arguments
	ThrowsFields // a service function's throws clause
)

// WalkFieldLists visits the field lists of every struct, union,
// exception, service function argument, and throws clause in document
// order.
func (d *Document) WalkFieldLists(fn func(fields []*Field, kind FieldListKind)) {
	for _, st := range d.Structs() {
		fn(st.Fields, StructFields)
	}

	for _, union := range d.Unions() {
		fn(union.Fields, UnionFields)
	}

	for _, excep := range d.Exceptions() {
		fn(excep.Fields, ExceptionFields)
	}

	for _, svc := range d.Services() {
		for _, fnx := range svc.Functions {
			fn(fnx.Args, FunctionArgs)

			if fnx.Throws != nil {
				fn(fnx.Throws.Fields, ThrowsFields)
			}
		}
	}
}

// AnnotationSite is one AST node that can carry annotations. Legacy
// annotations decorate the site after its primary syntax; structured
// annotations lead it. A site groups both forms so consumers do not need to
// repeat the set of AST nodes that can carry annotations.
type AnnotationSite struct {
	Legacy     *Annotations
	Structured []*StructuredAnnotation
}

// eachAnnotationSite visits every node that can carry annotations, in tree
// preorder. New annotation-bearing node kinds belong in AnnotationSiteOf;
// consumers then inherit the coverage automatically.
func (d *Document) eachAnnotationSite(fn func(AnnotationSite)) {
	Walk(d, func(n Node) bool {
		if site, ok := AnnotationSiteOf(n); ok {
			fn(site)
		}

		return true
	})
}

// AnnotationSiteOf returns the annotations carried by n, if any node kind can
// carry them.
func AnnotationSiteOf(n Node) (AnnotationSite, bool) {
	var site AnnotationSite

	switch v := n.(type) {
	case *Namespace:
		site.Legacy, site.Structured = v.Annotations, v.Structured
	case *Const:
		site.Structured = v.Structured
	case *Typedef:
		site.Legacy, site.Structured = v.Annotations, v.Structured
	case *Enum:
		site.Legacy, site.Structured = v.Annotations, v.Structured
	case *EnumValue:
		site.Legacy = v.Annotations
	case *Struct:
		site.Legacy, site.Structured = v.Annotations, v.Structured
	case *Service:
		site.Legacy, site.Structured = v.Annotations, v.Structured
	case *Function:
		site.Legacy, site.Structured = v.Annotations, v.Structured
	case *Field:
		site.Legacy, site.Structured = v.Annotations, v.Structured
	case *FieldType:
		site.Legacy = v.Annotations
	default:
		return AnnotationSite{}, false
	}

	return site, true
}

// EachStructuredAnnotation visits every structured annotation in the
// document. Ordering follows the carrying nodes' tree preorder.
func (d *Document) EachStructuredAnnotation(fn func(*StructuredAnnotation)) {
	d.eachAnnotationSite(func(site AnnotationSite) {
		for _, sa := range site.Structured {
			fn(sa)
		}
	})
}

// EachAnnotation visits every legacy annotation group attached anywhere in
// the document.
func (d *Document) EachAnnotation(fn func(*Annotations)) {
	d.eachAnnotationSite(func(site AnnotationSite) {
		if site.Legacy != nil {
			fn(site.Legacy)
		}
	})
}
