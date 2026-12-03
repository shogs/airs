// Package notes stores reader notes in a markdown file beside a document:
// README.md → README.notes.md. That file is the only record. Each note starts
// with a hidden marker line carrying its placement as JSON, followed by a
// human-readable heading, the quoted text and the note itself, so the file
// reads well in any editor and survives hand edits.
package notes

import (
	"bytes"
	"crypto/rand"
	"encoding/base32"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"
)

// Limits on what a note may hold, in bytes.
const (
	MaxText  = 10000
	MaxQuote = 2000
	maxMeta  = 1000 // block fingerprint, section id, heading
)

const (
	markerPrefix = "<!-- airs:note "
	markerSuffix = " -->"
	headingTime  = "2 Jan 2006, 15:04"
)

// Note is one saved note.
type Note struct {
	ID      string    `json:"id"`
	Block   string    `json:"block"`
	Index   int       `json:"index"`
	Section string    `json:"section"`
	Quote   string    `json:"quote"`
	Text    string    `json:"text"`
	Time    time.Time `json:"time"`
	Edited  time.Time `json:"edited,omitzero"`
	// Ink is the note's drawing, relative to the notes file's folder
	// ("README.ink/<id>.png"); empty for a text note.
	Ink string `json:"ink,omitempty"`
}

// Input is a new note as sent by a page.
type Input struct {
	Block   string `json:"block"`
	Index   int    `json:"index"`
	Section string `json:"section"`
	Heading string `json:"heading"`
	Quote   string `json:"quote"`
	Text    string `json:"text"`
}

// marker is the JSON inside a note's marker line.
type marker struct {
	ID      string    `json:"id"`
	Block   string    `json:"block"`
	Index   int       `json:"index"`
	Section string    `json:"section"`
	Time    time.Time `json:"time"`
	Edited  time.Time `json:"edited,omitzero"`
	Ink     string    `json:"ink,omitempty"`
}

// ErrNotFound is returned by Edit when no note has the given id.
var ErrNotFound = errors.New("note not found")

// ConflictError is returned by Edit when the note changed since the page loaded it.
type ConflictError struct{ Current Note }

func (e *ConflictError) Error() string { return "note changed on the Mac" }

// InputError reports a note that breaks a limit or rule.
type InputError struct{ Msg string }

func (e *InputError) Error() string { return e.Msg }

// Path is the notes file for document doc.
func Path(doc string) string {
	base := filepath.Base(doc)
	switch strings.ToLower(filepath.Ext(base)) {
	case ".md", ".markdown":
		base = strings.TrimSuffix(base, filepath.Ext(base))
	}
	return filepath.Join(filepath.Dir(doc), base+".notes.md")
}

// IsNotesFile reports whether doc is itself a notes file.
func IsNotesFile(doc string) bool {
	return strings.HasSuffix(strings.ToLower(filepath.Base(doc)), ".notes.md")
}

// PathIn is the notes file for document doc when its notes are kept in dir.
func PathIn(dir, doc string) string {
	return filepath.Join(dir, filepath.Base(Path(doc)))
}

// Read returns the notes for doc from beside it. A missing notes file means no notes.
func Read(doc string) ([]Note, error) { return ReadFile(Path(doc)) }

// ReadFile returns the notes in notes file p. A missing file means no notes.
func ReadFile(p string) ([]Note, error) {
	b, err := os.ReadFile(p)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return Parse(b), nil
}

// Parse reads notes from a notes file. Anything it does not understand is skipped.
func Parse(src []byte) []Note {
	lines := strings.Split(normalize(string(src)), "\n")
	var out []Note
	for i := 0; i < len(lines); i++ {
		m, ok := parseMarker(lines[i])
		if !ok {
			continue
		}
		j := i + 1
		for j < len(lines) && !isMarker(lines[j]) {
			j++
		}
		quote, text, _ := parseBody(lines[i+1:j], m.Ink != "")
		out = append(out, Note{ID: m.ID, Block: m.Block, Index: m.Index, Section: m.Section,
			Quote: quote, Text: text, Time: m.Time, Edited: m.Edited, Ink: m.Ink})
		i = j - 1
	}
	return out
}

func isMarker(line string) bool {
	return strings.HasPrefix(strings.TrimRight(line, "\r"), markerPrefix)
}

func parseMarker(line string) (marker, bool) {
	line = strings.TrimRight(line, "\r")
	if !strings.HasPrefix(line, markerPrefix) || !strings.HasSuffix(line, markerSuffix) {
		return marker{}, false
	}
	var m marker
	js := strings.TrimSuffix(strings.TrimPrefix(line, markerPrefix), markerSuffix)
	if err := json.Unmarshal([]byte(js), &m); err != nil || m.ID == "" {
		return marker{}, false
	}
	return m, true
}

// parseBody splits the lines after a marker into quote and text. header is the
// number of lines (blank lines, the ### line, quote lines) before the text.
func parseBody(lines []string, hasInk bool) (quote, text string, header int) {
	i := 0
	skipBlank := func() {
		for i < len(lines) && strings.TrimSpace(lines[i]) == "" {
			i++
		}
	}
	skipBlank()
	if i < len(lines) && strings.HasPrefix(lines[i], "### ") {
		i++
		header = i
	}
	save := i
	skipBlank()
	var q []string
	for i < len(lines) && strings.HasPrefix(strings.TrimRight(lines[i], "\r"), ">") {
		l := strings.TrimPrefix(strings.TrimRight(lines[i], "\r"), ">")
		q = append(q, strings.TrimPrefix(l, " "))
		i++
		header = i
	}
	if q == nil {
		i = save
	}
	// A drawing's image line belongs to its header, never to its text.
	j := i
	for j < len(lines) && strings.TrimSpace(lines[j]) == "" {
		j++
	}
	if hasInk && j < len(lines) && isImageLine(lines[j]) {
		i = j + 1
		header = i
	}
	text = strings.TrimSpace(strings.Join(lines[i:], "\n"))
	if strings.HasPrefix(text, `\>`) { // see escapeText
		text = text[1:]
	}
	return strings.TrimSpace(strings.Join(q, "\n")), text, header
}

// escapeText keeps note text that starts with ">" from reading back as a quote.
func escapeText(s string) string {
	if strings.HasPrefix(s, ">") {
		return `\` + s
	}
	return s
}

// ErrNotRegular is returned when a notes file is a symlink or other non-file:
// airs never writes through it.
var ErrNotRegular = errors.New("notes file is not a regular file")

func checkRegular(p string) error {
	fi, err := os.Lstat(p)
	if err == nil && !fi.Mode().IsRegular() {
		return ErrNotRegular
	}
	return nil
}

func normalize(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
}

// clean validates and normalises one field.
func clean(s string, max int, field string) (string, error) {
	if !utf8.ValidString(s) {
		return "", &InputError{field + " is not valid UTF-8"}
	}
	s = strings.TrimSpace(normalize(s))
	if len(s) > max {
		return "", &InputError{fmt.Sprintf("%s is too long (max %d bytes)", field, max)}
	}
	// A note must never start a marker of its own.
	return strings.ReplaceAll(s, "<!--", "<!‐‐"), nil
}

func cleanInput(in Input, hasInk bool) (Input, error) {
	var err error
	fields := []struct {
		p    *string
		max  int
		name string
	}{{&in.Text, MaxText, "note"}, {&in.Quote, MaxQuote, "quote"}, {&in.Block, maxMeta, "block"},
		{&in.Section, maxMeta, "section"}, {&in.Heading, maxMeta, "heading"}}
	for _, f := range fields {
		if *f.p, err = clean(*f.p, f.max, f.name); err != nil {
			return in, err
		}
	}
	if in.Text == "" && in.Quote == "" && !hasInk {
		return in, &InputError{"note is empty"}
	}
	if in.Index < 0 {
		in.Index = 0
	}
	in.Block = strings.Join(strings.Fields(in.Block), " ")
	in.Heading = strings.Join(strings.Fields(in.Heading), " ")
	if in.Heading == "" {
		in.Heading = "Note"
	}
	return in, nil
}

func newID(now time.Time) string {
	b := make([]byte, 5)
	rand.Read(b)
	return now.Format("20060102-150405") + "-" + strings.ToLower(base32.StdEncoding.EncodeToString(b))[:4]
}

func markerLine(m marker) string {
	js, _ := json.Marshal(m) // escapes <, > and &, so "-->" cannot appear
	return markerPrefix + string(js) + markerSuffix
}

// Writer serialises writes to notes files.
type Writer struct{ mu sync.Mutex }

// Append adds a note to notes file p, creating it if needed; docName is the
// document's file name, used in a new file's heading.
func (w *Writer) Append(p, docName string, in Input, now time.Time) (Note, error) {
	in, err := cleanInput(in, false)
	if err != nil {
		return Note{}, err
	}
	now = now.Truncate(time.Second)
	m := marker{ID: newID(now), Block: in.Block, Index: in.Index, Section: in.Section, Time: now}
	w.mu.Lock()
	defer w.mu.Unlock()
	if err := appendEntry(p, docName, m, in); err != nil {
		return Note{}, err
	}
	return noteOf(m, in), nil
}

func noteOf(m marker, in Input) Note {
	return Note{ID: m.ID, Block: m.Block, Index: m.Index, Section: m.Section, Quote: in.Quote, Text: in.Text, Time: m.Time, Ink: m.Ink}
}

// appendEntry appends the note with marker m to notes file p. The caller holds w.mu.
func appendEntry(p, docName string, m marker, in Input) error {
	var b strings.Builder
	b.WriteString(markerLine(m) + "\n")
	b.WriteString("### " + in.Heading + " · " + m.Time.Format(headingTime) + "\n\n")
	sep := false
	if in.Quote != "" {
		for _, l := range strings.Split(in.Quote, "\n") {
			b.WriteString(strings.TrimRight("> "+l, " ") + "\n")
		}
		sep = true
	}
	if m.Ink != "" {
		if sep {
			b.WriteString("\n")
		}
		b.WriteString(imageLine(m.Ink) + "\n")
		sep = true
	}
	if in.Text != "" {
		if sep {
			b.WriteString("\n")
		}
		b.WriteString(escapeText(in.Text) + "\n")
	}

	if err := checkRegular(p); err != nil {
		return err
	}
	f, err := os.OpenFile(p, os.O_RDWR|os.O_CREATE|os.O_APPEND|syscall.O_NOFOLLOW, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return err
	}
	prefix := ""
	if fi.Size() == 0 {
		prefix = "# Notes on " + docName + "\n\n"
	} else {
		tail := make([]byte, 2)
		off := max(fi.Size()-2, 0)
		n, _ := f.ReadAt(tail, off)
		tail = tail[:n]
		switch {
		case bytes.HasSuffix(tail, []byte("\n\n")):
		case bytes.HasSuffix(tail, []byte("\n")):
			prefix = "\n"
		default:
			prefix = "\n\n"
		}
	}
	_, err = f.WriteString(prefix + b.String())
	return err
}

// Edit replaces the text of note id. was is the text the editor started from;
// if the file now holds something else, Edit returns *ConflictError. Only that
// note's marker and text change; every other byte of the file is kept.
func (w *Writer) Edit(p, id, was, text string, now time.Time) (Note, error) {
	text, err := clean(text, MaxText, "note")
	if err != nil {
		return Note{}, err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	src, loc, err := locate(p, id, was)
	if err != nil {
		return Note{}, err
	}
	mStart, mEnd, end, m, lines, header, current := loc.mStart, loc.mEnd, loc.end, loc.m, loc.lines, loc.header, loc.current

	eol := string(src[mStart:mEnd])[len(strings.TrimRight(string(src[mStart:mEnd]), "\r\n")):]
	if eol == "" {
		eol = "\n"
	}
	m.Edited = now.Truncate(time.Second)
	var b strings.Builder
	b.WriteString(markerLine(m) + eol)
	hdr := strings.Join(lines[:header], "")
	if hdr != "" && !strings.HasSuffix(hdr, "\n") {
		hdr += "\n"
	}
	b.WriteString(hdr)
	if text != "" {
		if hdr != "" {
			b.WriteString("\n")
		}
		b.WriteString(escapeText(text) + "\n")
	}
	if end < len(src) {
		b.WriteString("\n")
	}

	out := append(append(append([]byte{}, src[:mStart]...), b.String()...), src[end:]...)
	if err := writeAtomic(p, out); err != nil {
		return Note{}, err
	}
	current.Text, current.Edited = text, m.Edited
	return current, nil
}

// located is one note's position in a notes file, in raw bytes.
type located struct {
	mStart, mEnd, end int      // marker line start/end, end of the note's region
	m                 marker   // the parsed marker
	lines             []string // the region after the marker, split after "\n"
	header            int      // lines before the note's text
	current           Note
}

// locate reads p and finds note id. was is the text the caller last saw; if
// the file now holds something else, it returns *ConflictError.
func locate(p, id, was string) ([]byte, located, error) {
	var l located
	if err := checkRegular(p); err != nil {
		return nil, l, err
	}
	src, err := os.ReadFile(p)
	if errors.Is(err, os.ErrNotExist) {
		return nil, l, ErrNotFound
	}
	if err != nil {
		return nil, l, err
	}
	l.mStart, l.mEnd, l.end = -1, -1, len(src)
	for off := 0; off < len(src); {
		nl := bytes.IndexByte(src[off:], '\n')
		lineEnd := len(src)
		if nl >= 0 {
			lineEnd = off + nl + 1
		}
		line := strings.TrimRight(string(src[off:lineEnd]), "\n")
		if l.mStart >= 0 && isMarker(line) {
			l.end = off
			break
		}
		if mk, ok := parseMarker(line); ok && mk.ID == id && l.mStart < 0 {
			l.mStart, l.mEnd, l.m = off, lineEnd, mk
		}
		off = lineEnd
	}
	if l.mStart < 0 {
		return nil, l, ErrNotFound
	}
	l.lines = strings.SplitAfter(string(src[l.mEnd:l.end]), "\n")
	trimmed := make([]string, len(l.lines))
	for i, s := range l.lines {
		trimmed[i] = strings.TrimRight(s, "\n")
	}
	quote, cur, header := parseBody(trimmed, l.m.Ink != "")
	quote, cur = normalize(quote), normalize(cur)
	l.header = header
	m := l.m
	l.current = Note{ID: m.ID, Block: m.Block, Index: m.Index, Section: m.Section, Quote: quote, Text: cur, Time: m.Time, Edited: m.Edited, Ink: m.Ink}
	if cur != strings.TrimSpace(normalize(was)) {
		return nil, l, &ConflictError{Current: l.current}
	}
	return src, l, nil
}

// Delete removes note id from notes file p. was is the text the reader
// saw; if the note changed since, Delete returns *ConflictError. Every other
// byte of the file is kept.
func (w *Writer) Delete(p, id, was string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	src, loc, err := locate(p, id, was)
	if err != nil {
		return err
	}
	out := append(append([]byte{}, src[:loc.mStart]...), src[loc.end:]...)
	if err := writeAtomic(p, out); err != nil {
		return err
	}
	if loc.m.Ink != "" {
		removeInk(p, loc.m.ID)
	}
	return nil
}

func writeAtomic(p string, data []byte) error {
	fi, err := os.Stat(p)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(p), "."+filepath.Base(p)+".tmp*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(fi.Mode().Perm()); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), p)
}
