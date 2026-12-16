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
	// Applied is false when the pin needs a confirmation, because files in the folder belong to other media.
	Applied bool                   `json:"applied"`
	Pin     *models.AnimeFolderPin `json:"pin,omitempty"`
	// FileCount is the number of video files found in the folder.
	FileCount int `json:"fileCount"`
	// ReassignedFileCount is the number of files in the folder that belong to another media.
	ReassignedFileCount int `json:"reassignedFileCount"`
	// OtherMediaCount is the number of other media these files belong to.
	OtherMediaCount int `json:"otherMediaCount"`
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
//	@desc If files in the folder belong to other media and 'confirm' is false, nothing changes and 'applied' is false.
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

	folder := filepath.Clean(strings.TrimSpace(b.Path))
	if !filepath.IsAbs(folder) {
		return h.RespondWithError(c, errors.New("the folder must be an absolute path"))
	}
	if err := h.guardStrictFilesystemPath(c, folder); err != nil {
		return err
	}
	info, err := os.Stat(folder)
	if err != nil || !info.IsDir() {
		return h.RespondWithError(c, errors.New("the folder does not exist"))
	}

	libraryPaths := h.App.Settings.GetLibrary().GetLibraryPaths()
	for _, libraryPath := range libraryPaths {
		if util.IsSameDir(libraryPath, folder) || util.IsSubdirectory(folder, libraryPath) {
			return h.RespondWithError(c, errors.New("a library folder cannot be pinned to a single entry, select the folder of this season instead"))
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

	paths, err := filesystem.GetMediaFilePathsFromDirS(folder)
	if err != nil {
		return h.RespondWithError(c, fmt.Errorf("could not read the folder: %w", err))
	}

	existing := make(map[string]*anime.LocalFile, len(lfs))
	for _, lf := range lfs {
		existing[lf.GetNormalizedPath()] = lf
	}

	result := &AnimeFolderPinResult{FileCount: len(paths)}
	otherMedia := make(map[int]struct{})
	for _, path := range paths {
		if lf, ok := existing[util.NormalizePath(path)]; ok && lf.MediaId != 0 && lf.MediaId != b.MediaId && !lf.IsIgnored() {
			result.ReassignedFileCount++
			otherMedia[lf.MediaId] = struct{}{}
		}
	}
	result.OtherMediaCount = len(otherMedia)

	if result.ReassignedFileCount > 0 && !b.Confirm {
		return h.RespondWithData(c, result)
	}

	result.Pin, err = h.App.Database.SaveAnimeFolderPin(b.MediaId, folder)
	if err != nil {
		return h.RespondWithError(c, err)
	}
	result.Applied = true

	// Match the files now, so that the entry does not have to wait for a scan
	parsePaths := append(append([]string{}, libraryPaths...), folder)
	targets := make([]*anime.LocalFile, 0, len(paths))
	targetPaths := make(map[string]struct{}, len(paths))
	for _, path := range paths {
		lf, ok := existing[util.NormalizePath(path)]
		if !ok {
			lf = anime.NewLocalFileS(path, parsePaths)
		} else if lf.IsIgnored() || (lf.IsLocked() && lf.MediaId == b.MediaId) {
			continue
		}
		if lf.MediaId != b.MediaId {
			lf.Locked = false
		}
		lf.MediaId = b.MediaId
		targets = append(targets, lf)
		targetPaths[lf.GetNormalizedPath()] = struct{}{}
	}

	if len(targets) > 0 {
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

	if err := h.App.Database.DeleteAnimeFolderPin(b.MediaId); err != nil {
		return h.RespondWithError(c, err)
	}

	h.App.RefreshLibraryWatcher()

	return h.RespondWithData(c, true)
}
