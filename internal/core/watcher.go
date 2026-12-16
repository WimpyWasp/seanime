package core

import (
	"seanime/internal/events"
	"seanime/internal/library/scanner"
	"seanime/internal/util"
	"slices"
	"sync"
)

func (a *App) UpdateLibrarySize(refreshAC bool) {
	if a.Settings == nil || a.Settings.Library == nil {
		return
	}
	paths := a.Settings.Library.GetLibraryPaths()
	if len(paths) == 0 {
		return
	}

	var dirSize uint64 = 0
	mu := sync.Mutex{}
	wg := sync.WaitGroup{}
	for _, path := range paths {
		if path == "" {
			continue
		}
		wg.Add(1)
		go func(path string) {
			defer wg.Done()
			ds, _ := util.DirSize(path)
			mu.Lock()
			dirSize += ds
			mu.Unlock()
		}(path)
	}
	wg.Wait()
	a.TotalLibrarySize = dirSize

	a.Logger.Info().Msgf("watcher: Library size updated: %s", util.Bytes(dirSize))

	if a.WSEventManager != nil && refreshAC {
		a.WSEventManager.SendEvent(events.RefreshedAnilistAnimeCollection, nil)
	}
}

// mediaRoots returns the non-empty library paths and the pinned folders outside them.
// The second return value is false if folder pins could not be loaded.
func (a *App) mediaRoots(libraryPaths []string) ([]string, bool) {
	roots := make([]string, 0, len(libraryPaths))
	for _, libraryPath := range libraryPaths {
		if libraryPath != "" {
			roots = append(roots, libraryPath)
		}
	}
	if a.Database == nil {
		return roots, false
	}
	pins, err := a.Database.GetAnimeFolderPins()
	if err != nil {
		a.Logger.Error().Err(err).Msg("app: Failed to get folder pins")
		return roots, false
	}
	return append(roots, scanner.FolderPinRootsOutside(roots, pins)...), true
}

// InvalidateAllowedMediaRoots clears the cached allowed media roots so the next lookup reloads folder pins.
func (a *App) InvalidateAllowedMediaRoots() {
	a.mediaRootsMu.Lock()
	a.allowedMediaRootsValid = false
	a.allowedMediaRoots = nil
	a.mediaRootsGen++
	a.mediaRootsMu.Unlock()
}

// AllowedMediaRoots returns the folders local media can be served from: the library paths (plus their canonical targets)
// and the pinned folders outside them.
func (a *App) AllowedMediaRoots() []string {
	a.mediaRootsMu.RLock()
	if a.allowedMediaRootsValid {
		ret := slices.Clone(a.allowedMediaRoots)
		a.mediaRootsMu.RUnlock()
		return ret
	}
	gen := a.mediaRootsGen
	a.mediaRootsMu.RUnlock()

	baseRoots, cacheable := a.mediaRoots(a.Settings.GetLibrary().GetLibraryPaths())
	roots := make([]string, 0, len(baseRoots)*2)
	seen := make(map[string]struct{}, len(baseRoots)*2)
	appendUnique := func(p string) {
		norm := util.NormalizePath(p)
		if norm == "" {
			return
		}
		if _, ok := seen[norm]; ok {
			return
		}
		seen[norm] = struct{}{}
		roots = append(roots, p)
	}
	for _, root := range baseRoots {
		appendUnique(root)
		if canonical := util.CanonicalPath(root); canonical != "" {
			appendUnique(canonical)
		}
	}

	if cacheable {
		a.mediaRootsMu.Lock()
		if a.mediaRootsGen == gen {
			a.allowedMediaRoots = slices.Clone(roots)
			a.allowedMediaRootsValid = true
		}
		a.mediaRootsMu.Unlock()
	}
	return roots
}

// RefreshLibraryWatcher restarts the library watcher so that it follows the current folder pins.
func (a *App) RefreshLibraryWatcher() {
	a.InvalidateAllowedMediaRoots()
	if a.Settings == nil || a.Settings.Library == nil || len(a.Settings.Library.LibraryPath) == 0 {
		return
	}
	gen := a.stopLibraryWatcher()
	roots, _ := a.mediaRoots(a.Settings.Library.GetLibraryPaths())
	go a.initLibraryWatcher(gen, roots)
}

// stopLibraryWatcher stops the current watcher and returns the generation a new watcher must match to be started.
func (a *App) stopLibraryWatcher() uint64 {
	a.watcherMu.Lock()
	defer a.watcherMu.Unlock()
	if a.Watcher != nil {
		a.Watcher.StopWatching()
		a.Watcher = nil
	}
	a.watcherGen++
	return a.watcherGen
}

// initLibraryWatcher will initialize the library watcher.
// It is dropped if the watcher was stopped again after the generation gen was returned by stopLibraryWatcher.
//   - Used by AutoScanner
func (a *App) initLibraryWatcher(gen uint64, paths []string) {
	// Create a new watcher
	watcher, err := scanner.NewWatcher(&scanner.NewWatcherOptions{
		Logger:         a.Logger,
		WSEventManager: a.WSEventManager,
	})
	if err != nil {
		a.Logger.Error().Err(err).Msg("app: Failed to initialize watcher")
		return
	}

	// Initialize library file watcher
	err = watcher.InitLibraryFileWatcher(&scanner.WatchLibraryFilesOptions{
		LibraryPaths: paths,
	})
	if err != nil {
		watcher.StopWatching()
		a.Logger.Error().Err(err).Msg("app: Failed to watch library files")
		return
	}

	a.watcherMu.Lock()
	if gen != a.watcherGen {
		// A newer refresh or stop happened while the directories were walked
		a.watcherMu.Unlock()
		watcher.StopWatching()
		return
	}
	a.Watcher = watcher
	a.Watcher.StartWatching(
		func() {
			// Notify the auto scanner when a file action occurs
			a.AutoScanner.Notify()
		})
	a.watcherMu.Unlock()

	go a.UpdateLibrarySize(false)
}
