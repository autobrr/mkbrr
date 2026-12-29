// Copyright (c) 2025-2026, s0up4200 <s0up4200@pm.me> and the mkbrr contributors.
// SPDX-License-Identifier: GPL-2.0-or-later

package torrent

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/autobrr/go-torrent/metainfo"

	"github.com/autobrr/mkbrr/internal/preset"
)

// ModifySettings are the modify settings that a caller gives as overrides.
// The CLI and the GUI build this type. Each setting is keep, set, or clear:
//   - keep: the zero value. The preset applies if it sets the setting,
//     otherwise the torrent keeps its current value.
//   - set: a value.
//   - clear: an empty Comment or Source, or the No field of the setting.
//
// Only an override can clear a setting. A preset cannot clear.
// The flag tag names the CLI flag, and the preset tag names the preset key.
// A field with no preset tag has no preset key.
// TestSettingsParity in cmd checks both tags.
type ModifySettings struct {
	TrackerURLs    []string `json:"trackerUrls" flag:"tracker" preset:"trackers"`       // replaces the trackers; empty keeps
	NoTracker      bool     `json:"noTracker" flag:"no-tracker"`                        // clears the trackers
	RemoveTrackers []string `json:"removeTrackers" flag:"remove-tracker"`               // removes the trackers on these hosts or the hosts of these URLs
	WebSeeds       []string `json:"webSeeds" flag:"web-seed" preset:"webseeds"`         // replaces the web seeds; empty keeps
	NoWebSeed      bool     `json:"noWebSeed" flag:"no-web-seed"`                       // clears the web seeds
	Name           string   `json:"name" flag:"name"`                                   // empty keeps
	Comment        *string  `json:"comment" flag:"comment" preset:"comment"`            // empty clears
	Source         *string  `json:"source" flag:"source" preset:"source"`               // empty clears
	IsPrivate      *bool    `json:"isPrivate" flag:"private" preset:"private"`          // sets the private flag
	NoPrivate      bool     `json:"noPrivate" flag:"no-private"`                        // clears the private flag; wins over IsPrivate
	NoDate         bool     `json:"noDate" flag:"no-date" preset:"no_date"`             // clears the creation date
	NoCreator      bool     `json:"noCreator" flag:"no-creator" preset:"no_creator"`    // clears the creator
	Entropy        *bool    `json:"entropy" flag:"entropy" preset:"entropy"`            // true writes a new entropy value; false keeps, also over a preset
	NoEntropy      bool     `json:"noEntropy" flag:"no-entropy"`                        // clears the entropy field
	OutputDir      string   `json:"outputDir" flag:"output-dir" preset:"output_dir"`    // empty uses the preset output dir
	OutputPattern  string   `json:"outputPattern" flag:"output"`                        // filename without extension, or absolute path when OutputDir is empty
	SkipPrefix     bool     `json:"skipPrefix" flag:"skip-prefix" preset:"skip_prefix"` // no filename prefix in the output filename
}

var errEntropyConflict = errors.New("cannot both add and remove entropy")

func (s ModifySettings) validate() error {
	if s.NoEntropy && s.Entropy != nil && *s.Entropy {
		return errEntropyConflict
	}
	conflicts := []struct {
		a, b       string
		hasA, hasB bool
	}{
		{"tracker", "no-tracker", len(s.TrackerURLs) > 0, s.NoTracker},
		{"tracker", "remove-tracker", len(s.TrackerURLs) > 0, len(s.RemoveTrackers) > 0},
		{"no-tracker", "remove-tracker", s.NoTracker, len(s.RemoveTrackers) > 0},
		{"web-seed", "no-web-seed", len(s.WebSeeds) > 0, s.NoWebSeed},
	}
	for _, c := range conflicts {
		if c.hasA && c.hasB {
			return fmt.Errorf("cannot use --%s with --%s", c.a, c.b)
		}
	}
	return nil
}

// ModifyOptions represents the options for modifying a torrent:
// the modify settings, the preset to apply, and the runtime fields.
type ModifyOptions struct {
	ModifySettings
	PresetName string
	PresetFile string
	Version    string
	DryRun     bool
	Verbose    bool
	Quiet      bool
}

// Result represents the result of modifying a torrent.
// Notices has a warning for each RemoveTrackers host that matched no tracker.
type Result struct {
	Error       error
	Path        string
	OutputPath  string
	WasModified bool
	Notices     []Notice
}

// LoadFromFile loads a torrent file from disk and returns a Torrent struct.
// The returned Torrent wraps the metainfo and provides additional functionality.
func LoadFromFile(path string) (*Torrent, error) {
	mi, err := metainfo.LoadFromFile(path)
	if err != nil {
		return nil, fmt.Errorf("could not load torrent: %w", err)
	}
	return &Torrent{MetaInfo: mi}, nil
}

// ModifyTorrent modifies a single torrent file according to the given options.
// It can change trackers, comment, source, piece length, and other metadata.
// Returns a Result containing the operation outcome and output path.
func ModifyTorrent(path string, opts ModifyOptions) (*Result, error) {
	result := &Result{
		Path: path,
	}

	if err := opts.validate(); err != nil {
		result.Error = err
		return result, err
	}

	mi, err := metainfo.LoadFromFile(path)
	if err != nil {
		result.Error = fmt.Errorf("could not load torrent: %w", err)
		return result, result.Error
	}

	plan, err := planModify(opts)
	if err != nil {
		result.Error = err
		return result, result.Error
	}

	return modifyLoadedTorrent(path, mi, opts, plan)
}

type preparedModify struct {
	result    *Result
	mi        *metainfo.MetaInfo
	outPath   string
	needsSave bool
}

func prepareModifyLoadedTorrent(path string, mi *metainfo.MetaInfo, opts ModifyOptions, resolution modifyPlan) preparedModify {
	result := &Result{
		Path: path,
	}

	// read the original name before any change, for the output path
	info, err := mi.UnmarshalInfo()
	if err != nil {
		result.Error = fmt.Errorf("could not unmarshal info: %w", err)
		return preparedModify{result: result}
	}
	originalMetaInfoName := info.Name

	spec := resolution.spec()
	if spec.Trackers.action == removeField {
		for _, host := range unmatchedHosts(mi, spec.Trackers.value) {
			result.Notices = append(result.Notices, Notice{Warn: true, Text: host + ": no matching tracker"})
		}
	}
	wasModified, err := applyMetadata(mi, spec)
	if err != nil {
		result.Error = err
		return preparedModify{result: result}
	}
	if spec.CreationDate.action == keepField && (wasModified || resolution.wantsDate() && mi.CreationDate == 0) {
		mi.CreationDate = time.Now().Unix()
		wasModified = true
	}

	if !wasModified {
		return preparedModify{result: result}
	}

	if opts.DryRun {
		result.WasModified = true
		return preparedModify{result: result}
	}

	result.OutputPath = modifyOutputPath(path, originalMetaInfoName, opts, resolution)

	return preparedModify{
		result:    result,
		mi:        mi,
		outPath:   result.OutputPath,
		needsSave: true,
	}
}

func modifyOutputPath(path, originalName string, opts ModifyOptions, resolution modifyPlan) string {
	if resolution.outputFile != "" {
		return resolution.outputFile
	}

	if resolution.outputIsDir {
		opts.OutputPattern = ""
	}
	if opts.OutputPattern == "" && originalName != "" {
		path = originalName + ".torrent"
	}
	var tracker string
	if len(opts.TrackerURLs) > 0 {
		tracker = opts.TrackerURLs[0]
	}
	name := cmp.Or(opts.Name, originalName)
	dir := resolution.OutputDir.Value
	out := preset.GenerateOutputPath(path, dir, opts.PresetName, opts.OutputPattern, tracker, name, resolution.SkipPrefix.Value)
	if resolution.outputIsDir {
		// filepath.Join cleans link/.. before the filesystem can follow link.
		return joinOutputDir(dir, filepath.Base(out))
	}
	return out
}

func makeModifyOutputDir(dir string) error {
	if dir == "" {
		return nil
	}
	// A missing prefix before /../ can hide a directory symlink from MkdirAll's initial Stat.
	if filepath.Separator == '/' {
		if i := strings.LastIndex(dir, "/../"); i > 0 {
			if err := makeModifyOutputDir(dir[:i]); err != nil {
				return err
			}
		}
	}
	return os.MkdirAll(dir, 0o755)
}

func savePreparedModify(p preparedModify, dirErr error) error {
	if dirErr != nil {
		p.result.Error = fmt.Errorf("could not create output directory: %w", dirErr)
		return p.result.Error
	}

	if err := writeTorrentOutput(p.outPath, 0o666, true, p.mi.Write); err != nil {
		p.result.Error = err
		return err
	}

	p.result.WasModified = true
	return nil
}

func modifyLoadedTorrent(path string, mi *metainfo.MetaInfo, opts ModifyOptions, resolution modifyPlan) (*Result, error) {
	p := prepareModifyLoadedTorrent(path, mi, opts, resolution)
	if p.result.Error != nil {
		return p.result, p.result.Error
	}
	if !p.needsSave {
		return p.result, nil
	}
	if err := savePreparedModify(p, makeModifyOutputDir(resolution.OutputDir.Value)); err != nil {
		return p.result, err
	}
	return p.result, nil
}

// ProcessTorrents modifies multiple torrent files according to the given options.
// It processes each torrent file and returns the results for all operations.
// This function provides parallel processing for better performance with multiple files.
func ProcessTorrents(paths []string, opts ModifyOptions) ([]*Result, error) {
	if len(paths) == 0 {
		return nil, errors.New("no torrent files specified")
	}
	// fail once before the first file, not once per file
	if err := opts.validate(); err != nil {
		return nil, err
	}

	resolution, err := planModify(opts)
	if err != nil {
		return nil, err
	}

	ensureOutputDir := sync.OnceValue(func() error {
		return makeModifyOutputDir(resolution.OutputDir.Value)
	})
	modifySequential := func(path string) *Result {
		mi, err := metainfo.LoadFromFile(path)
		if err != nil {
			return &Result{
				Path:  path,
				Error: fmt.Errorf("could not load torrent: %w", err),
			}
		}
		p := prepareModifyLoadedTorrent(path, mi, opts, resolution)
		if p.result.Error == nil && p.needsSave {
			_ = savePreparedModify(p, ensureOutputDir())
		}
		return p.result
	}

	if len(paths) == 1 {
		return []*Result{modifySequential(paths[0])}, nil
	}

	results := make([]*Result, len(paths))
	workers := min(len(paths), max(1, defaultWorkerCount(true)))
	// Bound retained MetaInfo payloads per batch while preserving input-order semantics across batches.
	batchSize := max(workers*2, 16)

	for batchStart := 0; batchStart < len(paths); batchStart += batchSize {
		batchEnd := min(batchStart+batchSize, len(paths))
		batchPaths := paths[batchStart:batchEnd]

		prepared := make([]preparedModify, len(batchPaths))
		batchWorkers := min(len(batchPaths), workers)
		var nextPrepare atomic.Int64

		var wg sync.WaitGroup
		for range batchWorkers {
			wg.Go(func() {
				for {
					idx := int(nextPrepare.Add(1) - 1)
					if idx >= len(batchPaths) {
						return
					}
					path := batchPaths[idx]
					mi, err := metainfo.LoadFromFile(path)
					if err != nil {
						prepared[idx] = preparedModify{
							result: &Result{
								Path:  path,
								Error: fmt.Errorf("could not load torrent: %w", err),
							},
						}
						continue
					}
					prepared[idx] = prepareModifyLoadedTorrent(path, mi, opts, resolution)
				}
			})
		}
		wg.Wait()

		// A newly created parent can expose a symlink that aliases a later input.
		var dirErr error
		for _, p := range prepared {
			if p.needsSave {
				dirErr = ensureOutputDir()
				break
			}
		}

		// Fall back to sequential execution for this batch when an earlier output overwrites a later input path.
		lastInputIndex := make(map[string]int, len(batchPaths))
		for i, path := range batchPaths {
			indexModifyInput(lastInputIndex, path, i)
		}
		overlapsLaterInput := false
		for i, p := range prepared {
			if !p.needsSave {
				continue
			}
			if lastIdx, ok := lastInputIndex[normalizeModifyPath(p.outPath)]; ok && lastIdx > i {
				overlapsLaterInput = true
				break
			}
		}
		if overlapsLaterInput {
			for i, path := range batchPaths {
				results[batchStart+i] = modifySequential(path)
			}
			continue
		}

		// Group writes by destination so colliding outputs stay in input order while distinct outputs run concurrently.
		groupIndexByDest := make(map[string]int, len(batchPaths))
		writeGroups := make([][]preparedModify, 0, len(batchPaths))
		for i, p := range prepared {
			results[batchStart+i] = p.result
			if !p.needsSave {
				continue
			}
			dest := normalizeModifyPath(p.outPath)
			groupIdx, exists := groupIndexByDest[dest]
			if !exists {
				groupIdx = len(writeGroups)
				groupIndexByDest[dest] = groupIdx
				writeGroups = append(writeGroups, nil)
			}
			writeGroups[groupIdx] = append(writeGroups[groupIdx], p)
		}

		if len(writeGroups) == 0 {
			continue
		}

		writeWorkers := min(len(writeGroups), batchWorkers)
		var nextGroup atomic.Int64
		for range writeWorkers {
			wg.Go(func() {
				for {
					idx := int(nextGroup.Add(1) - 1)
					if idx >= len(writeGroups) {
						return
					}
					for i := range writeGroups[idx] {
						_ = savePreparedModify(writeGroups[idx][i], dirErr)
						writeGroups[idx][i].mi = nil
					}
				}
			})
		}
		wg.Wait()
	}

	return results, nil
}

func resolveExistingDir(dir string) string {
	var tail []string
	cur := dir
	for {
		if resolved, err := filepath.EvalSymlinks(cur); err == nil {
			for i := len(tail) - 1; i >= 0; i-- {
				resolved = filepath.Join(resolved, tail[i])
			}
			return resolved
		}
		parent, name := filepath.Split(cur)
		parent = outputFolderName(parent)
		if parent == cur {
			return dir
		}
		tail = append(tail, name)
		cur = parent
	}
}

func absoluteModifyPath(path string) string {
	// Windows removes link/.. before resolving symlinks. Unix follows link first.
	if filepath.Separator == '\\' {
		if abs, err := filepath.Abs(path); err == nil {
			return abs
		}
		return filepath.Clean(path)
	}
	if !filepath.IsAbs(path) {
		if wd, err := os.Getwd(); err == nil {
			return joinOutputDir(wd, path)
		}
	}
	return path
}

func indexModifyInput(last map[string]int, path string, index int) {
	// A read follows file symlinks. A write can replace any link in the chain or its target.
	seen := make(map[string]bool)
	for {
		resolved := resolveModifyPath(path)
		last[strings.ToLower(pathKey(resolved))] = index
		target, err := os.Readlink(path)
		if err != nil || seen[resolved] {
			return
		}
		seen[resolved] = true
		path = modifyLinkTarget(resolved, target)
	}
}

func modifyLinkTarget(link, target string) string {
	if filepath.VolumeName(target) != "" {
		return target
	}
	// A rooted Windows target without a drive uses the link's volume.
	if len(target) > 0 && os.IsPathSeparator(target[0]) {
		return filepath.VolumeName(link) + target
	}
	dir, _ := filepath.Split(link)
	return dir + target
}

func resolveModifyPath(path string) string {
	dir, file := filepath.Split(absoluteModifyPath(path))
	return filepath.Join(resolveExistingDir(outputFolderName(dir)), file)
}

func normalizeModifyPath(path string) string {
	return strings.ToLower(pathKey(resolveModifyPath(path)))
}
