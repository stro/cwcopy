package main

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestFindProjects(t *testing.T) {
	root := t.TempDir()
	files := []string{
		"solo.cwp",
		`01-a\01-a.cwp`,
		`01-a\Auto-save Copy of 01-a.cwp`,
		`01-a\01-a.cwp.~2025-10-25-23-18-35-197`,
		`01-a\Audio\x.wav`,
		`02-b\Drums\AUTO-SAVE COPY OF drums.cwp`,
		`02-b\nested\inner.CWP`,
		`backup\01-a\01-a.cwp`, // destination inside the source: skipped
	}
	for _, f := range files {
		p := filepath.Join(root, f)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got, problems := findProjects(root, filepath.Join(root, "backup"))
	if len(problems) > 0 {
		t.Fatalf("problems: %v", problems)
	}
	for i := range got {
		got[i], _ = filepath.Rel(root, got[i])
	}
	want := []string{`01-a\01-a.cwp`, `02-b\nested\inner.CWP`, "solo.cwp"}
	for i := range want {
		want[i] = filepath.FromSlash(filepath.ToSlash(want[i]))
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestDedupe(t *testing.T) {
	in := []item{{dst: `E:\a\Audio\x.wav`}, {dst: `E:\a\a.cwp`}, {dst: `e:\A\audio\X.WAV`}, {dst: `E:\a\b.cwp`}}
	got := dedupe(in)
	if len(got) != 3 || got[2].dst != `E:\a\b.cwp` {
		t.Fatalf("got %+v", got)
	}
}

func TestRecursiveTarget(t *testing.T) {
	for _, c := range []struct{ src, dest, want string }{
		{`D:\Music\04-riff29`, `E:\`, `E:\04-riff29`},
		{`D:\Music\Album`, `E:\Backup`, `E:\Backup\Album`},
		{`D:\`, `E:\`, `E:\`},
	} {
		if got := recursiveTarget(c.src, c.dest); got != c.want {
			t.Errorf("recursiveTarget(%q, %q) = %q, want %q", c.src, c.dest, got, c.want)
		}
	}
}
