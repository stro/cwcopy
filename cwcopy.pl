#!/usr/bin/perl
# cwcopy.pl - copy Cakewalk projects (.cwp) with only the audio files they reference.
#
#   perl cwcopy.pl [-n] [-f] <project.cwp> <destination folder>
#   perl cwcopy.pl -r [-n] [-f] <folder> <destination folder>
#
# Same behaviour as cwcopy.exe; see README.md. File names are passed to the
# Windows ANSI APIs as stored in the project, so no code page conversion is
# needed here.
use strict;
use warnings;
use File::Basename qw(basename dirname);
use File::Find;
use File::Path qw(make_path);
use File::Spec;
use Time::HiRes qw(time);

our $VERSION = '1.000';

$| = 1;

my ($recursive, $dry, $force, $clean, @pos, @skips) = (0, 0, 0, 0);
while (@ARGV) {
    local $_ = shift @ARGV;
    if    (/^(?:-s|--skip)=(.*)$/s)       { push @skips, $1 }
    elsif (/^(-s|--skip)$/i)              { @ARGV or do { warn "cwcopy: $_ needs a regular expression\n"; exit 2 };
                                            push @skips, shift @ARGV }
    elsif (/^(-r|--recursive|\/r)$/i)     { $recursive = 1 }
    elsif (/^--clean$/i)                  { $clean = 1 }
    elsif (/^(-n|--dry-run|\/n)$/i)       { $dry = 1 }
    elsif (/^(-f|--force|\/f)$/i)         { $force = 1 }
    elsif (/^(-v|--version)$/i)           { print "cwcopy.pl $VERSION\n"; exit 0 }
    elsif (/^(-h|--help|\/\?)$/)          { usage(0) }
    elsif (/^-./)                         { warn "cwcopy: unknown option $_\n"; usage(2) }
    else                                  { push @pos, $_ }
}
usage(2) unless @pos == 2;
my $skip_re;
if (@skips) {
    $skip_re = eval { my $p = join '|', map "(?:$_)", @skips; qr/$p/i }
        or do { warn "cwcopy: bad -s pattern: $@"; exit 2 };
}

sub usage {
    print "cwcopy.pl $VERSION - copy Cakewalk projects with only the audio files they reference\n\n";
    print <<'EOT';
Usage: perl cwcopy.pl [--clean] [-n|--dry-run] [-f|--force] <project.cwp> <destination folder>
       perl cwcopy.pl -r [-s REGEX]... [--clean] [-n] [-f] <folder> <destination folder>

  perl cwcopy.pl "C:\Cakewalk Projects\Song\Song.cwp" E:\
copies Song.cwp to E:\Song\ and the referenced audio to E:\Song\Audio\.

  perl cwcopy.pl -r D:\Music\Album E:\
copies every project under D:\Music\Album into E:\Album, keeping the layout
(D:\Music\Album\01-Song\01-Song.cwp -> E:\Album\01-Song\01-Song.cwp).
"Auto-save Copy of ..." projects are skipped. With -r, -s REGEX also skips
projects whose .cwp file name matches REGEX (case-insensitive), e.g.
  perl cwcopy.pl -r -s "solo|demo" D:\Music\Album E:\

Files already present with the same size and time are skipped.

--clean then deletes files in the destination audio folders that no project
at the destination references (only those folders; try it with -n first).

-V or --version shows the version.
EOT
    exit $_[0];
}

my ($src_arg, $dest_root) = @pos;
for ($src_arg, $dest_root) { $_ .= '\\' if /^[A-Za-z]:$/ }
my $src = File::Spec->canonpath(File::Spec->rel2abs($src_arg));
$dest_root = File::Spec->canonpath(File::Spec->rel2abs($dest_root));
-e $src or die "cwcopy: $src: not found\n";

my (@items, @problems, @plans);
if (!$recursive) {
    die "cwcopy: $src is a folder; use -r to copy all projects in it\n" if -d $src;
    my $proj_dir  = dirname($src);
    my $proj_name = basename($proj_dir);
    $proj_name = basename($src, '.cwp') if $proj_name eq '' || $proj_name =~ /[\\\/]$/;
    my $p = plan_project($src, File::Spec->catdir($dest_root, $proj_name));
    die "cwcopy: $p->{error}\n" if $p->{error};
    print "Note: -s only applies with -r; a project named directly is always copied.\n" if $skip_re;
    printf "Project:  %s (%s)\nAudio:    %s\nTarget:   %s\nReferenced audio files: %d\n\n",
        $src, human(-s $src), $p->{audio_dir}, $p->{dest_proj}, $p->{nrefs};
    @items = @{ $p->{items} };
    @problems = @{ $p->{problems} };
    push @plans, $p;
} else {
    die "cwcopy: $src is not a folder (-r takes a folder)\n" unless -d $src;
    my @cwps;
    find({ no_chdir => 1, wanted => sub {
        if (-d $_) {
            $File::Find::prune = 1 if lc File::Spec->canonpath($_) eq lc $dest_root && lc $_ ne lc $src;
            return;
        }
        my $b = basename($_);
        push @cwps, File::Spec->canonpath($_) if $b =~ /\.cwp$/i && $b !~ /^auto-save copy of /i;
    } }, $src);
    # Sort folder by folder (separator sorts first), as the Go version walks.
    my $key = sub { (my $k = lc shift) =~ tr{\\/}{\0\0}; $k };
    @cwps = map { $_->[1] } sort { $a->[0] cmp $b->[0] } map { [$key->($_), $_] } @cwps;
    die "cwcopy: no Cakewalk projects found under $src\n" unless @cwps;
    my $nskip = $skip_re ? grep { basename($_) =~ $skip_re } @cwps : 0;
    # The folder itself is recreated inside the destination (a drive root has
    # no name to recreate, so its contents go straight in).
    my $src_name = basename($src);
    my $target = $src_name eq '' || $src_name =~ /[\\\/:]$/ ? $dest_root : File::Spec->catdir($dest_root, $src_name);
    printf "Source:   %s\nTarget:   %s\nProjects: %d%s\n\n", $src, $target, @cwps - $nskip,
        $nskip ? " ($nskip skipped by -s)" : '';
    my %seen;
    for my $cwp (@cwps) {
        my $rel_cwp = File::Spec->abs2rel($cwp, $src);
        if ($skip_re && basename($cwp) =~ $skip_re) { printf "  %-50s skipped (-s)\n", $rel_cwp; next }
        my $rel_dir = File::Spec->abs2rel(dirname($cwp), $src);
        my $dest_proj = $rel_dir eq '.' ? $target : File::Spec->catdir($target, $rel_dir);
        my $p = plan_project($cwp, $dest_proj);
        if ($p->{error}) { push @problems, "$rel_cwp: $p->{error}"; next }
        printf "  %-50s %3d audio file(s)\n", $rel_cwp, $p->{nrefs};
        # Drop repeated destinations, e.g. audio shared by projects in one folder.
        push @items, grep { !$seen{lc $_->{dst}}++ } @{ $p->{items} };
        push @problems, @{ $p->{problems} };
        push @plans, $p;
    }
    print "\n";
}

# Lists the files to copy for one project: its referenced audio first, then
# the .cwp itself, so a project is only complete once it appears.
sub plan_project {
    my ($cwp, $dest_proj) = @_;
    my $data = do { open my $fh, '<:raw', $cwp or return { error => "$cwp: $!" }; local $/; <$fh> };
    my $proj_dir = dirname($cwp);
    return { error => "destination $dest_proj is the project's own folder" } if lc $dest_proj eq lc $proj_dir;
    my ($audio_dir, @names) = project_audio($cwp, \$data);

    my (@items, @problems);
    my $add = sub {
        my ($from, $to) = @_;
        my $name = File::Spec->abs2rel($to, $dest_root);
        push @items, { name => $name, src => $from, dst => $to };
    };
    for my $name (@names) {
        my $from = File::Spec->file_name_is_absolute($name) ? $name : File::Spec->catfile($audio_dir, $name);
        $from = File::Spec->canonpath($from);
        my $rel = within($proj_dir, $from);
        unless (defined $rel) {
            push @problems, "outside the project folder, not copied (the copy will still use it from there): $from";
            next;
        }
        unless (-f $from) { push @problems, "missing: $from"; next }
        $add->($from, File::Spec->catfile($dest_proj, $rel));
    }
    my $dest_cwp = File::Spec->catfile($dest_proj, basename($cwp));
    $add->($cwp, $dest_cwp);
    my $rel_audio = within($proj_dir, $audio_dir);
    return { items => \@items, problems => \@problems, audio_dir => $audio_dir,
             dest_proj => $dest_proj, dest_cwp => $dest_cwp, nrefs => scalar @names,
             dest_audio_dir => defined $rel_audio ? File::Spec->catdir($dest_proj, $rel_audio) : undef };
}

# Relative path of $path inside $dir, or undef if it is outside.
sub within {
    my ($dir, $path) = @_;
    my $rel = File::Spec->abs2rel($path, $dir);
    return undef if $rel =~ /^\.\.(\\|\/|$)/ || File::Spec->file_name_is_absolute($rel);
    return $rel;
}

# The audio folder of the project at $cwp (contents in $$dref) and the names
# of the audio files it references.
sub project_audio {
    my ($cwp, $dref) = @_;
    my $data = $$dref;
    my $proj_dir = dirname($cwp);

    # Audio folder from the header: 0x01 0x10, u32le length, NUL-terminated path.
    my $audio_dir = File::Spec->catdir($proj_dir, 'Audio');
    my $hdr = substr($data, 0, 4096);
    for (my $i = index($hdr, "\x01\x10"); $i >= 0 && $i + 6 <= length $hdr; $i = index($hdr, "\x01\x10", $i + 1)) {
        my $n = unpack 'V', substr($hdr, $i + 2, 4);
        next if $n < 2 || $n > 1024;
        my $s = substr($data, $i + 6, $n);
        next unless length($s) == $n && $s =~ /^([^\x00-\x1f<>"|?*]+)\x00$/;
        my $d = $1;
        next unless $d =~ /^(\.\.?\\|\\\\|[A-Za-z]:\\)/;
        $audio_dir = File::Spec->file_name_is_absolute($d) ? $d : File::Spec->catdir($proj_dir, $d);
        last;
    }
    $audio_dir = File::Spec->canonpath($audio_dir);

    # Referenced audio: "fref", u32le count, count * { u32le len, name\0, u32le }.
    my (@names, %seen);
    for (my $p = index($data, 'fref'); $p >= 0; $p = index($data, 'fref', $p + 1)) {
        my @list = parse_fref(\$data, $p) or next;
        for (@list) { push @names, $_ unless $seen{lc $_}++ }
    }
    return ($audio_dir, @names);
}

# --clean: files directly inside the destination audio folders of the copied
# projects that no project at the destination references. A file is kept if
# it is being copied now, or if any other project (not an auto-save copy)
# under the destination root uses that audio folder and references it.
sub plan_clean {
    my $key = sub { lc File::Spec->canonpath(shift) };
    my (%clean_dirs, %src_audio, %keep, %planned);
    for my $p (@plans) {
        $src_audio{ $key->($p->{audio_dir}) } = 1;
        $planned{ $key->($p->{dest_cwp}) } = 1;
        $keep{ $key->($_->{dst}) } = 1 for @{ $p->{items} };
    }
    for my $p (@plans) {
        my $d = $p->{dest_audio_dir};
        next if !defined $d || $src_audio{ $key->($d) } || !-d $d;   # never clean a source folder
        $clean_dirs{ $key->($d) } = $d;
    }
    return () unless %clean_dirs;

    my $error;
    my $sysdir = qr/^(?:System Volume Information|\$.*)$/i;
    find({ no_chdir => 1, preprocess => sub { grep { !(-d "$File::Find::dir/$_" && /$sysdir/) } @_ },
           wanted => sub {
        return if $error || -d $_;
        my $b = basename($_);
        return unless $b =~ /\.cwp$/i && $b !~ /^auto-save copy of /i;
        my $path = File::Spec->canonpath($_);
        return if $planned{ $key->($path) };
        my $data = do { open my $fh, '<:raw', $path or do { $error = "$path: $!"; return }; local $/; <$fh> };
        my ($audio_dir, @names) = project_audio($path, \$data);
        return unless $clean_dirs{ $key->($audio_dir) };
        $keep{ $key->(File::Spec->catfile($audio_dir, $_)) } = 1 for @names;
    } }, $dest_root);
    die "cwcopy: --clean needs to check every project under $dest_root: $error\n" if $error;

    my @dels;
    for my $dir (values %clean_dirs) {
        opendir my $dh, $dir or die "cwcopy: $dir: $!\n";
        for my $f (readdir $dh) {
            my $path = File::Spec->catfile($dir, $f);
            next if !-f $path || $keep{ $key->($path) };
            push @dels, { name => File::Spec->abs2rel($path, $dest_root), dst => $path, size => -s _ };
        }
        closedir $dh;
    }
    return sort { lc $a->{name} cmp lc $b->{name} } @dels;
}

sub parse_fref {
    my ($dref, $at) = @_;
    my $o = $at + 4;
    my $len = length $$dref;
    return if $o + 4 > $len;
    my $count = unpack 'V', substr($$dref, $o, 4);
    return if $count > 1 << 20;
    $o += 4;
    my @list;
    for (1 .. $count) {
        return if $o + 4 > $len;
        my $n = unpack 'V', substr($$dref, $o, 4);
        return if $n < 2 || $n > 32768 || $o + 8 + $n > $len;
        my $s = substr($$dref, $o + 4, $n);
        return unless $s =~ /^([^\x00-\x1f<>"|?*]+)\x00$/;
        push @list, $1;
        $o += 8 + $n;
    }
    return @list ? @list : ();
}

warn "warning: $_\n" for @problems;
warn "\n" if @problems;

my ($total, $ncopy, $nskip) = (0, 0, 0);
for my $it (@items) {
    my @st = stat $it->{src};
    @$it{qw(size mtime)} = @st[7, 9];
    my @dt = stat $it->{dst};
    # stat gives whole seconds and FAT rounds times up to 2 s, so allow 2.
    $it->{skip} = !$force && @dt && $dt[7] == $it->{size} && abs($dt[9] - $it->{mtime}) <= 2;
    if ($it->{skip}) { $nskip++ } else { $ncopy++; $total += $it->{size} }
}

my @dels = $clean ? plan_clean() : ();

if ($dry) {
    printf "  %-18s %10s  %s\n", ($_->{skip} ? 'skip (up to date)' : 'copy'), human($_->{size}), $_->{name} for @items;
    my $del_size = 0;
    for (@dels) { printf "  %-18s %10s  %s\n", 'delete (--clean)', human($_->{size}), $_->{name}; $del_size += $_->{size} }
    printf "\nWould copy %d file(s), %s; %d already up to date.\n", $ncopy, human($total), $nskip;
    printf "Would delete %d unreferenced file(s), %s.\n", scalar @dels, human($del_size) if $clean;
    exit(@problems ? 1 : 0);
}

my $is_tty = -t STDOUT;
my ($done, $idx, $failed, $last_line) = (0, 0, 0, 0);
my $start = time;
my $interrupted = 0;
local $SIG{INT} = sub { $interrupted = 1 };

for my $it (@items) {
    if ($it->{skip}) { line("  up to date  $it->{name}"); next }
    $idx++;
    print "[$idx/$ncopy] $it->{name} (" . human($it->{size}) . ")\n" unless $is_tty;
    my $before = $done;
    my $err = copy_file($it, $idx);
    if ($interrupted) { print "\n"; die "cwcopy: interrupted\n" }
    if ($err) { $done = $before; $failed++; line("  FAILED      $it->{name}: $err") }
    else      { line("  copied      $it->{name} (" . human($it->{size}) . ")") if $is_tty }
}
clear_status();

my $el = time - $start;
printf "\nCopied %d file(s), %s in %s%s; %d up to date.\n", $ncopy - $failed, human($done), dur($el),
    ($el > 0.05 && $done ? ', ' . human($done / $el) . '/s' : ''), $nskip;

my $del_failed = 0;
if ($clean) {
    if    ($failed) { print "Not cleaning: some files failed to copy.\n" }
    elsif (!@dels)  { print "Nothing to clean.\n" }
    else {
        print "\n";
        my ($n, $size) = (0, 0);
        for my $it (@dels) {
            if (unlink($it->{dst}) || !-e $it->{dst}) {
                print "  removed     $it->{name} (" . human($it->{size}) . ")\n";
                $n++; $size += $it->{size};
            } else {
                print "  FAILED      remove $it->{name}: $!\n";
                $del_failed++;
            }
        }
        printf "\nRemoved %d unreferenced file(s), %s.\n", $n, human($size);
    }
}

if ($failed || @problems || $del_failed) {
    warn sprintf "cwcopy: %d file(s) failed to copy, %d failed to delete, %d problem(s) reported above\n",
        $failed, $del_failed, scalar @problems;
    exit 1;
}
exit 0;

sub copy_file {
    my ($it, $idx) = @_;
    make_path(dirname($it->{dst}));
    my $tmp = "$it->{dst}.cwcopy-tmp";
    open my $in,  '<:raw', $it->{src} or return "$!";
    open my $out, '>:raw', $tmp       or return "$!";
    my ($fdone, $t) = (0, 0);
    while (1) {
        if ($interrupted) { close $out; unlink $tmp; return 'interrupted' }
        my $n = sysread $in, my $buf, 4 << 20;
        unless (defined $n) { my $e = "$!"; close $out; unlink $tmp; return $e }
        last if $n == 0;
        unless (print {$out} $buf) { my $e = "$!"; close $out; unlink $tmp; return $e }
        $fdone += $n;
        $done  += $n;
        if ($is_tty && time - $t > 0.1) { $t = time; status($it, $idx, $fdone) }
    }
    close $in;
    unless (close $out) { my $e = "$!"; unlink $tmp; return $e }
    utime $it->{mtime}, $it->{mtime}, $tmp;
    unlink $it->{dst} if -e $it->{dst};
    rename $tmp, $it->{dst} or return "$!";
    return;
}

# Single status line: [i/n] name  file% | total bar  total%  speed  ETA
sub status {
    my ($it, $idx, $fdone) = @_;
    my $el = time - $start;
    my $bps = $el > 0.5 ? $done / $el : 0;
    my $w = 20;
    my $f = $total ? int($done * $w / $total) : $w;
    my $s = sprintf "[%d/%d] %3d%% [%s%s] %3d%%%s  %s", $idx, $ncopy,
        $it->{size} ? int($fdone * 100 / $it->{size}) : 100,
        '#' x $f, '-' x ($w - $f), $total ? int($done * 100 / $total) : 100,
        ($bps ? sprintf('  %s/s ETA %s', human($bps), dur(($total - $done) / $bps)) : ''),
        $it->{name};
    $s = substr($s, 0, 78) if length $s > 78;
    print "\r$s" . (' ' x ($last_line - length $s > 0 ? $last_line - length $s : 0));
    $last_line = length $s;
}

sub clear_status { if ($last_line) { print "\r" . (' ' x $last_line) . "\r"; $last_line = 0 } }
sub line { clear_status(); print "$_[0]\n" }

sub human {
    my $n = shift;
    return "$n B" if $n < 1024;
    my $i = -1;
    while ($n >= 1024 && $i < 5) { $n /= 1024; $i++ }
    return sprintf '%.1f %sB', $n, (qw(K M G T P E))[$i];
}

sub dur {
    my $s = int(shift() + 0.5);
    return $s >= 3600 ? sprintf('%d:%02d:%02d', $s / 3600, $s / 60 % 60, $s % 60) : sprintf('%d:%02d', $s / 60, $s % 60);
}
