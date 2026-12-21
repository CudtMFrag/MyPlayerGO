package scrape

import "testing"

// want is what a parse must find; Kind "" means "don't check", and Skip
// means the name must not be matched automatically.
type want struct {
	Title, AltTitle string
	Year            int
	Season, Episode int
	Kind            string
	Skip            bool
}

func checkGuess(t *testing.T, in string, got Guess, w want) {
	t.Helper()
	if w.Skip {
		if got.Matchable() {
			t.Errorf("%q: should not be matched, got %+v", in, got)
		}
		return
	}
	bad := got.Title != w.Title || got.AltTitle != w.AltTitle || got.Year != w.Year ||
		got.Season != w.Season || got.Episode != w.Episode || (w.Kind != "" && got.Kind != w.Kind)
	if bad || !got.Matchable() {
		t.Errorf("%q\n got  %+v\n want %+v (matchable)", in, got, w)
	}
}

func TestParseName(t *testing.T) {
	cases := []struct {
		in string
		w  want
	}{
		// The user's NAS.
		{"【01 F1狂飙飞车】F1.The.Movie.2025.2160p.iTunes.WEB-DL.DDP.5.1.Atmos.DV.H.265-DreamHD.mkv",
			want{Title: "F1 The Movie", AltTitle: "F1狂飙飞车", Year: 2025, Kind: "movie"}},
		{"【爱乐之城】La.La.Land.2016.V2.Bluray.2160p.TrueHD7.1.HDR.x265.10bit-DreamHD.mkv",
			want{Title: "La La Land", AltTitle: "爱乐之城", Year: 2016, Kind: "movie"}},
		{"【奥本海默】(2023) - Oppenheimer.2023.UHD.BluRay.2160p.DTS-HD.MA.5.1.HEVC.REMUX-FraMeSToR.mkv",
			want{Title: "Oppenheimer", AltTitle: "奥本海默", Year: 2023, Kind: "movie"}},
		{"【小城日常 S01E01】[SweetSub&LoliHouse] CITY THE ANIMATION - 01 [WebRip 1080p HEVC-10bit AAC ASSx2].mkv",
			want{Title: "CITY THE ANIMATION", AltTitle: "小城日常", Season: 1, Episode: 1, Kind: "tv"}},
		{"【03 更衣人偶S02E01】[Nekomoe kissaten&LoliHouse] Sono Bisque Doll wa Koi wo Suru - 13 [WebRip 1080p HEVC-10bit AAC ASSx2].mkv",
			want{Title: "Sono Bisque Doll wa Koi wo Suru", AltTitle: "更衣人偶", Season: 2, Episode: 1, Kind: "tv"}},
		{"【电锯人蕾赛篇】Chainsaw.Man.The.Movie.Reze.Arc.2025.2160p.WEB-DL.CLEAN.Japanese+English.DUAL.DDP5.1.DV.HDR10.x265.CHS.MULTISUB-PiPiXia.mkv",
			want{Title: "Chainsaw Man The Movie Reze Arc", AltTitle: "电锯人蕾赛篇", Year: 2025, Kind: "movie"}},
		{"Gravity.2013.BluRay.1080p.x265.2Audio-MiniHD.mkv", want{Title: "Gravity", Year: 2013, Kind: "movie"}},
		{"火星救援.2015.EXTENDED.UHD.BluRay.REMUX.2160p.HEVC.Atmos.TrueHD7.1.2Audio-DreamHD.mkv",
			want{Title: "火星救援", Year: 2015, Kind: "movie"}},

		// Scene and P2P releases.
		{`\\nas\movies\Blade.Runner.2049.2017.1080p.BluRay.x264.mkv`, want{Title: "Blade Runner 2049", Year: 2017, Kind: "movie"}},
		{"Blade.Runner.2049.1080p.mkv", want{Title: "Blade Runner 2049", Kind: "movie"}},
		{"1917.2019.2160p.mkv", want{Title: "1917", Year: 2019, Kind: "movie"}},
		{"2012.2009.1080p.BluRay.mkv", want{Title: "2012", Year: 2009, Kind: "movie"}},
		{"The.Matrix.1999.REMASTERED.1080p.BluRay.x264-GROUP.mkv", want{Title: "The Matrix", Year: 1999, Kind: "movie"}},
		{"Movie.Title.Extended.Cut.1080p.mkv", want{Title: "Movie Title", Kind: "movie"}},
		{"Dune.Part.Two.2024.2160p.WEB-DL.DDP5.1.Atmos.DV.HDR.H.265-FLUX.mkv", want{Title: "Dune Part Two", Year: 2024, Kind: "movie"}},
		{"Up (2009) [1080p].mkv", want{Title: "Up", Year: 2009, Kind: "movie"}},
		{"Inception.mkv", want{Title: "Inception", Kind: "movie"}},

		// Western TV.
		{"The.Last.of.Us.S01E03.1080p.WEB.mkv", want{Title: "The Last of Us", Season: 1, Episode: 3, Kind: "tv"}},
		{"Breaking Bad S05E14 Ozymandias 1080p.mkv", want{Title: "Breaking Bad", Season: 5, Episode: 14, Kind: "tv"}},
		{"Show.Name.S02.1080p.WEB-DL.mkv", want{Title: "Show Name", Season: 2, Kind: "tv"}},
		{"Show.1x04.720p.HDTV.mkv", want{Title: "Show", Season: 1, Episode: 4, Kind: "tv"}},
		{"Severance.S02E01E02.2160p.ATVP.WEB-DL.mkv", want{Title: "Severance", Season: 2, Episode: 1, Kind: "tv"}},
		{"Doctor.Who.2005.S01E01.mkv", want{Title: "Doctor Who", Year: 2005, Season: 1, Episode: 1, Kind: "tv"}},
		{"The Office Season 2 Episode 3.mkv", want{Title: "The Office", Season: 2, Episode: 3, Kind: "tv"}},
		{"Friends EP05.mkv", want{Title: "Friends", Season: 1, Episode: 5, Kind: "tv"}},

		// Anime fansubs.
		{"[Lilith-Raws][Some Show][05][1080p][CHT].mp4", want{Title: "Some Show", Season: 1, Episode: 5, Kind: "tv"}},
		{"[SubsPlease] Frieren - 12 (1080p) [ABCD1234].mkv", want{Title: "Frieren", Season: 1, Episode: 12, Kind: "tv"}},
		{"[Nekomoe kissaten] Shingeki no Kyojin - 01 [1080p].mkv", want{Title: "Shingeki no Kyojin", Season: 1, Episode: 1, Kind: "tv"}},
		{"[Group] Shingeki no Kyojin S2 - 05 [1080p].mkv", want{Title: "Shingeki no Kyojin", Season: 2, Episode: 5, Kind: "tv"}},
		{"[ANi] 葬送的芙莉莲 - 08 [1080P][Baha][WEB-DL][AAC AVC][CHT].mp4", want{Title: "葬送的芙莉莲", Season: 1, Episode: 8, Kind: "tv"}},
		{"[喵萌奶茶屋&LoliHouse] 药屋少女的呢喃 ／ Kusuriya no Hitorigoto - 03 [WebRip 1080p HEVC-10bit AAC][简繁日内封字幕].mkv",
			want{Title: "Kusuriya no Hitorigoto", AltTitle: "药屋少女的呢喃", Season: 1, Episode: 3, Kind: "tv"}},
		{"[Group] Some Anime [03][1080p].mkv", want{Title: "Some Anime", Season: 1, Episode: 3, Kind: "tv"}},
		{"[Group] Kimi no Na wa. The Movie [BDRip 1080p].mkv", want{Title: "Kimi no Na wa The Movie", Kind: "movie"}},
		{"剧场版 名侦探柯南 黑铁的鱼影 2023.mkv", want{Title: "剧场版 名侦探柯南 黑铁的鱼影", Year: 2023, Kind: "movie"}},

		// Chinese releases.
		{"火星救援.The.Martian.2015.1080p.mkv", want{Title: "The Martian", AltTitle: "火星救援", Year: 2015, Kind: "movie"}},
		{"某剧.第05集.mp4", want{Title: "某剧", Season: 1, Episode: 5, Kind: "tv"}},
		{"某剧 第二季 第3集.mkv", want{Title: "某剧", Season: 2, Episode: 3, Kind: "tv"}},
		{"庆余年第二季第12集.mp4", want{Title: "庆余年", Season: 2, Episode: 12, Kind: "tv"}},
		{"繁花 12集 4K.mp4", want{Title: "繁花", Season: 1, Episode: 12, Kind: "tv"}},
		{"【某电影 裁剪】Some.Film.2020.mkv", want{Title: "Some Film", AltTitle: "某电影", Year: 2020, Kind: "movie"}},
		{"流浪地球2（2023）.mkv", want{Title: "流浪地球2", Year: 2023, Kind: "movie"}},
		{"流浪地球2.The.Wandering.Earth.II.2023.2160p.WEB-DL.H265.DDP5.1.mkv",
			want{Title: "The Wandering Earth II", AltTitle: "流浪地球2", Year: 2023, Kind: "movie"}},
		{"让子弹飞.Let.the.Bullets.Fly.2010.BluRay.1080p.x265.10bit.国语中字.mkv",
			want{Title: "Let the Bullets Fly", AltTitle: "让子弹飞", Year: 2010, Kind: "movie"}},
		{"甄嬛传 01.mp4", want{Title: "甄嬛传", Season: 1, Episode: 1, Kind: "tv"}},

		// Not films: recordings, test clips, hash names, games.
		{"【影之刃零4K120 2】实机演示.mp4", want{Skip: true}},
		{"【影之刃零4K120 2】.mp4", want{Skip: true}},
		{"样张6 动效测试 网格 60fps.mp4", want{Skip: true}},
		{"28dbc179672f0e0a9d4c1e7b3a.mp4", want{Skip: true}},
		{"28dbc179672f0e0a9d.mp4", want{Skip: true}},
		{"Apex Legends 录像 2025.03.02.mp4", want{Skip: true}},
		{"Apex Legends 2025.03.02 - 22.11.05.01.mp4", want{Skip: true}},
		{"瓦.mp4", want{Skip: true}},
		{"瓦 2025-01-03 22-11-05.mp4", want{Skip: true}},
		{"三角洲 2025-01-03 22-11-05.mp4", want{Skip: true}},
		{"三角洲行动 高光时刻.mp4", want{Skip: true}},
		{"三角洲行动.mp4", want{Skip: true}},
		{"VID_20240512_183022.mp4", want{Skip: true}},
		{"20240512_183022.mp4", want{Skip: true}},
		{"Movie.Title.2019-sample.mkv", want{Skip: true}},
		{"Inception-trailer.mkv", want{Skip: true}},
		{"01.mkv", want{Skip: true}},
	}
	for _, c := range cases {
		checkGuess(t, c.in, ParseName(c.in), c.w)
	}
}

func TestParsePath(t *testing.T) {
	cases := []struct {
		in string
		w  want
	}{
		{`D:\TV\Breaking Bad\Season 2\E05.mkv`, want{Title: "Breaking Bad", Season: 2, Episode: 5, Kind: "tv"}},
		{`D:\TV\Breaking Bad (2008)\Season 02\05.mkv`, want{Title: "Breaking Bad", Year: 2008, Season: 2, Episode: 5, Kind: "tv"}},
		{"smb://nas/video/剧集/庆余年/第二季/第05集.mp4", want{Title: "庆余年", Season: 2, Episode: 5, Kind: "tv"}},
		{"smb://nas/video/动漫/葬送的芙莉莲/[ANi] 葬送的芙莉莲 - 08 [1080P].mp4", want{Title: "葬送的芙莉莲", Season: 1, Episode: 8, Kind: "tv"}},
		{"smb://nas/video/Show Name/Season 3/Show.Name.S03E07.1080p.mkv", want{Title: "Show Name", Season: 3, Episode: 7, Kind: "tv"}},
		{"smb://nas/video/Show Name/Season 3/S03E07 - The Title.mkv", want{Title: "Show Name", Season: 3, Episode: 7, Kind: "tv"}},
		{`D:\Movies\Inception (2010)\Inception.mkv`, want{Title: "Inception", Year: 2010, Kind: "movie"}},
		{`D:\Movies\火星救援 (2015)\The.Martian.1080p.mkv`, want{Title: "The Martian", AltTitle: "火星救援", Year: 2015, Kind: "movie"}},
		{`D:\Movies\Inception (2010)\movie.mkv`, want{Title: "Inception", Year: 2010, Kind: "movie"}},
		{"https://dav.example.com/dav/Movies/Up%20(2009)/Up.mkv", want{Title: "Up", Year: 2009, Kind: "movie"}},
		// An episode in a folder named in the other script: the folder is
		// the show's other name.
		{"/local/Media/3 Anime/安达与岛村/[Airota&Nekomoe kissaten&LoliHouse] Adachi to Shimamura - 01 [BDRip 1080p HEVC-10bit FLAC].mkv", want{Title: "Adachi to Shimamura", AltTitle: "安达与岛村", Season: 1, Episode: 1, Kind: "tv"}},
		{"smb://nas/Anime/Frieren/[ANi] 葬送的芙莉莲 - 08 [1080P].mp4", want{Title: "葬送的芙莉莲", AltTitle: "Frieren", Season: 1, Episode: 8, Kind: "tv"}},
		// Not from a folder in the same script, nor for a film.
		{"/local/Media/3 Anime/[Group] Adachi to Shimamura - 01.mkv", want{Title: "Adachi to Shimamura", Season: 1, Episode: 1, Kind: "tv"}},
		{`D:\Movies\Inception (2010)`, want{Title: "Inception", Year: 2010, Kind: "movie"}}, // a disc folder
		// The folder doesn't rescue a recording.
		{`D:\Videos\Apex Legends\Apex Legends 2025.03.02 - 22.11.05.01.mp4`, want{Skip: true}},
		{`D:\录像\瓦.mp4`, want{Skip: true}},
		{`D:\Downloads\28dbc179672f0e0a9d4c1e7b3a.mp4`, want{Skip: true}},
	}
	for _, c := range cases {
		checkGuess(t, c.in, ParsePath(c.in), c.w)
	}
}

func TestSplitPath(t *testing.T) {
	f, d := splitPath("smb://host/share/a%20b/c/file.mkv")
	if f != "file.mkv" || len(d) != 3 || d[0] != "c" || d[1] != "a%20b" && d[1] != "a b" || d[2] != "share" {
		t.Errorf("smb: %q %q", f, d)
	}
	f, d = splitPath(`\\nas\movies\x.mkv`)
	if f != "x.mkv" || len(d) != 1 || d[0] != "movies" {
		t.Errorf("unc: %q %q", f, d)
	}
	f, d = splitPath(`D:\x.mkv`)
	if f != "x.mkv" || len(d) != 0 {
		t.Errorf("drive: %q %q", f, d)
	}
}

func TestCNNum(t *testing.T) {
	for in, want := range map[string]int{"12": 12, "十": 10, "十二": 12, "二十": 20, "二十三": 23, "一百零": 0, "两": 2} {
		if got := cnNum(in); got != want {
			t.Errorf("cnNum(%q) = %d, want %d", in, got, want)
		}
	}
}

func TestSimilarity(t *testing.T) {
	sim := func(a, b string) float64 { return similarity(simNorm(a), simNorm(b)) }
	if s := sim("Ｌａ Ｌａ Ｌａｎｄ", "La La Land"); s != 1 {
		t.Errorf("full-width fold: %v", s)
	}
	if s := sim("F1狂飙飞车", "F1：狂飙飞车"); s != 1 {
		t.Errorf("punctuation: %v", s)
	}
	if s := sim("更衣人偶", "更衣人偶坠入爱河"); s < 0.75 {
		t.Errorf("CJK prefix: %v", s)
	}
	if s := sim("Alien", "Alien: Romulus"); s >= minTitleSim {
		t.Errorf("short Latin containment too generous: %v", s)
	}
	if s := sim("Gravity", "Gravity Falls"); s >= minTitleSim {
		t.Errorf("Gravity vs Gravity Falls: %v", s)
	}
	if s := sim("Chainsaw Man The Movie Reze Arc", "Chainsaw Man – The Movie: Reze Arc"); s != 1 {
		t.Errorf("film markers: %v", s)
	}
	if s := sim("电锯人蕾赛篇", "剧场版 电锯人 雷赛篇"); s < minTitleSim {
		t.Errorf("剧场版 stripped: %v", s)
	}
}
