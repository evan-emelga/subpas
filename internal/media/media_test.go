package media

import (
	"reflect"
	"testing"

	"github.com/evan-emelga/subpas/internal/align"
)

func TestParseProbe(t *testing.T) {
	got, err := parseProbe([]byte(`{"streams":[
	 {"index":0,"codec_name":"mjpeg","codec_type":"video","width":600,"height":900,"disposition":{"attached_pic":1}},
	 {"index":1,"codec_name":"hevc","codec_type":"video","width":3840,"height":2160,"color_transfer":"smpte2084","avg_frame_rate":"24000/1001","disposition":{"default":1}},
	 {"index":2,"codec_name":"truehd","codec_type":"audio","channels":8,"channel_layout":"7.1","disposition":{"default":1},"tags":{"language":"eng"}},
	 {"index":3,"codec_name":"subrip","codec_type":"subtitle","disposition":{"forced":1},"tags":{"language":"eng"}},
	 {"index":4,"codec_name":"hdmv_pgs_subtitle","codec_type":"subtitle","tags":{"language":"eng","title":"Full"}},
	 {"index":5,"codec_name":"ass","codec_type":"subtitle","tags":{"title":"Signs & Songs"}}],
	 "format":{"duration":"7200.5","start_time":"0.021"}}`))
	if err != nil {
		t.Fatal(err)
	}
	if got.Codec != "hevc" || got.Width != 3840 || got.HDR != "HDR10" || got.Duration != 7200.5 || got.Start != 0.021 {
		t.Errorf("%+v", got)
	}
	if got.FPS < 23.97 || got.FPS > 23.98 {
		t.Errorf("fps %v", got.FPS)
	}
	if full := got.FullSubs(); len(full) != 1 || full[0].Index != 4 {
		t.Errorf("full subtitle tracks: %+v", full)
	}
}

func TestDialogueTrack(t *testing.T) {
	cases := map[string]struct {
		tracks []Stream
		want   int
	}{
		"default":             {[]Stream{{Index: 1}, {Index: 2, Default: true}}, 2},
		"skip commentary":     {[]Stream{{Index: 1, Title: "Director Commentary", Default: true}, {Index: 2}}, 2},
		"simpler than TrueHD": {[]Stream{{Index: 1, Codec: "truehd", Language: "eng", Default: true}, {Index: 2, Codec: "ac3", Language: "fre"}, {Index: 3, Codec: "ac3", Language: "eng"}}, 3},
		"only TrueHD":         {[]Stream{{Index: 1, Codec: "truehd", Language: "eng"}}, 1},
	}
	for name, c := range cases {
		if got := dialogueTrack(c.tracks); got.Index != c.want {
			t.Errorf("%s: got track %d, want %d", name, got.Index, c.want)
		}
	}
}

func TestParsePacket(t *testing.T) {
	stream, p, ok := parsePacket("stream_index=3|pts_time=12.500000|duration_time=N/A|size=4210")
	if !ok || stream != 3 || p != (packet{start: 12.5, size: 4210}) {
		t.Errorf("%d %+v %v", stream, p, ok)
	}
	if _, _, ok := parsePacket("stream_index=3|pts_time=N/A|size=1"); ok {
		t.Error("a packet without a time must be ignored")
	}
}

func TestToSpans(t *testing.T) {
	cases := map[string]struct {
		in   []packet
		want []align.Span
	}{
		"subrip": {[]packet{{1, 2, 20}, {5, 1, 9}}, []align.Span{{Start: 1, End: 3}, {Start: 5, End: 6}}},
		// Picture, clear, picture, picture, and no clear at the end.
		"hdmv_pgs_subtitle": {[]packet{{1, 0, 9000}, {3, 0, 30}, {5, 0, 9000}, {6, 0, 9000}},
			[]align.Span{{Start: 1, End: 3}, {Start: 5, End: 6}, {Start: 6, End: 12}}},
		"mov_text": {[]packet{{0, 1, 2}, {1, 2, 20}, {3, 2, 2}}, []align.Span{{Start: 1, End: 3}}},
	}
	for codec, c := range cases {
		if got := toSpans(c.in, codec); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got %v, want %v", codec, got, c.want)
		}
	}
}
