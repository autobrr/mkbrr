// Copyright (c) 2026, s0up4200 <s0up4200@pm.me> and the mkbrr contributors.
// SPDX-License-Identifier: GPL-2.0-or-later

package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/spf13/pflag"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/autobrr/mkbrr/torrent"
)

// writeModifyFixture writes a valid torrent and a file that is not a torrent, and returns
// their paths and an output directory.
func writeModifyFixture(t *testing.T) (goodTorrent, brokenTorrent, outputDir string) {
	t.Helper()

	dir := t.TempDir()
	content := filepath.Join(dir, "content.bin")
	require.NoError(t, os.WriteFile(content, make([]byte, 64*1024), 0o644))

	goodTorrent = filepath.Join(dir, "good.torrent")
	_, err := torrent.Create(torrent.CreateOptions{Path: content, OutputPath: goodTorrent, IsPrivate: true, NoDate: true})
	require.NoError(t, err)

	brokenTorrent = filepath.Join(dir, "broken.torrent")
	require.NoError(t, os.WriteFile(brokenTorrent, []byte("not a torrent"), 0o644))

	return goodTorrent, brokenTorrent, filepath.Join(dir, "out")
}

// runModifyCommand runs "mkbrr modify" with args the way a user does, and resets
// the modify flags afterwards so that the next run starts clean.
func runModifyCommand(t *testing.T, args ...string) (stdout, stderr string, err error) {
	t.Helper()
	t.Cleanup(func() {
		modifyOpts = modifyOptions{Private: true}
		modifyCmd.Flags().VisitAll(func(f *pflag.Flag) { f.Changed = false })
	})

	stdout, stderr = captureOutput(t, func() {
		rootCmd.SetArgs(append([]string{"modify"}, args...))
		err = rootCmd.Execute()
	})
	return stdout, stderr, err
}

func TestModifyReturnsErrorWhenAFileFails(t *testing.T) {
	for _, quiet := range []bool{false, true} {
		t.Run(fmt.Sprintf("quiet=%v", quiet), func(t *testing.T) {
			goodTorrent, brokenTorrent, outputDir := writeModifyFixture(t)
			args := []string{goodTorrent, brokenTorrent, "--comment", "new comment", "--output-dir", outputDir}
			if quiet {
				args = append(args, "--quiet")
			}

			stdout, stderr, err := runModifyCommand(t, args...)

			require.EqualError(t, err, "1 of 2 torrent files failed")
			written, globErr := filepath.Glob(filepath.Join(outputDir, "*.torrent"))
			require.NoError(t, globErr)
			require.Len(t, written, 1, "files that succeeded keep their output")
			if quiet {
				assert.Contains(t, stdout, "Wrote: "+written[0])
				assert.Contains(t, stderr, "Failed: "+brokenTorrent+": ")
			}
		})
	}
}

func TestModifyDryRunReturnsErrorWhenAFileFails(t *testing.T) {
	goodTorrent, brokenTorrent, _ := writeModifyFixture(t)

	stdout, _, err := runModifyCommand(t, goodTorrent, brokenTorrent, "--comment", "new comment", "--dry-run")

	require.EqualError(t, err, "1 of 2 torrent files failed")
	assert.Contains(t, stdout, "Would modify "+goodTorrent)
}

func TestModifySucceedsWhenAllFilesPass(t *testing.T) {
	goodTorrent, _, outputDir := writeModifyFixture(t)

	stdout, stderr, err := runModifyCommand(t, goodTorrent, "--comment", "new comment", "--output-dir", outputDir, "--quiet")

	require.NoError(t, err)
	assert.Contains(t, stdout, "Wrote: "+outputDir)
	assert.Empty(t, stderr)
}

func TestModifyOutputPath(t *testing.T) {
	input, _, _ := writeModifyFixture(t)
	dir := t.TempDir()
	for _, tc := range []struct {
		name   string
		output string
		want   string
	}{
		{"filename", "edited", filepath.Join(filepath.Dir(input), "edited.torrent")},
		{"absolute path", filepath.Join(dir, "edited"), filepath.Join(dir, "edited.torrent")},
		{"absolute path with extension", filepath.Join(dir, "copy.torrent"), filepath.Join(dir, "copy.torrent")},
		{"hidden file", filepath.Join(dir, ".torrent"), filepath.Join(dir, ".torrent")},
		{"existing directory", dir, filepath.Join(dir, "modified_content.bin.torrent")},
		{"new directory", filepath.Join(dir, "new") + string(filepath.Separator), filepath.Join(dir, "new", "modified_content.bin.torrent")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stdout, stderr, err := runModifyCommand(t, input, "--comment", "new comment", "--output", tc.output, "--quiet")

			require.NoError(t, err, stderr)
			assert.Contains(t, stdout, "Wrote: "+tc.want)
			assert.FileExists(t, tc.want)
		})
	}

	t.Run("cannot inspect destination", func(t *testing.T) {
		output := filepath.Join(dir, "loop")
		if err := os.Symlink(output, output); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}
		_, statErr := os.Stat(output)
		var pathErr *os.PathError
		require.ErrorAs(t, statErr, &pathErr)

		_, _, err := runModifyCommand(t, input, "--comment", "new comment", "-o", output, "--quiet")

		require.ErrorIs(t, err, pathErr.Err)
		assert.NoFileExists(t, output+".torrent")
	})

	t.Run("input without extension", func(t *testing.T) {
		source, _, _ := writeModifyFixture(t)
		src := filepath.Join(dir, "source")
		require.NoError(t, os.Rename(source, src))
		dst := filepath.Join(dir, "renamed.torrent")
		_, stderr, err := runModifyCommand(t, src, "--comment", "new comment", "-o", dst, "--quiet")

		require.NoError(t, err, stderr)
		assert.FileExists(t, dst)
	})
}
