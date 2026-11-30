// Copyright (c) 2025-2026, s0up4200 <s0up4200@pm.me> and the mkbrr contributors.
// SPDX-License-Identifier: GPL-2.0-or-later

package cmd

import (
	"context"
	"fmt"
	"strings"

	"github.com/blang/semver"
	"github.com/creativeprojects/go-selfupdate"
	"github.com/spf13/cobra"
)

var updateCmd = &cobra.Command{
	Use:                   "update",
	Short:                 "Update mkbrr",
	Long:                  `Update mkbrr to latest version.`,
	RunE:                  runUpdate,
	DisableFlagsInUseLine: true,
}

func init() {
	updateCmd.SetUsageTemplate(`Usage:
  {{.CommandPath}}

Flags:
{{.LocalFlags.FlagUsages | trimTrailingWhitespaces}}
`)
}

func runUpdate(cmd *cobra.Command, args []string) error {
	_, err := semver.ParseTolerant(version)
	if err != nil {
		return fmt.Errorf("could not parse version: %w", err)
	}

	updater, err := newCLIUpdater(selfupdate.Config{})
	if err != nil {
		return fmt.Errorf("could not set up updater: %w", err)
	}

	latest, found, err := updater.DetectLatest(cmd.Context(), selfupdate.ParseSlug("autobrr/mkbrr"))
	if err != nil {
		return fmt.Errorf("error occurred while detecting version: %w", err)
	}
	if !found {
		return fmt.Errorf("latest version for %s/%s could not be found from github repository", "autobrr/mkbrr", version)
	}

	if latest.LessOrEqual(version) {
		fmt.Printf("Current binary is the latest version: %s\n", version)
		return nil
	}

	exe, err := selfupdate.ExecutablePath()
	if err != nil {
		return fmt.Errorf("could not locate executable path: %w", err)
	}

	if err := selfupdate.UpdateTo(cmd.Context(), latest.AssetURL, latest.AssetName, exe); err != nil {
		return fmt.Errorf("error occurred while updating binary: %w", err)
	}

	fmt.Printf("Successfully updated to version: %s\n", latest.Version())
	return nil
}

func newCLIUpdater(cfg selfupdate.Config) (*selfupdate.Updater, error) {
	if cfg.Source == nil {
		source, err := selfupdate.NewGitHubSource(selfupdate.GitHubConfig{})
		if err != nil {
			return nil, err
		}
		cfg.Source = source
	}
	cfg.Source = cliReleaseSource{cfg.Source}
	return selfupdate.NewUpdater(cfg)
}

type cliReleaseSource struct {
	selfupdate.Source
}

func (s cliReleaseSource) ListReleases(ctx context.Context, repository selfupdate.Repository) ([]selfupdate.SourceRelease, error) {
	releases, err := s.Source.ListReleases(ctx, repository)
	if err != nil {
		return nil, err
	}
	cliReleases := make([]selfupdate.SourceRelease, len(releases))
	for i, release := range releases {
		cliReleases[i] = cliRelease{release}
	}
	return cliReleases, nil
}

type cliRelease struct {
	selfupdate.SourceRelease
}

func (r cliRelease) GetAssets() []selfupdate.SourceAsset {
	var assets []selfupdate.SourceAsset
	for _, asset := range r.SourceRelease.GetAssets() {
		if strings.HasPrefix(asset.GetName(), "mkbrr_") {
			assets = append(assets, asset)
		}
	}
	return assets
}
