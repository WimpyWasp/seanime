package mediastream

import (
	"testing"

	"github.com/samber/mo"
	"github.com/stretchr/testify/assert"
)

func TestTerminationTargetsOtherMedia(t *testing.T) {
	ep4 := "O:/Anime/Show/S4/Show - 04.mkv"
	ep5 := "O:/Anime/Show/S4/Show - 05.mkv"

	tests := []struct {
		name       string
		playbackId string
		current    mo.Option[*MediaContainer]
		want       bool
	}{
		{"terminated episode replaced by next episode", ep4, mo.Some(&MediaContainer{Filepath: ep5}), true},
		{"terminated episode is still current", ep5, mo.Some(&MediaContainer{Filepath: ep5}), false},
		{"unknown playback id keeps old behavior", "", mo.Some(&MediaContainer{Filepath: ep5}), false},
		{"no current media", ep4, mo.None[*MediaContainer](), false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, terminationTargetsOtherMedia(tt.playbackId, tt.current))
		})
	}
}
