// cwcopy copies a Cakewalk project (.cwp) together with the audio files it
// actually references, leaving out unreferenced leftovers in the audio folder.
//
//	cwcopy [-n] [-f] <project.cwp> <destination folder>
//	cwcopy -r [-n] [-f] <folder> <destination folder>
//
// "cwcopy C:\Cakewalk Projects\Song\Song.cwp E:\" creates
// E:\Song\Song.cwp and E:\Song\Audio\<referenced files>;
// "cwcopy -r D:\Music\Album E:\" creates E:\Album\<projects>.
package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// version is the program version, shown by -V and in the help text.
const version = "1.000"

const usage = "cwcopy " + version + ` - copy Cakewalk projects with only the audio files they reference

Usage:
  cwcopy [options] <project.cwp> <destination folder>
  cwcopy -r [options] <folder> <destination folder>

The project folder is recreated inside the destination folder:
  cwcopy "C:\Cakewalk Projects\Song\Song.cwp" E:\
copies Song.cwp to E:\Song\Song.cwp and the referenced audio
to E:\Song\Audio\.

With -r, every project found under <folder> is copied; <folder> itself is
recreated inside the destination folder, keeping the layout below it:
  cwcopy -r D:\Music\Album E:\
copies D:\Music\Album\01-Song\01-Song.cwp to E:\Album\01-Song\01-Song.cwp
(with its audio), and so on. "Auto-save Copy of ..." projects are skipped.
To leave out more projects, give -s with a regular expression matched
(ignoring case) against the .cwp file name:
  cwcopy -r -s "solo|demo" D:\Music\Album E:\

Files already at the destination with the same size and modification time
are skipped, so an interrupted copy can be resumed by running it again.

Options:
  -r, --recursive copy all projects under a folder
  -s, --skip RE   with -r, skip projects whose file name matches RE
                  (case-insensitive; may be given more than once)
  --clean         after copying, delete files in the destination audio
                  folders that no project at the destination references
                  (only those folders, never subfolders; try with -n first)
  -n, --dry-run   list what would be copied, copy nothing
  -f, --force     copy every file, even ones that look up to date
  -V, --version   show the version
  -h, --help      show this help
`

type item struct {
	name string // display name, relative to the destination root
	src  string
	dst  string
	size int64
	mod  time.Time
	skip bool // already up to date
}

type options struct {
	recursive, dryRun, force, clean bool
	skip                            *regexp.Regexp // project file names to leave out with -r
}

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	var opt options
	var pos, skips []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		// -s <regex>, --skip <regex>, -s=<regex>, --skip=<regex>
		if k, v, ok := strings.Cut(a, "="); ok && (k == "-s" || k == "--skip") {
			skips = append(skips, v)
			continue
		}
		switch strings.ToLower(a) {
		case "-s", "--skip":
			if i+1 >= len(args) {
				fmt.Fprintf(os.Stderr, "cwcopy: %s needs a regular expression\n", a)
				return 2
			}
			i++
			skips = append(skips, args[i])
		case "-r", "--recursive", "/r":
			opt.recursive = true
		case "--clean":
			opt.clean = true
		case "-n", "--dry-run", "/n":
			opt.dryRun = true
		case "-f", "--force", "/f":
			opt.force = true
		case "-v", "--version":
			fmt.Println("cwcopy " + version)
			return 0
		case "-h", "--help", "/?", "-?":
			fmt.Print(usage)
			return 0
		default:
			if strings.HasPrefix(a, "-") && len(a) > 1 {
				fmt.Fprintf(os.Stderr, "cwcopy: unknown option %s\n\n%s", a, usage)
				return 2
			}
			pos = append(pos, a)
		}
	}
	if len(pos) != 2 {
		fmt.Fprint(os.Stderr, usage)
		return 2
	}
	if len(skips) > 0 {
		re, err := regexp.Compile("(?i)(?:" + strings.Join(skips, ")|(?:") + ")")
		if err != nil {
			fmt.Fprintf(os.Stderr, "cwcopy: bad -s pattern: %v\n", err)
			return 2
		}
		opt.skip = re
	}
	if err := cwcopy(pos[0], pos[1], opt); err != nil {
		if errors.Is(err, errInterrupted) {
			fmt.Fprintln(os.Stderr, "\ncwcopy: interrupted")
			return 130
		}
		fmt.Fprintf(os.Stderr, "cwcopy: %v\n", err)
		return 1
	}
	return 0
}

var errInterrupted = errors.New("interrupted")

var driveOnly = regexp.MustCompile(`^[A-Za-z]:$`)

func absPath(p string) (string, error) {
	// "E:" means the current directory on E: to Windows; the user means E:\.
	if driveOnly.MatchString(p) {
		p += `\`
	}
	return filepath.Abs(p)
}

func cwcopy(srcArg, destArg string, opt options) error {
	src, err := absPath(srcArg)
	if err != nil {
		return err
	}
	destRoot, err := absPath(destArg)
	if err != nil {
		return err
	}
	fi, err := os.Stat(src)
	if err != nil {
		return err
	}

	var items []item
	var problems []string
	var plans []*plan

	if !opt.recursive {
		if fi.IsDir() {
			return fmt.Errorf("%s is a folder; use -r to copy all projects in it", src)
		}
		projDir := filepath.Dir(src)
		projName := filepath.Base(projDir)
		if projName == "" || projName == "." || strings.HasSuffix(projName, `\`) || strings.HasSuffix(projName, "/") {
			projName = strings.TrimSuffix(filepath.Base(src), filepath.Ext(src))
		}
		p, err := planProject(src, filepath.Join(destRoot, projName), destRoot)
		if err != nil {
			return err
		}
		if opt.skip != nil {
			fmt.Println("Note: -s only applies with -r; a project named directly is always copied.")
		}
		fmt.Printf("Project:  %s (%s)\n", src, humanBytes(p.cwpSize))
		fmt.Printf("Audio:    %s\n", p.audioDir)
		fmt.Printf("Target:   %s\n", p.destProj)
		fmt.Printf("Referenced audio files: %d\n\n", p.nRefs)
		items, problems = p.items, p.problems
		plans = append(plans, p)
	} else {
		if !fi.IsDir() {
			return fmt.Errorf("%s is not a folder (-r takes a folder)", src)
		}
		cwps, walkProblems := findProjects(src, destRoot)
		problems = append(problems, walkProblems...)
		if len(cwps) == 0 {
			return fmt.Errorf("no Cakewalk projects found under %s", src)
		}
		target := recursiveTarget(src, destRoot)
		fmt.Printf("Source:   %s\n", src)
		fmt.Printf("Target:   %s\n", target)
		var nSkip int
		if opt.skip != nil {
			for _, cwp := range cwps {
				if opt.skip.MatchString(filepath.Base(cwp)) {
					nSkip++
				}
			}
		}
		if nSkip > 0 {
			fmt.Printf("Projects: %d (%d skipped by -s)\n\n", len(cwps)-nSkip, nSkip)
		} else {
			fmt.Printf("Projects: %d\n\n", len(cwps))
		}
		for _, cwp := range cwps {
			relCwp, _ := filepath.Rel(src, cwp)
			if opt.skip != nil && opt.skip.MatchString(filepath.Base(cwp)) {
				fmt.Printf("  %-50s skipped (-s)\n", relCwp)
				continue
			}
			rel, _ := filepath.Rel(src, filepath.Dir(cwp))
			p, err := planProject(cwp, filepath.Join(target, rel), destRoot)
			if err != nil {
				problems = append(problems, fmt.Sprintf("%s: %v", relCwp, err))
				continue
			}
			fmt.Printf("  %-50s %3d audio file(s)\n", relCwp, p.nRefs)
			items = append(items, p.items...)
			problems = append(problems, p.problems...)
			plans = append(plans, p)
		}
		fmt.Println()
		items = dedupe(items)
	}

	var dels []item
	if opt.clean {
		var err error
		if dels, err = planClean(plans, destRoot); err != nil {
			return err
		}
	}
	return execute(items, dels, problems, opt)
}

// recursiveTarget is where -r copies the folder src: like the project folder
// of a single project, the folder itself is recreated inside destRoot, so
// "-r D:\Music\04-riff29 E:" copies to E:\04-riff29. A drive root as the
// source has no name to recreate; its contents go straight into destRoot.
func recursiveTarget(src, destRoot string) string {
	name := filepath.Base(src)
	if name == "" || name == "." || strings.HasSuffix(name, `\`) || strings.HasSuffix(name, "/") {
		return destRoot
	}
	return filepath.Join(destRoot, name)
}

type plan struct {
	destProj     string
	audioDir     string // source audio folder
	destAudioDir string // its counterpart at the destination; "" if outside the project
	destCwp      string
	cwpSize      int64
	nRefs        int
	items        []item
	problems     []string
}

// projectAudio returns the audio folder of the project at cwp (whose file
// contents are data) and the names of the audio files it references.
func projectAudio(cwp string, data []byte) (audioDir string, names [][]byte) {
	projDir := filepath.Dir(cwp)
	audioDir = filepath.Join(projDir, "Audio")
	if raw := ParseAudioDir(data); raw != nil {
		s := decodeName(raw)
		if filepath.IsAbs(s) {
			audioDir = filepath.Clean(s)
		} else {
			audioDir = filepath.Join(projDir, s)
		}
	}
	names, _ = ParseAudioRefs(data)
	return audioDir, names
}

// within reports whether path lies inside dir (or is dir), returning the
// relative path.
func within(dir, path string) (string, bool) {
	rel, err := filepath.Rel(dir, path)
	if err != nil || rel == ".." || strings.HasPrefix(rel, `..\`) || strings.HasPrefix(rel, "../") || filepath.IsAbs(rel) {
		return "", false
	}
	return rel, true
}

// planProject lists the files to copy for one project: its referenced audio
// first, then the .cwp itself, so a project is only complete once it appears.
func planProject(cwp, destProj, destRoot string) (*plan, error) {
	cwpInfo, err := os.Stat(cwp)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(cwp)
	if err != nil {
		return nil, err
	}
	projDir := filepath.Dir(cwp)
	if strings.EqualFold(filepath.Clean(destProj), filepath.Clean(projDir)) {
		return nil, fmt.Errorf("destination %s is the project's own folder", destProj)
	}

	audioDir, names := projectAudio(cwp, data)
	p := &plan{destProj: destProj, audioDir: audioDir, cwpSize: cwpInfo.Size(), nRefs: len(names),
		destCwp: filepath.Join(destProj, filepath.Base(cwp))}
	if rel, ok := within(projDir, audioDir); ok {
		p.destAudioDir = filepath.Join(destProj, rel)
	}

	add := func(src, dst string, fi os.FileInfo) {
		name, err := filepath.Rel(destRoot, dst)
		if err != nil {
			name = dst
		}
		p.items = append(p.items, item{name: name, src: src, dst: dst, size: fi.Size(), mod: fi.ModTime()})
	}
	for _, raw := range names {
		src := resolveName(audioDir, raw)
		rel, ok := within(projDir, src)
		if !ok {
			p.problems = append(p.problems, fmt.Sprintf("outside the project folder, not copied (the copy will still use it from there): %s", src))
			continue
		}
		fi, err := os.Stat(src)
		if err != nil {
			p.problems = append(p.problems, fmt.Sprintf("missing: %s", src))
			continue
		}
		add(src, filepath.Join(destProj, rel), fi)
	}
	add(cwp, filepath.Join(destProj, filepath.Base(cwp)), cwpInfo)
	return p, nil
}

// isAutoSave reports whether name is one of Cakewalk's auto-save copies.
func isAutoSave(name string) bool {
	return strings.HasPrefix(strings.ToLower(name), "auto-save copy of ")
}

// findProjects returns all .cwp files under root in lexical order, skipping
// auto-save copies and the destination folder if it lies inside root.
func findProjects(root, destRoot string) (cwps, problems []string) {
	filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			problems = append(problems, fmt.Sprintf("cannot read %s: %v", path, err))
			if d != nil && d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			if path != root && strings.EqualFold(filepath.Clean(path), filepath.Clean(destRoot)) {
				return fs.SkipDir
			}
			return nil
		}
		if strings.EqualFold(filepath.Ext(path), ".cwp") && !isAutoSave(d.Name()) {
			cwps = append(cwps, path)
		}
		return nil
	})
	return cwps, problems
}

// dedupe drops repeated destinations, e.g. audio shared by two projects in
// the same folder, keeping the first occurrence.
func dedupe(items []item) []item {
	seen := map[string]bool{}
	out := items[:0]
	for _, it := range items {
		k := strings.ToLower(filepath.Clean(it.dst))
		if seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, it)
	}
	return out
}

func execute(items, dels []item, problems []string, opt options) error {
	for _, p := range problems {
		fmt.Fprintf(os.Stderr, "warning: %s\n", p)
	}
	if len(problems) > 0 {
		fmt.Fprintln(os.Stderr)
	}

	var toCopy int64
	var nCopy, nSkip int
	for i := range items {
		it := &items[i]
		if !opt.force && upToDate(it.dst, it.size, it.mod) {
			it.skip = true
			nSkip++
		} else {
			toCopy += it.size
			nCopy++
		}
	}

	if opt.dryRun {
		for _, it := range items {
			state := "copy"
			if it.skip {
				state = "skip (up to date)"
			}
			fmt.Printf("  %-18s %10s  %s\n", state, humanBytes(it.size), it.name)
		}
		var delSize int64
		for _, it := range dels {
			fmt.Printf("  %-18s %10s  %s\n", "delete (--clean)", humanBytes(it.size), it.name)
			delSize += it.size
		}
		fmt.Printf("\nWould copy %d file(s), %s; %d already up to date.\n", nCopy, humanBytes(toCopy), nSkip)
		if opt.clean {
			fmt.Printf("Would delete %d unreferenced file(s), %s.\n", len(dels), humanBytes(delSize))
		}
		if len(problems) > 0 {
			return fmt.Errorf("%d problem(s), see warnings above", len(problems))
		}
		return nil
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	prog := newProgress(os.Stdout, toCopy, nCopy)
	start := time.Now()
	idx := 0
	var failed int
	for _, it := range items {
		if it.skip {
			prog.Logf("  up to date  %s", it.name)
			continue
		}
		idx++
		prog.StartFile(idx, it.name, it.size)
		if err := copyFile(ctx, it, prog); err != nil {
			prog.Rewind()
			if errors.Is(err, errInterrupted) {
				prog.Finish()
				return err
			}
			prog.Logf("  FAILED      %s: %v", it.name, err)
			failed++
			continue
		}
		if prog.ansi {
			prog.Logf("  copied      %s (%s)", it.name, humanBytes(it.size))
		}
	}
	prog.Finish()

	el := time.Since(start)
	rate := ""
	if s := el.Seconds(); s > 0.05 && prog.done > 0 {
		rate = fmt.Sprintf(", %s/s", humanBytes(int64(float64(prog.done)/s)))
	}
	fmt.Printf("\nCopied %d file(s), %s in %s%s; %d up to date.\n",
		nCopy-failed, humanBytes(prog.done), fmtDuration(el), rate, nSkip)

	var delErrs []error
	if opt.clean {
		switch {
		case failed > 0:
			fmt.Println("Not cleaning: some files failed to copy.")
		case len(dels) == 0:
			fmt.Println("Nothing to clean.")
		default:
			fmt.Println()
			n, size, errs := removeFiles(dels, prog)
			delErrs = errs
			fmt.Printf("\nRemoved %d unreferenced file(s), %s.\n", n, humanBytes(size))
		}
	}

	if failed > 0 || len(problems) > 0 || len(delErrs) > 0 {
		return fmt.Errorf("%d file(s) failed to copy, %d failed to delete, %d problem(s) reported above",
			failed, len(delErrs), len(problems))
	}
	return nil
}
