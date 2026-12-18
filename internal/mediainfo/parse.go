package mediainfo

import (
	"encoding/json"
	"errors"
	"strconv"
	"strings"
)

// Track is one MediaInfo stream ("General", "Video", "Audio", "Text",
// "Menu", "Other", "Image") with its raw fields and its "extra" fields.
type Track struct {
	Type  string
	F     map[string]string
	Extra map[string]string
}

// File is a parsed MediaInfo JSON report.
type File struct {
	Library string // "26.10"
	Tracks  []Track
}

// Parse reads MediaInfo's --Output=JSON (with or without --Full).
func Parse(data []byte) (*File, error) {
	var doc struct {
		CreatingLibrary struct {
			Version string `json:"version"`
		} `json:"creatingLibrary"`
		Media *struct {
			Track []map[string]json.RawMessage `json:"track"`
		} `json:"media"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, errors.New("mediainfo: unreadable report")
	}
	f := &File{Library: doc.CreatingLibrary.Version}
	if doc.Media == nil {
		return f, nil
	}
	for _, raw := range doc.Media.Track {
		t := Track{F: map[string]string{}, Extra: map[string]string{}}
		for k, v := range raw {
			if k == "extra" {
				var ex map[string]json.RawMessage
				if json.Unmarshal(v, &ex) == nil {
					for ek, ev := range ex {
						if s, ok := rawText(ev); ok {
							t.Extra[ek] = s
						}
					}
				}
				continue
			}
			if s, ok := rawText(v); ok {
				t.F[k] = s
			}
		}
		t.Type = t.F["@type"]
		f.Tracks = append(f.Tracks, t)
	}
	return f, nil
}

func rawText(v json.RawMessage) (string, bool) {
	var s string
	if json.Unmarshal(v, &s) == nil {
		return strings.TrimSpace(s), true
	}
	var n json.Number
	if json.Unmarshal(v, &n) == nil {
		return n.String(), true
	}
	return "", false
}

// HasStreams says whether MediaInfo found any video or audio stream.
func (f *File) HasStreams() bool {
	for _, t := range f.Tracks {
		if t.Type == "Video" || t.Type == "Audio" {
			return true
		}
	}
	return false
}

// General is the file's General track (an empty one if missing).
func (f *File) General() Track {
	for _, t := range f.Tracks {
		if t.Type == "General" {
			return t
		}
	}
	return Track{Type: "General", F: map[string]string{}, Extra: map[string]string{}}
}

// Of returns the tracks of one type, in order.
func (f *File) Of(kind string) []Track {
	var out []Track
	for _, t := range f.Tracks {
		if t.Type == kind {
			out = append(out, t)
		}
	}
	return out
}

// S is a field's text ("" when absent).
func (t Track) S(key string) string {
	if t.F == nil {
		return ""
	}
	return t.F[key]
}

// N is a field's first numeric value (0 when absent).
func (t Track) N(key string) float64 {
	return num(t.S(key))
}

func num(s string) float64 {
	if i := strings.IndexByte(s, '/'); i >= 0 {
		s = s[:i]
	}
	v, _ := strconv.ParseFloat(strings.TrimSpace(s), 64)
	return v
}

// splitMulti splits a field whose sub-parts MediaInfo joins with " / "
// ("Dolby Vision / SMPTE ST 2086", "1.0 / " - the trailing space trimmed).
func splitMulti(s string) []string {
	if s == "" {
		return nil
	}
	parts := strings.Split(s, "/")
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	return parts
}
