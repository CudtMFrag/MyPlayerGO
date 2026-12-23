package service

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/i18n"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/mpv"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/subsync"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/subtrans"
)

type SubSyncState struct {
	Phase string `json:"phase"`
	Error string `json:"error,omitempty"`
}

var SubSyncEvent = mygo.NewEvent[SubSyncState]("myplayergo:sub-sync")

type subSyncJob struct {
	cancel                context.CancelFunc
	path                  string
	source                mpv.SubSource
	subID, audioID, delay int
	output                string
}

type subSyncSession struct {
	sync.Mutex
	job   *subSyncJob
	state SubSyncState
}

func (a *AppAPI) SubSyncGet() SubSyncState {
	a.subSync.Lock()
	defer a.subSync.Unlock()
	return a.subSync.state
}

func (a *AppAPI) emitSubSync(state SubSyncState) {
	for _, w := range a.extWindows() {
		_ = SubSyncEvent.Emit(w, state)
	}
}

func (a *AppAPI) SubSyncStart(extend bool) error {
	if !extOn(a.store.Snapshot().Extensions, subsync.ID) || !a.extInstalled(subsync.ID) {
		return i18n.Error("subsync.ext")
	}
	snap, req := a.mpv.Snapshot(), a.mpv.CurrentRequest()
	info, err := os.Stat(req.Path)
	if err != nil || !info.Mode().IsRegular() || !snap.Running || snap.Loading || snap.Duration <= 0 {
		return i18n.Error("subsync.local")
	}
	src, ok := a.mpv.SubtitleSource()
	if !ok || src.Image || (src.File == "" && src.Nth == 0) {
		return i18n.Error("subsync.subtitle")
	}
	audio, ok := subSyncAudio(snap)
	if !ok {
		return i18n.Error("subsync.audio")
	}
	if extend && src.File != "" && !strings.EqualFold(filepath.Ext(src.File), ".srt") {
		return i18n.Error("subsync.srt")
	}

	a.subSync.Lock()
	if a.subSync.state.Phase == "running" {
		a.subSync.Unlock()
		return nil
	}
	if old := a.subSync.job; old != nil && old.output != "" && src.File == old.output {
		a.subSync.Unlock()
		return i18n.Error("subsync.restoreFirst")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	job := &subSyncJob{cancel: cancel, path: snap.Path, source: src, subID: snap.SubID, audioID: snap.AudioID, delay: snap.SubDelayMs}
	state := SubSyncState{Phase: "running"}
	a.subSync.job, a.subSync.state = job, state
	a.subSync.Unlock()
	a.emitSubSync(state)
	go a.runSubSync(ctx, job, req, audio, extend)
	return nil
}

func subSyncAudio(snap mpv.LiveSnapshot) (int, bool) {
	index := 0
	for _, track := range snap.Tracks {
		if track.Type != "audio" {
			continue
		}
		if track.ID == snap.AudioID {
			return index, !track.External
		}
		if !track.External {
			index++
		}
	}
	return 0, false
}

func (a *AppAPI) runSubSync(ctx context.Context, job *subSyncJob, req mpv.PlayRequest, audio int, extend bool) {
	defer job.cancel()
	output, err := a.writeSyncedSubtitle(ctx, job.source, req, audio, extend)
	state := SubSyncState{Phase: "done"}
	if err != nil {
		switch {
		case errors.Is(err, subsync.ErrUnsure):
			err = i18n.Error("subsync.unsure")
		case errors.Is(err, subsync.ErrTooShort):
			err = i18n.Error("subsync.short")
		case errors.Is(err, context.DeadlineExceeded):
			err = i18n.Error("subsync.timeout")
		}
		state = SubSyncState{Phase: "error", Error: err.Error()}
	} else if output == "" {
		state.Phase = "unchanged"
	}

	a.subSync.Lock()
	active := a.subSync.job == job
	if active {
		if snap := a.mpv.Snapshot(); !snap.Running || snap.Path != job.path || snap.SubID != job.subID || snap.AudioID != job.audioID {
			state = SubSyncState{}
		}
		if state.Phase == "done" {
			if _, err := a.mpv.ShowSubtitleFile(output, i18n.T("subsync.title"), false); err != nil {
				state = SubSyncState{Phase: "error", Error: err.Error()}
			} else {
				job.output = output
				_ = a.MpvSetSubDelay(0)
			}
		}
		a.subSync.state = state
	}
	a.subSync.Unlock()
	if output != "" && job.output == "" {
		_ = os.Remove(output)
		_ = os.Remove(filepath.Dir(output))
	}
	if active {
		a.emitSubSync(state)
	}
}

func (a *AppAPI) writeSyncedSubtitle(ctx context.Context, src mpv.SubSource, req mpv.PlayRequest, audio int, extend bool) (string, error) {
	root := filepath.Join(a.store.DataDir, "subtitle-sync")
	if err := os.MkdirAll(root, 0o755); err != nil {
		return "", err
	}
	dir, err := os.MkdirTemp(root, "sync-")
	if err != nil {
		return "", err
	}
	keep := false
	defer func() {
		if !keep {
			_ = os.RemoveAll(dir)
		}
	}()
	input := src.File
	if input == "" {
		cues, err := a.subTransCues(ctx, req, src)
		if err != nil {
			return "", err
		}
		input = filepath.Join(dir, "source.srt")
		if err := os.WriteFile(input, []byte(subtrans.SRT(cues, nil, false)), 0o600); err != nil {
			return "", err
		}
		defer os.Remove(input)
	} else if info, err := os.Stat(input); err != nil || !info.Mode().IsRegular() {
		return "", i18n.Error("subsync.subtitle")
	}
	ext := strings.ToLower(filepath.Ext(input))
	name := filepath.Base(input)
	if src.File == "" {
		name = filepath.Base(req.Path)
	}
	output := filepath.Join(dir, strings.TrimSuffix(name, filepath.Ext(name))+".synced"+ext)
	result, err := subsync.Align(ctx, subsync.Dir(a.store.DataDir), req.Path, input, output, audio)
	if err != nil {
		return "", err
	}
	if !result.Written {
		if !extend {
			return "", nil
		}
		text, err := mpv.SubtitleText(input)
		if err != nil {
			return "", err
		}
		if err := os.WriteFile(output, []byte(text), 0o644); err != nil {
			return "", err
		}
	}
	if extend {
		if err := subsync.ExtendSRT(output, 1200); err != nil {
			return "", err
		}
	}
	keep = true
	return output, nil
}

func (a *AppAPI) SubSyncCancel() {
	a.subSync.Lock()
	if a.subSync.state.Phase != "running" {
		a.subSync.Unlock()
		return
	}
	a.subSync.job.cancel()
	a.subSync.job, a.subSync.state = nil, SubSyncState{}
	a.subSync.Unlock()
	a.emitSubSync(SubSyncState{})
}

func (a *AppAPI) SubSyncRestore() error {
	a.subSync.Lock()
	defer a.subSync.Unlock()
	job := a.subSync.job
	if job == nil || job.output == "" || a.mpv.Snapshot().Path != job.path {
		return nil
	}
	if err := a.mpv.SetTrack("sub", job.subID); err != nil {
		return err
	}
	a.mpv.DropSubtitleFile(job.output)
	_ = a.MpvSetSubDelay(job.delay)
	a.subSync.job, a.subSync.state = nil, SubSyncState{}
	return nil
}

func (a *AppAPI) subSyncObserve(snap mpv.LiveSnapshot) {
	a.subSync.Lock()
	job := a.subSync.job
	changed := job != nil && (!snap.Running || (snap.Path != "" && snap.Path != job.path) ||
		(a.subSync.state.Phase == "running" && (snap.SubID != job.subID || snap.AudioID != job.audioID)))
	if changed {
		job.cancel()
		a.subSync.job, a.subSync.state = nil, SubSyncState{}
	}
	a.subSync.Unlock()
	if changed {
		a.emitSubSync(SubSyncState{})
	}
}
