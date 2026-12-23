// Command extpack builds the extension catalogue: one zip per package and
// extensions.json, the assets of the "extensions" release
// (scripts/build-extensions.ps1 runs it; see scripts/README.md).
//
//	go run ./build/tools/extpack -out dist/extensions -bdj <runtime folder> -nvidia <folder> -cloud <folder> [-anime4k <folder>|download] [-only ext-bdj-menu] [-v ext-bdj-menu=1.5.2] [-min-app 0.0.1]
//
// A zip holds what goes into <data>\extensions\<dir>: the BD-J runtime
// folder as it is (libbluray's jars and jre\); 画面增强's Anime4K shaders
// with LICENSE.txt; HDR 分析's shader, generated from internal/shaders,
// with its ABI stamp; the folders scripts/build-nvidia-interp.ps1 and
// scripts/build-cloud-drives.ps1 (one for each platform) made.
// Packages left out with -only keep their entry from the manifest already
// in -out (as does the ext-anime4k entry builds up to 0.0.2 download).
package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/extcat"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/mpv"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/shaders"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/subsync"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/subtrans"
)

type multi []string

func (m *multi) String() string     { return strings.Join(*m, ",") }
func (m *multi) Set(v string) error { *m = append(*m, v); return nil }

func main() {
	out := flag.String("out", filepath.Join("dist", "extensions"), "output folder")
	bdj := flag.String("bdj", "", "the BD-J runtime folder (libbluray-j2se-*.jar and jre\\)")
	nvidia := flag.String("nvidia", "", "NVIDIA AI 插帧's folder (scripts/build-nvidia-interp.ps1)")
	cloud := flag.String("cloud", "", "网盘's folder, with one for each platform in it (scripts/build-cloud-drives.ps1)")
	lapse := flag.String("lapse", "", "LAPSE release folder, with one subfolder for each platform")
	a4k := flag.String("anime4k", "download", "a folder with Anime4K's shaders, or \"download\" (the official release, checked)")
	only := flag.String("only", "", "comma-separated package ids to build (default: all)")
	minApp := flag.String("min-app", "", "oldest app version the built packages need")
	platform := flag.String("platform", "", "target platform (<os>-<arch>) for platform-specific packages (e.g. darwin-arm64; empty keeps legacy Windows entry)")
	var versions multi
	flag.Var(&versions, "v", "id=version, to publish a package version other than the app's (repeatable)")
	flag.Parse()

	if err := run(*out, *bdj, *nvidia, *cloud, *lapse, *a4k, *only, *minApp, strings.TrimSpace(*platform), versions); err != nil {
		fmt.Fprintln(os.Stderr, "extpack:", err)
		os.Exit(1)
	}
}

func run(out, bdj, nvidia, cloud, lapse, a4k, only, minApp, platform string, versions []string) error {
	ver := map[string]string{}
	for _, v := range versions {
		id, n, ok := strings.Cut(v, "=")
		if !ok || n == "" {
			return fmt.Errorf("-v %q: want id=version", v)
		}
		if _, ok := extcat.PackageByID(id); !ok {
			return fmt.Errorf("-v %q: unknown package", v)
		}
		ver[id] = n
	}
	want := map[string]bool{}
	for _, id := range strings.Split(only, ",") {
		if id = strings.TrimSpace(id); id != "" {
			if _, ok := extcat.PackageByID(id); !ok {
				return fmt.Errorf("-only: unknown package %q", id)
			}
			want[id] = true
		}
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		return err
	}
	man := extcat.Manifest{Schema: extcat.Schema}
	if raw, err := os.ReadFile(filepath.Join(out, extcat.ManifestName)); err == nil {
		_ = json.Unmarshal(raw, &man)
	}
	man.Schema = extcat.Schema

	for _, p := range extcat.Packages {
		if len(want) > 0 && !want[p.ID] {
			continue
		}
		v := p.Version
		if ver[p.ID] != "" {
			v = ver[p.ID]
		}
		plat := ""
		if p.PlatformSpecific {
			plat = platform
			if plat == "" && extcat.CurrentPlatform() != extcat.DefaultWindowsPlatform {
				plat = extcat.CurrentPlatform()
			}
		}
		if p.ID == "ext-nvidia-interp" && plat != "" && plat != extcat.DefaultWindowsPlatform {
			continue // Windows only
		}
		if p.ID == subsync.ID && lapse == "" && !want[p.ID] {
			continue
		}
		files, err := sources(p, bdj, nvidia, cloud, lapse, a4k, plat)
		if err != nil {
			return fmt.Errorf("%s: %w", p.ID, err)
		}
		name := extcat.ZipNameFor(p.ID, v, plat)
		dst := filepath.Join(out, name)
		size, sum, err := writeZip(dst, files)
		if err != nil {
			return fmt.Errorf("%s: %w", p.ID, err)
		}
		e := extcat.Entry{ID: p.ID, Version: v, Category: p.Category, Platform: plat, Size: size, SHA256: sum, URL: name, MinApp: minApp}
		if p.ID == "ext-hdr-falsecolor" {
			e.ABI = shaders.HDRAnalysisABI
		}
		man.Extensions = slices.DeleteFunc(man.Extensions, func(x extcat.Entry) bool { return x.ID == p.ID && x.Platform == plat })
		man.Extensions = append(man.Extensions, e)
		fmt.Printf("%-14s %-14s %-8s %8.1f MB  %s\n", p.ID, plat, v, float64(size)/(1<<20), name)
	}
	slices.SortFunc(man.Extensions, func(a, b extcat.Entry) int {
		if c := strings.Compare(a.ID, b.ID); c != 0 {
			return c
		}
		if ra, rb := extcat.PlatformRank(a.Platform), extcat.PlatformRank(b.Platform); ra != rb {
			return ra - rb
		}
		return strings.Compare(a.Platform, b.Platform)
	})
	man.Generated = time.Now().UTC().Format(time.RFC3339)
	raw, err := json.MarshalIndent(man, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(out, extcat.ManifestName), append(raw, '\n'), 0o644); err != nil {
		return err
	}
	fmt.Println("manifest:", filepath.Join(out, extcat.ManifestName))
	return nil
}

// file is one zip entry: its name in the zip and its content (a path on
// disk, or bytes).
type file struct {
	name string
	path string
	data []byte
}

func sources(p extcat.Package, bdj, nvidia, cloud, lapse, a4k, platform string) ([]file, error) {
	switch p.ID {
	case subsync.ID:
		if platform == "" {
			platform = extcat.DefaultWindowsPlatform
		}
		dir := filepath.Join(lapse, platform)
		if lapse == "" || !subsync.Valid(dir, platform) {
			return nil, errors.New("-lapse: supply the unpacked LAPSE release for " + platform)
		}
		return walk(dir)
	case "ext-bdj-menu":
		if bdj == "" {
			return nil, errors.New("-bdj is required")
		}
		if !mpv.BDJValidForPlatform(bdj, platform) {
			return nil, fmt.Errorf("%s is not a valid BD-J runtime for platform %q", bdj, platform)
		}
		return walk(bdj)
	case "ext-enhance":
		if a4k != "download" {
			if !mpv.Anime4KValid(a4k) {
				return nil, fmt.Errorf("%s lacks Anime4K's shaders", a4k)
			}
			var list []file
			for _, n := range mpv.Anime4KFiles() {
				list = append(list, file{name: n, path: filepath.Join(a4k, n)})
			}
			return append(list, file{name: "LICENSE.txt", data: []byte(mpv.Anime4KLicense)}), nil
		}
		return anime4kUpstream()
	case "ext-hdr-falsecolor":
		stamp, err := json.MarshalIndent(mpv.HDRAnalysisStamp{ABI: shaders.HDRAnalysisABI}, "", "  ")
		if err != nil {
			return nil, err
		}
		return []file{
			{name: shaders.HDRAnalysisFile, data: []byte(shaders.HDRAnalysisGLSL())},
			{name: shaders.HDRAnalysisStamp, data: append(stamp, '\n')},
			{name: "LICENSE.txt", data: []byte(hdrAnalysisLicense)},
		}, nil
	}
	if p.ID == "ext-nvidia-interp" {
		if !mpv.NvidiaInterpValid(nvidia) {
			return nil, errors.New("-nvidia: run scripts/build-nvidia-interp.ps1 first")
		}
		return walk(nvidia)
	}
	if p.ID == "ext-cloud-drives" {
		if platform == "" {
			platform = extcat.DefaultWindowsPlatform
		}
		dir := filepath.Join(cloud, platform)
		if _, err := os.Stat(filepath.Join(dir, "NOTICE.txt")); cloud == "" || err != nil {
			return nil, errors.New("-cloud: run scripts/build-cloud-drives.ps1 first")
		}
		return walk(dir)
	}
	if p.ID == "ext-subtitle-translate" {
		raw, err := json.MarshalIndent(subtrans.DefaultConfig(), "", "  ")
		if err != nil {
			return nil, err
		}
		return []file{{name: subtrans.ConfigFile, data: append(raw, '\n')}}, nil
	}
	return nil, errors.New("no source for this package")
}

// hdrAnalysisLicense goes beside HDR 分析's shader (part of MyPlayerGO).
const hdrAnalysisLicense = `HDR analysis shader for MyPlayerGO
https://github.com/WhiteBr1ck/MyPlayerGO

Copyright (C) 2026 WhiteBr1ck

This program is free software: you can redistribute it and/or modify it
under the terms of the GNU General Public License as published by the Free
Software Foundation, either version 3 of the License, or (at your option)
any later version. See LICENSE in the MyPlayerGO repository for the full
text.
`

// walk lists a folder's files (the marker of an installed copy left out).
// Symlinks to regular files are dereferenced so every archive entry is a
// regular file that extractAll accepts on all platforms.
func walk(root string) ([]file, error) {
	var out []file
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		fi, err := os.Stat(p)
		if err != nil || fi.IsDir() || !fi.Mode().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if rel == extcat.MarkerName {
			return nil
		}
		out = append(out, file{name: rel, path: p})
		return nil
	})
	slices.SortFunc(out, func(a, b file) int { return strings.Compare(a.name, b.name) })
	return out, err
}

// anime4kUpstream downloads Anime4K's release and takes the shaders the app
// uses out of it.
func anime4kUpstream() ([]file, error) {
	resp, err := http.Get(mpv.Anime4KUpstreamURL)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: HTTP %d", mpv.Anime4KUpstreamURL, resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(raw)
	if hex.EncodeToString(sum[:]) != mpv.Anime4KUpstreamSHA256 {
		return nil, errors.New("Anime4K release checksum mismatch")
	}
	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return nil, err
	}
	need := mpv.Anime4KFiles()
	got := map[string][]byte{}
	for _, f := range zr.File {
		n := path.Base(f.Name)
		if !slices.Contains(need, n) || got[n] != nil {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return nil, err
		}
		b, err := io.ReadAll(io.LimitReader(rc, 8<<20))
		rc.Close()
		if err != nil {
			return nil, err
		}
		got[n] = b
	}
	var out []file
	for _, n := range need {
		if got[n] == nil {
			return nil, fmt.Errorf("Anime4K release lacks %s", n)
		}
		out = append(out, file{name: n, data: got[n]})
	}
	return append(out, file{name: "LICENSE.txt", data: []byte(mpv.Anime4KLicense)}), nil
}

// writeZip writes files to dst (via a temporary file) and returns its size
// and SHA-256.
func writeZip(dst string, files []file) (int64, string, error) {
	tmp := dst + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return 0, "", err
	}
	defer os.Remove(tmp)
	zw := zip.NewWriter(f)
	for _, x := range files {
		h := &zip.FileHeader{Name: x.name, Method: zip.Deflate}
		h.Modified = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
		if x.data == nil {
			if fi, err := os.Stat(x.path); err == nil {
				if fi.Mode()&0o111 != 0 {
					h.SetMode(0o755)
				} else {
					h.SetMode(0o644)
				}
			}
		} else {
			h.SetMode(0o644)
		}
		w, err := zw.CreateHeader(h)
		if err != nil {
			f.Close()
			return 0, "", err
		}
		if x.data != nil {
			_, err = w.Write(x.data)
		} else {
			var r *os.File
			if r, err = os.Open(x.path); err == nil {
				_, err = io.Copy(w, r)
				r.Close()
			}
		}
		if err != nil {
			f.Close()
			return 0, "", err
		}
	}
	if err := zw.Close(); err != nil {
		f.Close()
		return 0, "", err
	}
	if err := f.Close(); err != nil {
		return 0, "", err
	}
	if err := os.Rename(tmp, dst); err != nil {
		return 0, "", err
	}
	r, err := os.Open(dst)
	if err != nil {
		return 0, "", err
	}
	defer r.Close()
	h := sha256.New()
	n, err := io.Copy(h, r)
	if err != nil {
		return 0, "", err
	}
	return n, hex.EncodeToString(h.Sum(nil)), nil
}
