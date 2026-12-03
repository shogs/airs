package server

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"airs/internal/netinfo"
	"airs/internal/state"
)

func inkURL(t *testing.T, f *fixture, slug, rel string) string {
	t.Helper()
	return strings.Replace(notesURL(t, f, slug, rel), "/_airs/notes/", "/_airs/ink/", 1)
}

func tinyPNG(w, h int) string {
	var b bytes.Buffer
	png.Encode(&b, image.NewRGBA(image.Rect(0, 0, w, h)))
	return base64.StdEncoding.EncodeToString(b.Bytes())
}

const goodStrokes = `{"version":1,"width":600,"strokes":[{"points":[[1,2,0.5],[3,4,0.6]]}]}`

func inkBody(png, strokes string) string {
	return `{"block":"b","index":0,"section":"","heading":"Notes","quote":"q","text":"","png":"` + png + `","strokes":` + strokes + `}`
}

func postInk(t *testing.T, f *fixture, slug, rel string) map[string]any {
	t.Helper()
	code, m := f.send(t, "POST", inkURL(t, f, slug, rel), remote, inkBody(tinyPNG(4, 3), goodStrokes), nil)
	if code != 201 {
		t.Fatalf("post ink: %d %v", code, m)
	}
	return m
}

func TestPostInk(t *testing.T) {
	f := newFixture(t)
	m := postInk(t, f, "notes.md", "")
	id, _ := m["id"].(string)
	if m["ink"] != "notes.ink/"+id+".png" || m["quote"] != "q" {
		t.Fatalf("%v", m)
	}
	for _, ext := range []string{".png", ".json"} {
		if _, err := os.Stat(filepath.Join(f.dir, "notes.ink", id+ext)); err != nil {
			t.Fatal(err)
		}
	}
	if !strings.Contains(fileText(t, filepath.Join(f.dir, "notes.notes.md")), "![drawing](<notes.ink/"+id+".png>)") {
		t.Fatal("no image line")
	}
	if fileText(t, filepath.Join(f.dir, "notes.ink", id+".json")) != goodStrokes {
		t.Fatal("strokes not stored as sent")
	}
	m = postInk(t, f, "docs", "a.md")
	if _, err := os.Stat(filepath.Join(f.dir, "docs", "a.ink", m["id"].(string)+".png")); err != nil {
		t.Fatal(err)
	}
}

func TestPostInkRejects(t *testing.T) {
	f := newFixture(t)
	u := inkURL(t, f, "notes.md", "")
	var many, manyPts strings.Builder
	many.WriteString(`{"version":1,"width":600,"strokes":[`)
	for i := range 501 {
		if i > 0 {
			many.WriteString(",")
		}
		many.WriteString(`{"points":[[1,1,0.5]]}`)
	}
	many.WriteString(`]}`)
	manyPts.WriteString(`{"version":1,"width":600,"strokes":[{"points":[`)
	for i := range 50001 {
		if i > 0 {
			manyPts.WriteString(",")
		}
		manyPts.WriteString(`[1,1,0.5]`)
	}
	manyPts.WriteString(`]}]}`)
	for name, body := range map[string]string{
		"not base64":   inkBody("not base64!", goodStrokes),
		"not png":      inkBody(base64.StdEncoding.EncodeToString([]byte("GIF89a....")), goodStrokes),
		"too wide":     inkBody(tinyPNG(5000, 10), goodStrokes),
		"version 2":    inkBody(tinyPNG(4, 3), strings.Replace(goodStrokes, `"version":1`, `"version":2`, 1)),
		"no width":     inkBody(tinyPNG(4, 3), strings.Replace(goodStrokes, `"width":600`, `"width":0`, 1)),
		"501 strokes":  inkBody(tinyPNG(4, 3), many.String()),
		"50001 points": inkBody(tinyPNG(4, 3), manyPts.String()),
		"short point":  inkBody(tinyPNG(4, 3), `{"version":1,"width":600,"strokes":[{"points":[[1,2]]}]}`),
		"pressure 2":   inkBody(tinyPNG(4, 3), `{"version":1,"width":600,"strokes":[{"points":[[1,2,2]]}]}`),
		"no strokes":   inkBody(tinyPNG(4, 3), `null`),
	} {
		if code, m := f.send(t, "POST", u, remote, body, nil); code != 400 {
			t.Errorf("%s: %d %v", name, code, m)
		}
	}
	huge := inkBody(strings.Repeat("A", 4<<20), goodStrokes)
	if code, m := f.send(t, "POST", u, remote, huge, nil); code != 400 || m["error"] != "drawing is too large" {
		t.Errorf("huge: %d %v", code, m)
	}
	if _, err := os.Stat(filepath.Join(f.dir, "notes.notes.md")); err == nil {
		t.Fatal("a rejected drawing was saved")
	}
}

func TestPostInkChecks(t *testing.T) {
	f := newFixture(t)
	u := inkURL(t, f, "notes.md", "")
	body := inkBody(tinyPNG(4, 3), goodStrokes)
	if code, _ := f.send(t, "POST", u, remote, body, map[string]string{"Origin": "http://evil.example"}); code != 403 {
		t.Error("foreign origin", code)
	}
	if code, _ := f.send(t, "POST", u, remote, body, map[string]string{"Content-Type": "text/plain"}); code != 415 {
		t.Error("content type", code)
	}
	if code, _ := f.send(t, "POST", "/_airs/ink/nokey/", remote, body, nil); code != 410 {
		t.Error("unknown key", code)
	}
	f.ns.Set(netinfo.Info{LocalIP: "192.168.1.20"}, false)
	if code, _ := f.send(t, "POST", u, remote, body, nil); code != 403 {
		t.Error("untrusted", code)
	}
	f.ns.Set(netinfo.Info{LocalIP: "192.168.1.20"}, true)
	f.store.Add(filepath.Join(f.dir, "notes.md"), false, state.Flags{NoNotes: true})
	if code, _ := f.send(t, "POST", u, remote, body, nil); code != 403 {
		t.Error("notes off", code)
	}
}

func TestGetInk(t *testing.T) {
	f := newFixture(t)
	m := postInk(t, f, "notes.md", "")
	id := m["id"].(string)
	u := inkURL(t, f, "notes.md", "")
	code, hdr, body := f.get(t, u+"?id="+id+"&f=png", remote)
	want, _ := base64.StdEncoding.DecodeString(tinyPNG(4, 3))
	if code != 200 || hdr.Get("Content-Type") != "image/png" || body != string(want) {
		t.Fatalf("png: %d %v", code, hdr)
	}
	if code, hdr, body := f.get(t, u+"?id="+id+"&f=json", remote); code != 200 || !strings.HasPrefix(hdr.Get("Content-Type"), "application/json") || body != goodStrokes {
		t.Fatalf("json: %d %v %s", code, hdr, body)
	}
	for _, q := range []string{"?id=../../x&f=png", "?id=" + id + "&f=svg", "?f=png"} {
		if code, _, _ := f.get(t, u+q, remote); code != 404 {
			t.Errorf("%s: %d", q, code)
		}
	}
	_, tm := f.send(t, "POST", notesURL(t, f, "notes.md", ""), remote, goodNote, nil)
	if code, _, _ := f.get(t, u+"?id="+tm["id"].(string)+"&f=png", remote); code != 404 {
		t.Error("text note served as ink", code)
	}
	f.ns.Set(netinfo.Info{LocalIP: "192.168.1.20"}, false)
	if code, _, _ := f.get(t, u+"?id="+id+"&f=png", remote); code != 403 {
		t.Error("untrusted", code)
	}
	f.ns.Set(netinfo.Info{LocalIP: "192.168.1.20"}, true)
	os.Remove(filepath.Join(f.dir, "notes.ink", id+".png"))
	if code, _, _ := f.get(t, u+"?id="+id+"&f=png", remote); code != 404 {
		t.Error("removed file", code)
	}
}

func TestInkSpacesInDocName(t *testing.T) {
	f := newFixture(t)
	p := filepath.Join(f.dir, "My Plan.md")
	os.WriteFile(p, []byte("# Plan\n"), 0o644)
	it, _, err := f.store.Add(p, false, state.Flags{Project: "p"})
	if err != nil {
		t.Fatal(err)
	}
	u := "/_airs/ink/" + url.PathEscape(it.Key()) + "/"
	code, m := f.send(t, "POST", u, remote, inkBody(tinyPNG(4, 3), goodStrokes), nil)
	if code != 201 {
		t.Fatal(code, m)
	}
	id := m["id"].(string)
	if _, err := os.Stat(filepath.Join(f.dir, "My Plan.ink", id+".png")); err != nil {
		t.Fatal(err)
	}
	if code, _, _ := f.get(t, u+"?id="+id+"&f=png", remote); code != 200 {
		t.Fatal(code)
	}
}

func TestDeleteInkNote(t *testing.T) {
	f := newFixture(t)
	id := postInk(t, f, "notes.md", "")["id"].(string)
	b, _ := json.Marshal(map[string]string{"id": id, "was": ""})
	if code, m := f.send(t, "DELETE", notesURL(t, f, "notes.md", ""), remote, string(b), nil); code != 200 {
		t.Fatal(code, m)
	}
	for _, ext := range []string{".png", ".json"} {
		if _, err := os.Stat(filepath.Join(f.dir, "notes.ink", id+ext)); err == nil {
			t.Fatal(ext, "still there")
		}
	}
}

func TestListingHidesInkDir(t *testing.T) {
	f := newFixture(t)
	docs := filepath.Join(f.dir, "docs")
	os.WriteFile(filepath.Join(docs, "a.notes.md"), []byte("# Notes\n"), 0o644)
	os.MkdirAll(filepath.Join(docs, "a.ink"), 0o755)
	os.MkdirAll(filepath.Join(docs, "pics.ink"), 0o755)
	mkfile(t, filepath.Join(docs, "pics.ink", "x.md"))
	_, _, body := f.get(t, "/p/docs/", remote)
	if strings.Contains(body, "a.ink/") {
		t.Fatal("ink folder listed")
	}
	if !strings.Contains(body, "pics.ink/") {
		t.Fatal(fmt.Sprintf("unrelated .ink folder hidden: %s", body))
	}
}
