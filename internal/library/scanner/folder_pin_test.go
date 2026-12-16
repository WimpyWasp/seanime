package scanner

import (
	"os"
	"path/filepath"
	"seanime/internal/database/models"
	"seanime/internal/library/anime"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func pin(mediaId int, path string) *models.AnimeFolderPin {
	return &models.AnimeFolderPin{MediaId: mediaId, Path: path}
}

func TestFolderPinIndexMediaIdFor(t *testing.T) {
	index := NewFolderPinIndex([]*models.AnimeFolderPin{
		pin(1, "/anime/Slime"),
		pin(4, "/anime/Slime/S4/"),
		nil,
		pin(0, "/anime/ignored"),
	})

	tests := []struct {
		name string
		path string
		want int
	}{
		{"file in pinned folder", "/anime/Slime/ep1.mkv", 1},
		{"deepest pin wins", "/anime/Slime/S4/ep1.mkv", 4},
		{"nested folder inherits pin", "/anime/Slime/S4/batch/ep1.mkv", 4},
		{"sibling with same prefix is not pinned", "/anime/Slime Extra/ep1.mkv", 0},
		{"unrelated file", "/anime/Other/ep1.mkv", 0},
		{"pin without media ID is dropped", "/anime/ignored/ep1.mkv", 0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, index.MediaIdFor(tt.path))
		})
	}
}

func TestAssignFolderPins(t *testing.T) {
	index := NewFolderPinIndex([]*models.AnimeFolderPin{pin(4, "/anime/Slime/S4")})
	inFolder := &anime.LocalFile{Path: "/anime/Slime/S4/ep1.mkv"}
	outside := &anime.LocalFile{Path: "/anime/Slime/S3/ep1.mkv", MediaId: 3}

	unpinned, pinned := assignFolderPins([]*anime.LocalFile{inFolder, outside}, index)

	assert.Equal(t, []*anime.LocalFile{inFolder}, pinned)
	assert.Equal(t, 4, inFolder.MediaId)
	assert.Equal(t, []*anime.LocalFile{outside}, unpinned)
	assert.Equal(t, 3, outside.MediaId)
}

func TestFolderPinRootsOutside(t *testing.T) {
	roots := FolderPinRootsOutside([]string{"/anime"}, []*models.AnimeFolderPin{
		pin(1, "/anime/Slime/S4"),
		pin(2, "/other/Show/Season 1"),
		pin(3, "/other/Show"),
		pin(4, "/anime"),
		nil,
	})

	assert.Equal(t, []string{"/other/Show"}, roots)
}

func TestFolderPinRootsOutsideSkipsEmptyLibraryPath(t *testing.T) {
	// An empty library path must not cover anything, e.g. the working directory
	wd, err := os.Getwd()
	require.NoError(t, err)
	child := filepath.Join(wd, "Show")
	roots := FolderPinRootsOutside([]string{"", "/anime"}, []*models.AnimeFolderPin{pin(1, child)})

	assert.Equal(t, []string{child}, roots)
}

func TestFolderPinIndexResolvesSymlinks(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "target")
	require.NoError(t, os.MkdirAll(filepath.Join(target, "Show"), 0o755))
	link := filepath.Join(root, "library")
	if err := os.Symlink(target, link); err != nil {
		t.Skip("symlinks are not supported:", err)
	}

	// A pin saved with the resolved path matches files scanned through the link, and the reverse
	index := NewFolderPinIndex([]*models.AnimeFolderPin{pin(1, filepath.Join(target, "Show"))})
	assert.Equal(t, 1, index.MediaIdFor(filepath.Join(link, "Show", "ep1.mkv")))

	index = NewFolderPinIndex([]*models.AnimeFolderPin{pin(1, filepath.Join(link, "Show"))})
	assert.Equal(t, 1, index.MediaIdFor(filepath.Join(target, "Show", "ep1.mkv")))

	// A pin inside a linked library is covered by it
	assert.Empty(t, FolderPinRootsOutside([]string{link}, []*models.AnimeFolderPin{pin(1, filepath.Join(target, "Show"))}))
}
