package main

import (
	"bytes"
	"encoding/binary"
)

// Cakewalk .cwp parsing.
//
// The format is undocumented; what is used here was established empirically
// from projects saved by Cakewalk by BandLab / Sonar (versions 28.x - 29.x):
//
//   - The project's audio folder (normally ".\Audio") is stored near the start
//     of the file as a tagged string: 0x01 0x10, u32le length (including the
//     terminating NUL), then the bytes of the path.
//
//   - The list of audio files actually referenced by the project is stored in
//     a "fref" table:
//
//         "fref"  u32le count
//         count * { u32le len, len bytes (name, NUL-terminated), u32le unknown }
//
//     Names are relative to the project's audio folder. Files left over in the
//     audio folder (deleted takes, old bounces, ...) are not in this table.

// maxNameLen bounds a single file name entry; anything larger means we are not
// looking at a real fref table.
const maxNameLen = 32 * 1024

// maxRefs bounds the entry count of a fref table for the same reason.
const maxRefs = 1 << 20

// parseFrefAt tries to decode a fref table whose tag starts at data[at].
// It returns ok=false if the bytes there do not form a well-formed table.
func parseFrefAt(data []byte, at int) (names [][]byte, ok bool) {
	o := at + 4
	if o+4 > len(data) {
		return nil, false
	}
	count := binary.LittleEndian.Uint32(data[o:])
	o += 4
	if count > maxRefs {
		return nil, false
	}
	for i := uint32(0); i < count; i++ {
		if o+4 > len(data) {
			return nil, false
		}
		n := int(binary.LittleEndian.Uint32(data[o:]))
		o += 4
		if n < 2 || n > maxNameLen || o+n+4 > len(data) {
			return nil, false
		}
		s := data[o : o+n]
		if s[n-1] != 0 || !isNameBytes(s[:n-1]) {
			return nil, false
		}
		names = append(names, s[:n-1])
		o += n + 4 // name + trailing u32
	}
	return names, true
}

// isNameBytes reports whether b looks like a file name: no control characters
// and no characters Windows forbids in names (path separators and ':' allowed).
func isNameBytes(b []byte) bool {
	for _, c := range b {
		if c < 0x20 || c == '<' || c == '>' || c == '"' || c == '|' || c == '?' || c == '*' {
			return false
		}
	}
	return true
}

// ParseAudioRefs returns the names of all audio files referenced by the
// project, in file order, without duplicates. found reports whether any fref
// table was present (projects without audio clips have none).
func ParseAudioRefs(data []byte) (names [][]byte, found bool) {
	seen := map[string]bool{}
	tag := []byte("fref")
	for off := 0; ; {
		i := bytes.Index(data[off:], tag)
		if i < 0 {
			break
		}
		at := off + i
		if list, ok := parseFrefAt(data, at); ok {
			found = true
			for _, n := range list {
				k := string(bytes.ToLower(n))
				if !seen[k] {
					seen[k] = true
					names = append(names, n)
				}
			}
		}
		off = at + 1
	}
	return names, found
}

// ParseAudioDir returns the project's audio folder as stored in the header
// (e.g. ".\Audio"), or nil if it cannot be found.
func ParseAudioDir(data []byte) []byte {
	limit := len(data)
	if limit > 4096 {
		limit = 4096
	}
	for i := 0; i+6 <= limit; i++ {
		if data[i] != 0x01 || data[i+1] != 0x10 {
			continue
		}
		n := int(binary.LittleEndian.Uint32(data[i+2:]))
		if n < 2 || n > 1024 || i+6+n > len(data) {
			continue
		}
		s := data[i+6 : i+6+n]
		if s[n-1] != 0 || bytes.IndexByte(s[:n-1], 0) >= 0 || !isNameBytes(s[:n-1]) {
			continue
		}
		if looksLikeDir(s[:n-1]) {
			return s[:n-1]
		}
	}
	return nil
}

func looksLikeDir(s []byte) bool {
	switch {
	case bytes.HasPrefix(s, []byte(`.\`)), bytes.HasPrefix(s, []byte(`..\`)), bytes.HasPrefix(s, []byte(`\\`)):
		return true
	case len(s) >= 3 && s[1] == ':' && s[2] == '\\' && isLetter(s[0]):
		return true
	}
	return false
}

func isLetter(c byte) bool { return c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' }
