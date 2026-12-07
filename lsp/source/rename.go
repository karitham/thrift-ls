package source

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf16"

	"go.lsp.dev/protocol"
	"go.lsp.dev/uri"

	"github.com/karitham/thrift-ls/sema"
	"github.com/karitham/thrift-ls/store"
)

// PrepareRename returns the range of the identifier under the cursor when
// renaming is supported: definition names, const values, and services.
func PrepareRename(ctx context.Context, view *store.View, file uri.URI, pos protocol.Position) (res *protocol.Range, err error) {
	pf, target, err := resolveTarget(ctx, view, file, pos)
	if err != nil {
		return res, err
	}

	switch target.kind {
	case TargetDefinition, TargetConstValue, TargetService:
		rg := renamedRange(nodeRange(pf, target.node), target.text())

		return &rg, nil
	case TargetTypeName:
		// Rename supports type references; basic types are the only
		// position it rejects, so prepare must reject them too.
		ft := target.fieldType()
		if ft == nil || sema.TypeReferenceName(ft) == "" || sema.IsBasicType(sema.TypeReferenceName(ft)) {
			return nil, fmt.Errorf("rename not supported for basic types")
		}

		rg := renamedRange(nodeRange(pf, target.node), target.text())

		return &rg, nil
	}

	return nil, fmt.Errorf("rename not supported at this position")
}

// Rename renames the definition under the cursor and all its references,
// preserving include qualifiers on qualified references (user.Test becomes
// user.newtext, not newtext).
func Rename(ctx context.Context, view *store.View, file uri.URI, pos protocol.Position, newName string) (res *protocol.WorkspaceEdit, err error) {
	pf, target, err := resolveTarget(ctx, view, file, pos)
	if err != nil {
		return res, err
	}

	var refs []indexHit

	switch target.kind {
	case TargetTypeName:
		ft := target.fieldType()
		if ft == nil || sema.TypeReferenceName(ft) == "" || sema.IsBasicType(sema.TypeReferenceName(ft)) {
			return nil, fmt.Errorf("rename not supported for basic types")
		}

		refs, err = searchTypeNameRefs(ctx, sema.NewIndex(view), view, pf, target)
		if err != nil {
			return nil, err
		}

	case TargetConstValue:
		refs, err = searchConstValueRefs(ctx, sema.NewIndex(view), view, pf, target)
		if err != nil {
			return nil, err
		}

	case TargetService:
		svcName := target.identifier().Text
		if !strings.Contains(svcName, ".") {
			svcName = fmt.Sprintf("%s.%s", sema.IncludeNameOf(file), svcName)
		} else {
			include, _ := sema.ParseIdent(file, pf.AST().Includes(), svcName)

			resolver := view.Resolver()
			if path := resolver.GetIncludePath(pf.AST(), include); path != "" {
				file = resolver.ResolveInclude(ctx, file, path)
			}
		}

		refs, err = searchServiceRefs(ctx, sema.NewIndex(view), view, file, svcName)
		if err != nil {
			return nil, err
		}

	case TargetDefinition:
		refs, err = searchDefRefs(ctx, sema.NewIndex(view), view, file, pf, target)
		if err != nil {
			return nil, err
		}

	default:
		return nil, fmt.Errorf("rename not supported at this position")
	}

	// The definition under the cursor itself.
	refs = append(refs, indexHit{
		loc: protocol.Location{
			URI:   file,
			Range: nodeRange(pf, target.node),
		},
		text: target.text(),
	})

	return convertHitsToWorkspaceEdit(refs, newName), nil
}

// renamedRange narrows rg — the range of the whole reference text — to the
// last dotted segment: renaming "songs.Song" replaces "Song" and leaves the
// include qualifier alone. Edits then never overlap, and no edit has to
// rebuild a qualifier.
func renamedRange(rg protocol.Range, text string) protocol.Range {
	i := strings.LastIndexByte(text, '.')
	if i < 0 {
		return rg
	}

	rg.Start.Character += uint32(len(utf16.Encode([]rune(text[:i+1]))))

	return rg
}

// convertHitsToWorkspaceEdit groups the edits by file, one per occurrence:
// the same name segment can be reported by several searches (a type
// reference is also the definition under the cursor), and a workspace edit
// must not carry the same range twice.
func convertHitsToWorkspaceEdit(refs []indexHit, newName string) *protocol.WorkspaceEdit {
	changes := make(map[uri.URI][]protocol.TextEdit)
	seen := make(map[struct {
		uri.URI
		protocol.Range
	}]bool, len(refs))

	for i := range refs {
		rg := renamedRange(refs[i].loc.Range, refs[i].text)
		key := struct {
			uri.URI
			protocol.Range
		}{URI: refs[i].loc.URI, Range: rg}
		if seen[key] {
			continue
		}

		seen[key] = true

		changes[refs[i].loc.URI] = append(changes[refs[i].loc.URI], protocol.TextEdit{
			Range:   rg,
			NewText: newName,
		})
	}

	return &protocol.WorkspaceEdit{
		Changes: changes,
	}
}
