// Copyright (c) 2026, s0up4200 <s0up4200@pm.me> and the mkbrr contributors.
// SPDX-License-Identifier: GPL-2.0-or-later

package torrent

import (
	"context"
	"crypto/sha1"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/autobrr/go-torrent/bencode"
	"github.com/autobrr/go-torrent/metainfo"
)

func BenchmarkUpdateMatchFiles(b *testing.B) {
	const numFiles = 2000

	oldFiles := make([]reuseFile, numFiles)
	newFiles := make([]reuseFile, numFiles)
	var offset int64
	for i := range numFiles {
		name := fmt.Sprintf("vol%02d/ch%04d/page_%04d.png", i/200, i/10, i)
		oldFiles[i] = reuseFile{path: name, length: 4096, offset: offset}
		newFiles[i] = reuseFile{path: name, length: 4096, offset: offset}
		offset += 4096
	}
	renames := map[string]string{
		oldFiles[10].path: "vol00/ch0001/renamed_0010.png",
		oldFiles[20].path: "vol00/ch0002/renamed_0020.png",
	}
	newFiles[10].path = renames[oldFiles[10].path]
	newFiles[20].path = renames[oldFiles[20].path]
	newFiles[numFiles-1].path = "vol99/new_addition.png"

	r := &pieceReuse{
		oldFiles: oldFiles,
		renames:  renames,
	}

	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		mapping, err := r.matchFiles(newFiles)
		if err != nil {
			b.Fatalf("matchFiles failed: %v", err)
		}
		if len(mapping) != numFiles {
			b.Fatalf("unexpected mapping length: %d", len(mapping))
		}
	}
}

func BenchmarkPieceHasherTailReuse(b *testing.B) {
	const (
		totalSize    = 256 << 20
		pieceLen     = 1 << 20
		totalPieces  = totalSize / pieceLen
		reusedPieces = totalPieces - 32
	)

	files := createBenchmarkFiles(b, 1, totalSize, pieceLen)
	reusable := make(map[int][]byte, reusedPieces)
	dummyHash := make([]byte, sha1.Size)
	for i := range reusedPieces {
		reusable[i] = dummyHash
	}

	b.ReportAllocs()
	b.SetBytes((totalPieces - reusedPieces) * pieceLen)
	b.ResetTimer()
	for range b.N {
		hasher := newPieceHasher(files, pieceLen, totalPieces, &mockDisplay{})
		hasher.reusablePieces = reusable
		if err := hasher.hashPieces(0); err != nil {
			b.Fatalf("hashPieces failed: %v", err)
		}
	}
}

func BenchmarkProcessTorrents(b *testing.B) {
	const numTorrents = 40

	dir := b.TempDir()
	inDir := filepath.Join(dir, "in")
	outDir := filepath.Join(dir, "out")
	if err := os.MkdirAll(inDir, 0o755); err != nil {
		b.Fatal(err)
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		b.Fatal(err)
	}

	presetFile := filepath.Join(dir, "presets.yaml")
	presetYAML := `version: 1
presets:
  bench:
    trackers:
      - https://tracker.example/announce
    private: true
    source: BENCH
    comment: updated
`
	if err := os.WriteFile(presetFile, []byte(presetYAML), 0o600); err != nil {
		b.Fatal(err)
	}

	paths := make([]string, numTorrents)
	pieces := make([]byte, sha1.Size*4)
	for i := range numTorrents {
		info := metainfo.Info{
			Name:        fmt.Sprintf("release-%03d", i),
			PieceLength: 1 << 18,
			Length:      4 * (1 << 18),
			Pieces:      pieces,
		}
		infoBytes, err := bencode.Marshal(info)
		if err != nil {
			b.Fatal(err)
		}
		mi := metainfo.MetaInfo{
			Announce:  "https://old.example/announce",
			InfoBytes: infoBytes,
		}
		p := filepath.Join(inDir, fmt.Sprintf("release-%03d.torrent", i))
		f, err := os.Create(p)
		if err != nil {
			b.Fatal(err)
		}
		if err := mi.Write(f); err != nil {
			_ = f.Close()
			b.Fatal(err)
		}
		if err := f.Close(); err != nil {
			b.Fatal(err)
		}
		paths[i] = p
	}

	opts := ModifyOptions{
		ModifySettings: ModifySettings{
			OutputDir: outDir,
		},
		PresetName: "bench",
		PresetFile: presetFile,
		Version:    "bench",
	}

	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		results, err := ProcessTorrents(paths, opts)
		if err != nil {
			b.Fatalf("ProcessTorrents failed: %v", err)
		}
		for _, res := range results {
			if res.Error != nil {
				b.Fatalf("modify failed for %s: %v", res.Path, res.Error)
			}
		}
	}
}

func BenchmarkVerifyMissingRanges(b *testing.B) {
	const (
		pieceLen    = int64(64 << 10)
		numPieces   = 4000
		numMissing  = 2000
		missingStep = 2
	)

	missingRanges := make([][2]int64, 0, numMissing)
	for i := range numMissing {
		start := int64(i*missingStep) * pieceLen
		missingRanges = append(missingRanges, [2]int64{start, start + pieceLen})
	}
	pieces := make([]byte, numPieces*sha1.Size)

	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		display := NewDisplay(NewFormatter(false))
		display.SetQuiet(true)
		v := &pieceVerifier{
			torrentInfo: &metainfo.Info{
				PieceLength: pieceLen,
				Pieces:      pieces,
			},
			display:       display,
			pieceLen:      pieceLen,
			numPieces:     numPieces,
			missingRanges: missingRanges,
		}
		if err := v.verifyPieces(1); err != nil {
			b.Fatalf("verifyPieces failed: %v", err)
		}
		if v.missingPieces.Load() != numMissing {
			b.Fatalf("got %d missing pieces, want %d", v.missingPieces.Load(), numMissing)
		}
	}
}

func BenchmarkPrepareCreateWalk(b *testing.B) {
	root := b.TempDir()
	for d := range 20 {
		sub := filepath.Join(root, fmt.Sprintf("dir_%02d", d))
		if err := os.MkdirAll(sub, 0o755); err != nil {
			b.Fatal(err)
		}
		for f := range 100 {
			ext := ".mkv"
			if f%10 == 0 {
				ext = ".nfo"
			}
			p := filepath.Join(sub, fmt.Sprintf("file_%03d%s", f, ext))
			if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
				b.Fatal(err)
			}
		}
	}

	opts := CreateOptions{
		Path:            root,
		NoCreator:       true,
		NoDate:          true,
		ExcludePatterns: []string{"*.nfo,*.txt,**/extras/**,*.jpg"},
	}

	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		prepared, err := prepareCreateContext(context.Background(), opts, createTorrentOptions{})
		if err != nil {
			b.Fatalf("prepareCreateContext failed: %v", err)
		}
		if len(prepared.files) != 1800 {
			b.Fatalf("got %d files, want 1800", len(prepared.files))
		}
	}
}

func BenchmarkAnalyzeSeasonPack(b *testing.B) {
	files := make([]fileEntry, 500)
	for i := range files {
		files[i] = fileEntry{
			path:   fmt.Sprintf("/media/Show.S01.1080p/Show.S01E%03d.mkv", i+1),
			length: 1 << 20,
		}
	}

	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		info := AnalyzeSeasonPack(files)
		if !info.IsSeasonPack || info.VideoFileCount != 500 {
			b.Fatalf("unexpected season pack info: %+v", info)
		}
	}
}
