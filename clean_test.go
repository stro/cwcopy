package main

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"sort"
	"testing"
)

// fakeCwp builds just enough of a project file for the parser: the audio
// folder header and a fref table.
func fakeCwp(audioDir string, names ...string) []byte {
	b := []byte{0x01, 0x10}
	b = binary.LittleEndian.AppendUint32(b, uint32(len(audioDir)+1))
	b = append(b, audioDir...)
	b = append(b, 0)
	return append(b, frefTable(names...)...)
}

func TestPlanClean(t *testing.T) {
	dest := t.TempDir()
	write := func(rel string, data []byte) {
		p := filepath.Join(dest, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(`song\Audio\copied.wav`, nil)       // being copied: keep
	write(`song\Audio\old.wav`, nil)          // unreferenced: delete
	write(`song\Audio\x.wav.cwcopy-tmp`, nil) // leftover temp: delete
	write(`song\Audio\solo.wav`, nil)         // used by song-solo.cwp at dest: keep
	write(`song\Audio\shared.wav`, nil)       // used by root.cwp via .\song\Audio: keep
	write(`song\Audio\autosave.wav`, nil)     // only an auto-save uses it: delete
	write(`song\Audio\sub\deep.wav`, nil)     // subfolder: never touched
	write(`song\notes.txt`, nil)              // project folder: never touched
	write(`song\song-solo.cwp`, fakeCwp(`.\Audio`, "solo.wav"))
	write(`root.cwp`, fakeCwp(`.\song\Audio`, "shared.wav"))
	write(`song\Auto-save Copy of song.cwp`, fakeCwp(`.\Audio`, "autosave.wav"))
	write(`other\Audio\keep-me.wav`, nil) // not a destination of this run

	p := &plan{
		audioDir:     `C:\src\song\Audio`,
		destAudioDir: filepath.Join(dest, `song\Audio`),
		destCwp:      filepath.Join(dest, `song\song.cwp`),
		items: []item{
			{dst: filepath.Join(dest, `song\Audio\copied.wav`)},
			{dst: filepath.Join(dest, `song\song.cwp`)},
		},
	}
	dels, err := planClean([]*plan{p}, dest)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, d := range dels {
		got = append(got, d.name)
	}
	sort.Strings(got)
	want := []string{`song\Audio\autosave.wav`, `song\Audio\old.wav`, `song\Audio\x.wav.cwcopy-tmp`}
	if len(got) != len(want) {
		t.Fatalf("got %q, want %q", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %q, want %q", got, want)
		}
	}
}

func TestPlanCleanNeverSource(t *testing.T) {
	dir := t.TempDir()
	audio := filepath.Join(dir, "Audio")
	os.MkdirAll(audio, 0o755)
	os.WriteFile(filepath.Join(audio, "x.wav"), nil, 0o644)
	p := &plan{audioDir: audio, destAudioDir: audio, destCwp: filepath.Join(dir, "a.cwp")}
	dels, err := planClean([]*plan{p}, dir)
	if err != nil || len(dels) != 0 {
		t.Fatalf("dels %v, err %v", dels, err)
	}
}
