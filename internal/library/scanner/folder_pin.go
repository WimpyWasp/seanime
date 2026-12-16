package scanner

import (
	"context"
	"path/filepath"
	"seanime/internal/api/anilist"
	"seanime/internal/database/models"
	"seanime/internal/library/anime"
	"seanime/internal/util"
	"seanime/internal/util/limiter"
	"sort"
	"strings"

	"github.com/samber/lo"
)

// folderPinIndex resolves a file path to the media its folder is pinned to.
type folderPinIndex []folderPinIndexEntry

type folderPinIndexEntry struct {
	prefix  string // normalized folder path with a trailing slash
	mediaId int
}

func normalizeFolderPinPath(path string) string {
	return strings.TrimRight(util.NormalizePath(filepath.Clean(path)), "/")
}

// newFolderPinIndex builds an index where the deepest folder is matched first.
func newFolderPinIndex(pins []*models.AnimeFolderPin) folderPinIndex {
	index := make(folderPinIndex, 0, len(pins))
	for _, pin := range pins {
		if pin == nil || pin.MediaId == 0 || pin.Path == "" {
			continue
		}
		index = append(index, folderPinIndexEntry{
			prefix:  normalizeFolderPinPath(pin.Path) + "/",
			mediaId: pin.MediaId,
		})
	}
	sort.SliceStable(index, func(i, j int) bool {
		return len(index[i].prefix) > len(index[j].prefix)
	})
	return index
}

// mediaIdFor returns the pinned media ID of a file, or 0 when its folder is not pinned.
func (idx folderPinIndex) mediaIdFor(filePath string) int {
	normalized := util.NormalizePath(filePath)
	for _, entry := range idx {
		if strings.HasPrefix(normalized, entry.prefix) {
			return entry.mediaId
		}
	}
	return 0
}

// FolderPinRootsOutside returns the pinned folders that the given library paths do not already cover.
// A folder nested in another returned folder is left out, so that no directory is walked twice.
func FolderPinRootsOutside(libraryPaths []string, pins []*models.AnimeFolderPin) []string {
	sorted := lo.Filter(pins, func(pin *models.AnimeFolderPin, _ int) bool {
		return pin != nil && pin.Path != ""
	})
	sorted = append([]*models.AnimeFolderPin{}, sorted...)
	sort.SliceStable(sorted, func(i, j int) bool {
		return len(sorted[i].Path) < len(sorted[j].Path)
	})

	covered := append([]string{}, libraryPaths...)
	roots := make([]string, 0)
	for _, pin := range sorted {
		isCovered := lo.SomeBy(covered, func(dir string) bool {
			return dir != "" && (util.IsSameDir(dir, pin.Path) || util.IsSubdirectory(dir, pin.Path))
		})
		if isCovered {
			continue
		}
		covered = append(covered, pin.Path)
		roots = append(roots, pin.Path)
	}
	return roots
}

// assignFolderPins sets the pinned media ID on files in pinned folders and returns the files split by that condition.
func assignFolderPins(lfs []*anime.LocalFile, index folderPinIndex) (unpinned []*anime.LocalFile, pinned []*anime.LocalFile) {
	unpinned = make([]*anime.LocalFile, 0, len(lfs))
	pinned = make([]*anime.LocalFile, 0)
	for _, lf := range lfs {
		if mediaId := index.mediaIdFor(lf.Path); mediaId != 0 {
			lf.MediaId = mediaId
			pinned = append(pinned, lf)
			continue
		}
		unpinned = append(unpinned, lf)
	}
	return unpinned, pinned
}

// hydrateFolderPinnedFiles hydrates files in pinned folders, one forced media at a time.
// Forcing the media ID stops the media tree analysis from moving a file to a related season.
// It returns the media that had to be fetched because the media container did not have them.
func (scn *Scanner) hydrateFolderPinnedFiles(
	ctx context.Context,
	pinnedLfs []*anime.LocalFile,
	allMedia []*anime.NormalizedMedia,
	completeAnimeCache *anilist.CompleteAnimeCache,
	anilistRateLimiter *limiter.Limiter,
) []*anime.NormalizedMedia {
	extraMedia := make([]*anime.NormalizedMedia, 0)

	for mediaId, files := range lo.GroupBy(pinnedLfs, func(lf *anime.LocalFile) int { return lf.MediaId }) {
		media, found := lo.Find(allMedia, func(m *anime.NormalizedMedia) bool { return m.ID == mediaId })
		if !found {
			baseAnime, err := scn.PlatformRef.Get().GetAnime(ctx, mediaId)
			if err != nil {
				scn.Logger.Error().Err(err).Int("mediaId", mediaId).Msg("scanner: Could not fetch media of pinned folder, its files are left unmatched")
				for _, lf := range files {
					lf.MediaId = 0
				}
				continue
			}
			media = anime.NewNormalizedMedia(baseAnime)
			extraMedia = append(extraMedia, media)
		}

		hydrator := &FileHydrator{
			AllMedia:            []*anime.NormalizedMedia{media},
			LocalFiles:          files,
			MetadataProviderRef: scn.MetadataProviderRef,
			PlatformRef:         scn.PlatformRef,
			CompleteAnimeCache:  completeAnimeCache,
			AnilistRateLimiter:  anilistRateLimiter,
			Logger:              scn.Logger,
			ScanLogger:          scn.ScanLogger,
			ScanSummaryLogger:   scn.ScanSummaryLogger,
			ForceMediaId:        mediaId,
			Config:              scn.Config,
		}
		hydrator.HydrateMetadata()
	}

	return extraMedia
}
