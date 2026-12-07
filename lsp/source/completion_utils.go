package source

import (
	"os"
	"path"
	"path/filepath"
	"strings"

	"go.lsp.dev/protocol"

	"github.com/karitham/thrift-ls/syntax"
)

// ListDirAndFiles lists the entries matching the typed include path prefix,
// one level deep, under the current file's directory and every configured
// include path root. Directories are returned with a trailing slash; only
// .thrift files are returned. Results are deduplicated across roots.
func ListDirAndFiles(dir string, includePaths []string, prefix string) []Candidate {
	prefix = strings.Trim(prefix, "'\"")

	roots := make([]string, 0, 1+len(includePaths))
	if dir != "" {
		roots = append(roots, dir)
	}

	for _, p := range includePaths {
		if p != "" {
			roots = append(roots, p)
		}
	}

	// Split the typed prefix into the directory part (resolved per root)
	// and the file prefix.
	dirPart, filePrefix := "", prefix
	if i := strings.LastIndex(prefix, "/"); i >= 0 {
		dirPart, filePrefix = prefix[:i+1], prefix[i+1:]
	}

	seen := make(map[string]struct{})

	var res []Candidate

	for _, root := range roots {
		entries, err := os.ReadDir(filepath.Join(root, filepath.FromSlash(dirPart)))
		if err != nil {
			continue
		}

		for _, e := range entries {
			name := e.Name()
			if !strings.HasPrefix(name, filePrefix) {
				continue
			}

			var text string

			switch {
			case e.IsDir():
				text = path.Join(dirPart, name) + "/"
			case strings.HasSuffix(name, ".thrift"):
				text = path.Join(dirPart, name)
			default:
				continue
			}

			if _, ok := seen[text]; ok {
				continue
			}

			seen[text] = struct{}{}

			res = append(res, Candidate{
				showText:   text,
				insertText: text,
				format:     protocol.InsertTextFormatPlainText,
			})
		}
	}

	return res
}

// includeForPrefix returns the direct include whose alias is the longest
// prefix of prefix followed by a dot, with the text typed after that alias.
// "ann.Na" selects annotations and leaves "Na"; nil when the prefix names no
// include. Callers that need the edit range use the remainder to tell a
// complete alias ("ann.") from a partial one ("ann.Na").
func includeForPrefix(doc *syntax.Document, prefix string) (*syntax.Include, string) {
	var match *syntax.Include

	for _, inc := range doc.Includes() {
		if name := inc.Name(); strings.HasPrefix(prefix, name+".") && (match == nil || len(name) > len(match.Name())) {
			match = inc
		}
	}

	if match == nil {
		return nil, ""
	}

	return match, strings.TrimPrefix(prefix, match.Name()+".")
}
