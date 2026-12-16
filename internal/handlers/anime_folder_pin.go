package handlers

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"seanime/internal/api/anilist"
	"seanime/internal/database/db_bridge"
	"seanime/internal/database/models"
	"seanime/internal/library/anime"
	"seanime/internal/library/filesystem"
	"seanime/internal/library/scanner"
	"seanime/internal/library/summary"
	"seanime/internal/util"
	"seanime/internal/util/limiter"
	"strconv"
	"strings"

	"github.com/labstack/echo/v4"
)

// AnimeFolderPinResult is the outcome of a request to pin a folder to a media.
type AnimeFolderPinResult struct {
	// Applied is false when the pin needs a confirmation, because files in the folder belong to other media
	// or the folder is outside the configured library paths.
	Applied bool                   `json:"applied"`
	Pin     *models.AnimeFolderPin `json:"pin,omitempty"`
	// FileCount is the number of video files found in the folder.
	FileCount int `json:"fileCount"`
	// ReassignedFileCount is the number of files in the folder that belong to another media.
	ReassignedFileCount int `json:"reassignedFileCount"`
	// OtherMediaCount is the number of other media these files belong to.
	OtherMediaCount int `json:"otherMediaCount"`
	// OutsideLibrary is true when the folder is not in a library folder.
	// Seanime will then scan, watch and serve the files of this folder.
	OutsideLibrary bool `json:"outsideLibrary"`
}

// HandleGetAnimeEntryFolderPin
//
//	@summary returns the folder pinned to a media.
//	@desc The response is null when the media has no pinned folder.
//	@route /api/v1/library/anime-entry/folder-pin/{id} [GET]
//	@param id - int - true - "AniList anime media ID"
//	@returns models.AnimeFolderPin
func (h *Handler) HandleGetAnimeEntryFolderPin(c echo.Context) error {
	mediaId, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		return h.RespondWithError(c, err)
	}

	pin, err := h.App.Database.GetAnimeFolderPin(mediaId)
	if err != nil {
		return h.RespondWithError(c, err)
	}

	return h.RespondWithData(c, pin)
}

// HandleSetAnimeEntryFolderPin
//
//	@summary pins a folder to a media, so that all of its video files belong to this media.
//	@desc The files are matched at once and on every later scan, without title matching.
//	@desc If files in the folder belong to other media or the folder is outside the library and 'confirm' is false, nothing changes and 'applied' is false.
//	@route /api/v1/library/anime-entry/folder-pin [POST]
//	@returns handlers.AnimeFolderPinResult
func (h *Handler) HandleSetAnimeEntryFolderPin(c echo.Context) error {
	if err := h.guardStrictLocalOnlyAction(c); err != nil {
		return err
	}

	type body struct {
		MediaId int    `json:"mediaId"`
		Path    string `json:"path"`
		Confirm bool   `json:"confirm"`
	}

	b := new(body)
	if err := c.Bind(b); err != nil {
		return h.RespondWithError(c, err)
	}

	if b.MediaId <= 0 {
		return h.RespondWithError(c, errors.New("invalid media ID"))
	}

	folder := strings.TrimSpace(b.Path)
	if !filepath.IsAbs(folder) {
		return h.RespondWithError(c, errors.New("the folder must be an absolute path"))
	}
	folder = util.CanonicalPath(folder)
	if isFilesystemRoot(folder) {
		return h.RespondWithError(c, errors.New("a drive or filesystem root cannot be pinned"))
	}
	info, err := os.Stat(folder)
	if err != nil || !info.IsDir() {
		return h.RespondWithError(c, errors.New("the folder does not exist"))
	}

	libraryPaths := make([]string, 0)
	for _, libraryPath := range h.App.Settings.GetLibrary().GetLibraryPaths() {
		if libraryPath != "" {
			libraryPaths = append(libraryPaths, libraryPath)
		}
	}

	// The folder is walked through the library path that contains it, so that file paths match the scanned ones
	walkFolder := folder
	isOutsideLibrary := true
	for _, libraryPath := range libraryPaths {
		canonicalLibraryPath := util.CanonicalPath(libraryPath)
		if util.IsSameDir(canonicalLibraryPath, folder) || util.IsSubdirectory(folder, canonicalLibraryPath) {
			return h.RespondWithError(c, errors.New("a library folder cannot be pinned to a single entry, select the folder of this season instead"))
		}
		if isOutsideLibrary && util.IsSubdirectory(canonicalLibraryPath, folder) {
			isOutsideLibrary = false
			if rel, err := filepath.Rel(canonicalLibraryPath, folder); err == nil {
				walkFolder = filepath.Join(libraryPath, rel)
			}
		}
	}

	media, err := h.App.AnilistPlatformRef.Get().GetAnime(c.Request().Context(), b.MediaId)
	if err != nil {
		return h.RespondWithError(c, err)
	}

	lfs, lfsId, err := db_bridge.GetLocalFiles(h.App.Database)
	if err != nil {
		return h.RespondWithError(c, err)
	}

	pins, err := h.App.Database.GetAnimeFolderPins()
	if err != nil {
		return h.RespondWithError(c, err)
	}
	// Pins as they will be once this one is saved
	effectivePins := make([]*models.AnimeFolderPin, 0, len(pins)+1)
	for _, pin := range pins {
		if pin.MediaId != b.MediaId && !util.IsSameDir(util.CanonicalPath(pin.Path), folder) {
			effectivePins = append(effectivePins, pin)
		}
	}
	effectivePins = append(effectivePins, &models.AnimeFolderPin{MediaId: b.MediaId, Path: folder})

	paths, err := filesystem.GetMediaFilePathsFromDirS(walkFolder)
	if err != nil {
		return h.RespondWithError(c, fmt.Errorf("could not read the folder: %w", err))
	}

	existing := make(map[string]*anime.LocalFile, len(lfs))
	for _, lf := range lfs {
		existing[lf.GetNormalizedPath()] = lf
	}

	files := folderPinFiles(paths, existing, scanner.NewFolderPinIndex(effectivePins), b.MediaId)

	result := &AnimeFolderPinResult{FileCount: len(files), OutsideLibrary: isOutsideLibrary}
	otherMedia := make(map[int]struct{})
	for _, file := range files {
		if file.lf != nil && file.lf.MediaId != 0 && file.lf.MediaId != b.MediaId {
			result.ReassignedFileCount++
			otherMedia[file.lf.MediaId] = struct{}{}
		}
	}
	result.OtherMediaCount = len(otherMedia)

	if (result.ReassignedFileCount > 0 || result.OutsideLibrary) && !b.Confirm {
		return h.RespondWithData(c, result)
	}

	result.Pin, err = h.App.Database.SaveAnimeFolderPin(b.MediaId, folder)
	if err != nil {
		return h.RespondWithError(c, err)
	}
	h.App.InvalidateAllowedMediaRoots()
	result.Applied = true

	// Match the files now, so that the entry does not have to wait for a scan.
	// Files are copied, the current ones are shared with the rest of the app.
	parsePaths := append(append([]string{}, libraryPaths...), scanner.FolderPinRootsOutside(libraryPaths, effectivePins)...)
	targets := make([]*anime.LocalFile, 0, len(files))
	targetPaths := make(map[string]struct{}, len(files))
	for _, file := range files {
		var lf *anime.LocalFile
		if file.lf == nil {
			lf = anime.NewLocalFileS(file.path, parsePaths)
		} else if file.lf.IsLocked() && file.lf.MediaId == b.MediaId {
			continue
		} else {
			lf = cloneLocalFile(file.lf)
		}
		if lf.MediaId != b.MediaId {
			lf.Locked = false
		}
		lf.MediaId = b.MediaId
		targets = append(targets, lf)
		targetPaths[lf.GetNormalizedPath()] = struct{}{}
	}

	if len(targets) > 0 {
		var scannerConfig *scanner.Config
		if configStr := h.App.Settings.GetLibrary().ScannerConfig; configStr != "" {
			scannerConfig, _ = scanner.ToConfig(configStr)
		}
		if scannerConfig == nil {
			scannerConfig = &scanner.Config{}
		}

		fh := scanner.FileHydrator{
			LocalFiles:          targets,
			CompleteAnimeCache:  anilist.NewCompleteAnimeCache(),
			PlatformRef:         h.App.AnilistPlatformRef,
			MetadataProviderRef: h.App.MetadataProviderRef,
			AnilistRateLimiter:  limiter.NewAnilistLimiter(),
			Logger:              h.App.Logger,
			ScanSummaryLogger:   summary.NewScanSummaryLogger(),
			AllMedia:            []*anime.NormalizedMedia{anime.NewNormalizedMedia(media)},
			ForceMediaId:        media.GetID(),
			Config:              scannerConfig,
		}
		fh.HydrateMetadata()

		merged := make([]*anime.LocalFile, 0, len(lfs)+len(targets))
		for _, lf := range lfs {
			if _, ok := targetPaths[lf.GetNormalizedPath()]; !ok {
				merged = append(merged, lf)
			}
		}
		merged = append(merged, targets...)

		if _, err := db_bridge.SaveLocalFiles(h.App.Database, lfsId, merged); err != nil {
			return h.RespondWithError(c, err)
		}
		anime.ClearMissingEpisodesCache()
	}

	h.App.RefreshLibraryWatcher()

	return h.RespondWithData(c, result)
}

type folderPinFile struct {
	path string
	lf   *anime.LocalFile // nil when the file is not in the library yet
}

// folderPinFiles returns the files that a pin on mediaId owns.
// Ignored files and files in a deeper pinned folder are left out.
func folderPinFiles(paths []string, existing map[string]*anime.LocalFile, index *scanner.FolderPinIndex, mediaId int) []folderPinFile {
	ret := make([]folderPinFile, 0, len(paths))
	for _, path := range paths {
		if index.MediaIdFor(path) != mediaId {
			continue
		}
		lf := existing[util.NormalizePath(path)]
		if lf != nil && lf.IsIgnored() {
			continue
		}
		ret = append(ret, folderPinFile{path: path, lf: lf})
	}
	return ret
}

func cloneLocalFile(lf *anime.LocalFile) *anime.LocalFile {
	clone := *lf
	if lf.Metadata != nil {
		metadata := *lf.Metadata
		clone.Metadata = &metadata
	}
	return &clone
}

// isFilesystemRoot reports whether path is "/", a drive root like "C:\" or a UNC share root like "\\server\share".
func isFilesystemRoot(path string) bool {
	p := strings.TrimRight(strings.ReplaceAll(path, `\`, "/"), "/")
	if p == "" {
		return true
	}
	if len(p) == 2 && p[1] == ':' {
		return true
	}
	if strings.HasPrefix(p, "//") {
		return len(strings.Split(strings.TrimPrefix(p, "//"), "/")) <= 2
	}
	return false
}

// HandleDeleteAnimeEntryFolderPin
//
//	@summary removes the folder pinned to a media.
//	@desc The files stay matched until the next scan, which matches them by title again.
//	@route /api/v1/library/anime-entry/folder-pin [DELETE]
//	@returns bool
func (h *Handler) HandleDeleteAnimeEntryFolderPin(c echo.Context) error {
	if err := h.guardStrictLocalOnlyAction(c); err != nil {
		return err
	}

	type body struct {
		MediaId int `json:"mediaId"`
	}

	b := new(body)
	if err := c.Bind(b); err != nil {
		return h.RespondWithError(c, err)
	}

	if b.MediaId <= 0 {
		return h.RespondWithError(c, errors.New("invalid media ID"))
	}

	if err := h.App.Database.DeleteAnimeFolderPin(b.MediaId); err != nil {
		return h.RespondWithError(c, err)
	}

	h.App.RefreshLibraryWatcher()

	return h.RespondWithData(c, true)
}
