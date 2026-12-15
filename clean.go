package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// --clean removes files from the destination audio folders of the copied
// projects that no project at the destination references.
//
// Only files directly inside those audio folders are candidates; project
// folders, other folders and subfolders are never touched. A file is kept if
// it is being copied now, or if any other project (.cwp, not an auto-save
// copy) anywhere under the destination root uses that audio folder and
// references it, so cleaning after "-s solo" does not break a solo project
// that is already at the destination.

func key(path string) string { return strings.ToLower(filepath.Clean(path)) }

// planClean returns the files --clean would delete. If the destination cannot
// be fully examined it returns an error and nothing should be deleted.
func planClean(plans []*plan, destRoot string) ([]item, error) {
	cleanDirs := map[string]string{}
	srcAudio := map[string]bool{}
	keep := map[string]bool{}
	planned := map[string]bool{}
	for _, p := range plans {
		srcAudio[key(p.audioDir)] = true
		planned[key(p.destCwp)] = true
		for _, it := range p.items {
			keep[key(it.dst)] = true
		}
	}
	for _, p := range plans {
		if p.destAudioDir == "" || srcAudio[key(p.destAudioDir)] {
			continue // never clean a folder that is also a source
		}
		if fi, err := os.Stat(p.destAudioDir); err == nil && fi.IsDir() {
			cleanDirs[key(p.destAudioDir)] = p.destAudioDir
		}
	}
	if len(cleanDirs) == 0 {
		return nil, nil
	}

	// Protect the files of every other project at the destination that uses
	// one of these audio folders.
	err := filepath.WalkDir(destRoot, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if d != nil && d.IsDir() && path != destRoot && isSystemDir(d.Name()) {
				return fs.SkipDir
			}
			return err
		}
		if d.IsDir() {
			if path != destRoot && isSystemDir(d.Name()) {
				return fs.SkipDir
			}
			return nil
		}
		if !strings.EqualFold(filepath.Ext(path), ".cwp") || isAutoSave(d.Name()) || planned[key(path)] {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		audioDir, names := projectAudio(path, data)
		if _, ok := cleanDirs[key(audioDir)]; !ok {
			return nil
		}
		for _, raw := range names {
			keep[key(filepath.Join(audioDir, decodeName(raw)))] = true
			keep[key(filepath.Join(audioDir, string(raw)))] = true
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("--clean needs to check every project under %s: %w", destRoot, err)
	}

	var dels []item
	for _, dir := range cleanDirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return nil, err
		}
		for _, e := range entries {
			if !e.Type().IsRegular() {
				continue
			}
			path := filepath.Join(dir, e.Name())
			if keep[key(path)] {
				continue
			}
			fi, err := e.Info()
			if err != nil {
				return nil, err
			}
			name, _ := filepath.Rel(destRoot, path)
			dels = append(dels, item{name: name, dst: path, size: fi.Size()})
		}
	}
	sortItems(dels)
	return dels, nil
}

func isSystemDir(name string) bool {
	return strings.EqualFold(name, "System Volume Information") || strings.HasPrefix(name, "$")
}

func sortItems(items []item) {
	sort.Slice(items, func(i, j int) bool { return strings.ToLower(items[i].name) < strings.ToLower(items[j].name) })
}

// removeFiles deletes the planned files, logging each one.
func removeFiles(dels []item, prog *progress) (n int, size int64, errs []error) {
	for _, it := range dels {
		if err := os.Remove(it.dst); err != nil && !errors.Is(err, fs.ErrNotExist) {
			prog.Logf("  FAILED      remove %s: %v", it.name, err)
			errs = append(errs, err)
			continue
		}
		prog.Logf("  removed     %s (%s)", it.name, humanBytes(it.size))
		n++
		size += it.size
	}
	return n, size, errs
}
