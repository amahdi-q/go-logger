package logger

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Cleanup deletes log files that haven't been written to for more than Config.KeepDays days,
// then removes folders left empty. It does nothing when KeepDays is 0.
// It runs automatically in the background; call it yourself only if you want to run it now.
// It returns how many files were deleted.
//
// Safety: only regular files ending in Config.FileExt inside Config.Dir are deleted.
// Symbolic links, other files and Dir itself are never touched.
func (l *Logger) Cleanup() int {
	if l.cfg.KeepDays <= 0 {
		return 0
	}
	cutoff := l.now().Add(-time.Duration(l.cfg.KeepDays) * 24 * time.Hour)
	deleted := 0
	var dirs []string

	err := filepath.WalkDir(l.cfg.Dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if !errors.Is(err, fs.ErrNotExist) { // something removed while we walked: not a problem
				l.cfg.OnError(err)
			}
			return nil // keep going with the rest
		}
		if d.IsDir() {
			if path != l.cfg.Dir {
				dirs = append(dirs, path)
			}
			return nil
		}
		if !d.Type().IsRegular() || !strings.EqualFold(filepath.Ext(path), l.cfg.FileExt) {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			if !errors.Is(err, fs.ErrNotExist) {
				l.cfg.OnError(err)
			}
			return nil
		}
		if info.ModTime().Before(cutoff) {
			switch err := os.Remove(path); {
			case err == nil:
				deleted++
			case !errors.Is(err, fs.ErrNotExist):
				l.cfg.OnError(err)
			}
		}
		return nil
	})
	if err != nil {
		l.cfg.OnError(err)
	}

	// remove empty folders, deepest first; os.Remove refuses folders that aren't empty
	sort.Slice(dirs, func(i, j int) bool { return len(dirs[i]) > len(dirs[j]) })
	for _, d := range dirs {
		_ = os.Remove(d)
	}
	return deleted
}

func (l *Logger) cleanupLoop() {
	defer close(l.done)
	l.Cleanup()
	ticker := time.NewTicker(l.cfg.CleanupEvery)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			l.Cleanup()
		case <-l.stop:
			return
		}
	}
}
