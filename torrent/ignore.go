// Copyright (c) 2025-2026, s0up4200 <s0up4200@pm.me> and the mkbrr contributors.
// SPDX-License-Identifier: GPL-2.0-or-later

package torrent

import (
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/bmatcuk/doublestar/v4"
)

// file patterns to ignore in source directory (case insensitive) - These are always ignored.
var ignoredPatterns = []string{
	".torrent",
	".ds_store",
	"thumbs.db",
	"desktop.ini",
	"zone.identifier", // https://superuser.com/questions/1692240/auto-generated-zone-identity-files-can-should-i-delete
}

// directories to ignore in source directory (case insensitive) - These are always ignored.
var ignoredDirNames = []string{
	"@eadir",
}

// normalizePattern converts a pattern to doublestar format for consistent matching.
// Simple patterns without path separators (like "*.nfo") are prefixed with "**/"
// to maintain backward compatibility and match files at any depth.
func normalizePattern(pattern string) string {
	pattern = strings.TrimSpace(pattern)
	if pattern == "" {
		return ""
	}

	// Normalize backslashes to forward slashes first
	pattern = strings.ReplaceAll(pattern, "\\", "/")

	// If pattern doesn't contain path separators and doesn't start with **,
	// it's a simple filename pattern - wrap it to match at any depth
	if !strings.Contains(pattern, "/") && !strings.HasPrefix(pattern, "**") {
		return "**/" + pattern
	}

	return pattern
}

// splitPatterns splits a comma-separated pattern string into individual patterns,
// respecting brace expressions like {a,b,c} which should not be split.
func splitPatterns(patternGroup string) []string {
	var patterns []string
	var current strings.Builder
	braceDepth := 0

	for _, r := range patternGroup {
		switch r {
		case '{':
			braceDepth++
			current.WriteRune(r)
		case '}':
			braceDepth--
			current.WriteRune(r)
		case ',':
			if braceDepth > 0 {
				// Inside braces, keep the comma
				current.WriteRune(r)
			} else {
				// Outside braces, this is a pattern separator
				if s := strings.TrimSpace(current.String()); s != "" {
					patterns = append(patterns, s)
				}
				current.Reset()
			}
		default:
			current.WriteRune(r)
		}
	}

	// Don't forget the last pattern
	if s := strings.TrimSpace(current.String()); s != "" {
		patterns = append(patterns, s)
	}

	return patterns
}

type compiledPattern struct {
	pattern   string
	dirMiddle string
}

func compilePattern(pattern string) (compiledPattern, bool) {
	pattern = normalizePattern(pattern)
	if pattern == "" {
		return compiledPattern{}, false
	}
	lowerPattern := strings.ToLower(pattern)
	var dirMiddle string
	if strings.HasPrefix(lowerPattern, "**/") && strings.HasSuffix(lowerPattern, "/**") {
		middle := strings.TrimSuffix(strings.TrimPrefix(lowerPattern, "**/"), "/**")
		if !strings.ContainsAny(middle, "*?[{") {
			dirMiddle = middle
		}
	}
	return compiledPattern{
		pattern:   lowerPattern,
		dirMiddle: dirMiddle,
	}, true
}

func pathHasSegment(lowerPath, want string) bool {
	for segment := range strings.SplitSeq(lowerPath, "/") {
		if segment == want {
			return true
		}
	}
	return false
}

func hasIgnoredDirSegment(lowerPath string) bool {
	for segment := range strings.SplitSeq(lowerPath, "/") {
		if slices.Contains(ignoredDirNames, segment) {
			return true
		}
	}
	return false
}

func (p compiledPattern) match(lowerPath string, isDir bool) (bool, error) {
	match, err := doublestar.Match(p.pattern, lowerPath)
	if err != nil || match {
		return match, err
	}

	if isDir {
		match, err = doublestar.Match(p.pattern, lowerPath+"/")
		if err != nil || match {
			return match, err
		}
		if p.dirMiddle != "" && pathHasSegment(lowerPath, p.dirMiddle) {
			return true, nil
		}
	}

	return false, nil
}

func matchPattern(pattern, relPath string, isDir bool) (bool, error) {
	if pattern == "" || relPath == "" {
		return false, nil
	}
	compiled, ok := compilePattern(pattern)
	if !ok {
		return false, nil
	}
	return compiled.match(strings.ToLower(filepath.ToSlash(relPath)), isDir)
}

type ignoreMatcher struct {
	includes    []compiledPattern
	excludes    []compiledPattern
	hasIncludes bool
}

func compilePatternGroups(groups []string) []compiledPattern {
	if len(groups) == 0 {
		return nil
	}
	compiled := make([]compiledPattern, 0, len(groups))
	for _, group := range groups {
		for _, raw := range splitPatterns(group) {
			if p, ok := compilePattern(raw); ok {
				compiled = append(compiled, p)
			}
		}
	}
	return compiled
}

func newIgnoreMatcher(excludePatterns, includePatterns []string) ignoreMatcher {
	hasIncludes := len(includePatterns) > 0
	if hasIncludes {
		return ignoreMatcher{
			includes:    compilePatternGroups(includePatterns),
			hasIncludes: true,
		}
	}
	return ignoreMatcher{
		excludes: compilePatternGroups(excludePatterns),
	}
}

func (m ignoreMatcher) shouldIgnore(relPath string, isDir bool) (bool, error) {
	if relPath == "" || relPath == "." {
		return false, nil
	}

	lowerRelPath := strings.ToLower(filepath.ToSlash(relPath))

	if hasIgnoredDirSegment(lowerRelPath) {
		return true, nil
	}

	if !isDir {
		base := lowerRelPath
		if idx := strings.LastIndexByte(lowerRelPath, '/'); idx >= 0 {
			base = lowerRelPath[idx+1:]
		}
		if isActiveTempTorrentFilename(base) {
			return true, nil
		}
		for _, pattern := range ignoredPatterns {
			if strings.HasSuffix(lowerRelPath, pattern) {
				return true, nil
			}
		}
	}

	if m.hasIncludes {
		if isDir {
			return false, nil
		}
		for _, pattern := range m.includes {
			match, err := pattern.match(lowerRelPath, false)
			if err != nil {
				return false, err
			}
			if match {
				return false, nil
			}
		}
		return true, nil
	}

	for _, pattern := range m.excludes {
		match, err := pattern.match(lowerRelPath, isDir)
		if err != nil {
			return false, err
		}
		if match {
			return true, nil
		}
	}

	return false, nil
}

func shouldIgnoreEntry(relPath string, isDir bool, excludePatterns []string, includePatterns []string) (bool, error) {
	return newIgnoreMatcher(excludePatterns, includePatterns).shouldIgnore(relPath, isDir)
}

func shouldIgnoreFile(path string, excludePatterns []string, includePatterns []string) (bool, error) {
	filename := filepath.Base(path)
	return shouldIgnoreEntry(filename, false, excludePatterns, includePatterns)
}

func isIgnoredDirSegment(seg string) bool {
	for i := range len(seg) {
		if seg[i] >= utf8.RuneSelf {
			return slices.Contains(ignoredDirNames, strings.ToLower(seg))
		}
	}
	for _, ignored := range ignoredDirNames {
		if strings.EqualFold(seg, ignored) {
			return true
		}
	}
	return false
}

func shouldIgnoreDir(path string) bool {
	start := 0
	for i := 0; i <= len(path); i++ {
		if i < len(path) && path[i] != '/' && path[i] != '\\' {
			continue
		}
		if seg := path[start:i]; seg != "" && isIgnoredDirSegment(seg) {
			return true
		}
		start = i + 1
	}
	return false
}
