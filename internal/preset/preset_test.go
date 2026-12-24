// Copyright (c) 2025-2026, s0up4200 <s0up4200@pm.me> and the mkbrr contributors.
// SPDX-License-Identifier: GPL-2.0-or-later

package preset

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gopkg.in/yaml.v3"
)

func TestOutputDirMerging(t *testing.T) {
	// Create a temporary file for test config
	tmpFile, err := os.CreateTemp("", "presets-*.yaml")
	if err != nil {
		t.Fatalf("Failed to create temp file: %v", err)
	}
	defer os.Remove(tmpFile.Name())

	// Write test presets config
	testConfig := `version: 1
default:
  output_dir: "/default/output/dir"
  private: true

presets:
  with_output_dir:
    output_dir: "/preset/output/dir"
    source: "TEST"

  without_output_dir:
    source: "TEST2"
`
	if err := os.WriteFile(tmpFile.Name(), []byte(testConfig), 0644); err != nil {
		t.Fatalf("Failed to write test config: %v", err)
	}

	// Load the config
	config, err := Load(tmpFile.Name())
	if err != nil {
		t.Fatalf("Failed to load test config: %v", err)
	}

	presetWithDir, err := config.PresetValues("with_output_dir")
	if err != nil {
		t.Fatalf("Failed to get preset: %v", err)
	}

	if presetWithDir.OutputDir != "/preset/output/dir" {
		t.Errorf("Expected preset output_dir to be '/preset/output/dir', got '%s'", presetWithDir.OutputDir)
	}

	presetWithoutDir, err := config.PresetValues("without_output_dir")
	if err != nil {
		t.Fatalf("Failed to get preset: %v", err)
	}

	if presetWithoutDir.OutputDir != "/default/output/dir" {
		t.Errorf("Expected preset to inherit default output_dir '/default/output/dir', got '%s'", presetWithoutDir.OutputDir)
	}
}

func TestPresetTargetPieceCountMerge(t *testing.T) {
	tmpFile, err := os.CreateTemp("", "presets-*.yaml")
	if err != nil {
		t.Fatalf("Failed to create temp file: %v", err)
	}
	defer func() { _ = os.Remove(tmpFile.Name()) }()

	tests := []struct {
		name            string
		config          string
		presetName      string
		wantPieceLength uint
		wantTargetCount uint
	}{
		{
			name: "preset with both values: last writer wins (target_piece_count clears piece_length)",
			config: `version: 1
presets:
  both:
    piece_length: 20
    target_piece_count: 1000
    source: "TEST"
`,
			presetName:      "both",
			wantPieceLength: 0,
			wantTargetCount: 1000,
		},
		{
			name: "default piece_length overridden by preset target_piece_count",
			config: `version: 1
default:
  piece_length: 20
presets:
  with_target:
    target_piece_count: 1000
    source: "TEST"
`,
			presetName:      "with_target",
			wantPieceLength: 0,
			wantTargetCount: 1000,
		},
		{
			name: "default target_piece_count overridden by preset piece_length",
			config: `version: 1
default:
  target_piece_count: 500
presets:
  with_piece:
    piece_length: 22
    source: "TEST"
`,
			presetName:      "with_piece",
			wantPieceLength: 22,
			wantTargetCount: 0,
		},
		{
			name: "preset target_piece_count alone",
			config: `version: 1
presets:
  target_only:
    target_piece_count: 1000
    source: "TEST"
`,
			presetName:      "target_only",
			wantPieceLength: 0,
			wantTargetCount: 1000,
		},
		{
			name: "preset piece_length alone",
			config: `version: 1
presets:
  piece_only:
    piece_length: 20
    source: "TEST"
`,
			presetName:      "piece_only",
			wantPieceLength: 20,
			wantTargetCount: 0,
		},
		{
			name: "preset target_piece_count overrides default target_piece_count",
			config: `version: 1
default:
  target_piece_count: 500
presets:
  override:
    target_piece_count: 1000
    source: "TEST"
`,
			presetName:      "override",
			wantPieceLength: 0,
			wantTargetCount: 1000,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := os.WriteFile(tmpFile.Name(), []byte(tt.config), 0644); err != nil {
				t.Fatalf("Failed to write test config: %v", err)
			}

			config, err := Load(tmpFile.Name())
			if err != nil {
				t.Fatalf("Failed to load config: %v", err)
			}

			preset, err := config.PresetValues(tt.presetName)
			if err != nil {
				t.Fatalf("PresetValues failed: %v", err)
			}

			if preset.PieceLength != tt.wantPieceLength {
				t.Errorf("PieceLength = %d, want %d", preset.PieceLength, tt.wantPieceLength)
			}
			if preset.TargetPieceCount != tt.wantTargetCount {
				t.Errorf("TargetPieceCount = %d, want %d", preset.TargetPieceCount, tt.wantTargetCount)
			}
		})
	}
}

func TestSaveRestrictsPresetFilePermissions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX file modes are not meaningful on Windows")
	}

	configPath := filepath.Join(t.TempDir(), "mkbrr", "presets.yaml")
	config := &Config{
		Version: 1,
		Presets: map[string]Options{
			"private-tracker": {
				Trackers: []string{"https://tracker.example/announce?passkey=secret"},
			},
		},
	}

	if err := Save(configPath, config); err != nil {
		t.Fatalf("Save() error = %v", err)
	}

	fileInfo, err := os.Stat(configPath)
	if err != nil {
		t.Fatalf("stat saved preset file: %v", err)
	}
	if got := fileInfo.Mode().Perm(); got != 0o600 {
		t.Fatalf("preset file mode = %o, want 600", got)
	}

	dirInfo, err := os.Stat(filepath.Dir(configPath))
	if err != nil {
		t.Fatalf("stat preset dir: %v", err)
	}
	if got := dirInfo.Mode().Perm(); got != 0o700 {
		t.Fatalf("preset dir mode = %o, want 700", got)
	}
}

func TestSaveFixesExistingPresetFilePermissions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX file modes are not meaningful on Windows")
	}

	configDir := filepath.Join(t.TempDir(), "mkbrr")
	if err := os.MkdirAll(configDir, 0o755); err != nil {
		t.Fatalf("create config dir: %v", err)
	}
	if err := os.Chmod(configDir, 0o755); err != nil {
		t.Fatalf("chmod config dir: %v", err)
	}

	configPath := filepath.Join(configDir, "presets.yaml")
	if err := os.WriteFile(configPath, []byte("version: 1\n"), 0o644); err != nil {
		t.Fatalf("write existing config: %v", err)
	}
	if err := os.Chmod(configPath, 0o644); err != nil {
		t.Fatalf("chmod existing config: %v", err)
	}

	if err := Save(configPath, &Config{Version: 1, Presets: map[string]Options{}}); err != nil {
		t.Fatalf("Save() error = %v", err)
	}

	fileInfo, err := os.Stat(configPath)
	if err != nil {
		t.Fatalf("stat saved preset file: %v", err)
	}
	if got := fileInfo.Mode().Perm(); got != 0o600 {
		t.Fatalf("preset file mode = %o, want 600", got)
	}

	dirInfo, err := os.Stat(configDir)
	if err != nil {
		t.Fatalf("stat preset dir: %v", err)
	}
	if got := dirInfo.Mode().Perm(); got != 0o700 {
		t.Fatalf("preset dir mode = %o, want 700", got)
	}
}

func TestPresetValuesLeavesAbsentKeysUnset(t *testing.T) {
	config := &Config{
		Version: 1,
		Default: &Options{NoCreator: new(false)},
		Presets: map[string]Options{"p": {Source: "SRC"}},
	}

	values, err := config.PresetValues("p")
	require.NoError(t, err)
	assert.Nil(t, values.Private)
	assert.Nil(t, values.NoDate)
	assert.Equal(t, new(false), values.NoCreator)
	assert.Equal(t, "SRC", values.Source)
}

const commentedPresets = `# my presets
version: 1

# for every tracker
default:
  private: true # keep it

presets:
  # movies
  zeta:
    source: "ZETA" # as the rules ask
    trackers:
      # main
      - "https://zeta.example/announce"
      - "https://backup.example/announce" # slow
    exclude_patterns: # no samples
      - "*sample*"
    # workers: 1

  # series
  alpha:
    private: false # public tracker
    source: ALPHA
    unknown_key: 1
`

func TestSaveKeepsComments(t *testing.T) {
	// yaml.v3 does not keep blank lines.
	base := strings.ReplaceAll(commentedPresets, "\n\n", "\n")
	beforeZeta, _, _ := strings.Cut(base, "  # movies")
	_, alpha, _ := strings.Cut(base, "  # series")

	tests := []struct {
		name string
		edit func(c *Config)
		want string
	}{
		{"no change", func(*Config) {}, base},
		{"change values", func(c *Config) {
			p := c.Presets["zeta"]
			p.Source = "NEW"
			p.Trackers = []string{"https://new.example/announce", "https://backup.example/announce"}
			p.NoDate = new(false)
			c.Presets["zeta"] = p
		}, strings.NewReplacer(
			`"ZETA" #`, `"NEW" #`,
			"      # main\n      - \"https://zeta.example/announce\"\n", "      - https://new.example/announce\n",
			"    # workers: 1\n", "    # workers: 1\n\n    no_date: false\n",
		).Replace(base)},
		{"clear the last key", func(c *Config) {
			p := c.Presets["zeta"]
			p.ExcludePatterns = []string{}
			c.Presets["zeta"] = p
		}, strings.Replace(base, "    exclude_patterns: # no samples\n      - \"*sample*\"\n", "", 1)},
		{"change the last list", func(c *Config) {
			p := c.Presets["zeta"]
			p.ExcludePatterns = []string{"*.nfo"}
			c.Presets["zeta"] = p
		}, strings.Replace(base, `"*sample*"`, `'*.nfo'`, 1)},
		{"add a preset", func(c *Config) {
			c.Presets["beta"] = Options{Source: "BETA", Trackers: []string{"https://beta.example/announce"}}
		}, base + "  beta:\n    source: BETA\n    trackers:\n      - https://beta.example/announce\n"},
		{"delete a preset", func(c *Config) {
			delete(c.Presets, "zeta")
		}, beforeZeta + "  # series" + alpha},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := saveEdited(t, commentedPresets, tt.edit); got != tt.want {
				t.Errorf("saved file:\n%s\nwant:\n%s", got, tt.want)
			}
		})
	}
}

func TestSaveKeepsCommentsAtTheEdges(t *testing.T) {
	setSource := func(c *Config) { c.Presets["a"] = Options{Source: "A"} }
	clearTrackers := func(c *Config) {
		p := c.Presets["a"]
		p.Trackers = nil
		c.Presets["a"] = p
	}

	tests := []struct {
		name, file string
		edit       func(c *Config)
		want       string
	}{
		{
			"null preset", "version: 1\npresets:\n  a: null # note\n  b:\n    source: B # b\n", setSource,
			"version: 1\npresets:\n  a: # note\n    source: A\n  b:\n    source: B # b\n",
		},
		{
			"null presets", "# mine\nversion: 1\npresets: # list\n", setSource,
			"# mine\nversion: 1\npresets: # list\n    a:\n        source: A\n",
		},
		{
			"empty map", "version: 1\npresets: {} # list\n", setSource,
			"version: 1\npresets: # list\n    a:\n        source: A\n",
		},
		{
			"first key", "version: 1\npresets:\n  a:\n    trackers:\n      - x\n    # workers: 1\n\n    source: S\n", clearTrackers,
			"version: 1\npresets:\n  a:\n    # workers: 1\n    source: S\n",
		},
		{
			"only key", "version: 1\npresets:\n  a:\n    trackers:\n      - x\n    # workers: 1\n", clearTrackers,
			"version: 1\npresets:\n  a: {}\n  # workers: 1\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := saveEdited(t, tt.file, tt.edit); got != tt.want {
				t.Errorf("saved file:\n%s\nwant:\n%s", got, tt.want)
			}
		})
	}

	for _, file := range []string{"# mine", "# mine\n"} {
		if got := saveEdited(t, file, setSource); !strings.HasPrefix(got, "# mine\n") {
			t.Errorf("a file with only %q lost it:\n%s", file, got)
		}
	}
}

// Whatever the file looks like, the saved values are the ones that the caller sent.
func TestSaveKeepsValues(t *testing.T) {
	files := map[string]string{
		"empty":           "",
		"no version":      "presets:\n  a:\n    source: A\n",
		"no presets":      "# mine\nversion: 1\n",
		"null presets":    "version: 1\npresets:\n",
		"empty map":       "version: 1\npresets: {}\n",
		"null preset":     "version: 1\npresets:\n  a:\n",
		"flow style":      "version: 1\npresets: {a: {source: A, workers: 2}, b: {source: B}}\n",
		"numeric name":    "version: 1\npresets:\n  123:\n    source: N\n",
		"shared preset":   "version: 1\npresets:\n  a: &a\n    source: A\n  b: *a\n",
		"merge key":       "version: 1\npresets:\n  a: &a\n    source: A\n    workers: 2\n  b:\n    <<: *a\n",
		"written by Save": "",
	}
	edits := map[string]func(c *Config){
		"none": func(*Config) {},
		"add": func(c *Config) {
			c.Presets["true"] = Options{Source: "yes", Comment: "a: b # c\nd", PieceLength: 20}
		},
		"change": func(c *Config) {
			c.Presets["a"] = Options{Source: "123", Private: new(false)}
		},
		"delete": func(c *Config) { delete(c.Presets, "a") },
	}
	for fileName, file := range files {
		if fileName == "written by Save" {
			data, err := yaml.Marshal(&Config{Version: 1, Presets: map[string]Options{"a": {Source: "A"}}})
			if err != nil {
				t.Fatal(err)
			}
			file = string(data)
		}
		for editName, edit := range edits {
			t.Run(fileName+"/"+editName, func(t *testing.T) {
				var want []byte
				saved := saveEdited(t, file, func(c *Config) {
					edit(c)
					var err error
					if want, err = yaml.Marshal(c); err != nil {
						t.Fatal(err)
					}
				})
				if !sameConfig([]byte(saved), want) {
					t.Errorf("saved file:\n%s\nwant the values of:\n%s", saved, want)
				}
			})
		}
	}
}

func saveEdited(t *testing.T, file string, edit func(c *Config)) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "presets.yaml")
	if err := os.WriteFile(path, []byte(file), 0o600); err != nil {
		t.Fatal(err)
	}
	config, err := LoadOrCreate(path)
	if err != nil {
		t.Fatal(err)
	}
	edit(config)
	if err := Save(path, config); err != nil {
		t.Fatal(err)
	}
	saved, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(saved)
}
