package main

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"time"
	"unicode/utf8"
)

// decodeName converts a name stored in the project to a Go string. Cakewalk
// writes names in the ANSI code page; plain ASCII needs no conversion.
func decodeName(b []byte) string {
	ascii := true
	for _, c := range b {
		if c >= 0x80 {
			ascii = false
			break
		}
	}
	if ascii {
		return string(b)
	}
	if s, ok := decodeANSI(b); ok {
		return s
	}
	return string(b)
}

// resolveName finds the file for a referenced name. Non-ASCII names are tried
// as ANSI first and as UTF-8 second, in case newer versions store UTF-8.
func resolveName(audioDir string, raw []byte) string {
	cands := []string{decodeName(raw)}
	if utf8.Valid(raw) && string(raw) != cands[0] {
		cands = append(cands, string(raw))
	}
	var paths []string
	for _, c := range cands {
		p := c
		if !filepath.IsAbs(c) {
			p = filepath.Join(audioDir, c)
		}
		paths = append(paths, filepath.Clean(p))
	}
	for _, p := range paths {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return paths[0]
}

// upToDate reports whether dst exists with the given size and a modification
// time within 2 s (FAT/exFAT drives store times coarsely).
func upToDate(dst string, size int64, mod time.Time) bool {
	fi, err := os.Stat(dst)
	if err != nil || fi.IsDir() || fi.Size() != size {
		return false
	}
	d := fi.ModTime().Sub(mod)
	return d > -2*time.Second && d < 2*time.Second
}

// copyFile copies through a temporary file that is renamed into place when
// complete, so an interrupted copy never leaves a truncated file behind.
func copyFile(ctx context.Context, it item, prog *progress) (err error) {
	if err := os.MkdirAll(filepath.Dir(it.dst), 0o755); err != nil {
		return err
	}
	in, err := os.Open(it.src)
	if err != nil {
		return err
	}
	defer in.Close()

	tmp := it.dst + ".cwcopy-tmp"
	out, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			out.Close()
			os.Remove(tmp)
		}
	}()

	buf := make([]byte, 4<<20)
	for {
		if ctx.Err() != nil {
			return errInterrupted
		}
		n, rerr := in.Read(buf)
		if n > 0 {
			if _, werr := out.Write(buf[:n]); werr != nil {
				return werr
			}
			prog.Add(int64(n))
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return rerr
		}
	}
	if err = out.Close(); err != nil {
		return err
	}
	if err = os.Chtimes(tmp, it.mod, it.mod); err != nil {
		return err
	}
	return os.Rename(tmp, it.dst)
}
