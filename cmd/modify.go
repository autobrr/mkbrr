// Copyright (c) 2025-2026, s0up4200 <s0up4200@pm.me> and the mkbrr contributors.
// SPDX-License-Identifier: GPL-2.0-or-later

package cmd

import (
	"fmt"
	"os"
	"time"

	"github.com/spf13/cobra"

	"github.com/autobrr/mkbrr/torrent"
)

// modifyOptions encapsulates command-line flag values for the modify command
type modifyOptions struct {
	PresetName     string
	PresetFile     string
	Name           string
	OutputDir      string
	Output         string
	Trackers       []string
	NoTracker      bool
	RemoveTrackers []string
	Comment        string
	Source         string
	WebSeeds       []string
	NoWebSeed      bool
	DryRun         bool
	NoDate         bool
	NoCreator      bool
	Verbose        bool
	Quiet          bool
	SkipPrefix     bool
	Private        bool
	NoPrivate      bool
	Entropy        bool
	NoEntropy      bool
}

var modifyOpts = modifyOptions{
	Private: true,
}

var modifyCmd = &cobra.Command{
	Use:   "modify [torrent files...]",
	Short: "Modify existing torrent files using a preset",
	Long: `Modify existing torrent files using a preset or flags.
This allows batch modification of torrent files with new tracker URLs, source tags, etc.
Original files are preserved and new files are created with the tracker domain (without TLD) as prefix, e.g. "example_filename.torrent".
Use --output for a custom filename or an absolute path.

Note: All unnecessary metadata will be stripped.`,
	Args:                  cobra.MinimumNArgs(1),
	RunE:                  runModify,
	DisableFlagsInUseLine: true,
	SilenceUsage:          true,
}

func init() {
	modifyCmd.Flags().SortFlags = false
	modifyCmd.Flags().StringVarP(&modifyOpts.PresetName, "preset", "P", "", "use preset from config")
	modifyCmd.Flags().StringVar(&modifyOpts.PresetFile, "preset-file", "", "preset config file (default: ~/.config/mkbrr/presets.yaml)")
	modifyCmd.Flags().StringVar(&modifyOpts.Name, "name", "", "set the torrent's internal name")
	modifyCmd.Flags().StringVar(&modifyOpts.OutputDir, "output-dir", "", "output directory for modified files")
	modifyCmd.Flags().StringVarP(&modifyOpts.Output, "output", "o", "", "custom filename without extension, or an absolute file or directory path without --output-dir")
	modifyCmd.Flags().BoolVarP(&modifyOpts.NoDate, "no-date", "d", false, "remove creation date")
	modifyCmd.Flags().BoolVarP(&modifyOpts.NoCreator, "no-creator", "", false, "remove creator")
	modifyCmd.Flags().StringArrayVarP(&modifyOpts.Trackers, "tracker", "t", nil, "replace all trackers with these URLs (can be specified multiple times)")
	modifyCmd.Flags().BoolVar(&modifyOpts.NoTracker, "no-tracker", false, "remove all trackers")
	modifyCmd.Flags().StringArrayVar(&modifyOpts.RemoveTrackers, "remove-tracker", nil, "remove the trackers on this host or on the host of this URL (can be specified multiple times)")
	modifyCmd.Flags().StringArrayVarP(&modifyOpts.WebSeeds, "web-seed", "w", nil, "replace all web seeds with these URLs")
	modifyCmd.Flags().BoolVar(&modifyOpts.NoWebSeed, "no-web-seed", false, "remove all web seeds")
	modifyCmd.Flags().BoolVarP(&modifyOpts.Private, "private", "p", true, "make torrent private")
	modifyCmd.Flags().BoolVar(&modifyOpts.NoPrivate, "no-private", false, "remove private flag entirely")
	modifyCmd.Flags().StringVarP(&modifyOpts.Comment, "comment", "c", "", "set comment (use empty string to remove)")
	modifyCmd.Flags().StringVarP(&modifyOpts.Source, "source", "s", "", "set source string (use empty string to remove)")
	modifyCmd.Flags().BoolVarP(&modifyOpts.Entropy, "entropy", "e", false, "randomize info hash by adding entropy field")
	modifyCmd.Flags().BoolVar(&modifyOpts.NoEntropy, "no-entropy", false, "remove entropy field")
	modifyCmd.Flags().BoolVarP(&modifyOpts.Verbose, "verbose", "v", false, "be verbose")
	modifyCmd.Flags().BoolVarP(&modifyOpts.Quiet, "quiet", "q", false, "reduced output mode (prints only final torrent paths)")
	modifyCmd.Flags().BoolVarP(&modifyOpts.SkipPrefix, "skip-prefix", "", false, "leave out the filename prefix from the output filename")
	modifyCmd.Flags().BoolVarP(&modifyOpts.DryRun, "dry-run", "n", false, "show what would be modified without making changes")

	modifyCmd.SetUsageTemplate(`Usage:
  {{.CommandPath}} [flags] [torrent files...]

Flags:
{{.LocalFlags.FlagUsages | trimTrailingWhitespaces}}
`)
}

// buildTorrentOptions creates a torrent.ModifyOptions struct from command-line flags
func buildTorrentOptions(cmd *cobra.Command, opts modifyOptions) torrent.ModifyOptions {
	torrentOpts := torrent.ModifyOptions{
		ModifySettings: torrent.ModifySettings{
			TrackerURLs:    opts.Trackers,
			NoTracker:      opts.NoTracker,
			RemoveTrackers: opts.RemoveTrackers,
			WebSeeds:       opts.WebSeeds,
			NoWebSeed:      opts.NoWebSeed,
			Name:           opts.Name,
			NoPrivate:      opts.NoPrivate,
			NoDate:         opts.NoDate,
			NoCreator:      opts.NoCreator,
			NoEntropy:      opts.NoEntropy,
			OutputDir:      opts.OutputDir,
			OutputPattern:  opts.Output,
			SkipPrefix:     opts.SkipPrefix,
		},
		PresetName: opts.PresetName,
		PresetFile: opts.PresetFile,
		Version:    version,
		DryRun:     opts.DryRun,
		Verbose:    opts.Verbose,
		Quiet:      opts.Quiet,
	}

	if cmd.Flags().Changed("private") {
		torrentOpts.IsPrivate = &opts.Private
	}
	if cmd.Flags().Changed("source") {
		torrentOpts.Source = &opts.Source
	}
	if cmd.Flags().Changed("comment") {
		torrentOpts.Comment = &opts.Comment
	}
	if cmd.Flags().Changed("entropy") {
		torrentOpts.Entropy = &opts.Entropy
	}

	return torrentOpts
}

// displayModifyResults handles showing the results of torrent modification and returns the number of files that failed
func displayModifyResults(results []*torrent.Result, opts modifyOptions, display *torrent.Display, startTime time.Time) int {
	failed := 0

	for _, result := range results {
		if result.Error != nil {
			failed++
			if opts.Quiet {
				fmt.Fprintf(os.Stderr, "Failed: %s: %v\n", result.Path, result.Error)
			} else {
				display.ShowError(fmt.Sprintf("Error processing %s: %v", result.Path, result.Error))
			}
			continue
		}

		for _, n := range result.Notices {
			if opts.Quiet {
				fmt.Fprintf(os.Stderr, "Warning: %s: %s\n", result.Path, n.Text)
			} else {
				display.ShowWarning(fmt.Sprintf("%s: %s", result.Path, n.Text))
			}
		}

		if !result.WasModified {
			display.ShowMessage(fmt.Sprintf("Skipping %s (no changes needed)", result.Path))
			continue
		}

		if opts.DryRun {
			display.ShowMessage("Would modify " + result.Path)
			continue
		}

		if opts.Verbose {
			// Load the modified torrent to display its info
			mi, err := torrent.LoadFromFile(result.OutputPath)
			if err == nil {
				info, err := mi.UnmarshalInfo()
				if err == nil {
					display.ShowTorrentInfo(mi, &info)
				}
			}
		}

		if opts.Quiet {
			fmt.Println("Wrote:", result.OutputPath)
		} else {
			display.ShowOutputPathWithTime(result.OutputPath, time.Since(startTime))
		}
	}

	return failed
}

func runModify(cmd *cobra.Command, args []string) error {
	start := time.Now()

	display := torrent.NewDisplay(torrent.NewFormatter(modifyOpts.Verbose))
	display.SetQuiet(modifyOpts.Quiet)
	display.ShowMessage(fmt.Sprintf("Modifying %d torrent files...", len(args)))

	// Build torrent options from command-line flags
	torrentOpts := buildTorrentOptions(cmd, modifyOpts)

	// Process the torrent files
	results, err := torrent.ProcessTorrents(args, torrentOpts)
	if err != nil {
		return fmt.Errorf("could not process torrent files: %w", err)
	}

	// Display the results
	if failed := displayModifyResults(results, modifyOpts, display, start); failed > 0 {
		return fmt.Errorf("%d of %d torrent files failed", failed, len(results))
	}

	return nil
}
