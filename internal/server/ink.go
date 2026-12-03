package server

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/png" // image.DecodeConfig for drawings
	"math"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"airs/internal/notes"
)

// Drawing limits.
const (
	maxInkBody    = 4 << 20
	maxInkSide    = 4096
	maxInkStrokes = 500
	maxInkPoints  = 50000
)

var pngMagic = []byte("\x89PNG\r\n\x1a\n")

type inkInput struct {
	notes.Input
	PNG     string          `json:"png"`
	Strokes json.RawMessage `json:"strokes"`
}

// checkInk validates a drawing sent by a page and returns its files.
func checkInk(pngB64 string, strokes json.RawMessage) (notes.Ink, error) {
	img, err := base64.StdEncoding.DecodeString(pngB64)
	if err != nil || !bytes.HasPrefix(img, pngMagic) {
		return notes.Ink{}, errors.New("drawing image is not a PNG")
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(img))
	if err != nil {
		return notes.Ink{}, errors.New("drawing image is not a PNG")
	}
	if cfg.Width < 1 || cfg.Height < 1 || cfg.Width > maxInkSide || cfg.Height > maxInkSide {
		return notes.Ink{}, fmt.Errorf("drawing image is too big (max %d×%d)", maxInkSide, maxInkSide)
	}
	var s struct {
		Version int     `json:"version"`
		Width   float64 `json:"width"`
		Strokes []struct {
			Points [][]float64 `json:"points"`
		} `json:"strokes"`
	}
	if err := json.Unmarshal(strokes, &s); err != nil || s.Version != 1 || s.Strokes == nil {
		return notes.Ink{}, errors.New("drawing strokes are not version 1")
	}
	if !(s.Width > 0 && s.Width <= 10000) {
		return notes.Ink{}, errors.New("drawing width is out of range")
	}
	if len(s.Strokes) > maxInkStrokes {
		return notes.Ink{}, fmt.Errorf("drawing has too many strokes (max %d)", maxInkStrokes)
	}
	n := 0
	for _, st := range s.Strokes {
		n += len(st.Points)
		if n > maxInkPoints {
			return notes.Ink{}, fmt.Errorf("drawing has too many points (max %d)", maxInkPoints)
		}
		for _, p := range st.Points {
			if len(p) != 3 || math.IsNaN(p[0]) || math.IsNaN(p[1]) || p[2] < 0 || p[2] > 1 {
				return notes.Ink{}, errors.New("drawing has a bad point")
			}
		}
	}
	var buf bytes.Buffer
	if err := json.Compact(&buf, strokes); err != nil {
		return notes.Ink{}, errors.New("drawing strokes are not version 1")
	}
	return notes.Ink{PNG: img, Strokes: buf.Bytes()}, nil
}

func (s *httpServer) postInk(w http.ResponseWriter, r *http.Request) {
	var in inkInput
	doc, nf, ok := s.noteDoc(w, r, &in, maxInkBody)
	if !ok {
		return
	}
	ink, err := checkInk(in.PNG, in.Strokes)
	if err != nil {
		noteError(w, http.StatusBadRequest, err.Error())
		return
	}
	n, err := s.notes.AppendInk(nf, filepath.Base(doc), in.Input, ink, time.Now())
	if err != nil {
		saveError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, n)
}

// getInk serves one file of a drawing note: ?id=<note id>&f=png|json.
func (s *httpServer) getInk(w http.ResponseWriter, r *http.Request) {
	it, ok := s.byKey(r.PathValue("key"))
	if !ok {
		writeJSON(w, http.StatusGone, map[string]bool{"gone": true})
		return
	}
	if !s.allowed(r, it) {
		s.forbidden(w)
		return
	}
	id, f := r.URL.Query().Get("id"), r.URL.Query().Get("f")
	if !notes.ValidID(id) || (f != "png" && f != "json") {
		s.notFound(w)
		return
	}
	abs, err := Resolve(it, r.PathValue("rel"))
	if err != nil {
		s.notFound(w)
		return
	}
	real, err := filepath.EvalSymlinks(abs)
	if err != nil || !s.notesOn(it, abs) || !s.notesOn(it, real) {
		s.notFound(w)
		return
	}
	nf := notesFile(it, real)
	ns, err := notes.ReadFile(nf)
	if err != nil {
		s.notFound(w)
		return
	}
	found := false
	for _, n := range ns {
		found = found || (n.ID == id && n.Ink != "")
	}
	if !found {
		s.notFound(w)
		return
	}
	p := filepath.Join(notes.InkDir(nf), id+"."+f)
	if fi, err := os.Lstat(notes.InkDir(nf)); err != nil || !fi.IsDir() {
		s.notFound(w)
		return
	}
	fi, err := os.Lstat(p)
	if err != nil || !fi.Mode().IsRegular() {
		s.notFound(w)
		return
	}
	file, err := os.Open(p)
	if err != nil {
		s.notFound(w)
		return
	}
	defer file.Close()
	ct := "image/png"
	if f == "json" {
		ct = "application/json"
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Cache-Control", "private, max-age=3600")
	http.ServeContent(w, r, "", fi.ModTime(), file)
}
