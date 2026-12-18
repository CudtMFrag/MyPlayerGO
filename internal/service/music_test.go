package service

import (
	"bytes"
	"context"
	"encoding/binary"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/dhowden/tag"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/mpv"
)

// id3Frame is one ID3v2.3 frame.
func id3Frame(id string, body []byte) []byte {
	var b bytes.Buffer
	b.WriteString(id)
	_ = binary.Write(&b, binary.BigEndian, uint32(len(body)))
	b.Write([]byte{0, 0})
	b.Write(body)
	return b.Bytes()
}

// testMP3 is an ID3v2.3 tag (title, artist, a PNG picture) and a little
// padding standing in for the audio.
func testMP3(pic []byte) []byte {
	var frames bytes.Buffer
	frames.Write(id3Frame("TIT2", append([]byte{3}, "夜航"...)))
	frames.Write(id3Frame("TPE1", append([]byte{3}, "林间四重奏"...)))
	apic := append([]byte{0}, "image/png\x00"...)
	apic = append(apic, 3, 0)
	apic = append(apic, pic...)
	frames.Write(id3Frame("APIC", apic))
	n := frames.Len()
	var b bytes.Buffer
	b.WriteString("ID3")
	b.Write([]byte{3, 0, 0, byte(n >> 21 & 0x7f), byte(n >> 14 & 0x7f), byte(n >> 7 & 0x7f), byte(n & 0x7f)})
	b.Write(frames.Bytes())
	b.Write(make([]byte, 300<<10))
	return b.Bytes()
}

func TestHTTPRangeReaderReadsTags(t *testing.T) {
	pic := append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte{7}, 200<<10)...)
	data := testMP3(pic)
	ranges := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Range") != "" {
			ranges++
		}
		http.ServeContent(w, r, "a.mp3", time.Now(), bytes.NewReader(data))
	}))
	defer srv.Close()
	rs, closeFn, err := openMusicSource(context.Background(), srv.URL+"/stream/smb/x?path=m%2Fa.mp3")
	if err != nil {
		t.Fatal(err)
	}
	defer closeFn()
	m, err := tag.ReadFrom(rs)
	if err != nil {
		t.Fatal(err)
	}
	if m.Title() != "夜航" || m.Artist() != "林间四重奏" {
		t.Errorf("tags %q %q", m.Title(), m.Artist())
	}
	if p := m.Picture(); p == nil || !bytes.Equal(p.Data, pic) {
		t.Error("picture not read whole")
	}
	if ranges == 0 || ranges > 6 {
		t.Errorf("%d range requests", ranges)
	}
}

func TestReadAudioHeader(t *testing.T) {
	// FLAC STREAMINFO: 96 kHz, 2 channels, 24 bit.
	si := make([]byte, 34)
	rate, ch, bps := 96000, 2, 24
	si[10] = byte(rate >> 12)
	si[11] = byte(rate >> 4)
	si[12] = byte(rate<<4) | byte((ch-1)<<1) | byte((bps-1)>>4)
	si[13] = byte((bps-1)&0x0f) << 4
	flac := append([]byte("fLaC\x00\x00\x00\x22"), si...)
	if b, r := readAudioHeader(bytes.NewReader(flac), true, ".flac"); b != 24 || r != 96000 {
		t.Errorf("flac: %d bit %d Hz", b, r)
	}
	// WAV fmt chunk: 48 kHz, 24 bit.
	var w bytes.Buffer
	w.WriteString("RIFF\x00\x00\x00\x00WAVEfmt ")
	_ = binary.Write(&w, binary.LittleEndian, uint32(16))
	_ = binary.Write(&w, binary.LittleEndian, []uint16{1, 2})
	_ = binary.Write(&w, binary.LittleEndian, []uint32{48000, 48000 * 6})
	_ = binary.Write(&w, binary.LittleEndian, []uint16{6, 24})
	if b, r := readAudioHeader(bytes.NewReader(w.Bytes()), true, ".wav"); b != 24 || r != 48000 {
		t.Errorf("wav: %d bit %d Hz", b, r)
	}
}

func TestFindFolderArtLocal(t *testing.T) {
	dir := t.TempDir()
	png := append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 64)...)
	if err := os.WriteFile(filepath.Join(dir, "Folder.PNG"), png, 0o644); err != nil {
		t.Fatal(err)
	}
	data, mime := findFolderArt(context.Background(), filepath.Join(dir, "01.flac"))
	if !bytes.Equal(data, png) || mime != "image/png" {
		t.Errorf("folder art: %d bytes %q", len(data), mime)
	}
}

func TestIsAudioSnapshot(t *testing.T) {
	s := mpv.LiveSnapshot{Running: true, Path: `D:\m\a.flac`}
	if !isAudioSnapshot(s) {
		t.Error("flac by extension")
	}
	s = mpv.LiveSnapshot{Running: true, Path: "http://srv/Audio/1/stream", Tracks: []mpv.TrackInfo{{Type: "audio"}, {Type: "video", Image: true}}}
	if !isAudioSnapshot(s) {
		t.Error("sound and cover art only")
	}
	s.Tracks = append(s.Tracks, mpv.TrackInfo{Type: "video"})
	if isAudioSnapshot(s) {
		t.Error("a moving picture is not music")
	}
	if isAudioSnapshot(mpv.LiveSnapshot{Running: true, Path: `D:\f\a.mkv`, Tracks: []mpv.TrackInfo{{Type: "audio"}}}) {
		t.Error("a video file stays a video file")
	}
	if fileOf("http://127.0.0.1:1/stream/smb/s?path=m%2F03+%E5%A4%9C.flac") != "03 夜.flac" {
		t.Error("fileOf gateway URL")
	}
}
