package main

import (
	"bytes"
	"encoding/binary"
	"testing"
)

func frefTable(names ...string) []byte {
	var b bytes.Buffer
	b.WriteString("fref")
	binary.Write(&b, binary.LittleEndian, uint32(len(names)))
	for _, n := range names {
		binary.Write(&b, binary.LittleEndian, uint32(len(n)+1))
		b.WriteString(n)
		b.WriteByte(0)
		binary.Write(&b, binary.LittleEndian, uint32(0))
	}
	return b.Bytes()
}

func TestParseAudioRefs(t *testing.T) {
	var data []byte
	data = append(data, []byte("junk fref\x05\x00\x00\x00 not a table ")...)
	data = append(data, frefTable("Song, Bass (2).wav", "Kick (Bounced, 86).wav", "song, BASS (2).wav")...)
	data = append(data, []byte("more junk")...)

	got, found := ParseAudioRefs(data)
	if !found {
		t.Fatal("fref table not found")
	}
	want := []string{"Song, Bass (2).wav", "Kick (Bounced, 86).wav"}
	if len(got) != len(want) {
		t.Fatalf("got %d names %q, want %q", len(got), got, want)
	}
	for i := range want {
		if string(got[i]) != want[i] {
			t.Errorf("name %d = %q, want %q", i, got[i], want[i])
		}
	}
}

func TestParseAudioRefsNone(t *testing.T) {
	if names, found := ParseAudioRefs([]byte("no table here")); found || len(names) != 0 {
		t.Fatalf("got %q, %v", names, found)
	}
}

func TestParseAudioDir(t *testing.T) {
	// Header bytes as found in a real project.
	hdr := []byte("\x00\x00\x00\x01\x00\x01\x10\x08\x00\x00\x00.\\Audio\x00\x10\x00")
	if got := string(ParseAudioDir(hdr)); got != `.\Audio` {
		t.Fatalf("got %q", got)
	}
	if got := ParseAudioDir([]byte("nothing")); got != nil {
		t.Fatalf("got %q", got)
	}
}
