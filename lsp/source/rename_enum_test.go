package source

import (
	"sort"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.lsp.dev/protocol"
	"go.lsp.dev/uri"

	"github.com/karitham/thrift-ls/store"
)

// TestRenameEnumQualifiedValues pins that renaming an enum also updates
// references in value positions (field defaults, const values), where the
// enum name appears as the qualifier of an enum value: songs.Song.FUWA
// becomes songs.NewName.FUWA, keeping the value part.
func TestRenameEnumQualifiedValues(t *testing.T) {
	tests := []struct {
		name    string
		files   map[string]string
		cursor  uri.URI
		pos     protocol.Position
		newName string
		// want maps each file to the ordered NewTexts of its edits.
		want map[string][]string
	}{
		{
			name: "cross-file qualified value references",
			files: map[string]string{
				"file:///tmp/songs.thrift": "enum Song {\n  FUWA_FUWA_TIME = 1,\n  MY_SONG = 2\n}\nconst Song favorite = Song.FUWA_FUWA_TIME\n",
				"file:///tmp/club.thrift":  "include \"songs.thrift\"\nstruct Club {\n  1: optional songs.Song favorite = songs.Song.FUWA_FUWA_TIME\n}\n",
			},
			cursor:  "file:///tmp/songs.thrift",
			pos:     protocol.Position{Line: 0, Character: 5}, // 'S' of Song
			newName: "HoukagoTeaTime",
			want: map[string][]string{
				"file:///tmp/songs.thrift": {
					"HoukagoTeaTime", // the const's Song type reference
					"HoukagoTeaTime", // the same-file Song.FUWA_FUWA_TIME qualifier
					"HoukagoTeaTime", // the enum definition under the cursor
				},
				"file:///tmp/club.thrift": {
					"HoukagoTeaTime", // the name segment of the songs.Song type reference
					"HoukagoTeaTime", // the songs.Song.FUWA_FUWA_TIME qualifier
				},
			},
		},
		{
			name: "type rename leaves value references untouched",
			files: map[string]string{
				"file:///tmp/songs.thrift": "enum Song {\n  FUWA_FUWA_TIME = 1\n}\n",
				"file:///tmp/club.thrift":  "include \"songs.thrift\"\nstruct Club {\n  1: optional songs.Song favorite = songs.Song.FUWA_FUWA_TIME\n}\n",
			},
			cursor:  "file:///tmp/club.thrift",
			pos:     protocol.Position{Line: 2, Character: 14}, // 'S' of the songs.Song type reference
			newName: "Track",
			want: map[string][]string{
				"file:///tmp/club.thrift": {
					"Track", // the name segment of the type reference under the cursor
				},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			changes := make([]*store.FileChange, 0, len(tt.files))
			for file, src := range tt.files {
				changes = append(changes, &store.FileChange{
					URI:     uri.URI(file),
					Version: 0,
					Content: []byte(src),
					From:    store.FileChangeTypeDidOpen,
				})
			}

			view := store.BuildViewForTest(changes)

			edit, err := Rename(t.Context(), view, tt.cursor, tt.pos, tt.newName)
			require.NoError(t, err)

			for file, wantNewTexts := range tt.want {
				edits := edit.Changes[uri.URI(file)]
				require.Len(t, edits, len(wantNewTexts), "edits for %s", file)

				var got []string
				for _, te := range edits {
					got = append(got, te.NewText)
					assert.Greater(t, te.Range.End.Character, te.Range.Start.Character,
						"edit %q in %s covers a range", te.NewText, file)
				}

				// A workspace edit must not carry overlapping edits: a
				// client applies them against one document version.
				sorted := append([]protocol.TextEdit(nil), edits...)
				sort.Slice(sorted, func(i, j int) bool {
					a, b := sorted[i].Range.Start, sorted[j].Range.Start
					if a.Line != b.Line {
						return a.Line < b.Line
					}

					return a.Character < b.Character
				})
				for i := 1; i < len(sorted); i++ {
					prev, cur := sorted[i-1].Range, sorted[i].Range
					if prev.Start.Line == cur.Start.Line {
						assert.LessOrEqual(t, prev.End.Character, cur.Start.Character,
							"edits in %s must not overlap", file)
					}
				}

				assert.Equal(t, wantNewTexts, got, "edits for %s", file)
			}
		})
	}
}
