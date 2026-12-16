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

// FolderPinIndex resolves a file path to the media its folder is pinned to.
// It is not safe for concurrent use.
type FolderPinIndex struct {
	entries []folderPinIndexEntry
	dirs    map[string]string // file directory -> canonical normalized directory
}

type folderPinIndexEntry struct {
	prefix  string // canonical normalized folder path with a trailing slash
	mediaId int
}

func normalizeFolderPinPath(path string) string {
	return strings.TrimRight(util.NormalizePath(util.CanonicalPath(path)), "/")
}

// NewFolderPinIndex builds an index where the deepest folder is matched first.
func NewFolderPinIndex(pins []*models.AnimeFolderPin) *FolderPinIndex {
	index := &FolderPinIndex{
		entries: make([]folderPinIndexEntry, 0, len(pins)),
		dirs:    make(map[string]string),
	}
	for _, pin := range pins {
		if pin == nil || pin.MediaId == 0 || pin.Path == "" {
			continue
		}
		index.entries = append(index.entries, folderPinIndexEntry{
			prefix:  normalizeFolderPinPath(pin.Path) + "/",
			mediaId: pin.MediaId,
		})
	}
	sort.SliceStable(index.entries, func(i, j int) bool {
		return len(index.entries[i].prefix) > len(index.entries[j].prefix)
	})
	return index
}

// MediaIdFor returns the pinned media ID of a file, or 0 when its folder is not pinned.
func (idx *FolderPinIndex) MediaIdFor(filePath string) int {
	if len(idx.entries) == 0 {
		return 0
	}
	dir := filepath.Dir(filePath)
	normalizedDir, ok := idx.dirs[dir]
	if !ok {
		normalizedDir = normalizeFolderPinPath(dir)
		idx.dirs[dir] = normalizedDir
	}
	normalized := normalizedDir + "/"
	for _, entry := range idx.entries {
		if strings.HasPrefix(normalized, entry.prefix) {
			return entry.mediaId
		}
	}
	return 0
}

// FolderPinRootsOutside returns the pinned folders that the given library paths do not already cover.
// A folder nested in another returned folder is left out, so that no directory is walked twice.
func FolderPinRootsOutside(libraryPaths []string, pins []*models.AnimeFolderPin) []string {
	type rootPin struct {
		raw       string
		canonical string
		normLen   int
	}

	entries := make([]rootPin, 0, len(pins))
	for _, pin := range pins {
		if pin == nil || pin.Path == "" {
			continue
		}
		canonical := util.CanonicalPath(pin.Path)
		entries = append(entries, rootPin{
			raw:       pin.Path,
			canonical: canonical,
			normLen:   len(strings.TrimRight(util.NormalizePath(canonical), "/")),
		})
	}
	sort.SliceStable(entries, func(i, j int) bool {
		return entries[i].normLen < entries[j].normLen
	})

	covered := make([]string, 0, len(libraryPaths)+len(entries))
	for _, libraryPath := range libraryPaths {
		if libraryPath != "" {
			covered = append(covered, util.CanonicalPath(libraryPath))
		}
	}
	roots := make([]string, 0)
	for _, entry := range entries {
		isCovered := lo.SomeBy(covered, func(dir string) bool {
			return util.IsSameDir(dir, entry.canonical) || util.IsSubdirectory(dir, entry.canonical)
		})
		if isCovered {
			continue
		}
		covered = append(covered, entry.canonical)
		roots = append(roots, entry.raw)
	}
	return roots
}

// assignFolderPins sets the pinned media ID on files in pinned folders and returns the files split by that condition.
func assignFolderPins(lfs []*anime.LocalFile, index *FolderPinIndex) (unpinned []*anime.LocalFile, pinned []*anime.LocalFile) {
	unpinned = make([]*anime.LocalFile, 0, len(lfs))
	pinned = make([]*anime.LocalFile, 0)
	for _, lf := range lfs {
		if mediaId := index.MediaIdFor(lf.Path); mediaId != 0 {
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
