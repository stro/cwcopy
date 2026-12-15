//go:build !windows

package main

import "os"

func setupConsole(f *os.File) (isTerm, ansi bool) {
	fi, err := f.Stat()
	if err != nil || fi.Mode()&os.ModeCharDevice == 0 {
		return false, false
	}
	return true, true
}

func termWidth(f *os.File) int { return 80 }

// decodeANSI falls back to Latin-1 off Windows.
func decodeANSI(b []byte) (string, bool) {
	r := make([]rune, len(b))
	for i, c := range b {
		r[i] = rune(c)
	}
	return string(r), true
}
