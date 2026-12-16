package scanner

import (
	"seanime/internal/database/models"
	"seanime/internal/library/anime"
	"testing"

	"github.com/stretchr/testify/assert"
)

func pin(mediaId int, path string) *models.AnimeFolderPin {
	return &models.AnimeFolderPin{MediaId: mediaId, Path: path}
}

func TestFolderPinIndexMediaIdFor(t *testing.T) {
	index := newFolderPinIndex([]*models.AnimeFolderPin{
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
			assert.Equal(t, tt.want, index.mediaIdFor(tt.path))
		})
	}
}

func TestAssignFolderPins(t *testing.T) {
	index := newFolderPinIndex([]*models.AnimeFolderPin{pin(4, "/anime/Slime/S4")})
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
