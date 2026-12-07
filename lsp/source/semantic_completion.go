package source

import (
	"context"

	"go.lsp.dev/protocol"
	"go.lsp.dev/uri"

	"github.com/karitham/thrift-ls/store"
	"github.com/karitham/thrift-ls/syntax"
)

// typeCandidates collects declared types and base/container keywords.
func typeCandidates(ctx context.Context, view *store.View, file uri.URI, c Context) []Candidate {
	res := typeDefinitionCandidates(ctx, view, file, c)

	for _, kw := range typeKeywords {
		res = append(res, Candidate{showText: kw.text, insertText: kw.text, format: kw.format})
	}

	sortCandidates(res)

	return res
}

// typeDefinitionCandidates returns only declared types. Structured
// annotations use it directly so base keywords cannot complete after @.
// A type is suggested in the spelling that resolves to it from this file:
// bare for the file itself, qualified for a direct include. Types reachable
// only through another include are left out: no spelling of theirs is known
// to resolve here.
func typeDefinitionCandidates(ctx context.Context, view *store.View, file uri.URI, c Context) []Candidate {
	if include, ok := completionInclude(ctx, view, c.Doc, file, c.Prefix); ok {
		pf, err := view.Parse(ctx, include.URI)
		if err != nil || pf.AST() == nil {
			return nil
		}

		names := make(map[string]struct{})
		collectTypeNames(pf.AST(), names)

		res := make([]Candidate, 0, len(names))
		for name := range names {
			show := include.Name + "." + name
			res = append(res, Candidate{showText: show, insertText: show, format: protocol.InsertTextFormatPlainText})
		}

		sortCandidates(res)

		return res
	}

	names := make(map[string]struct{})
	collectTypeNames(c.Doc, names)
	res := setCandidates(names)

	for _, inc := range directIncludes(ctx, view, file, c.Doc) {
		pf, err := view.Parse(ctx, inc.URI)
		if err != nil || pf.AST() == nil {
			continue
		}

		incNames := make(map[string]struct{})
		collectTypeNames(pf.AST(), incNames)

		for name := range incNames {
			show := inc.Name + "." + name
			res = append(res, Candidate{showText: show, insertText: show, format: protocol.InsertTextFormatPlainText})
		}
	}

	sortCandidates(res)

	return res
}

type directInclude struct {
	Name string
	URI  uri.URI
}

func directIncludes(ctx context.Context, view *store.View, file uri.URI, doc *syntax.Document) []directInclude {
	resolver := view.Resolver()
	out := make([]directInclude, 0, len(doc.Includes()))

	for _, inc := range doc.Includes() {
		if path := inc.PathText(); path != "" {
			out = append(out, directInclude{Name: inc.Name(), URI: resolver.ResolveInclude(ctx, file, path)})
		}
	}

	return out
}

// completionInclude reports the direct include a complete or partial alias
// prefix selects.
func completionInclude(ctx context.Context, view *store.View, doc *syntax.Document, file uri.URI, prefix string) (directInclude, bool) {
	inc, _ := includeForPrefix(doc, prefix)
	if inc == nil || inc.PathText() == "" {
		return directInclude{}, false
	}

	return directInclude{Name: inc.Name(), URI: view.Resolver().ResolveInclude(ctx, file, inc.PathText())}, true
}

// collectTypeNames adds the type definition names of a document to names:
// structs, unions, exceptions, enums, and typedefs. Services are not
// types and never complete in a type position.
func collectTypeNames(ast *syntax.Document, names map[string]struct{}) {
	for _, st := range ast.Structs() {
		names[st.Name.Text] = struct{}{}
	}

	for _, st := range ast.Unions() {
		names[st.Name.Text] = struct{}{}
	}

	for _, st := range ast.Exceptions() {
		names[st.Name.Text] = struct{}{}
	}

	for _, enum := range ast.Enums() {
		names[enum.Name.Text] = struct{}{}
	}

	for _, td := range ast.Typedefs() {
		names[td.Name.Text] = struct{}{}
	}
}

// typeKeywords are the base and container type keywords offered in a type
// position.
var typeKeywords = []struct {
	text   string
	format protocol.InsertTextFormat
}{
	{"bool", protocol.InsertTextFormatPlainText},
	{"byte", protocol.InsertTextFormatPlainText},
	{"i8", protocol.InsertTextFormatPlainText},
	{"i16", protocol.InsertTextFormatPlainText},
	{"i32", protocol.InsertTextFormatPlainText},
	{"i64", protocol.InsertTextFormatPlainText},
	{"double", protocol.InsertTextFormatPlainText},
	{"string", protocol.InsertTextFormatPlainText},
	{"binary", protocol.InsertTextFormatPlainText},
	{"slist", protocol.InsertTextFormatPlainText},
	{"uuid", protocol.InsertTextFormatPlainText},
	{"list<$1>", protocol.InsertTextFormatSnippet},
	{"set<$1>", protocol.InsertTextFormatSnippet},
	{"map<$1, $2>", protocol.InsertTextFormatSnippet},
}

// valueCandidates collects constants and enum values visible in the value
// slot. A prefix beginning with a direct include name scopes candidates to
// that file and keeps the qualifier in labels.
func valueCandidates(ctx context.Context, view *store.View, file uri.URI, doc *syntax.Document, prefix string) []Candidate {
	if include, ok := completionInclude(ctx, view, doc, file, prefix); ok {
		pf, err := view.Parse(ctx, include.URI)
		if err != nil || pf.AST() == nil {
			return nil
		}

		names := valueNames(pf.AST())
		res := make([]Candidate, 0, len(names))
		for name := range names {
			show := include.Name + "." + name
			res = append(res, Candidate{showText: show, insertText: show, format: protocol.InsertTextFormatPlainText})
		}

		sortCandidates(res)

		return res
	}

	names := valueNames(doc)
	for _, inc := range includedFiles(view, file) {
		if pf, err := view.Parse(ctx, inc); err == nil && pf.AST() != nil {
			for name := range valueNames(pf.AST()) {
				names[name] = struct{}{}
			}
		}
	}

	return setCandidates(names)
}

func valueNames(ast *syntax.Document) map[string]struct{} {
	names := make(map[string]struct{})
	for _, cst := range ast.Consts() {
		names[cst.Name.Text] = struct{}{}
	}

	for _, enum := range ast.Enums() {
		names[enum.Name.Text] = struct{}{}
		for _, value := range enum.Values {
			names[value.Name.Text] = struct{}{}
			names[enum.Name.Text+"."+value.Name.Text] = struct{}{}
		}
	}

	return names
}

// includedFiles returns the files transitively included by file, per the
// include graph.
func includedFiles(view *store.View, file uri.URI) []uri.URI {
	var out []uri.URI

	visited := make(map[uri.URI]bool)

	var visit func(f uri.URI)

	visit = func(f uri.URI) {
		if visited[f] {
			return
		}

		visited[f] = true

		for _, inc := range view.Includes(f) {
			out = append(out, inc)
			visit(inc)
		}
	}
	visit(file)

	return out
}
