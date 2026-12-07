package source

import (
	"context"
	"path/filepath"
	"sort"

	"go.lsp.dev/protocol"
	"go.lsp.dev/uri"

	"github.com/karitham/thrift-ls/sema"
	"github.com/karitham/thrift-ls/store"
	"github.com/karitham/thrift-ls/syntax"
)

// Provider supplies completion candidates for one grammar slot. Prefix
// filtering, sorting, the edit range, and the item cap stay in the shared
// pipeline (TokenCompletion.Completion).
type Provider interface {
	// Candidates returns unfiltered candidates for the slot. The current
	// context carries the prefix and the document.
	Candidates(ctx context.Context, view *store.View, file uri.URI, c Context) []Candidate
}

// providersFor returns the providers for a slot: the exact slot provider
// first, then supplementary providers (e.g. base type keywords on type
// positions). Unknown or intentionally empty slots (CtxNone, CtxFieldID,
// CtxDefinitionName, CtxFunctionName, CtxAnnotationValue) return nothing.
func providersFor(kind ContextKind) []Provider {
	switch kind {
	case CtxIncludePath:
		return []Provider{includeProvider{}}
	case CtxType:
		// The type provider covers base and container keywords itself, so
		// the identifier-dumping keyword provider cannot leak non-type
		// names (services) into a type position.
		return []Provider{typeProvider{}}
	case CtxFieldValue:
		return []Provider{valueProvider{}}
	case CtxFieldName:
		return []Provider{fieldNameProvider{}}
	case CtxEnumValueName:
		return []Provider{valueProvider{}}
	case CtxAnnotationKey:
		return []Provider{annotationKeyProvider{}}
	case CtxStructuredAnnotationType:
		return []Provider{structuredAnnotationTypeProvider{}}
	case CtxStructuredAnnotationField:
		return []Provider{structuredAnnotationFieldProvider{}}
	case CtxServiceExtends:
		return []Provider{serviceExtendsProvider{}}
	case CtxKeyword:
		return []Provider{keywordProvider{}}
	default:
		return nil
	}
}

type includeProvider struct{}

func (includeProvider) Candidates(_ context.Context, view *store.View, file uri.URI, c Context) []Candidate {
	return ListDirAndFiles(filepath.Dir(file.FsPath()), view.Resolver().IncludePaths(), c.Prefix)
}

type typeProvider struct{}

func (typeProvider) Candidates(ctx context.Context, view *store.View, file uri.URI, c Context) []Candidate {
	return typeCandidates(ctx, view, file, c)
}

type valueProvider struct{}

func (valueProvider) Candidates(ctx context.Context, view *store.View, file uri.URI, c Context) []Candidate {
	return valueCandidates(ctx, view, file, c.Doc, c.Prefix)
}

type keywordProvider struct{}

// Candidates returns the keyword snippets and every identifier token known
// to the file (and its includes).
func (keywordProvider) Candidates(_ context.Context, view *store.View, file uri.URI, _ Context) []Candidate {
	res := make([]Candidate, 0, len(keywords)+16)

	for text, format := range keywords {
		res = append(res, Candidate{showText: text, insertText: text, format: format})
	}

	for text := range view.TokensForFile(file) {
		res = append(res, Candidate{showText: text, insertText: text, format: protocol.InsertTextFormatPlainText})
	}

	return res
}

type fieldNameProvider struct{}

// Candidates returns the field modifiers and every identifier token, so a
// field name position suggests required/optional and names from the
// codebase — never value candidates.
func (fieldNameProvider) Candidates(_ context.Context, view *store.View, file uri.URI, _ Context) []Candidate {
	res := []Candidate{
		{showText: "required", insertText: "required", format: protocol.InsertTextFormatPlainText},
		{showText: "optional", insertText: "optional", format: protocol.InsertTextFormatPlainText},
	}

	for text := range view.TokensForFile(file) {
		res = append(res, Candidate{showText: text, insertText: text, format: protocol.InsertTextFormatPlainText})
	}

	return res
}

type annotationKeyProvider struct{}

// Candidates collects the annotation names used in the file and its
// transitively included files.
func (annotationKeyProvider) Candidates(ctx context.Context, view *store.View, file uri.URI, c Context) []Candidate {
	keys := make(map[string]struct{})

	collect := func(pf *store.ParsedFile) {
		pf.EachAnnotationKey(func(key string) { keys[key] = struct{}{} })
	}

	if current, err := view.Parse(ctx, file); err == nil {
		collect(current)
	}

	for _, inc := range includedFiles(view, file) {
		if pf, err := view.Parse(ctx, inc); err == nil && pf.AST() != nil {
			collect(pf)
		}
	}

	return setCandidates(keys)
}

type structuredAnnotationTypeProvider struct{}

func (structuredAnnotationTypeProvider) Candidates(ctx context.Context, view *store.View, file uri.URI, c Context) []Candidate {
	return typeDefinitionCandidates(ctx, view, file, c)
}

type structuredAnnotationFieldProvider struct{}

func (structuredAnnotationFieldProvider) Candidates(ctx context.Context, view *store.View, file uri.URI, c Context) []Candidate {
	name := structuredAnnotationNameAt(c.Doc, c.Path, c.Offset)
	if name == "" {
		return nil
	}

	pf, err := view.Parse(ctx, file)
	if err != nil || pf.AST() == nil {
		return nil
	}

	fields, _ := sema.NewIndex(view).StructFields(ctx, pf, name)
	if len(fields) == 0 {
		return nil
	}

	names := make(map[string]struct{}, len(fields))
	for _, field := range fields {
		if field.Name != nil {
			names[field.Name.Text] = struct{}{}
		}
	}

	return setCandidates(names)
}

// structuredAnnotationNameAt returns the name of the annotation carrying the
// cursor, including while its value is incomplete and no AST node exists yet.
func structuredAnnotationNameAt(doc *syntax.Document, path []syntax.Node, offset int) string {
	if sa := structuredAnnotationInPath(path); sa != nil && sa.Name != nil {
		return sa.Name.Text
	}

	idx, _ := tokenAt(doc, offset)
	name, ok := activeStructuredAnnotationTokens(doc, syntax.PrevReal(doc.Tokens, idx))
	if !ok || name >= len(doc.Tokens) || doc.Tokens[name].Kind != syntax.TokenIdentifier {
		return ""
	}

	return doc.Tokens[name].Text
}

type serviceExtendsProvider struct{}

// Candidates returns the service names from the file and its includes.
func (serviceExtendsProvider) Candidates(ctx context.Context, view *store.View, file uri.URI, c Context) []Candidate {
	names := make(map[string]struct{})

	collect := func(doc *syntax.Document) {
		for _, svc := range doc.Services() {
			names[svc.Name.Text] = struct{}{}
		}
	}

	collect(c.Doc)

	for _, inc := range includedFiles(view, file) {
		if pf, err := view.Parse(ctx, inc); err == nil && pf.AST() != nil {
			collect(pf.AST())
		}
	}

	return setCandidates(names)
}

// setCandidates converts a name set into alphabetically sorted candidates.
func setCandidates(names map[string]struct{}) []Candidate {
	res := make([]Candidate, 0, len(names))

	for name := range names {
		res = append(res, Candidate{showText: name, insertText: name, format: protocol.InsertTextFormatPlainText})
	}

	sortCandidates(res)

	return res
}

// sortCandidates sorts candidates alphabetically by show text.
func sortCandidates(res []Candidate) {
	sort.Slice(res, func(i, j int) bool { return res[i].showText < res[j].showText })
}
