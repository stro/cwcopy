# cwcopy

Version 1.000

Copies a Cakewalk project (`.cwp`) together with only the audio files the
project actually references. Leftovers in the audio folder (deleted takes, old
bounces) are not copied.

```
cwcopy "C:\Cakewalk Projects\Song\Song.cwp" E:\
```

creates `E:\Song\Song.cwp` and `E:\Song\Audio\<referenced files>`.

```
cwcopy -r D:\Music\Album E:\
```

copies every project found under `D:\Music\Album` into `E:\Album`, keeping
the folder layout: `D:\Music\Album\01-Song\01-Song.cwp` becomes
`E:\Album\01-Song\01-Song.cwp`, with its audio, and so on. Like a single
project's folder, the source folder itself is recreated in the destination, so
`cwcopy -r 04-riff29 E:` copies to `E:\04-riff29\`. (A drive root as the
source, e.g. `-r D:\`, has no name, so its contents go straight into the
destination.) `Auto-save Copy of ...`
projects are skipped, and audio shared by several projects is copied once.

Options:

- `-r`, `--recursive`: copy all projects under a folder.
- `-s REGEX`, `--skip REGEX`: with `-r`, skip projects whose `.cwp` file name
  matches REGEX, ignoring case. The pattern can match anywhere in the name, so
  `-s "solo|demo"` skips `03-Song-solo.cwp`; anchor it (`^`, `$`, `\b`) when
  you need to. `-s` can be given more than once.
- `--clean`: after copying, delete files in the destination audio folders
  that no project at the destination references, such as old takes left from
  an earlier backup. Only the audio folders of the projects being copied are
  cleaned: files directly in them, never subfolders, project folders or
  anything else. A file is kept if any other project under the destination
  folder uses that audio folder and references it, so cleaning after `-s solo`
  does not break a solo project that is already there. Auto-save copies don't
  protect files. Nothing is deleted if any copy failed. Run it with `-n` first
  to see the list.
- `-n`, `--dry-run`: list what would be copied, without copying anything.
- `-f`, `--force`: copy every file, even ones that are already up to date.
- `-V`, `--version`: show the version.

Files that already exist at the destination with the same size and timestamp
are skipped, so an interrupted copy resumes when you run it again. Each file is
written to a `*.cwcopy-tmp` file and renamed only when complete. The `.cwp` is
copied last. Exit code: 0 on success, 1 if a referenced file was missing or
failed to copy, 2 for usage errors.

Build: `go build -buildvcs=false -ldflags "-s -w" -o cwcopy.exe .` (standard library only).
A Perl version with the same behaviour is in `cwcopy.pl`.

## How references are found

The `.cwp` format is undocumented. These structures were found by inspecting
projects saved by Cakewalk 28.x and 29.x:

- **Audio folder**: stored near the start of the file as `01 10`, a u32le
  length, then a NUL-terminated path (normally `.\Audio`).
- **Referenced audio**: a table tagged `fref`: a u32le count, then for each
  entry a u32le length, the NUL-terminated file name (relative to the audio
  folder) and an unknown u32le. In all of the sample projects, this table
  listed exactly the files in use and none of the leftovers.

Names that point outside the project folder (absolute paths) produce a warning
and are not copied, because the copied project would still refer to the
original location.
