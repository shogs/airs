package version

import "testing"

func TestPick(t *testing.T) {
	for _, c := range []struct{ name, set, build, want string }{
		{"release build", "0.0.1", "v0.0.0-2026", "0.0.1"},
		{"leading v dropped", "v0.0.1", "", "0.0.1"},
		{"go install at a tag", "", "v0.0.1", "0.0.1"},
		{"go install between tags", "", "v0.0.2-0.20261125-abc+dirty", "0.0.2-0.20261125-abc+dirty"},
		{"go run", "", "(devel)", "dev"},
		{"no build info", "", "", "dev"},
	} {
		if got := pick(c.set, c.build); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}
