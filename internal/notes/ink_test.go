package notes

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var testInk = Ink{PNG: []byte("\x89PNG fake"), Strokes: []byte(`{"version":1}`)}

func TestInkDir(t *testing.T) {
	for in, want := range map[string]string{
		"/a/README.notes.md":  "/a/README.ink",
		"/a/My Plan.notes.md": "/a/My Plan.ink",
	} {
		if got := InkDir(in); got != want {
			t.Errorf("InkDir(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestValidID(t *testing.T) {
	if id := newID(t0); !ValidID(id) {
		t.Errorf("ValidID(%q) = false", id)
	}
	for _, id := range []string{"", "../x", "20261123-140200-ABCD", "20261123-140200-abcd/x", "20261123-140200-abc"} {
		if ValidID(id) {
			t.Errorf("ValidID(%q) = true", id)
		}
	}
}

func TestAppendInkRoundTrip(t *testing.T) {
	p := Path(doc(t))
	var w Writer
	n, err := w.AppendInk(p, "README.md", Input{Heading: "Intro", Quote: "remove --all"}, testInk, t0)
	if err != nil {
		t.Fatal(err)
	}
	if n.Ink != "README.ink/"+n.ID+".png" {
		t.Fatalf("Ink = %q", n.Ink)
	}
	dir := InkDir(p)
	if read(t, filepath.Join(dir, n.ID+".png")) != string(testInk.PNG) || read(t, filepath.Join(dir, n.ID+".json")) != string(testInk.Strokes) {
		t.Fatal("ink files not written")
	}
	if s := read(t, p); !strings.Contains(s, "![drawing](<README.ink/"+n.ID+".png>)") {
		t.Fatalf("no image line:\n%s", s)
	}
	ns, _ := ReadFile(p)
	if len(ns) != 1 || ns[0].Ink != n.Ink || ns[0].Quote != "remove --all" || ns[0].Text != "" {
		t.Fatalf("%+v", ns)
	}
}

func TestAppendInkEmptyIsValid(t *testing.T) {
	p := Path(doc(t))
	var w Writer
	if _, err := w.AppendInk(p, "README.md", Input{}, testInk, t0); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Append(p, "README.md", Input{}, t0); err == nil || err.Error() != "note is empty" {
		t.Fatalf("plain empty note: %v", err)
	}
}

func TestInkSpacesInName(t *testing.T) {
	p := Path(filepath.Join(t.TempDir(), "My Plan.md"))
	var w Writer
	n, err := w.AppendInk(p, "My Plan.md", Input{Text: "x"}, testInk, t0)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(read(t, p), "![drawing](<My Plan.ink/"+n.ID+".png>)") {
		t.Fatal(read(t, p))
	}
	ns, _ := ReadFile(p)
	if ns[0].Ink != "My Plan.ink/"+n.ID+".png" {
		t.Fatal(ns[0].Ink)
	}
}

func TestInkImageLineNotInText(t *testing.T) {
	p := Path(doc(t))
	var w Writer
	n, _ := w.AppendInk(p, "README.md", Input{Quote: "q"}, testInk, t0)
	got, err := w.Edit(p, n.ID, "", "a comment", t0)
	if err != nil {
		t.Fatal(err)
	}
	if got.Text != "a comment" || got.Ink != n.Ink {
		t.Fatalf("%+v", got)
	}
	s := read(t, p)
	if !strings.Contains(s, "![drawing](<README.ink/"+n.ID+".png>)") {
		t.Fatalf("image line lost:\n%s", s)
	}
	ns, _ := ReadFile(p)
	if ns[0].Text != "a comment" || ns[0].Quote != "q" {
		t.Fatalf("%+v", ns[0])
	}
}

func TestInkLineRemovedByHand(t *testing.T) {
	p := Path(doc(t))
	var w Writer
	n, _ := w.AppendInk(p, "README.md", Input{}, testInk, t0)
	var keep []string
	for _, l := range strings.Split(read(t, p), "\n") {
		if !strings.HasPrefix(l, "![drawing]") {
			keep = append(keep, l)
		}
	}
	os.WriteFile(p, []byte(strings.Join(keep, "\n")), 0o644)
	ns, _ := ReadFile(p)
	if len(ns) != 1 || ns[0].Ink != n.Ink || ns[0].Text != "" {
		t.Fatalf("%+v", ns)
	}
}

func TestDeleteRemovesInkFiles(t *testing.T) {
	p := Path(doc(t))
	var w Writer
	n, _ := w.AppendInk(p, "README.md", Input{}, testInk, t0)
	keep, _ := w.Append(p, "README.md", Input{Text: "keep"}, t0)
	if err := w.Delete(p, n.ID, ""); err != nil {
		t.Fatal(err)
	}
	for _, ext := range []string{".png", ".json"} {
		if _, err := os.Stat(filepath.Join(InkDir(p), n.ID+ext)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("%s still there: %v", ext, err)
		}
	}
	ns, _ := ReadFile(p)
	if len(ns) != 1 || ns[0].ID != keep.ID {
		t.Fatalf("%+v", ns)
	}

	// Files already removed by hand: deleting the note still works.
	m, _ := w.AppendInk(p, "README.md", Input{}, testInk, t0)
	os.Remove(filepath.Join(InkDir(p), m.ID+".png"))
	os.Remove(filepath.Join(InkDir(p), m.ID+".json"))
	if err := w.Delete(p, m.ID, ""); err != nil {
		t.Fatal(err)
	}
	if err := w.Delete(p, m.ID, ""); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}

func TestInkSymlinkedDirRefused(t *testing.T) {
	p := Path(doc(t))
	target := t.TempDir()
	if err := os.Symlink(target, InkDir(p)); err != nil {
		t.Fatal(err)
	}
	var w Writer
	if _, err := w.AppendInk(p, "README.md", Input{}, testInk, t0); !errors.Is(err, ErrNotRegular) {
		t.Fatalf("err = %v", err)
	}
	if ents, _ := os.ReadDir(target); len(ents) != 0 {
		t.Fatalf("wrote into symlink target: %v", ents)
	}
	if _, err := os.Stat(p); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("notes file written")
	}
}

func TestInkAppendFailureCleansUp(t *testing.T) {
	p := Path(doc(t))
	if err := os.Symlink(filepath.Join(t.TempDir(), "elsewhere.md"), p); err != nil {
		t.Fatal(err)
	}
	var w Writer
	if _, err := w.AppendInk(p, "README.md", Input{}, testInk, t0); err == nil {
		t.Fatal("no error")
	}
	if ents, _ := os.ReadDir(InkDir(p)); len(ents) != 0 {
		t.Fatalf("ink files left behind: %v", ents)
	}
}

func TestImageLineKeptInTextNote(t *testing.T) {
	p := Path(doc(t))
	var w Writer
	n, err := w.Append(p, "README.md", Input{Text: "![drawing](<x.png>)"}, t0)
	if err != nil {
		t.Fatal(err)
	}
	ns, _ := ReadFile(p)
	if len(ns) != 1 || ns[0].Text != "![drawing](<x.png>)" {
		t.Fatalf("%+v", ns)
	}
	if got, err := w.Edit(p, n.ID, "![drawing](<x.png>)", "new", t0); err != nil || got.Text != "new" || strings.Contains(read(t, p), "x.png") {
		t.Fatalf("%+v %v\n%s", got, err, read(t, p))
	}
}
