//go:build integration

package app_test

import (
	"bytes"
	"image"
	"image/color"
	"image/gif"
	"image/png"
	"net/http"
	"strings"
	"testing"

	"github.com/go-telegram/bot/models"

	"github.com/ordinary-yuyuko/rulegram/internal/records"
	"github.com/ordinary-yuyuko/rulegram/internal/testutil/fakellm"
	"github.com/ordinary-yuyuko/rulegram/internal/testutil/faketg"
)

func m55PNG(t *testing.T, w, h int) []byte {
	t.Helper()
	m := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := range m.Pix {
		m.Pix[i] = uint8(i)
	}
	var b bytes.Buffer
	if err := png.Encode(&b, m); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func m55GIF(t *testing.T, same bool) []byte {
	t.Helper()
	pal := color.Palette{color.Black, color.White}
	g := &gif.GIF{}
	for i := 0; i < 2; i++ {
		f := image.NewPaletted(image.Rect(0, 0, 40, 30), pal)
		if i == 1 && !same {
			for j := range f.Pix {
				f.Pix[j] = 1
			}
		}
		g.Image = append(g.Image, f)
		g.Delay = append(g.Delay, 10)
	}
	var b bytes.Buffer
	if err := gif.EncodeAll(&b, g); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func m55AllowImages(t *testing.T, e *plEnv, id int64) {
	t.Helper()
	e.call(t, e.root, http.MethodPatch, "/api/root/llm-upstreams/"+gcIDs(id), map[string]any{"allow_images": true}).want(t, "updateLLMUpstream", http.StatusOK)
}

func m55Photo(fileID string, w, h int) models.Message {
	return models.Message{Caption: "图", Photo: []models.PhotoSize{{FileID: fileID, FileUniqueID: fileID + "-u", Width: w, Height: h}}}
}

var m55ImagesOn = map[string]bool{"images": true}

// m55ImagesStart: images granted, the jev LLM upstream allows images, one jev chain with images on.
func m55ImagesStart(t *testing.T, chat int64, allow bool) (*plEnv, *m55Seen) {
	t.Helper()
	e, seen := m55Start(t, chat, nil)
	m55Grants(t, e, e.root, map[string]bool{"images": true}).want(t, "setGrantDefaults", http.StatusOK)
	if allow {
		m55AllowImages(t, e, e.jev)
	}
	return e, seen
}

func m55LastBody(e *plEnv, prefix string) []byte {
	var body []byte
	for _, r := range e.up.Requests() {
		if r.Method == http.MethodPost && strings.HasPrefix(r.Path, "/"+prefix) {
			body = r.Body
		}
	}
	return body
}

func m55Decisions(tr records.Trace) []records.Step {
	var out []records.Step
	for _, st := range tr.Steps {
		if st.Decision != nil {
			out = append(out, st)
		}
	}
	return out
}

func m55Size(t *testing.T, b []byte) (int, int) {
	t.Helper()
	c, format, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil || format != "png" {
		t.Fatalf("not a png: %v %s", err, format)
	}
	return c.Width, c.Height
}

func m55Entry(tr records.Trace, kind string) (records.ImageEntry, bool) {
	for _, it := range tr.Images {
		if it.Kind == kind {
			return it, true
		}
	}
	return records.ImageEntry{}, false
}

// m55US2 runs inside TestMS55Acceptance so that -run TestMS55Acceptance/US2 picks it up.
func m55US2(t *testing.T) {
	t.Run("US2/three_protocols", func(t *testing.T) {
		e, seen := m55ImagesStart(t, -1005561, true)
		oa, oaPreset := e.platform(t, "OpenAI", fakellm.ProtocolOpenAI, e.up.OpenAIURL(), "m-a")
		an, anPreset := e.platform(t, "Anthropic", fakellm.ProtocolAnthropic, e.up.AnthropicURL(), "claude-x")
		m55AllowImages(t, e, oa)
		m55AllowImages(t, e, an)
		g := graph2([]any{m55Source("message", m55ImagesOn),
			m55Decision("dj", e.jev, e.jevPreset, 0),
			m55Decision("do", oa, oaPreset, 160),
			m55Decision("da", an, anPreset, 320),
			plRecord("图"),
		}, []any{edge("e1", "src", "dj"), edge("e2", "dj", "do"), edge("e3", "do", "da"), edge("e4", "da", "r1")})
		e.only(t, g)
		e.TG.AddFile("big", "big-u", m55PNG(t, 1600, 1200))
		e.push(m55Photo("big", 1600, 1200))
		tr := e.latest(t, 1).Trace
		if n := e.TG.Downloads("big"); n != 1 {
			t.Fatalf("downloads %d", n)
		}
		steps := m55Decisions(tr)
		if len(steps) != 3 || len(tr.Images) != 1 || tr.Images[0].ID != "i1" || tr.Images[0].Status != "ok" {
			t.Fatalf("steps %d images %+v", len(steps), tr.Images)
		}
		for i, p := range []struct{ prefix, protocol string }{{"jev", fakellm.ProtocolJev}, {"openai", fakellm.ProtocolOpenAI}, {"anthropic", fakellm.ProtocolAnthropic}} {
			imgs := fakellm.Images(m55LastBody(e, p.prefix), p.protocol)
			if len(imgs) != 1 {
				t.Fatalf("%s images %d", p.prefix, len(imgs))
			}
			if w, h := m55Size(t, imgs[0].PNG); w != 512 || h != 384 {
				t.Fatalf("%s size %dx%d", p.prefix, w, h)
			}
			im := steps[i].Decision.Images
			if im == nil || len(im.Sent) != 1 || im.Sent[0].Ref != imgs[0].Ref || im.Sent[0].Image != "i1" || im.Reason != "" {
				t.Fatalf("%s step images %+v (got ref %s)", p.prefix, im, imgs[0].Ref)
			}
			if !strings.Contains(string(steps[i].Decision.Material), `{"type":"photo","image":"`+imgs[0].Ref+`"}`) {
				t.Fatalf("%s material %s", p.prefix, steps[i].Decision.Material)
			}
		}
		m55NoToken(t, e, seen)
	})

	t.Run("US2/small_and_avatar", func(t *testing.T) {
		e, seen := m55ImagesStart(t, -1005562, true)
		e.only(t, e.jevChain("u2", m55Source("message", m55ImagesOn)))
		e.TG.AddFile("small", "small-u", m55PNG(t, 300, 200))
		e.TG.AddFile("av", "av-u", m55PNG(t, 640, 640))
		e.TG.SetUserBio(plMemberID, "hi")
		e.TG.SetUserAvatar(plMemberID, "av", "av-u")
		e.push(m55Photo("small", 300, 200))
		tr := e.latest(t, 1).Trace
		imgs := fakellm.Images(m55LastBody(e, "jev"), fakellm.ProtocolJev)
		if len(imgs) != 2 {
			t.Fatalf("images %d", len(imgs))
		}
		sizes := map[[2]int]bool{}
		for _, im := range imgs {
			w, h := m55Size(t, im.PNG)
			sizes[[2]int{w, h}] = true
		}
		if !sizes[[2]int{300, 200}] || !sizes[[2]int{512, 512}] {
			t.Fatalf("sizes %v", sizes)
		}
		av, ok := m55Entry(tr, "sender_avatar")
		if !ok || av.Owner != "sender" || av.Status != "ok" || !strings.Contains(m55Mat(t, tr), `"avatar":"img_`) {
			t.Fatalf("avatar %+v material %s", tr.Images, m55Mat(t, tr))
		}
		m55NoToken(t, e, seen)
	})

	t.Run("US2/animated", func(t *testing.T) {
		e, seen := m55ImagesStart(t, -1005563, true)
		e.only(t, e.jevChain("u3", m55Source("message", m55ImagesOn)))
		e.TG.AddFile("g2", "g2-u", m55GIF(t, false))
		e.TG.AddFile("g1", "g1-u", m55GIF(t, true))
		for _, f := range []string{"at", "st", "vt"} {
			e.TG.AddFile(f, f+"-u", m55PNG(t, 320, 240))
		}
		thumb := func(f string) *models.PhotoSize {
			return &models.PhotoSize{FileID: f, FileUniqueID: f + "-u", Width: 320, Height: 240}
		}
		cases := []struct {
			msg   models.Message
			n     int
			kinds []string
			want  string
		}{
			{models.Message{Document: &models.Document{FileID: "g2", FileUniqueID: "g2-u", MimeType: "image/gif", FileName: "a.gif"}}, 2,
				[]string{"gif_first", "gif_last"}, `"frames":[{"position":"first","image":"img_`},
			{models.Message{Document: &models.Document{FileID: "g1", FileUniqueID: "g1-u", MimeType: "image/gif", FileName: "b.gif"}}, 1,
				[]string{"gif_first"}, `"frames":[{"position":"first","image":"img_`},
			{models.Message{Animation: &models.Animation{FileID: "an", FileUniqueID: "an-u", Width: 640, Height: 480, Duration: 2, MimeType: "video/mp4", Thumbnail: thumb("at")},
				Document: &models.Document{FileID: "an", FileUniqueID: "an-u", MimeType: "video/mp4"}}, 1, []string{"thumbnail"}, `"image_source":"thumbnail"`},
			{models.Message{Sticker: &models.Sticker{FileID: "s1", FileUniqueID: "s1-u", Type: "regular", Width: 512, Height: 512, IsAnimated: true, Thumbnail: thumb("st")}}, 1,
				[]string{"thumbnail"}, `"image_source":"thumbnail"`},
			{models.Message{Sticker: &models.Sticker{FileID: "v1", FileUniqueID: "v1-u", Type: "regular", Width: 512, Height: 512, IsVideo: true, Thumbnail: thumb("vt")}}, 1,
				[]string{"thumbnail"}, `"image_source":"thumbnail"`},
		}
		for i, tc := range cases {
			e.push(tc.msg)
			tr := e.latest(t, i+1).Trace
			imgs := fakellm.Images(m55LastBody(e, "jev"), fakellm.ProtocolJev)
			if len(imgs) != tc.n || len(tr.Images) != len(tc.kinds) {
				t.Fatalf("case %d: images %d entries %+v", i, len(imgs), tr.Images)
			}
			for j, k := range tc.kinds {
				if tr.Images[j].Kind != k || tr.Images[j].Owner != "message" {
					t.Fatalf("case %d: entries %+v", i, tr.Images)
				}
			}
			if !strings.Contains(m55Mat(t, tr), tc.want) {
				t.Fatalf("case %d: material %s", i, m55Mat(t, tr))
			}
		}
		if e.TG.Downloads("an") != 0 || e.TG.Downloads("s1") != 0 || e.TG.Downloads("v1") != 0 {
			t.Fatal("downloaded an original that only sends its thumbnail")
		}
		m55NoToken(t, e, seen)
	})

	t.Run("US2/too_large", func(t *testing.T) {
		e, seen := m55ImagesStart(t, -1005564, true)
		e.only(t, e.jevChain("u5", m55Source("message", m55ImagesOn)))
		e.TG.AddFile("huge", "huge-u", m55PNG(t, 800, 600))
		e.TG.SetFileMode("huge", faketg.FileTooBig)
		e.TG.AddFile("av", "av-u", m55PNG(t, 100, 100))
		e.TG.SetUserBio(plMemberID, "hi")
		e.TG.SetUserAvatar(plMemberID, "av", "av-u")
		e.push(m55Photo("huge", 800, 600))
		tr := e.latest(t, 1).Trace
		ph, ok := m55Entry(tr, "photo")
		if !ok || ph.Status != "too_large" || ph.Width != nil || ph.Hash != nil {
			t.Fatalf("photo %+v", tr.Images)
		}
		if av, ok := m55Entry(tr, "sender_avatar"); !ok || av.Status != "ok" {
			t.Fatalf("avatar %+v", tr.Images)
		}
		st := m55Decisions(tr)[0]
		if st.Status != records.StatusOK || len(st.Decision.Images.Sent) != 1 {
			t.Fatalf("step %+v", st)
		}
		if n := len(fakellm.Images(m55LastBody(e, "jev"), fakellm.ProtocolJev)); n != 1 {
			t.Fatalf("images %d", n)
		}
		m55NoToken(t, e, seen)
	})

	t.Run("US2/not_allowed", func(t *testing.T) {
		e, seen := m55ImagesStart(t, -1005565, false)
		g := e.jevChain("u6", m55Source("message", m55ImagesOn))
		if ws := m55Check(t, e, g); !m55Has(ws, "images_not_allowed", "nodes/d1/config/llm_upstream", "") {
			t.Fatalf("warnings %+v", ws)
		}
		e.only(t, g)
		e.TG.AddFile("p6", "p6-u", m55PNG(t, 800, 600))
		e.push(m55Photo("p6", 800, 600))
		tr := e.latest(t, 1).Trace
		if n := e.TG.Downloads("p6"); n != 0 {
			t.Fatalf("downloads %d", n)
		}
		if n := len(fakellm.Images(m55LastBody(e, "jev"), fakellm.ProtocolJev)); n != 0 {
			t.Fatalf("images %d", n)
		}
		st := m55Decisions(tr)[0]
		if st.Status != records.StatusOK || st.Decision.Images == nil || st.Decision.Images.Reason != "llm_upstream_disallows_images" || len(st.Decision.Images.Sent) != 0 {
			t.Fatalf("step %+v", st.Decision.Images)
		}
		if strings.Contains(m55Mat(t, tr), `"image"`) {
			t.Fatalf("material %s", m55Mat(t, tr))
		}
		m55NoToken(t, e, seen)
	})

	t.Run("US2/upstream_rejects", func(t *testing.T) {
		e, seen := m55ImagesStart(t, -1005566, true)
		id, _ := e.only(t, e.jevChain("u7", m55Source("message", m55ImagesOn)))
		e.TG.AddFile("p7", "p7-u", m55PNG(t, 800, 600))
		e.up.Script(fakellm.Step{Status: http.StatusBadRequest, Body: `{"error":"images not supported"}`})
		e.push(m55Photo("p7", 800, 600))
		tr := e.msLastTrace(t, id, 1)
		e.WaitIdle(t)
		if tr.Outcome != records.OutcomeFailed {
			t.Fatalf("outcome %s", tr.Outcome)
		}
		if n := e.decisions(); n != 1 {
			t.Fatalf("decision requests %d", n)
		}
		if n := len(fakellm.Images(m55LastBody(e, "jev"), fakellm.ProtocolJev)); n != 1 {
			t.Fatalf("images %d", n)
		}
		m55NoToken(t, e, seen)
	})

	t.Run("US2/two_decisions_one_download", func(t *testing.T) {
		e, seen := m55ImagesStart(t, -1005567, true)
		g := graph2([]any{m55Source("message", m55ImagesOn),
			m55Decision("d1", e.jev, e.jevPreset, 0),
			m55Decision("d2", e.jev, e.jevPreset, 160),
			plRecord("两次"),
		}, []any{edge("e1", "src", "d1"), edge("e2", "d1", "d2"), edge("e3", "d2", "r1")})
		e.only(t, g)
		e.TG.AddFile("p8", "p8-u", m55PNG(t, 800, 600))
		e.push(m55Photo("p8", 800, 600))
		tr := e.latest(t, 1).Trace
		steps := m55Decisions(tr)
		if n := e.TG.Downloads("p8"); n != 1 || len(tr.Images) != 1 || len(steps) != 2 {
			t.Fatalf("downloads %d images %+v", n, tr.Images)
		}
		a, b := steps[0].Decision.Images.Sent, steps[1].Decision.Images.Sent
		if len(a) != 1 || len(b) != 1 || a[0].Image != "i1" || b[0].Image != "i1" {
			t.Fatalf("sent %+v %+v", a, b)
		}
		m55NoToken(t, e, seen)
	})

	t.Run("US2/member_join_options", func(t *testing.T) {
		e, seen := m55ImagesStart(t, -1005568, true)
		r := e.call(t, e.owner, http.MethodGet, "/api/groups/"+gcIDs(e.gid)+"/blueprint-options", nil)
		r.want(t, "getBlueprintOptions", http.StatusOK)
		var o struct {
			Events []struct {
				Event        string   `json:"event"`
				ConfigFields []string `json:"config_fields"`
			} `json:"events"`
			LLMUpstreams struct {
				Platform []struct {
					ID          int64 `json:"id"`
					AllowImages bool  `json:"allow_images"`
				} `json:"platform"`
			} `json:"llm_upstreams"`
		}
		mustJSON(t, r.body, &o)
		found := 0
		for _, ev := range o.Events {
			has := false
			for _, f := range ev.ConfigFields {
				has = has || f == "images"
			}
			if ev.Event == "member_join" || ev.Event == "join_request" {
				found++
				if has {
					t.Fatalf("%s config_fields %v", ev.Event, ev.ConfigFields)
				}
			}
			if ev.Event == "message" && !has {
				t.Fatalf("message config_fields %v", ev.ConfigFields)
			}
		}
		allowed := false
		for _, p := range o.LLMUpstreams.Platform {
			allowed = allowed || p.ID == e.jev && p.AllowImages
		}
		if found != 2 || !allowed {
			t.Fatalf("options %+v", o)
		}
		m55NoToken(t, e, seen)
	})
}
