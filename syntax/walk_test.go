package syntax

import (
	"fmt"
	"reflect"
	"slices"
	"testing"
)

// TestWalkPreorder pins the traversal order over every child-bearing node
// kind: Document, Namespace, Include, Const, Enum, Typedef, Struct, Service,
// nested container types, const list/map values, and function signatures.
// The order must match nodeChildren's child enumeration exactly.
func TestWalkPreorder(t *testing.T) {
	src := `namespace go demo

include "shared.thrift"

const i32 MAX = 3

enum Color {
  RED,
  BLUE = 2
}

typedef shared.Color Alias

struct User {
  1: required shared.Color fav;
  2: optional map<string, list<i32>> idx = {"a": [1]};
}

service Svc extends Base {
  User get(1: i32 id) throws (string err)
}
`
	doc, errs := Parse([]byte(src))
	for _, e := range errs {
		if e.Severity == SeverityError {
			t.Fatalf("unexpected parse errors: %v", errs)
		}
	}

	want := []string{
		"*syntax.Document",
		"*syntax.Namespace",
		"*syntax.Identifier", // demo
		"*syntax.Include",
		"*syntax.Const",
		"*syntax.FieldType",  // i32
		"*syntax.Identifier", // MAX
		"*syntax.ConstValue", // 3
		"*syntax.Enum",
		"*syntax.Identifier", // Color
		"*syntax.EnumValue",  // RED
		"*syntax.Identifier", // RED
		"*syntax.EnumValue",  // BLUE
		"*syntax.Identifier", // BLUE
		"*syntax.Typedef",
		"*syntax.FieldType",  // shared.Color
		"*syntax.Identifier", // shared.Color
		"*syntax.Identifier", // Alias
		"*syntax.Struct",
		"*syntax.Identifier", // User
		"*syntax.Field",      // fav
		"*syntax.FieldType",  // shared.Color
		"*syntax.Identifier", // shared.Color
		"*syntax.Identifier", // fav
		"*syntax.Field",      // idx
		"*syntax.FieldType",  // map<...>
		"*syntax.FieldType",  // string key
		"*syntax.FieldType",  // list<...>
		"*syntax.FieldType",  // i32 element
		"*syntax.Identifier", // idx
		"*syntax.ConstValue", // {"a": [1]}
		"*syntax.ConstValue", // "a"
		"*syntax.ConstValue", // [1]
		"*syntax.ConstValue", // 1
		"*syntax.Service",
		"*syntax.Identifier", // Svc
		"*syntax.Identifier", // Base
		"*syntax.Function",
		"*syntax.Identifier", // get
		"*syntax.FieldType",  // User
		"*syntax.Identifier", // User
		"*syntax.Field",      // id
		"*syntax.FieldType",  // i32
		"*syntax.Identifier", // id
		"*syntax.Throws",
		"*syntax.Field",      // err
		"*syntax.FieldType",  // string
		"*syntax.Identifier", // err
	}

	got := []string{}
	Walk(doc, func(n Node) bool {
		got = append(got, reflect.TypeOf(n).String())

		return true
	})
	if !slices.Equal(got, want) {
		t.Errorf("preorder mismatch:\n got (%d):\n%v\nwant (%d):\n%v", len(got), got, len(want), want)
	}
}

// TestWalkCollectsIdentifiers checks that a document's identifier names are
// all reachable through Walk: definition names, field names, references,
// namespace names, and extends targets.
func TestWalkCollectsIdentifiers(t *testing.T) {
	src := `namespace go demo

include "shared.thrift"

typedef shared.Color Alias

struct User {
  1: shared.Color fav;
}

service Svc extends Base {
  void ping()
}
`
	doc, errs := Parse([]byte(src))
	for _, e := range errs {
		if e.Severity == SeverityError {
			t.Fatalf("unexpected parse errors: %v", errs)
		}
	}

	var got []string

	Walk(doc, func(n Node) bool {
		if id, ok := n.(*Identifier); ok {
			got = append(got, id.Text)
		}

		return true
	})

	want := []string{"demo", "shared.Color", "shared.Color", "Alias", "User", "fav", "Svc", "Base", "ping"}
	slices.Sort(got)
	slices.Sort(want)

	if !slices.Equal(got, want) {
		t.Errorf("identifiers = %v, want %v", got, want)
	}
}

// TestWalkDescendControl verifies that returning false skips a subtree.
func TestWalkDescendControl(t *testing.T) {
	doc, errs := Parse([]byte(`struct A { 1: i32 x }`))
	for _, e := range errs {
		if e.Severity == SeverityError {
			t.Fatalf("unexpected parse errors: %v", errs)
		}
	}

	var visits int

	Walk(doc, func(Node) bool {
		visits++

		return false
	})

	if visits != 1 {
		t.Errorf("visits = %d, want 1 (only the root)", visits)
	}
}

// TestNodeChildrenLeaves pins the explicit leaf node types: they have no
// children, so traversals stop at them by design rather than by accident.
func TestNodeChildrenLeaves(t *testing.T) {
	leaves := []Node{
		&Identifier{},
		&Include{},
		&CPPInclude{},
		&Annotation{},
		&Annotations{},
	}

	for _, leaf := range leaves {
		if got := nodeChildren(leaf); got != nil {
			t.Errorf("%T children = %v, want nil", leaf, got)
		}
	}

	if got := nodeChildren(&StructuredAnnotation{Name: &Identifier{}}); len(got) != 1 {
		t.Errorf("StructuredAnnotation children = %v, want [Name]", got)
	}
}

// TestEachAnnotation pins the coverage of EveryAnnotation: every group on
// namespaces, typedefs, structs, fields, enum values, services, functions,
// arguments, throws members, and container types is visited.
func TestEachAnnotation(t *testing.T) {
	src := `namespace go demo (ns.note = "x")

typedef i32 T (td.a)

enum E { RED } (e.a)
enum E2 { GREEN (green.a) }

struct S {
  1: required string f (f.ann);
  2: required map<string, i32> (map.ann) m;
} (s.ann = "1")

service Svc {
  void go(1: string arg (arg.ann)) throws (1: string err (err.ann))
} (svc.ann)
`
	doc, errs := Parse([]byte(src))
	for _, e := range errs {
		if e.Severity == SeverityError {
			t.Fatalf("unexpected parse errors: %v", errs)
		}
	}

	var got []string

	doc.EachAnnotation(func(a *Annotations) {
		for _, item := range a.Items {
			got = append(got, item.Name.Text)
		}
	})

	want := []string{"ns.note", "td.a", "e.a", "green.a", "s.ann", "f.ann", "map.ann", "svc.ann", "arg.ann", "err.ann"}
	slices.Sort(got)
	slices.Sort(want)

	if !slices.Equal(got, want) {
		t.Errorf("annotations = %v, want %v", got, want)
	}
}

// TestAnnotationSites pins which node kinds carry annotations and what the
// shared accessors expose, against literal expectations: indexing, folding,
// and semantic tokens all inherit this coverage from AnnotationSiteOf.
func TestAnnotationSites(t *testing.T) {
	doc, errs := Parse([]byte(`@top.Flag(1)
namespace go demo (ns = "x")

@const.Flag(2)
const list<i32> C = [1]

@td.Flag(3)
typedef map<string, i32> (type_note = "x") T (td_note = "x")

@enum.Flag(4)
enum E { A (member_note = "x") } (enum_note = "x")

@struct.Flag(5)
struct S {
  @field.Flag(6) 1: list<string> (list_note = "x") x (field_note = "x")
} (struct_note = "x")

@service.Flag(7)
service Svc {
  @fn.Flag(8) i32 f(@arg.Flag(9) 1: string (arg_type_note = "x") x (arg_note = "x")) throws (@throws.Flag(10) 1: string e (throws_note = "x")) (fn_note = "x")
} (svc_note = "x")
`))
	for _, err := range errs {
		if err.Severity == SeverityError {
			t.Fatalf("unexpected parse errors: %v", errs)
		}
	}

	var legacy, structured []string

	doc.EachAnnotation(func(a *Annotations) {
		for _, item := range a.Items {
			legacy = append(legacy, item.Name.Text)
		}
	})
	doc.EachStructuredAnnotation(func(a *StructuredAnnotation) {
		structured = append(structured, a.Name.Text)
	})

	wantLegacy := []string{"arg_note", "arg_type_note", "enum_note", "field_note", "fn_note",
		"list_note", "member_note", "ns", "struct_note", "svc_note", "td_note", "throws_note", "type_note"}
	wantStructured := []string{"arg.Flag", "const.Flag", "enum.Flag", "field.Flag", "fn.Flag",
		"service.Flag", "struct.Flag", "td.Flag", "throws.Flag", "top.Flag"}

	slices.Sort(legacy)
	slices.Sort(structured)

	if !slices.Equal(legacy, wantLegacy) {
		t.Errorf("legacy annotations = %v, want %v", legacy, wantLegacy)
	}

	if !slices.Equal(structured, wantStructured) {
		t.Errorf("structured annotations = %v, want %v", structured, wantStructured)
	}

	// AnnotationSiteOf answers for every annotation-carrying kind the walk
	// reaches, and for nothing else.
	carrying := make(map[string]bool)

	Walk(doc, func(n Node) bool {
		if _, ok := AnnotationSiteOf(n); ok {
			carrying[fmt.Sprintf("%T", n)] = true
		}

		return true
	})

	got := make([]string, 0, len(carrying))
	for kind := range carrying {
		got = append(got, kind)
	}

	slices.Sort(got)

	want := []string{"*syntax.Const", "*syntax.Enum", "*syntax.EnumValue", "*syntax.Field",
		"*syntax.FieldType", "*syntax.Function", "*syntax.Namespace", "*syntax.Service",
		"*syntax.Struct", "*syntax.Typedef"}
	if !slices.Equal(got, want) {
		t.Errorf("annotation-carrying kinds = %v, want %v", got, want)
	}

	if _, ok := AnnotationSiteOf(doc); ok {
		t.Error("a document carries no annotations of its own")
	}
}

func TestWalkConstValueKeys(t *testing.T) {
	doc, errs := Parse([]byte(`@Meta{field: MODE, nested: {inner: Color.RED}, items: [LIMIT]}
struct S {}`))
	if len(errs) != 0 {
		t.Fatalf("parse errors: %v", errs)
	}

	idents := func(keys bool) []string {
		var got []string

		WalkConstValue(doc.Structs()[0].Structured[0].Value, keys, func(v *ConstValue) {
			if v.Kind == ValueIdent {
				got = append(got, v.Text)
			}
		})

		slices.Sort(got)

		return got
	}

	if got, want := idents(false), []string{"Color.RED", "LIMIT", "MODE"}; !slices.Equal(got, want) {
		t.Errorf("values without keys = %v, want %v", got, want)
	}

	if got, want := idents(true), []string{"Color.RED", "LIMIT", "MODE", "field", "inner", "items", "nested"}; !slices.Equal(got, want) {
		t.Errorf("values with keys = %v, want %v", got, want)
	}
}

func TestWalkConstValueScalarRoot(t *testing.T) {
	var got []string

	WalkConstValue(&ConstValue{Kind: ValueIdent, Text: "MODE"}, false, func(v *ConstValue) {
		got = append(got, v.Text)
	})

	if !slices.Equal(got, []string{"MODE"}) {
		t.Errorf("scalar root = %v, want [MODE]", got)
	}
}

func TestIncludeName(t *testing.T) {
	for path, want := range map[string]string{
		"base.thrift":              "base",
		"dir/base.thrift":          "base",
		"federation.gundam.thrift": "federation.gundam",
		"base.idl":                 "base",
		"base":                     "base",
	} {
		if got := IncludeName(path); got != want {
			t.Errorf("IncludeName(%q) = %q, want %q", path, got, want)
		}
	}
}
