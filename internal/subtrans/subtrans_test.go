package subtrans

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

// el is a Matroska element with an 8-byte size.
func el(id int64, data ...[]byte) []byte {
	var b []byte
	for s := 24; s >= 0; s -= 8 {
		if c := byte(id >> s); c != 0 || len(b) > 0 {
			b = append(b, c)
		}
	}
	d := bytes.Join(data, nil)
	n := uint64(len(d))
	b = append(b, 0x01)
	for s := 48; s >= 0; s -= 8 {
		b = append(b, byte(n>>s))
	}
	return append(b, d...)
}

func num(v int64) []byte { return []byte{byte(v >> 24), byte(v >> 16), byte(v >> 8), byte(v)} }

// film makes a Matroska film: a video track, an SRT track packed with zlib
// and an ASS one, a line each per cluster, with or without an index.
func film(index bool, junk int) []byte { return build(index, junk, 0) }

func build(index bool, junk, shift int) []byte {
	var z bytes.Buffer
	zw := zlib.NewWriter(&z)
	_, _ = zw.Write([]byte("<i>Hello</i> there"))
	_ = zw.Close()
	info := el(idInfo, el(idScale, num(1_000_000)))
	tracks := el(idTracks,
		el(idTrackEntry, el(idTrackNumber, []byte{1}), el(idTrackType, []byte{1}), el(idCodecID, []byte("V_X"))),
		el(idTrackEntry, el(idTrackNumber, []byte{3}), el(idTrackType, []byte{17}), el(idCodecID, []byte("S_TEXT/UTF8")),
			el(idEncodings, el(idEncoding, el(idCompression, el(idCompAlgo, []byte{0}))))),
		el(idTrackEntry, el(idTrackNumber, []byte{4}), el(idTrackType, []byte{17}), el(idCodecID, []byte("S_TEXT/ASS"))),
		el(idTrackEntry, el(idTrackNumber, []byte{5}), el(idTrackType, []byte{17}), el(idCodecID, []byte("S_HDMV/PGS"))))
	head := append(info, tracks...)
	var cues, clusters []byte
	for i := range int64(3) {
		t := 1000 + i*5000
		body := el(idTimecode, num(t))
		body = append(body, el(idSimpleBlock, []byte{0x81, 0, 0, 0x80}, make([]byte, junk))...)
		at := int64(len(head) + len(clusters) + shift)
		add := func(track byte, rel byte, dur int64, text []byte) {
			cues = append(cues, el(idCuePoint, el(idCueTime, num(t+int64(rel))), el(idCueTrackPos, el(idCueTrack, []byte{track}), el(idCueCluster, num(at)), el(idCueRel, num(int64(len(body))))))...)
			body = append(body, el(idBlockGroup, el(idBlock, []byte{0x80 | track, 0, rel, 0}, text), el(idBlockDur, num(dur)))...)
		}
		add(3, 100, 2000, z.Bytes())
		add(4, 50, 1500, []byte("7,0,Default,,0,0,0,,{\\an8}One, two\\NThree"))
		clusters = append(clusters, el(idCluster, body)...)
	}
	seg := append(append([]byte{}, head...), clusters...)
	if index && shift == 0 {
		return build(true, junk, len(el(idCues, cues)))
	}
	if index { // the index before the clusters: the same positions, moved by its size
		c := el(idCues, cues)
		seg = append(append(append([]byte{}, head...), c...), clusters...)
	}
	return append(el(idEBML, []byte{0}), el(idSegment, seg)...)
}

type counting struct {
	*bytes.Reader
	bytes atomic.Int64
}

func (c *counting) ReadAt(p []byte, off int64) (int, error) {
	c.bytes.Add(int64(len(p)))
	return c.Reader.ReadAt(p, off)
}

// With an index only the lines are read, not the film around them.
func TestReadMKVIndexed(t *testing.T) {
	b := film(true, 3_000_000)
	r := &counting{Reader: bytes.NewReader(b)}
	got, err := ReadMKV(context.Background(), r, int64(len(b)), 4, 0, false)
	if err != nil || len(got) != 3 || got[2].Text != "One, two\nThree" || got[2].Start != 11.05 || got[2].End != 12.55 {
		t.Fatalf("%v %+v", err, got)
	}
	if n := r.bytes.Load(); n > 100_000 {
		t.Errorf("read %d bytes of %d", n, len(b))
	}
}

func TestReadMKVWalk(t *testing.T) {
	b := film(false, 100_000)
	for _, c := range []struct {
		number int64
		nth    int
		want   string
		start  float64
		end    float64
	}{{3, 0, "Hello there", 1.1, 3.1}, {0, 2, "One, two\nThree", 1.05, 2.55}} {
		got, err := ReadMKV(context.Background(), bytes.NewReader(b), int64(len(b)), c.number, c.nth, true)
		if err != nil || len(got) != 3 || got[0].Text != c.want || got[0].Start != c.start || got[0].End != c.end {
			t.Errorf("track %d/%d: %v %+v", c.number, c.nth, err, got)
		}
	}
	if _, err := ReadMKV(context.Background(), bytes.NewReader(b), int64(len(b)), 0, 1, false); !errors.Is(err, ErrNoIndex) {
		t.Errorf("no index, no walk: %v", err)
	}
	if _, err := ReadMKV(context.Background(), bytes.NewReader(b), int64(len(b)), 5, 0, true); !errors.Is(err, ErrNotText) {
		t.Errorf("a picture track: %v", err)
	}
	if _, err := ReadMKV(context.Background(), strings.NewReader("not a film, just text"), 21, 0, 1, true); err == nil {
		t.Error("text was read as a film")
	}
}

func TestDamagedMKVDoesNotPanic(t *testing.T) {
	b := film(false, 10)
	for i := range b {
		c := bytes.Clone(b)
		c[i] ^= 0xFF
		_, _ = ReadMKV(context.Background(), bytes.NewReader(c), int64(len(c)), 0, 1, true)
		_, _ = ReadMKV(context.Background(), bytes.NewReader(b[:i]), int64(i), 0, 2, true)
	}
}

func TestParse(t *testing.T) {
	srt := Parse("1\r\n00:00:01,500 --> 00:00:03,000\r\n<i>Hi</i>\r\nthere\r\n\r\n2\n00:01:00.000 --> 00:01:02.000\n{\\an8}A &amp; B\n")
	if len(srt) != 2 || srt[0].Text != "Hi\nthere" || srt[0].Start != 1.5 || srt[1].Text != "A & B" || srt[1].Start != 60 {
		t.Errorf("srt %+v", srt)
	}
	ass := Parse("[Events]\nFormat: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text\nDialogue: 0,0:00:05.00,0:00:06.50,D,,0,0,0,,a, b\\Nc\nDialogue: 0,0:00:01.00,0:00:02.00,D,,0,0,0,,{\\p1}m 0 0{\\p0}\n")
	if len(ass) != 1 || ass[0].Text != "a, b\nc" || ass[0].End != 6.5 {
		t.Errorf("ass %+v", ass)
	}
	out := SRT(srt, map[string]string{"A & B": "甲和乙"}, true)
	if !strings.Contains(out, "00:01:00,000 --> 00:01:02,000\n甲和乙\nA & B\n") || !strings.Contains(out, "Hi\nthere") {
		t.Errorf("written: %s", out)
	}
}

func TestEngines(t *testing.T) {
	miscount := true
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		reply := func(user string) string {
			var in []string
			_ = json.Unmarshal([]byte(user), &in)
			if len(in) == 3 && miscount { // once: a model that merges lines
				miscount = false
				in = in[:2]
			}
			for i := range in {
				in[i] = "译" + in[i]
			}
			o, _ := json.Marshal(in)
			return "<think>[1]</think>```json\n" + string(o) + "\n```"
		}
		var q struct {
			Messages []struct{ Role, Content string }
			Input    string
			Contents []struct{ Parts []struct{ Text string } }
		}
		_ = json.Unmarshal(b, &q)
		j := func(v any) { _ = json.NewEncoder(w).Encode(v) }
		type o = map[string]any
		switch {
		case r.Header.Get("Authorization") == "Bearer bad-key":
			w.WriteHeader(401)
			j(o{"error": o{"message": "wrong key bad-key"}})
		case r.URL.Path == "/ms" && r.URL.Query().Get("to") == "zh-Hans":
			var in []string
			_ = json.Unmarshal(b, &in)
			var out []o
			for _, s := range in {
				out = append(out, o{"translations": []o{{"text": "译" + s}}})
			}
			j(out)
		case r.URL.Path == "/v1/chat/completions" && r.Header.Get("Authorization") == "Bearer k":
			j(o{"choices": []o{{"message": o{"content": reply(q.Messages[1].Content)}}}})
		case r.URL.Path == "/v1/responses":
			j(o{"output": []o{{"type": "reasoning"}, {"content": []o{{"type": "output_text", "text": reply(q.Input)}}}}})
		case r.URL.Path == "/v1/messages" && r.Header.Get("x-api-key") == "k":
			j(o{"content": []o{{"type": "text", "text": reply(q.Messages[0].Content)}}})
		case r.URL.Path == "/v1/models/m:generateContent" && r.Header.Get("x-goog-api-key") == "k":
			j(o{"candidates": []o{{"content": o{"parts": []o{{"text": "hm", "thought": true}, {"text": reply(q.Contents[0].Parts[0].Text)}}}}}})
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	cfg := DefaultConfig()
	cfg.MicrosoftURL = srv.URL + "/ms?to={to}"
	lines := []string{"a & <b>", "c", "d\ne"}
	check := func(e *Engine) {
		t.Helper()
		got, err := e.Translate(context.Background(), lines)
		if err != nil || len(got) != 3 || got[0] != "译a & <b>" || got[2] != "译d\ne" {
			t.Errorf("%s: %v %q", e.ID(), err, got)
		}
	}
	check(&Engine{Config: cfg, Client: srv.Client(), Lang: LanguageOf("zh-CN")})
	for _, p := range Protocols {
		miscount = true
		check(&Engine{Config: cfg, Client: srv.Client(), Lang: LanguageOf("zh-CN"), AI: true, Protocol: p, BaseURL: srv.URL + "/v1/", Model: "m", Key: "k"})
	}
	_, err := (&Engine{Config: cfg, Client: srv.Client(), AI: true, Protocol: "openai", BaseURL: srv.URL + "/v1", Model: "m", Key: "bad-key"}).Translate(context.Background(), lines)
	if err == nil || !Fatal(err) || strings.Contains(err.Error(), "bad-key") || !strings.Contains(err.Error(), "401") {
		t.Errorf("a refused key: %v", err)
	}
}
