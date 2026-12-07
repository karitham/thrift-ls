package analyzers

import (
	"context"
	"fmt"

	"github.com/karitham/thrift-ls/sema"
	"github.com/karitham/thrift-ls/store"
	"github.com/karitham/thrift-ls/syntax"
)

// UnusedIncludeCheck reports an include no reference in the file resolves
// into. Unused includes bloat the compile and make the dependency graph
// look worse than it is.
type UnusedIncludeCheck struct{}

func (c *UnusedIncludeCheck) Name() string {
	return "UnusedIncludeCheck"
}

func (c *UnusedIncludeCheck) AnalyzeFile(ctx context.Context, f sema.File) ([]sema.Diagnostic, error) {
	return unusedIncludeDiagnostics(ctx, f, f.PF), nil
}

// unusedIncludeDiagnostics warns on every include whose target file never
// receives a resolved reference from this document. A reference is a type
// name, a constant value identifier, or a service extends clause, used
// qualified ("base.Type") or unqualified (resolving through the include
// chain).
func unusedIncludeDiagnostics(ctx context.Context, f sema.File, pf *store.ParsedFile) []sema.Diagnostic {
	includes := pf.AST().Includes()
	if len(includes) == 0 {
		return nil
	}

	used := usedIncludes(ctx, f, pf)

	var ret []sema.Diagnostic

	content, contentErr := pf.Content()

	for _, inc := range includes {
		if used[inc] {
			continue
		}

		d := sema.Diagnostic{
			Span:     sema.SpanOf(pf, inc),
			Severity: sema.SeverityWarning,
			Code:     sema.CodeUnusedInclude,
			Message:  fmt.Sprintf("unused include %q", inc.PathText()),
		}

		// Delete the statement and line ending. If the source has trailing
		// comment trivia, leave the comment at its original column boundary.
		if contentErr == nil {
			span := sema.LineSpan(content, d.Span.Start)
			commentIndex := inc.TokEnd() + 1
			for commentIndex < len(pf.AST().Tokens) {
				comment := pf.AST().Tokens[commentIndex]
				if comment.Line != d.Span.Start.Line {
					break
				}

				if syntax.IsComment(comment.Kind) {
					span.End = sema.TokenSpan(&comment).Start
					indent := leadingWhitespace(content, span.Start.Offset)
					span.Start.Offset += indent
					span.Start.Col += indent

					break
				}

				if comment.Kind != syntax.TokenSemicolon {
					break
				}

				commentIndex++
			}

			d.Fixes = append(d.Fixes, sema.Fix{
				Title: fmt.Sprintf("Remove unused include %q", inc.PathText()),
				Edits: []sema.Edit{{Span: span}},
			})
		}

		ret = append(ret, d)
	}

	return ret
}

// usedIncludes marks every direct include whose graph receives at least one
// resolved reference. The index owns both slot dispatch and transitive route
// accounting, so this check cannot drift from navigation and diagnostics.
func usedIncludes(ctx context.Context, f sema.File, pf *store.ParsedFile) map[*syntax.Include]bool {
	used := make(map[*syntax.Include]bool)
	ix := f.Index()

	for _, ref := range pf.Index().References() {
		inc, err := ix.ReferenceInclude(ctx, pf, ref)
		if err == nil && inc != nil {
			used[inc] = true
		}
	}

	return used
}

func leadingWhitespace(content []byte, lineStart int) int {
	i := lineStart
	for i < len(content) && (content[i] == ' ' || content[i] == '\t') {
		i++
	}

	return i - lineStart
}
