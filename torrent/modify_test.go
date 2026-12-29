// Copyright (c) 2025-2026, s0up4200 <s0up4200@pm.me> and the mkbrr contributors.
// SPDX-License-Identifier: GPL-2.0-or-later

package torrent

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/autobrr/go-torrent/bencode"
	"github.com/autobrr/go-torrent/metainfo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/autobrr/mkbrr/internal/preset"
)

func TestModifyAbsoluteOutputThroughSymlink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows resolves parent segments before following symlinks")
	}
	dir := t.TempDir()
	realDir := filepath.Join(dir, "real")
	child := filepath.Join(realDir, "child")
	require.NoError(t, os.MkdirAll(child, 0o755))
	link := filepath.Join(dir, "link")
	require.NoError(t, os.Symlink(child, link))
	in := writeTrackerTorrent(t, realDir, "", nil, nil)

	t.Run("symlinked working directory", func(t *testing.T) {
		absolute := writeTrackerTorrent(t, child, "", nil, nil)
		t.Chdir(link)
		assert.Equal(t, normalizeModifyPath(in), normalizeModifyPath("../in.torrent"))
		opts := ModifyOptions{ModifySettings: ModifySettings{Comment: new("changed"), OutputPattern: "in"}}
		results, err := ProcessTorrents([]string{"in.torrent", absolute}, opts)
		require.NoError(t, err)
		require.Len(t, results, 2)
		require.NoError(t, results[0].Error)
		require.NoError(t, results[1].Error)
		assert.True(t, results[0].WasModified)
		assert.False(t, results[1].WasModified)
	})

	t.Run("file in a new folder", func(t *testing.T) {
		opts := ModifyOptions{ModifySettings: ModifySettings{Comment: new("changed"), OutputPattern: link + "/../new/edited"}}
		_, err := ModifyTorrent(in, opts)
		require.NoError(t, err)
		assert.FileExists(t, filepath.Join(realDir, "new", "edited.torrent"))
		assert.NoDirExists(t, filepath.Join(dir, "new"))
	})

	t.Run("missing parent before a directory symlink", func(t *testing.T) {
		out := dir + "/missing/../link/../nested/edited"
		opts := ModifyOptions{ModifySettings: ModifySettings{Comment: new("changed"), OutputPattern: out}}
		_, err := ModifyTorrent(in, opts)
		require.NoError(t, err)
		assert.FileExists(t, filepath.Join(realDir, "nested", "edited.torrent"))
		assert.NoDirExists(t, filepath.Join(dir, "nested"))
	})

	t.Run("missing parent before an alias of a later input", func(t *testing.T) {
		laterDir := filepath.Join(realDir, "later")
		require.NoError(t, os.Mkdir(laterDir, 0o755))
		later := writeTrackerTorrent(t, laterDir, "", nil, nil)
		out := dir + "/absent/../link/../later/in.torrent"
		opts := ModifyOptions{ModifySettings: ModifySettings{Comment: new("changed"), OutputPattern: out}}
		results, err := ProcessTorrents([]string{in, later}, opts)
		require.NoError(t, err)
		require.Len(t, results, 2)
		require.NoError(t, results[0].Error)
		require.NoError(t, results[1].Error)
		assert.True(t, results[0].WasModified)
		assert.False(t, results[1].WasModified)
	})

	t.Run("existing directory", func(t *testing.T) {
		require.NoError(t, os.Mkdir(filepath.Join(realDir, "out"), 0o755))
		require.NoError(t, os.Mkdir(filepath.Join(dir, "out"), 0o755))
		opts := ModifyOptions{ModifySettings: ModifySettings{Comment: new("changed"), OutputPattern: link + "/../out"}}
		_, err := ModifyTorrent(in, opts)
		require.NoError(t, err)
		assert.FileExists(t, filepath.Join(realDir, "out", "modified_file.txt.torrent"))
		assert.NoFileExists(t, filepath.Join(dir, "out", "modified_file.txt.torrent"))
	})

	t.Run("output aliases a later input", func(t *testing.T) {
		opts := ModifyOptions{ModifySettings: ModifySettings{Comment: new("changed"), OutputPattern: link + "/../in.torrent"}}
		results, err := ProcessTorrents([]string{in, in}, opts)
		require.NoError(t, err)
		require.Len(t, results, 2)
		require.NoError(t, results[0].Error)
		require.NoError(t, results[1].Error)
		assert.True(t, results[0].WasModified)
		assert.False(t, results[1].WasModified)
	})
}

func TestModifyTorrent_OutputDirPriority(t *testing.T) {
	// Setup temporary directories for test
	tmpDir, err := os.MkdirTemp("", "mkbrr-modify-test")
	if err != nil {
		t.Fatalf("Failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tmpDir)

	// Create a non-empty file in the temp directory for the torrent content
	dummyFilePath := filepath.Join(tmpDir, "dummy.txt")
	if err := os.WriteFile(dummyFilePath, []byte("test content"), 0644); err != nil {
		t.Fatalf("Failed to create dummy file: %v", err)
	}

	// Create test torrent file (minimal content for test)
	torrentPath := filepath.Join(tmpDir, "test.torrent")
	torrent, err := Create(CreateOptions{
		Path:       tmpDir,
		OutputPath: torrentPath,
		IsPrivate:  true,
		NoDate:     true,
	})
	if err != nil {
		t.Fatalf("Failed to create test torrent: %v", err)
	}

	// Create preset file
	presetDir := filepath.Join(tmpDir, "presets")
	if err := os.Mkdir(presetDir, 0755); err != nil {
		t.Fatalf("Failed to create presets dir: %v", err)
	}
	presetPath := filepath.Join(presetDir, "presets.yaml")
	presetConfig := `version: 1
presets:
  test:
    output_dir: "` + filepath.ToSlash(filepath.Join(tmpDir, "preset_output")) + `"
    private: true
    source: "TEST"
`
	if err := os.WriteFile(presetPath, []byte(presetConfig), 0644); err != nil {
		t.Fatalf("Failed to write preset config: %v", err)
	}

	// Create the output directories
	cmdLineOutputDir := filepath.Join(tmpDir, "cmdline_output")
	presetOutputDir := filepath.Join(tmpDir, "preset_output")
	if err := os.Mkdir(cmdLineOutputDir, 0755); err != nil {
		t.Fatalf("Failed to create cmdline output dir: %v", err)
	}
	if err := os.Mkdir(presetOutputDir, 0755); err != nil {
		t.Fatalf("Failed to create preset output dir: %v", err)
	}

	// Test cases
	tests := []struct {
		name           string
		opts           ModifyOptions
		expectedOutDir string
	}{
		{
			name: "Command-line OutputDir should take precedence",
			opts: ModifyOptions{
				PresetName: "test",
				PresetFile: presetPath,
				OutputDir:  cmdLineOutputDir,
				Version:    "test",
			},
			expectedOutDir: cmdLineOutputDir,
		},
		{
			name: "Preset OutputDir should be used when no command-line OutputDir",
			opts: ModifyOptions{
				PresetName: "test",
				PresetFile: presetPath,
				OutputDir:  "", // empty to use preset
				Version:    "test",
			},
			expectedOutDir: presetOutputDir,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, err := ModifyTorrent(torrent.Path, tt.opts)
			if err != nil {
				t.Fatalf("ModifyTorrent failed: %v", err)
			}

			// Verify the output path contains the expected directory
			dir := filepath.Dir(result.OutputPath)
			if dir != tt.expectedOutDir {
				t.Errorf("Expected output directory %q, got %q", tt.expectedOutDir, dir)
			}

			// Verify the file was actually created in the expected directory
			if _, err := os.Stat(result.OutputPath); os.IsNotExist(err) {
				t.Errorf("Output file wasn't created at expected path: %s", result.OutputPath)
			}
		})
	}
}

func TestModifyTorrent_MultipleAndNoTrackers(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "mkbrr-modify-multitracker-test")
	if err != nil {
		t.Fatalf("Failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tmpDir)

	dummyFilePath := filepath.Join(tmpDir, "dummy.txt")
	if err := os.WriteFile(dummyFilePath, []byte("test content"), 0644); err != nil {
		t.Fatalf("Failed to create dummy file: %v", err)
	}

	torrentPath := filepath.Join(tmpDir, "test.torrent")
	torrent, err := Create(CreateOptions{
		Path:       tmpDir,
		OutputPath: torrentPath,
		IsPrivate:  true,
		NoDate:     true,
	})
	if err != nil {
		t.Fatalf("Failed to create test torrent: %v", err)
	}

	t.Run("Multiple trackers", func(t *testing.T) {
		opts := ModifyOptions{
			OutputDir: tmpDir,
			TrackerURLs: []string{
				"https://tracker1.com/announce",
				"https://tracker2.com/announce",
				"https://tracker3.com/announce",
			},
			Version: "test",
		}
		result, err := ModifyTorrent(torrent.Path, opts)
		if err != nil {
			t.Fatalf("ModifyTorrent failed: %v", err)
		}
		if result.OutputPath == "" {
			t.Errorf("Expected output path to be set")
		}
		mi, err := LoadFromFile(result.OutputPath)
		if err != nil {
			t.Fatalf("Failed to load modified torrent: %v", err)
		}
		if mi.Announce != opts.TrackerURLs[0] {
			t.Errorf("Announce not set to first tracker, got %q", mi.Announce)
		}
		if mi.AnnounceList == nil || len(mi.AnnounceList) != len(opts.TrackerURLs) {
			t.Errorf("AnnounceList not set correctly: %#v", mi.AnnounceList)
		}
		for i, tracker := range opts.TrackerURLs {
			if len(mi.AnnounceList) <= i || len(mi.AnnounceList[i]) != 1 {
				t.Errorf("AnnounceList tier %d invalid: %#v", i, mi.AnnounceList)
				continue
			}
			if mi.AnnounceList[i][0] != tracker {
				t.Errorf("AnnounceList tier %d = %q, want %q", i, mi.AnnounceList[i][0], tracker)
			}
		}
	})

	t.Run("No changes writes no file", func(t *testing.T) {
		opts := ModifyOptions{
			OutputDir:   tmpDir,
			TrackerURLs: nil,
			Version:     "test",
		}
		result, err := ModifyTorrent(torrent.Path, opts)
		if err != nil {
			t.Fatalf("ModifyTorrent failed: %v", err)
		}
		if result.WasModified {
			t.Error("Expected no modification")
		}
		if result.OutputPath != "" {
			t.Errorf("Expected no output path, got %q", result.OutputPath)
		}
	})
}

func TestModifyTorrent_PresetEntropy(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "mkbrr-modify-entropy-test")
	if err != nil {
		t.Fatalf("Failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tmpDir)

	dummyFilePath := filepath.Join(tmpDir, "dummy.txt")
	if err := os.WriteFile(dummyFilePath, []byte("test content for entropy"), 0644); err != nil {
		t.Fatalf("Failed to create dummy file: %v", err)
	}

	torrentPath := filepath.Join(tmpDir, "test.torrent")
	torrent, err := Create(CreateOptions{
		Path:       tmpDir,
		OutputPath: torrentPath,
		IsPrivate:  true,
		NoDate:     true,
	})
	if err != nil {
		t.Fatalf("Failed to create test torrent: %v", err)
	}

	// Create preset file with entropy: true
	presetDir := filepath.Join(tmpDir, "presets")
	if err := os.Mkdir(presetDir, 0755); err != nil {
		t.Fatalf("Failed to create presets dir: %v", err)
	}
	presetPath := filepath.Join(presetDir, "presets.yaml")
	presetConfig := `version: 1
presets:
  entropy_test:
    private: true
    source: "TEST"
    entropy: true
`
	if err := os.WriteFile(presetPath, []byte(presetConfig), 0644); err != nil {
		t.Fatalf("Failed to write preset config: %v", err)
	}

	opts := ModifyOptions{
		PresetName: "entropy_test",
		PresetFile: presetPath,
		OutputDir:  tmpDir,
		Version:    "test",
	}

	result, err := ModifyTorrent(torrent.Path, opts)
	if err != nil {
		t.Fatalf("ModifyTorrent failed: %v", err)
	}

	if !result.WasModified {
		t.Fatal("Expected torrent to be modified")
	}

	// Load modified torrent and check for entropy field in info dict
	mi, err := LoadFromFile(result.OutputPath)
	if err != nil {
		t.Fatalf("Failed to load modified torrent: %v", err)
	}

	infoMap := make(map[string]interface{})
	if err := bencode.Unmarshal(mi.InfoBytes, &infoMap); err != nil {
		t.Fatalf("Failed to unmarshal info bytes: %v", err)
	}

	if _, ok := infoMap["entropy"]; !ok {
		t.Error("Expected entropy field in info dict when preset has entropy: true")
	}
}

func TestModify_NameArgument(t *testing.T) {
	tracker := "https://unknown.customtracker.com/announce"
	tracker2 := "https://unknown.customtracker2.com/announce"

	// Create temporary directory
	tmpDir, err := os.MkdirTemp("", "mkbrr-modify-TestModify_NameArgument-*")
	if err != nil {
		t.Fatalf("Failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tmpDir)

	// Create test file
	filename := "oldname"
	testFile := filepath.Join(tmpDir, filename)
	if err := os.WriteFile(testFile, []byte("modify test with -name argument"), 0644); err != nil {
		t.Fatalf("Failed to create test file: %v", err)
	}

	// Create test torrent
	createresult, err := Create(CreateOptions{
		Path:        testFile,
		Name:        "oldname",
		OutputDir:   tmpDir,
		TrackerURLs: []string{tracker},
		SkipPrefix:  true,
		Quiet:       true,
	})
	if err != nil {
		t.Fatalf("Create() failed: %v", err)
	}

	prefixedCreateResult, err := Create(CreateOptions{
		Path:        testFile,
		Name:        "oldname",
		OutputDir:   tmpDir,
		TrackerURLs: []string{tracker},
		Quiet:       true,
	})
	if err != nil {
		t.Fatalf("Create() with prefix failed: %v", err)
	}

	// Verify the file was actually created
	torrentFilepath := createresult.Path
	if _, err := os.Stat(torrentFilepath); err != nil {
		t.Fatalf("Created torrent file, %q does not exist: %v", torrentFilepath, err)
	}
	prefixedTorrentFilepath := prefixedCreateResult.Path
	if _, err := os.Stat(prefixedTorrentFilepath); err != nil {
		t.Fatalf("Created prefixed torrent file, %q does not exist: %v", prefixedTorrentFilepath, err)
	}

	// Test cases
	tests := []struct {
		name             string
		path             string
		opts             ModifyOptions
		expectedName     string
		expectedFilename string
	}{
		{
			name: "No --name argument no --skip-prefix no -o",
			path: torrentFilepath,
			opts: ModifyOptions{
				SkipPrefix: false,
				Quiet:      true,
			},
			expectedName:     "oldname",
			expectedFilename: "modified_oldname.torrent",
		},
		{
			name: "No --name argument --skip-prefix present -o supplied",
			path: torrentFilepath,
			opts: ModifyOptions{
				OutputPattern: "customfilename",
				SkipPrefix:    true,
				Quiet:         true,
			},
			expectedName:     "oldname",
			expectedFilename: "customfilename.torrent",
		},
		{
			name: "No --name argument no --skip-prefix -o supplied -t supplied",
			path: torrentFilepath,
			opts: ModifyOptions{
				OutputPattern: "customfilename",
				TrackerURLs:   []string{tracker2},
				SkipPrefix:    false,
				Quiet:         true,
			},
			expectedName:     "oldname",
			expectedFilename: "customfilename.torrent", // original behavior -  does not add prefix on modify
		},
		{
			name: "With --name argument no --skip-prefix no -o",
			path: torrentFilepath,
			opts: ModifyOptions{
				Name:       "customname",
				SkipPrefix: false,
				Quiet:      true,
			},
			expectedName:     "customname",
			expectedFilename: "modified_oldname.torrent",
		},
		{
			name: "With --name argument --skip-prefix present -o supplied",
			path: torrentFilepath,
			opts: ModifyOptions{
				Name:          "customname",
				OutputPattern: "customfilename",
				SkipPrefix:    true,
				Quiet:         true,
			},
			expectedName:     "customname",
			expectedFilename: "customfilename.torrent",
		},
		{
			name: "With --name argument no --skip-prefix -o supplied",
			path: torrentFilepath,
			opts: ModifyOptions{
				Name:          "customname",
				OutputPattern: "customfilename",
				SkipPrefix:    false,
				Quiet:         true,
			},
			expectedName:     "customname",
			expectedFilename: "customfilename.torrent", // original behavior -  does not add prefix on modify
		},
		{
			name: "With --name argument no --skip-prefix -o supplied -t supplied",
			path: torrentFilepath,
			opts: ModifyOptions{
				Name:          "customname",
				OutputPattern: "customfilename",
				TrackerURLs:   []string{tracker2},
				SkipPrefix:    false,
				Quiet:         true,
			},
			expectedName:     "customname",
			expectedFilename: "customfilename.torrent", // original behavior -  does not add prefix on modify
		},
		{
			name: "Prefixed input no --name argument no --skip-prefix no -o",
			path: prefixedTorrentFilepath,
			opts: ModifyOptions{
				SkipPrefix: false,
				Quiet:      true,
			},
			expectedName:     "oldname",
			expectedFilename: "modified_oldname.torrent",
		},
		{
			name: "Prefixed input with --name argument no --skip-prefix no -o",
			path: prefixedTorrentFilepath,
			opts: ModifyOptions{
				Name:       "customname",
				SkipPrefix: false,
				Quiet:      true,
			},
			expectedName:     "customname",
			expectedFilename: "modified_oldname.torrent",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// a run with no change writes no file
			tt.opts.Comment = new("changed")

			// Modify the torrent
			result, err := ModifyTorrent(tt.path, tt.opts)
			if err != nil {
				t.Fatalf("Modify() failed: %v", err)
			}

			// Verify the output file was actually written
			if _, err := os.Stat(result.OutputPath); err != nil {
				t.Fatalf("Modified torrent output file, %q does not exist: %v", result.OutputPath, err)
			}

			// Get the modified torrent internals
			mi, err := LoadFromFile(result.OutputPath)
			if err != nil {
				t.Fatalf("Failed to load modified torrent: %v", err)
			}
			info, err := mi.UnmarshalInfo()
			if err != nil {
				t.Fatalf("Failed to unmarshal info from created torrent: %v", err)
			}

			// Check the name
			if info.Name != tt.expectedName {
				t.Fatalf("Expected torrent name %q, got %q", tt.expectedName, info.Name)
			}

			// Check the output filename
			createdFilename := filepath.Base(result.OutputPath)
			if createdFilename != tt.expectedFilename {
				t.Fatalf("Expected output filename %q, got %q", tt.expectedFilename, createdFilename)
			}

			t.Logf("Torrent modified with name %q and filename %q as expected.", info.Name, createdFilename)
		})
	}
}

func TestModifyTorrent_RemoveFields(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "mkbrr-modify-remove-test")
	if err != nil {
		t.Fatalf("Failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tmpDir)

	// create a dummy file for torrent content
	dummyFilePath := filepath.Join(tmpDir, "dummy.txt")
	if err := os.WriteFile(dummyFilePath, []byte("test content for removal"), 0644); err != nil {
		t.Fatalf("Failed to create dummy file: %v", err)
	}

	// create a test torrent with private, source, and comment set
	torrentPath := filepath.Join(tmpDir, "test.torrent")
	_, err = Create(CreateOptions{
		Path:       tmpDir,
		OutputPath: torrentPath,
		IsPrivate:  true,
		Source:     "TESTSOURCE",
		Comment:    "test comment",
		NoDate:     true,
	})
	if err != nil {
		t.Fatalf("Failed to create test torrent: %v", err)
	}

	t.Run("RemovePrivate", func(t *testing.T) {
		outPath := filepath.Join(tmpDir, "removed_private.torrent")
		result, err := ModifyTorrent(torrentPath, ModifyOptions{
			NoPrivate:     true,
			OutputDir:     tmpDir,
			OutputPattern: "removed_private",
			Version:       "test",
		})
		if err != nil {
			t.Fatalf("ModifyTorrent failed: %v", err)
		}
		if !result.WasModified {
			t.Fatal("Expected torrent to be modified")
		}

		// verify private field is removed
		mi, err := LoadFromFile(outPath)
		if err != nil {
			t.Fatalf("Failed to load modified torrent: %v", err)
		}
		info, err := mi.UnmarshalInfo()
		if err != nil {
			t.Fatalf("Failed to unmarshal info: %v", err)
		}
		if info.Private != nil {
			t.Errorf("Expected private field to be nil (removed), got %v", *info.Private)
		}
	})

	t.Run("ClearSource", func(t *testing.T) {
		outPath := filepath.Join(tmpDir, "cleared_source.torrent")
		result, err := ModifyTorrent(torrentPath, ModifyOptions{
			Source:        new(""),
			OutputDir:     tmpDir,
			OutputPattern: "cleared_source",
			Version:       "test",
		})
		if err != nil {
			t.Fatalf("ModifyTorrent failed: %v", err)
		}
		if !result.WasModified {
			t.Fatal("Expected torrent to be modified")
		}

		// verify source field is cleared
		mi, err := LoadFromFile(outPath)
		if err != nil {
			t.Fatalf("Failed to load modified torrent: %v", err)
		}
		info, err := mi.UnmarshalInfo()
		if err != nil {
			t.Fatalf("Failed to unmarshal info: %v", err)
		}
		if info.Source != "" {
			t.Errorf("Expected source to be empty, got %q", info.Source)
		}

		// verify source key is not present in raw bencode
		infoMap := make(map[string]interface{})
		if err := bencode.Unmarshal(mi.InfoBytes, &infoMap); err != nil {
			t.Fatalf("Failed to unmarshal info bytes: %v", err)
		}
		if _, exists := infoMap["source"]; exists {
			t.Error("Expected source key to be absent from info dict")
		}
	})

	t.Run("ClearComment", func(t *testing.T) {
		outPath := filepath.Join(tmpDir, "cleared_comment.torrent")
		result, err := ModifyTorrent(torrentPath, ModifyOptions{
			Comment:       new(""),
			OutputDir:     tmpDir,
			OutputPattern: "cleared_comment",
			Version:       "test",
		})
		if err != nil {
			t.Fatalf("ModifyTorrent failed: %v", err)
		}
		if !result.WasModified {
			t.Fatal("Expected torrent to be modified")
		}

		// verify comment is cleared
		mi, err := LoadFromFile(outPath)
		if err != nil {
			t.Fatalf("Failed to load modified torrent: %v", err)
		}
		if mi.Comment != "" {
			t.Errorf("Expected comment to be empty, got %q", mi.Comment)
		}
	})

	t.Run("RemovePrivateAndClearSourceAndComment", func(t *testing.T) {
		outPath := filepath.Join(tmpDir, "removed_all.torrent")
		result, err := ModifyTorrent(torrentPath, ModifyOptions{
			NoPrivate:     true,
			Source:        new(""),
			Comment:       new(""),
			OutputDir:     tmpDir,
			OutputPattern: "removed_all",
			Version:       "test",
		})
		if err != nil {
			t.Fatalf("ModifyTorrent failed: %v", err)
		}
		if !result.WasModified {
			t.Fatal("Expected torrent to be modified")
		}

		mi, err := LoadFromFile(outPath)
		if err != nil {
			t.Fatalf("Failed to load modified torrent: %v", err)
		}
		info, err := mi.UnmarshalInfo()
		if err != nil {
			t.Fatalf("Failed to unmarshal info: %v", err)
		}

		if info.Private != nil {
			t.Errorf("Expected private to be nil, got %v", *info.Private)
		}
		if info.Source != "" {
			t.Errorf("Expected source to be empty, got %q", info.Source)
		}
		if mi.Comment != "" {
			t.Errorf("Expected comment to be empty, got %q", mi.Comment)
		}
	})

	t.Run("PreserveEntropyWhenRemovingPrivate", func(t *testing.T) {
		// create a torrent with entropy enabled
		entropyTorrentPath := filepath.Join(tmpDir, "entropy_test.torrent")
		_, err := Create(CreateOptions{
			Path:       tmpDir,
			OutputPath: entropyTorrentPath,
			IsPrivate:  true,
			Source:     "SRC",
			NoDate:     true,
			Entropy:    true,
		})
		if err != nil {
			t.Fatalf("Failed to create entropy torrent: %v", err)
		}

		// verify entropy exists in original
		origMi, err := LoadFromFile(entropyTorrentPath)
		if err != nil {
			t.Fatalf("Failed to load original torrent: %v", err)
		}
		origMap := make(map[string]any)
		if err := bencode.Unmarshal(origMi.InfoBytes, &origMap); err != nil {
			t.Fatalf("Failed to unmarshal original info: %v", err)
		}
		origEntropy, hasEntropy := origMap["entropy"]
		if !hasEntropy {
			t.Fatal("Expected entropy key in original torrent")
		}

		// remove private and clear source — entropy must survive
		outPath := filepath.Join(tmpDir, "entropy_preserved.torrent")
		result, err := ModifyTorrent(entropyTorrentPath, ModifyOptions{
			NoPrivate:     true,
			Source:        new(""),
			OutputDir:     tmpDir,
			OutputPattern: "entropy_preserved",
			Version:       "test",
		})
		if err != nil {
			t.Fatalf("ModifyTorrent failed: %v", err)
		}
		if !result.WasModified {
			t.Fatal("Expected torrent to be modified")
		}

		// verify entropy is preserved
		mi, err := LoadFromFile(outPath)
		if err != nil {
			t.Fatalf("Failed to load modified torrent: %v", err)
		}
		modMap := make(map[string]any)
		if err := bencode.Unmarshal(mi.InfoBytes, &modMap); err != nil {
			t.Fatalf("Failed to unmarshal modified info: %v", err)
		}
		modEntropy, hasEntropy := modMap["entropy"]
		if !hasEntropy {
			t.Error("Expected entropy key to be preserved after removing private/source")
		}
		if fmt.Sprintf("%v", origEntropy) != fmt.Sprintf("%v", modEntropy) {
			t.Errorf("Entropy value changed: %v -> %v", origEntropy, modEntropy)
		}

		// verify private and source are gone
		if _, exists := modMap["private"]; exists {
			t.Error("Expected private key to be removed")
		}
		if _, exists := modMap["source"]; exists {
			t.Error("Expected source key to be removed")
		}
	})

	t.Run("ClearAlreadyEmptySource", func(t *testing.T) {
		// create a torrent without source, then manually inject an empty source key
		noSrcTorrentPath := filepath.Join(tmpDir, "empty_source.torrent")
		_, err := Create(CreateOptions{
			Path:       tmpDir,
			OutputPath: noSrcTorrentPath,
			IsPrivate:  true,
			Source:     "PLACEHOLDER",
			NoDate:     true,
		})
		if err != nil {
			t.Fatalf("Failed to create torrent: %v", err)
		}

		// manually set source to empty string in the raw bencode (simulating a torrent
		// that has the key present but with empty value)
		mi, err := LoadFromFile(noSrcTorrentPath)
		if err != nil {
			t.Fatalf("Failed to load torrent: %v", err)
		}
		infoMap := make(map[string]any)
		if err := bencode.Unmarshal(mi.InfoBytes, &infoMap); err != nil {
			t.Fatalf("Failed to unmarshal info: %v", err)
		}
		infoMap["source"] = "" // set empty source key
		infoBytes, err := bencode.Marshal(infoMap)
		if err != nil {
			t.Fatalf("Failed to marshal modified info: %v", err)
		}
		mi.InfoBytes = infoBytes

		// save the modified torrent
		emptySourcePath := filepath.Join(tmpDir, "has_empty_source.torrent")
		f, err := os.Create(emptySourcePath)
		if err != nil {
			t.Fatalf("Failed to create file: %v", err)
		}
		if err := mi.Write(f); err != nil {
			f.Close()
			t.Fatalf("Failed to write torrent: %v", err)
		}
		f.Close()

		// verify the empty source key exists before modification
		preMi, _ := LoadFromFile(emptySourcePath)
		preMap := make(map[string]any)
		require.NoError(t, bencode.Unmarshal(preMi.InfoBytes, &preMap))
		if _, exists := preMap["source"]; !exists {
			t.Fatal("Setup failed: expected source key to exist (even if empty)")
		}

		// now use --source "" to clear it
		outPath := filepath.Join(tmpDir, "cleared_empty_source.torrent")
		result, err := ModifyTorrent(emptySourcePath, ModifyOptions{
			Source:        new(""),
			OutputDir:     tmpDir,
			OutputPattern: "cleared_empty_source",
			Version:       "test",
		})
		if err != nil {
			t.Fatalf("ModifyTorrent failed: %v", err)
		}
		if !result.WasModified {
			t.Fatal("Expected torrent to be modified even when source was already empty")
		}

		// verify the source key is completely removed from the raw bencode
		postMi, err := LoadFromFile(outPath)
		if err != nil {
			t.Fatalf("Failed to load modified torrent: %v", err)
		}
		postMap := make(map[string]any)
		if err := bencode.Unmarshal(postMi.InfoBytes, &postMap); err != nil {
			t.Fatalf("Failed to unmarshal info: %v", err)
		}
		if _, exists := postMap["source"]; exists {
			t.Error("Expected source key to be completely removed from info dict")
		}
	})
}

func TestModifySpec_Precedence(t *testing.T) {
	creator := createdBy("1")

	tests := []struct {
		name   string
		opts   ModifyOptions
		preset *preset.Options
		want   metadataSpec
	}{
		{
			name: "no override and no preset keeps everything",
			opts: ModifyOptions{Version: "1"},
			want: metadataSpec{},
		},
		{
			name: "override beats preset",
			opts: ModifyOptions{
				TrackerURLs: []string{"https://flag.test/announce"},
				WebSeeds:    []string{"https://flag.test/seed"},
				Source:      new("FLAG"),
				Comment:     new("flag"),
				IsPrivate:   new(false),
				Entropy:     new(false),
			},
			preset: &preset.Options{
				Trackers: []string{"https://preset.test/announce"},
				WebSeeds: []string{"https://preset.test/seed"},
				Source:   "PRESET",
				Comment:  "preset",
				Private:  new(true),
				Entropy:  new(true),
			},
			want: metadataSpec{
				Trackers: setTo([]string{"https://flag.test/announce"}),
				WebSeeds: setTo([]string{"https://flag.test/seed"}),
				Source:   setTo("FLAG"),
				Comment:  setTo("flag"),
				Private:  setTo(false),
			},
		},
		{
			name:   "preset fills what no override sets",
			opts:   ModifyOptions{Version: "1"},
			preset: &preset.Options{Trackers: []string{"https://preset.test/announce"}, Source: "PRESET", Private: new(true), Entropy: new(true)},
			want: metadataSpec{
				Trackers: setTo([]string{"https://preset.test/announce"}),
				Source:   setTo("PRESET"),
				Private:  setTo(true),
				Entropy:  setField,
			},
		},
		{
			name:   "explicit preset false writes the creator",
			opts:   ModifyOptions{Version: "1"},
			preset: &preset.Options{NoCreator: new(false)},
			want:   metadataSpec{CreatedBy: setTo(creator)},
		},
		{
			name:   "--no-creator beats preset false",
			opts:   ModifyOptions{Version: "1", NoCreator: true},
			preset: &preset.Options{NoCreator: new(false)},
			want:   metadataSpec{CreatedBy: cleared[string]()},
		},
		{
			name:   "only an override clears",
			opts:   ModifyOptions{Source: new(""), Comment: new(""), NoPrivate: true, IsPrivate: new(true), NoEntropy: true},
			preset: &preset.Options{Source: "PRESET", Comment: "preset"},
			want:   metadataSpec{Source: cleared[string](), Comment: cleared[string](), Private: cleared[bool](), Entropy: clearField},
		},
		{
			name:   "--no-tracker and --no-web-seed beat the preset",
			opts:   ModifyOptions{NoTracker: true, NoWebSeed: true},
			preset: &preset.Options{Trackers: []string{"https://preset.test/announce"}, WebSeeds: []string{"https://preset.test/seed"}},
			want:   metadataSpec{Trackers: cleared[[]string](), WebSeeds: cleared[[]string]()},
		},
		{
			name:   "--remove-tracker beats the preset",
			opts:   ModifyOptions{RemoveTrackers: []string{"old.test"}},
			preset: &preset.Options{Trackers: []string{"https://preset.test/announce"}},
			want:   metadataSpec{Trackers: field[[]string]{action: removeField, value: []string{"old.test"}}},
		},
		{
			name:   "preset entropy false keeps the entropy field",
			preset: &preset.Options{Entropy: new(false)},
			want:   metadataSpec{},
		},
		{
			name:   "preset no date clears the creation date",
			preset: &preset.Options{NoDate: new(true)},
			want:   metadataSpec{CreationDate: cleared[int64]()},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, resolveModify(tt.opts, tt.preset).spec())
		})
	}
}

func TestModifyTorrent_ChangeRule(t *testing.T) {
	dir := t.TempDir()
	content := filepath.Join(dir, "file.txt")
	require.NoError(t, os.WriteFile(content, []byte("change rule"), 0o644))
	torrentPath := filepath.Join(dir, "in.torrent")
	_, err := Create(CreateOptions{Path: content, OutputPath: torrentPath, IsPrivate: true, Source: "SRC", NoDate: true, Quiet: true})
	require.NoError(t, err)

	presetPath := filepath.Join(dir, "presets.yaml")
	require.NoError(t, os.WriteFile(presetPath, []byte(`version: 1
presets:
  same:
    private: true
    source: SRC
  date:
    no_date: false
`), 0o644))

	for _, dryRun := range []bool{true, false} {
		result, err := ModifyTorrent(torrentPath, ModifyOptions{PresetName: "same", PresetFile: presetPath, OutputDir: dir, DryRun: dryRun, Version: "test"})
		require.NoError(t, err)
		assert.False(t, result.WasModified, "unchanged preset, dry run %v", dryRun)
		assert.Empty(t, result.OutputPath, "unchanged preset, dry run %v", dryRun)
	}

	result, err := ModifyTorrent(torrentPath, ModifyOptions{PresetName: "date", PresetFile: presetPath, OutputDir: dir, Version: "test"})
	require.NoError(t, err)
	require.True(t, result.WasModified, "preset no_date: false must write a missing date")
	mi, err := LoadFromFile(result.OutputPath)
	require.NoError(t, err)
	assert.NotZero(t, mi.CreationDate)
}

func TestModifyTorrent_NoEntropy(t *testing.T) {
	dir := t.TempDir()
	content := filepath.Join(dir, "file.txt")
	require.NoError(t, os.WriteFile(content, []byte("no entropy"), 0o644))
	withEntropy := filepath.Join(dir, "with.torrent")
	_, err := Create(CreateOptions{Path: content, OutputPath: withEntropy, IsPrivate: true, NoDate: true, Entropy: true, Quiet: true})
	require.NoError(t, err)
	withoutEntropy := filepath.Join(dir, "without.torrent")
	_, err = Create(CreateOptions{Path: content, OutputPath: withoutEntropy, IsPrivate: true, NoDate: true, Quiet: true})
	require.NoError(t, err)

	opts := ModifyOptions{NoEntropy: true, OutputDir: dir, OutputPattern: "cleared", Version: "test"}

	t.Run("clears entropy and changes the info hash", func(t *testing.T) {
		result, err := ModifyTorrent(withEntropy, opts)
		require.NoError(t, err)
		require.True(t, result.WasModified)

		before, err := LoadFromFile(withEntropy)
		require.NoError(t, err)
		after, err := LoadFromFile(result.OutputPath)
		require.NoError(t, err)
		info := make(map[string]any)
		require.NoError(t, bencode.Unmarshal(after.InfoBytes, &info))
		assert.NotContains(t, info, "entropy")
		assert.NotEqual(t, before.HashInfoBytes(), after.HashInfoBytes())
	})

	t.Run("no entropy field reports no change", func(t *testing.T) {
		result, err := ModifyTorrent(withoutEntropy, opts)
		require.NoError(t, err)
		assert.False(t, result.WasModified)
	})

	t.Run("entropy with no entropy is an error", func(t *testing.T) {
		conflict := opts
		conflict.Entropy = new(true)
		_, err := ModifyTorrent(withEntropy, conflict)
		require.ErrorIs(t, err, errEntropyConflict)
		_, err = ProcessTorrents([]string{withEntropy}, conflict)
		require.ErrorIs(t, err, errEntropyConflict)
	})
}

func TestModifyTorrent_PresetSkipPrefix(t *testing.T) {
	dir := t.TempDir()
	content := filepath.Join(dir, "file.txt")
	require.NoError(t, os.WriteFile(content, []byte("skip prefix"), 0o644))
	torrentPath := filepath.Join(dir, "in.torrent")
	_, err := Create(CreateOptions{Path: content, OutputPath: torrentPath, IsPrivate: true, NoDate: true, Quiet: true})
	require.NoError(t, err)

	presetPath := filepath.Join(dir, "presets.yaml")
	require.NoError(t, os.WriteFile(presetPath, []byte(`version: 1
presets:
  noprefix:
    source: NEW
    skip_prefix: true
`), 0o644))

	result, err := ModifyTorrent(torrentPath, ModifyOptions{PresetName: "noprefix", PresetFile: presetPath, OutputDir: dir, Version: "test"})
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(dir, "file.txt.torrent"), result.OutputPath)
}

func writeTrackerTorrent(t *testing.T, dir string, announce string, announceList metainfo.AnnounceList, webSeeds []string) string {
	t.Helper()
	content := filepath.Join(dir, "file.txt")
	require.NoError(t, os.WriteFile(content, []byte("trackers"), 0o644))
	created := filepath.Join(dir, "created.torrent")
	_, err := Create(CreateOptions{Path: content, OutputPath: created, IsPrivate: true, NoDate: true, Quiet: true})
	require.NoError(t, err)

	mi, err := metainfo.LoadFromFile(created)
	require.NoError(t, err)
	mi.Announce = announce
	mi.AnnounceList = announceList
	mi.UrlList = webSeeds
	path := filepath.Join(dir, "in.torrent")
	f, err := os.Create(path)
	require.NoError(t, err)
	defer f.Close()
	require.NoError(t, mi.Write(f))
	return path
}

func TestModifyTorrent_RemoveTrackers(t *testing.T) {
	const (
		trackerA = "https://tracker-a.example/announce/PASSKEY"
		oldUDP   = "udp://old.example:1337"
		gold     = "https://gold.example/announce"
	)

	tests := []struct {
		name         string
		announce     string
		announceList metainfo.AnnounceList
		remove       []string
		wantAnnounce string
		wantList     metainfo.AnnounceList
	}{
		{
			name:         "by host keeps the other tracker",
			announce:     trackerA,
			announceList: metainfo.AnnounceList{{trackerA}, {oldUDP}},
			remove:       []string{"old.example"},
			wantAnnounce: trackerA,
			wantList:     metainfo.AnnounceList{{trackerA}},
		},
		{
			name:         "by full URL",
			announce:     trackerA,
			announceList: metainfo.AnnounceList{{trackerA}, {oldUDP}},
			remove:       []string{oldUDP},
			wantAnnounce: trackerA,
			wantList:     metainfo.AnnounceList{{trackerA}},
		},
		{
			name:         "ignores case and port",
			announce:     trackerA,
			announceList: metainfo.AnnounceList{{trackerA}, {oldUDP}, {"udp://other.example:1"}},
			remove:       []string{" OLD.example ", "udp://Other.Example.:6969"},
			wantAnnounce: trackerA,
			wantList:     metainfo.AnnounceList{{trackerA}},
		},
		{
			name:         "a host with a port removes the trackers on any port",
			announce:     trackerA,
			announceList: metainfo.AnnounceList{{trackerA}, {oldUDP}},
			remove:       []string{"old.example:6969"},
			wantAnnounce: trackerA,
			wantList:     metainfo.AnnounceList{{trackerA}},
		},
		{
			name:         "keeps a tracker whose host only ends with the host",
			announce:     gold,
			announceList: metainfo.AnnounceList{{gold}, {oldUDP}, {"https://sub.old.example/announce"}},
			remove:       []string{"old.example"},
			wantAnnounce: gold,
			wantList:     metainfo.AnnounceList{{gold}, {"https://sub.old.example/announce"}},
		},
		{
			name:         "keeps the tier order and drops an empty tier",
			announce:     trackerA,
			announceList: metainfo.AnnounceList{{trackerA, oldUDP}, {"https://old.example/announce"}, {gold, "https://c.example/announce"}},
			remove:       []string{"old.example"},
			wantAnnounce: trackerA,
			wantList:     metainfo.AnnounceList{{trackerA}, {gold, "https://c.example/announce"}},
		},
		{
			name:         "the next tracker becomes the main tracker",
			announce:     oldUDP,
			announceList: metainfo.AnnounceList{{oldUDP}, {gold}, {trackerA}},
			remove:       []string{"old.example"},
			wantAnnounce: gold,
			wantList:     metainfo.AnnounceList{{gold}, {trackerA}},
		},
		{
			name:         "removes the only tracker",
			announce:     oldUDP,
			remove:       []string{"old.example"},
			wantAnnounce: "",
		},
		{
			name:         "removing every tracker clears the trackers",
			announce:     trackerA,
			announceList: metainfo.AnnounceList{{trackerA}, {oldUDP}},
			remove:       []string{"old.example", "tracker-a.example"},
			wantAnnounce: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			in := writeTrackerTorrent(t, dir, tt.announce, tt.announceList, nil)

			result, err := ModifyTorrent(in, ModifyOptions{
				RemoveTrackers: tt.remove, OutputDir: dir, OutputPattern: "out",
				Version: "test",
			})
			require.NoError(t, err)
			require.True(t, result.WasModified)
			assert.Empty(t, result.Notices)

			before, err := LoadFromFile(in)
			require.NoError(t, err)
			after, err := LoadFromFile(result.OutputPath)
			require.NoError(t, err)
			assert.Equal(t, tt.wantAnnounce, after.Announce)
			assert.Equal(t, tt.wantList, after.AnnounceList)
			assert.Equal(t, before.HashInfoBytes(), after.HashInfoBytes())
		})
	}
}

func TestModifyTorrent_RemoveTrackersNoMatch(t *testing.T) {
	dir := t.TempDir()
	in := writeTrackerTorrent(t, dir, "https://tracker-a.example/announce/PASSKEY", nil, nil)
	opts := ModifyOptions{
		RemoveTrackers: []string{"old.example"}, OutputDir: dir, OutputPattern: "out",
		Version: "test",
	}

	results, err := ProcessTorrents([]string{in, in}, opts)
	require.NoError(t, err)
	require.Len(t, results, 2)
	for _, result := range results {
		require.NoError(t, result.Error)
		assert.False(t, result.WasModified)
		assert.Empty(t, result.OutputPath)
		assert.Equal(t, []Notice{{Warn: true, Text: "old.example: no matching tracker"}}, result.Notices)
	}
	assert.NoFileExists(t, filepath.Join(dir, "out.torrent"))
}

func TestModifyTorrent_ClearTrackersAndWebSeeds(t *testing.T) {
	dir := t.TempDir()
	in := writeTrackerTorrent(t, dir, "https://a.example/announce",
		metainfo.AnnounceList{{"https://a.example/announce"}, {"udp://b.example:1"}},
		[]string{"https://seed.example/files/"})

	modify := func(s ModifySettings) *Torrent {
		t.Helper()
		s.OutputDir, s.OutputPattern = dir, "out"
		result, err := ModifyTorrent(in, ModifyOptions{ModifySettings: s, Version: "test"})
		require.NoError(t, err)
		require.True(t, result.WasModified)
		after, err := LoadFromFile(result.OutputPath)
		require.NoError(t, err)
		before, err := LoadFromFile(in)
		require.NoError(t, err)
		assert.Equal(t, before.HashInfoBytes(), after.HashInfoBytes())
		return after
	}

	t.Run("no tracker", func(t *testing.T) {
		after := modify(ModifySettings{NoTracker: true})
		assert.Empty(t, after.Announce)
		assert.Empty(t, after.AnnounceList)
		assert.Equal(t, metainfo.UrlList{"https://seed.example/files/"}, after.UrlList)
	})

	t.Run("no web seed", func(t *testing.T) {
		after := modify(ModifySettings{NoWebSeed: true})
		assert.Empty(t, after.UrlList)
		assert.Equal(t, "https://a.example/announce", after.Announce)
	})
}

func TestModifyTorrent_PresetTrackersAndTrackerFlags(t *testing.T) {
	dir := t.TempDir()
	in := writeTrackerTorrent(t, dir, "https://a.example/announce",
		metainfo.AnnounceList{{"https://a.example/announce"}, {"udp://old.example:1"}},
		[]string{"https://seed.example/files/"})
	presetPath := filepath.Join(dir, "presets.yaml")
	require.NoError(t, os.WriteFile(presetPath, []byte(`version: 1
presets:
  ptp:
    trackers:
      - https://preset.example/announce
    webseeds:
      - https://preset.example/seed/
`), 0o644))

	result, err := ModifyTorrent(in, ModifyOptions{
		RemoveTrackers: []string{"old.example"}, NoWebSeed: true, OutputDir: dir,
		PresetName: "ptp",
		PresetFile: presetPath,
		Version:    "test",
	})
	require.NoError(t, err)
	require.True(t, result.WasModified)
	assert.Equal(t, "ptp_file.txt.torrent", filepath.Base(result.OutputPath))
	after, err := LoadFromFile(result.OutputPath)
	require.NoError(t, err)
	assert.Equal(t, "https://a.example/announce", after.Announce)
	assert.Equal(t, metainfo.AnnounceList{{"https://a.example/announce"}}, after.AnnounceList)
	assert.Empty(t, after.UrlList)
}

func TestModifyTorrent_TrackerFlagConflicts(t *testing.T) {
	dir := t.TempDir()
	in := writeTrackerTorrent(t, dir, "https://a.example/announce", nil, nil)

	tests := []struct {
		settings ModifySettings
		wantErr  string
	}{
		{ModifySettings{TrackerURLs: []string{"https://b.example/announce"}, NoTracker: true}, "cannot use --tracker with --no-tracker"},
		{ModifySettings{TrackerURLs: []string{"https://b.example/announce"}, RemoveTrackers: []string{"a.example"}}, "cannot use --tracker with --remove-tracker"},
		{ModifySettings{NoTracker: true, RemoveTrackers: []string{"a.example"}}, "cannot use --no-tracker with --remove-tracker"},
		{ModifySettings{WebSeeds: []string{"https://seed.example/"}, NoWebSeed: true}, "cannot use --web-seed with --no-web-seed"},
	}
	for _, tt := range tests {
		t.Run(tt.wantErr, func(t *testing.T) {
			tt.settings.OutputDir = dir
			_, err := ModifyTorrent(in, ModifyOptions{ModifySettings: tt.settings, Version: "test"})
			require.EqualError(t, err, tt.wantErr)
			_, err = ProcessTorrents([]string{in}, ModifyOptions{ModifySettings: tt.settings, Version: "test"})
			require.EqualError(t, err, tt.wantErr)
		})
	}
}

func TestProcessTorrents_ParallelOrderAndSameOutputPath(t *testing.T) {
	dir := t.TempDir()
	inDir := filepath.Join(dir, "in")
	outDir := filepath.Join(dir, "out")
	require.NoError(t, os.MkdirAll(inDir, 0o755))

	presetPath := filepath.Join(dir, "presets.yaml")
	require.NoError(t, os.WriteFile(presetPath, []byte(`version: 1
presets:
  batch:
    trackers:
      - https://new.example/announce
    source: BATCH
`), 0o600))

	makeTorrent := func(name string) string {
		t.Helper()
		info := metainfo.Info{
			Name:        name,
			PieceLength: 1 << 16,
			Length:      1 << 16,
			Pieces:      make([]byte, 20),
		}
		infoBytes, err := bencode.Marshal(info)
		require.NoError(t, err)
		mi := metainfo.MetaInfo{
			Announce:  "https://old.example/announce",
			InfoBytes: infoBytes,
		}
		p := filepath.Join(inDir, name+".torrent")
		f, err := os.Create(p)
		require.NoError(t, err)
		require.NoError(t, mi.Write(f))
		require.NoError(t, f.Close())
		return p
	}

	t.Run("preserves order across parallel workers and mixed errors", func(t *testing.T) {
		paths := make([]string, 12)
		for i := range paths {
			if i == 5 {
				paths[i] = filepath.Join(inDir, "does-not-exist.torrent")
				continue
			}
			paths[i] = makeTorrent(fmt.Sprintf("item-%02d", i))
		}

		results, err := ProcessTorrents(paths, ModifyOptions{
			ModifySettings: ModifySettings{OutputDir: outDir},
			PresetName:     "batch",
			PresetFile:     presetPath,
			Version:        "test",
		})
		require.NoError(t, err)
		require.Len(t, results, len(paths))

		for i, res := range results {
			assert.Equal(t, paths[i], res.Path)
			if i == 5 {
				require.Error(t, res.Error)
				assert.False(t, res.WasModified)
				continue
			}
			require.NoError(t, res.Error)
			assert.True(t, res.WasModified)
			loaded, err := LoadFromFile(res.OutputPath)
			require.NoError(t, err)
			assert.Equal(t, "https://new.example/announce", loaded.Announce)
		}
	})

	t.Run("preserves input order for distinct inputs targeting the same output path", func(t *testing.T) {
		sameOutDir := filepath.Join(dir, "same-out")
		paths := make([]string, 8)
		for i := range paths {
			paths[i] = makeTorrent(fmt.Sprintf("colliding-%02d", i))
		}

		for range 10 {
			results, err := ProcessTorrents(paths, ModifyOptions{
				ModifySettings: ModifySettings{
					TrackerURLs:   []string{"https://shared.example/announce"},
					OutputDir:     sameOutDir,
					OutputPattern: "combined",
				},
				Version: "test",
			})
			require.NoError(t, err)
			require.Len(t, results, len(paths))
			for _, res := range results {
				require.NoError(t, res.Error)
				assert.True(t, res.WasModified)
				assert.Equal(t, filepath.Join(sameOutDir, "combined.torrent"), res.OutputPath)
			}
			loaded, err := LoadFromFile(filepath.Join(sameOutDir, "combined.torrent"))
			require.NoError(t, err)
			info, err := loaded.UnmarshalInfo()
			require.NoError(t, err)
			assert.Equal(t, "colliding-07", info.Name)
			assert.Equal(t, "https://shared.example/announce", loaded.Announce)
		}
	})

	t.Run("preserves sequential semantics for duplicate in-place inputs", func(t *testing.T) {
		inPlaceDir := filepath.Join(dir, "inplace")
		require.NoError(t, os.MkdirAll(inPlaceDir, 0o755))

		info := metainfo.Info{
			Name:        "inplace-item",
			PieceLength: 1 << 16,
			Length:      1 << 16,
			Pieces:      make([]byte, 20),
		}
		infoBytes, err := bencode.Marshal(info)
		require.NoError(t, err)
		mi := metainfo.MetaInfo{
			Announce:  "https://old.example/announce",
			InfoBytes: infoBytes,
		}
		in := filepath.Join(inPlaceDir, "inplace-item.torrent")
		f, err := os.Create(in)
		require.NoError(t, err)
		require.NoError(t, mi.Write(f))
		require.NoError(t, f.Close())

		results, err := ProcessTorrents([]string{in, in}, ModifyOptions{
			ModifySettings: ModifySettings{
				TrackerURLs: []string{"https://updated.example/announce"},
				OutputDir:   inPlaceDir,
				SkipPrefix:  true,
			},
			Version: "test",
		})
		require.NoError(t, err)
		require.Len(t, results, 2)
		require.NoError(t, results[0].Error)
		require.NoError(t, results[1].Error)
		assert.True(t, results[0].WasModified)
		assert.False(t, results[1].WasModified)
	})

	t.Run("fails upfront on missing preset", func(t *testing.T) {
		in := makeTorrent("preset-err")
		_, err := ProcessTorrents([]string{in, in}, ModifyOptions{
			PresetName: "nonexistent",
			PresetFile: presetPath,
			Version:    "test",
		})
		require.Error(t, err)
	})

	t.Run("output replaces the target of a later file symlink", func(t *testing.T) {
		first, later := makeTorrent("before"), makeTorrent("target")
		alias := filepath.Join(inDir, "alias.torrent")
		if err := os.Symlink(filepath.Base(later), alias); err != nil {
			if runtime.GOOS == "windows" {
				t.Skipf("cannot create file symlink: %v", err)
			}
			t.Fatal(err)
		}

		opts := ModifyOptions{ModifySettings: ModifySettings{Comment: new("changed"), OutputPattern: later}}
		results, err := ProcessTorrents([]string{first, alias}, opts)
		require.NoError(t, err)
		require.Len(t, results, 2)
		require.NoError(t, results[0].Error)
		require.NoError(t, results[1].Error)
		assert.True(t, results[0].WasModified)
		assert.False(t, results[1].WasModified)

		got, err := LoadFromFile(later)
		require.NoError(t, err)
		info, err := got.UnmarshalInfo()
		require.NoError(t, err)
		assert.Equal(t, "before", info.Name)
	})

	t.Run("output aliases a later input through a symlink and parent segment", func(t *testing.T) {
		first, later := makeTorrent("first"), makeTorrent("later")
		// Windows removes link/.. before following link. Unix follows link first.
		linkDir, targetDir := dir, inDir
		if runtime.GOOS == "windows" {
			linkDir, targetDir = inDir, dir
		}
		child := filepath.Join(targetDir, "child")
		require.NoError(t, os.Mkdir(child, 0o755))
		link := filepath.Join(linkDir, "link")
		if err := os.Symlink(child, link); err != nil {
			if runtime.GOOS == "windows" {
				t.Skipf("cannot create directory symlink: %v", err)
			}
			t.Fatal(err)
		}

		alias := link + "/../" + filepath.Base(later)
		opts := ModifyOptions{ModifySettings: ModifySettings{Comment: new("changed"), OutputDir: inDir, OutputPattern: "later"}}
		results, err := ProcessTorrents([]string{first, alias}, opts)
		require.NoError(t, err)
		require.Len(t, results, 2)
		require.NoError(t, results[0].Error)
		require.NoError(t, results[1].Error)
		assert.True(t, results[0].WasModified)
		assert.False(t, results[1].WasModified)
	})

	t.Run("preserves input order across symlinked directory aliases", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("skipping symlink test on Windows")
		}
		realDir := filepath.Join(dir, "real-alias-dir")
		aliasDir := filepath.Join(dir, "symlink-alias-dir")
		require.NoError(t, os.MkdirAll(realDir, 0o755))
		require.NoError(t, os.Symlink(realDir, aliasDir))

		writeIn := func(targetDir, name string) string {
			t.Helper()
			info := metainfo.Info{
				Name:        name,
				PieceLength: 1 << 16,
				Length:      1 << 16,
				Pieces:      make([]byte, 20),
			}
			infoBytes, err := bencode.Marshal(info)
			require.NoError(t, err)
			mi := metainfo.MetaInfo{
				Announce:  "https://old.example/announce",
				InfoBytes: infoBytes,
			}
			p := filepath.Join(targetDir, name+".torrent")
			f, err := os.Create(p)
			require.NoError(t, err)
			require.NoError(t, mi.Write(f))
			require.NoError(t, f.Close())
			return p
		}

		a := writeIn(realDir, "alias-first")
		writeIn(realDir, "alias-second")
		bViaAlias := filepath.Join(aliasDir, "alias-second.torrent")

		for range 10 {
			results, err := ProcessTorrents([]string{a, bViaAlias}, ModifyOptions{
				ModifySettings: ModifySettings{
					TrackerURLs:   []string{"https://alias.example/announce"},
					OutputPattern: "combined",
				},
				Version: "test",
			})
			require.NoError(t, err)
			require.Len(t, results, 2)
			require.NoError(t, results[0].Error)
			require.NoError(t, results[1].Error)

			loaded, err := LoadFromFile(filepath.Join(realDir, "combined.torrent"))
			require.NoError(t, err)
			info, err := loaded.UnmarshalInfo()
			require.NoError(t, err)
			assert.Equal(t, "alias-second", info.Name)
		}
	})
}
