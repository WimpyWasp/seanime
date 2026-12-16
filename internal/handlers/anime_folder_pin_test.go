package handlers

import (
	"seanime/internal/database/models"
	"seanime/internal/library/anime"
	"seanime/internal/library/scanner"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestAnimeFolderPinIsFilesystemRoot(t *testing.T) {
	roots := []string{"/", `\`, `C:\`, "C:/", "c:", `\\server\share`, `\\server\share\`, "//server/share"}
	for _, root := range roots {
		assert.True(t, isFilesystemRoot(root), root)
	}

	folders := []string{"/anime", `C:\Anime`, "C:/Anime/Show", `\\server\share\Anime`, "//server/share/Anime"}
	for _, folder := range folders {
		assert.False(t, isFilesystemRoot(folder), folder)
	}
}

func TestAnimeFolderPinFilesExcludesNestedPins(t *testing.T) {
	index := scanner.NewFolderPinIndex([]*models.AnimeFolderPin{
		{MediaId: 1, Path: "/anime/Show"},
		{MediaId: 2, Path: "/anime/Show/Season 2"},
	})
	ignored := &anime.LocalFile{Path: "/anime/Show/ignored.mkv", Ignored: true}
	other := &anime.LocalFile{Path: "/anime/Show/ep2.mkv", MediaId: 3}
	existing := map[string]*anime.LocalFile{
		ignored.GetNormalizedPath(): ignored,
		other.GetNormalizedPath():   other,
	}

	files := folderPinFiles([]string{
		"/anime/Show/ep1.mkv",
		"/anime/Show/ep2.mkv",
		"/anime/Show/ignored.mkv",
		"/anime/Show/Season 2/ep1.mkv",
		"/anime/Show/Extras/op.mkv",
	}, existing, index, 1)

	assert.Equal(t, []folderPinFile{
		{path: "/anime/Show/ep1.mkv"},
		{path: "/anime/Show/ep2.mkv", lf: other},
		{path: "/anime/Show/Extras/op.mkv"},
	}, files)
}

func TestAnimeFolderPinCloneLocalFile(t *testing.T) {
	lf := &anime.LocalFile{Path: "/anime/Show/ep1.mkv", MediaId: 3, Locked: true, Metadata: &anime.LocalFileMetadata{Episode: 1}}

	clone := cloneLocalFile(lf)
	clone.MediaId = 1
	clone.Locked = false
	clone.Metadata.Episode = 5

	assert.Equal(t, 3, lf.MediaId)
	assert.True(t, lf.Locked)
	assert.Equal(t, 1, lf.Metadata.Episode)
}
