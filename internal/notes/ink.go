package notes

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// Ink is a drawing's files, already validated by the caller: the image an
// agent reads and the strokes the page redraws.
type Ink struct {
	PNG, Strokes []byte
}

// InkDir is the folder holding the drawings of notes file p:
// README.notes.md → README.ink.
func InkDir(p string) string {
	base := strings.TrimSuffix(filepath.Base(p), ".notes.md")
	return filepath.Join(filepath.Dir(p), base+".ink")
}

var idPattern = regexp.MustCompile(`^[0-9]{8}-[0-9]{6}-[a-z2-7]{4}$`)

// ValidID reports whether id has the shape newID makes, so it is safe in a file name.
func ValidID(id string) bool { return idPattern.MatchString(id) }

func imageLine(ink string) string { return "![drawing](<" + ink + ">)" }

func isImageLine(line string) bool {
	line = strings.TrimSpace(line)
	return strings.HasPrefix(line, "![drawing](") && strings.HasSuffix(line, ")")
}

// AppendInk adds a drawing note to notes file p: it writes the drawing's
// files into InkDir(p), then appends the note. If the note can't be
// appended, the files are removed again.
func (w *Writer) AppendInk(p, docName string, in Input, ink Ink, now time.Time) (Note, error) {
	in, err := cleanInput(in, true)
	if err != nil {
		return Note{}, err
	}
	now = now.Truncate(time.Second)
	id := newID(now)
	m := marker{ID: id, Block: in.Block, Index: in.Index, Section: in.Section, Time: now,
		Ink: filepath.Base(InkDir(p)) + "/" + id + ".png"}

	w.mu.Lock()
	defer w.mu.Unlock()
	dir := InkDir(p)
	if err := os.Mkdir(dir, 0o755); err != nil && !errors.Is(err, os.ErrExist) {
		return Note{}, err
	}
	if fi, err := os.Lstat(dir); err != nil {
		return Note{}, err
	} else if !fi.IsDir() {
		return Note{}, ErrNotRegular
	}
	if err := writeNew(filepath.Join(dir, id+".png"), ink.PNG); err != nil {
		removeInk(p, id)
		return Note{}, err
	}
	if err := writeNew(filepath.Join(dir, id+".json"), ink.Strokes); err != nil {
		removeInk(p, id)
		return Note{}, err
	}
	if err := appendEntry(p, docName, m, in); err != nil {
		removeInk(p, id)
		return Note{}, err
	}
	return noteOf(m, in), nil
}

// writeNew writes data to p through a temporary file, refusing to replace
// anything that isn't a regular file.
func writeNew(p string, data []byte) error {
	if err := checkRegular(p); err != nil {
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
	if err := tmp.Chmod(0o644); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), p)
}

// removeInk deletes note id's drawing files; files already gone are fine.
func removeInk(p, id string) {
	if !ValidID(id) {
		return
	}
	dir := InkDir(p)
	if fi, err := os.Lstat(dir); err != nil || !fi.IsDir() {
		return
	}
	os.Remove(filepath.Join(dir, id+".png"))
	os.Remove(filepath.Join(dir, id+".json"))
}
