package mpv

import (
	"fmt"
	"strings"
)

// SubSource says where the selected subtitle's lines are: a file (File),
// or a track inside the film (Number in the file when known, Nth among the
// film's own subtitles from 1).
type SubSource struct {
	File   string
	Number int64
	Nth    int
	Image  bool
}

// SubtitleSource is the selected subtitle's source; ok is false when none
// is selected. A text file shown as a converted copy names the original.
func (c *Controller) SubtitleSource() (src SubSource, ok bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	nth := 0
	for _, t := range c.snap.Tracks {
		if t.Type != "sub" {
			continue
		}
		if !t.External {
			nth++
		}
		if !t.Selected {
			continue
		}
		if t.External {
			return SubSource{File: c.originalSub(t.ExternalFile), Image: t.Image}, true
		}
		return SubSource{Number: int64(t.SrcID), Nth: nth, Image: t.Image}, true
	}
	return SubSource{}, false
}

// originalSub is the file a converted subtitle was made of (or file).
func (c *Controller) originalSub(file string) string {
	c.convMu.Lock()
	defer c.convMu.Unlock()
	if o, ok := c.converted[file]; ok {
		return o
	}
	return file
}

// SubtitleText reads a subtitle file or address as text, whatever its encoding.
func SubtitleText(src string) (string, error) {
	b, err := readSubSource(src)
	if err != nil {
		return "", err
	}
	return decodeSubText(b), nil
}

// DropSubtitleFile takes the subtitle file at path off the list.
func (c *Controller) DropSubtitleFile(path string) {
	c.mu.Lock()
	tracks := append([]TrackInfo(nil), c.snap.Tracks...)
	c.mu.Unlock()
	for _, t := range tracks {
		if t.Type == "sub" && t.External && strings.EqualFold(c.originalSub(t.ExternalFile), path) {
			_ = c.send("sub-remove", t.ID)
		}
	}
}

// ShowSubtitleFile selects the subtitle file at path, loading it first if
// needed. With update it only reads a changed file again, and only while
// it is the one showing (mpv selects a track it reloads); shown says so.
func (c *Controller) ShowSubtitleFile(path, title string, update bool) (shown bool, err error) {
	c.mu.Lock()
	tracks := append([]TrackInfo(nil), c.snap.Tracks...)
	style := c.subStyle
	c.mu.Unlock()
	for _, t := range tracks {
		if t.Type != "sub" || !t.External || !strings.EqualFold(c.originalSub(t.ExternalFile), path) {
			continue
		}
		if update && !t.Selected {
			return false, nil
		}
		if t.ExternalFile != path { // shown as a copy in the user's style
			if err := writeConverted(path, t.ExternalFile, style); err != nil {
				return false, err
			}
		}
		return true, c.send("sub-reload", t.ID)
	}
	if update {
		return false, fmt.Errorf("subtitle not loaded")
	}
	return true, c.send("sub-add", path, "select", title)
}
