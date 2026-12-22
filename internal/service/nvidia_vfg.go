package service

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/i18n"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/mpv"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/winx"
)

// extNvidiaInterp is NVIDIA AI 插帧 (mpv/nvidia_vfg.go). extNvidiaVfx is the
// download of NVIDIA's own libraries for it: no extension of the catalogue,
// it only reports its progress as one.
const (
	extNvidiaInterp = "ext-nvidia-interp"
	extNvidiaVfx    = "nvidia-vfx"
)

// NvidiaInterpStatus is what NVIDIA AI 插帧 still needs.
type NvidiaInterpStatus struct {
	// Supported: an RTX 40 or 50 card with a driver new enough (Driver).
	Supported bool   `json:"supported"`
	Driver    string `json:"driver,omitempty"`
	// Libraries: NVIDIA's libraries are installed.
	Libraries  bool   `json:"libraries"`
	Version    string `json:"version"`
	Size       int64  `json:"size"`
	LicenseURL string `json:"licenseUrl"`
	TermsURL   string `json:"termsUrl"`
}

// nvidiaVfg looks for the card, but only where there is an NVIDIA one:
// asking loads its driver's libraries.
var nvidiaVfg = func() winx.NvidiaVfgHW {
	if slices.ContainsFunc(gpuAdapters(), func(g winx.GPUAdapter) bool { return g.Vendor == "nvidia" }) {
		return winx.NvidiaVfg()
	}
	return winx.NvidiaVfgHW{}
}

// NvidiaInterpStatus answers the extension's page.
func (a *AppAPI) NvidiaInterpStatus() NvidiaInterpStatus {
	hw := nvidiaVfg()
	return NvidiaInterpStatus{
		Supported:  hw.Supported,
		Driver:     hw.Driver,
		Libraries:  mpv.NvidiaVfxReady(a.store.DataDir),
		Version:    mpv.NvidiaVfxVersion,
		Size:       mpv.NvidiaVfxSize,
		LicenseURL: mpv.NvidiaLicenseURL,
		TermsURL:   mpv.NvidiaTermsURL,
	}
}

// nvidiaInterpOn says NVIDIA AI 插帧 can be chosen: the card, the extension
// switched on, and every file.
func (a *AppAPI) nvidiaInterpOn() bool {
	return a.store != nil && extOn(a.store.Snapshot().Extensions, extNvidiaInterp) &&
		nvidiaVfg().Supported && mpv.NvidiaInterpReady(a.store.DataDir)
}

// NvidiaVfxInstall downloads NVIDIA's package from NVIDIA and puts it in
// place. accepted says the user accepted NVIDIA's licence.
func (a *AppAPI) NvidiaVfxInstall(accepted bool) error {
	if !accepted {
		return errors.New(i18n.T("ext.err.nvidiaLicense"))
	}
	if !nvidiaVfg().Supported {
		return errors.New(i18n.T("ext.err.nvidiaGpu"))
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Minute)
	defer cancel()
	extJobs.Lock()
	if _, running := extJobs.m[extNvidiaVfx]; running {
		extJobs.Unlock()
		return errors.New(i18n.T("ext.err.downloading"))
	}
	job := &extJob{done: make(chan struct{}), cancel: cancel, prog: ExtensionProgress{ID: extNvidiaVfx, Phase: "download", Total: mpv.NvidiaVfxSize}}
	extJobs.m[extNvidiaVfx] = job
	extJobs.Unlock()
	report := func(p ExtensionProgress) {
		p.ID = extNvidiaVfx
		extJobs.Lock()
		job.prog = p
		extJobs.Unlock()
		a.emitExtProgress(p)
	}
	job.err = installNvidiaVfx(ctx, extClient(), nvidiaVfxSource, a.store.DataDir, report)
	stopped := errors.Is(ctx.Err(), context.Canceled)
	extJobs.Lock()
	delete(extJobs.m, extNvidiaVfx)
	extJobs.Unlock()
	close(job.done)
	switch {
	case job.err != nil && stopped:
		report(ExtensionProgress{Phase: "done"})
		return nil
	case job.err != nil:
		report(ExtensionProgress{Phase: "error", Error: job.err.Error()})
		return job.err
	}
	report(ExtensionProgress{Phase: "done", Bytes: mpv.NvidiaVfxSize, Total: mpv.NvidiaVfxSize})
	a.extensionsChanged()
	return nil
}

// NvidiaVfxCancel stops that download and waits until its files are gone.
func (a *AppAPI) NvidiaVfxCancel() {
	extJobs.Lock()
	job := extJobs.m[extNvidiaVfx]
	extJobs.Unlock()
	if job != nil {
		job.cancel()
		<-job.done
	}
}

// nvidiaVfxSource is NVIDIA's package (tests swap it).
var nvidiaVfxSource = extSource{
	ID:      extNvidiaVfx,
	URL:     mpv.NvidiaVfxURL,
	SHA256:  mpv.NvidiaVfxSHA256,
	Size:    mpv.NvidiaVfxSize,
	MaxSize: mpv.NvidiaVfxSize,
	Version: mpv.NvidiaVfxVersion,
	Dir:     mpv.NvidiaVfxDir,
}

// checkNvidiaVfx checks the unpacked package (tests swap it).
var checkNvidiaVfx = mpv.CheckNvidiaVfx

// installNvidiaVfx downloads the package, checks its SHA-256, unpacks all of
// it, checks who signed it and only then moves it into place.
func installNvidiaVfx(ctx context.Context, hc *http.Client, src extSource, root string, report func(ExtensionProgress)) error {
	final := src.Dir(root)
	if err := os.MkdirAll(filepath.Dir(final), 0o755); err != nil {
		return err
	}
	stage, err := os.MkdirTemp(filepath.Dir(final), "."+filepath.Base(final)+"-")
	if err != nil {
		return err
	}
	defer discard(stage)

	archive := filepath.Join(stage, "download.zip")
	sum, n, err := download(ctx, hc, src, archive, report)
	if err != nil {
		return err
	}
	report(ExtensionProgress{Phase: "verify", Bytes: n, Total: n})
	if !strings.EqualFold(sum, src.SHA256) {
		return errors.New(i18n.T("ext.err.verify"))
	}
	report(ExtensionProgress{Phase: "extract", Bytes: n, Total: n})
	out := filepath.Join(stage, "files")
	if err := os.Mkdir(out, 0o755); err != nil {
		return err
	}
	if err := extractAll(archive, out); err != nil {
		return err
	}
	if err := checkNvidiaVfx(out); err != nil {
		return errors.New(i18n.T("ext.err.nvidiaSignature", err))
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return swapDir(out, final, filepath.Join(stage, "old"))
}
