package layers

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/ouroboric-dev/gungnir/schema"
)

// Source reads one repository. The tests of the checks have one in memory.
type Source interface {
	// Read reads a commit, or the head of the default branch when commit is "". An error starts with the address and is
	// one line. Several goroutines call it at a time.
	Read(ctx context.Context, a schema.Address, commit string) (Level, error)
}

const (
	wide = "its object names are SHA-256, and only a repository with SHA-1 names is read"

	mostFiles    = 1000     // that the check reads
	mostBytes    = 10 << 20 // of one fetch, of a list of names, and of the files together
	longestPath  = 4096     // bytes; more is no path on Linux
	commandLimit = time.Minute
	layerLimit   = 2 * time.Minute
)

// gitSource reads repositories with git, each into a folder of its own that is removed at once. Nothing is checked out:
// the files are read as git objects.
type gitSource struct {
	timeout time.Duration // of each git command
	whole   time.Duration // of the reading of one layer
	blocks  int           // the limit on the size of a file that git writes, as sh counts: 512 bytes, or 1,024 in some

	mu   sync.Mutex
	tied []string // the variables that tie git to a repository, once this git has said which
}

// GitSource reads repositories with the git of the machine, over https and ssh alone.
func GitSource() Source { return newGitSource() }

func newGitSource() *gitSource {
	return &gitSource{timeout: commandLimit, whole: layerLimit, blocks: mostBytes / 512}
}

var (
	commitID     = regexp.MustCompile(`^[0-9a-f]{40}$`)
	wideID       = regexp.MustCompile(`^[0-9a-f]{64}$`)
	namesProgram = regexp.MustCompile(`(?i)^(https|ssh)::`)
	userInfo     = regexp.MustCompile(`([A-Za-z][A-Za-z0-9+.-]*://)[^/\s'"]*@`)
)

// layerFetch is the fetch of one layer.
type layerFetch struct {
	*gitSource
	dir     string // the folder of the fetch; the repository is git/ in it
	address schema.Address
	ssh     string // GIT_SSH_COMMAND for the fetch, or "" to leave it to git
}

func (s *gitSource) Read(ctx context.Context, a schema.Address, commit string) (level Level, err error) {
	defer func() {
		if err != nil { // a host's own words may stand in it
			level, err = Level{}, errors.New(onOneLine(a.String()+": "+err.Error()))
		}
	}()
	dir, err := os.MkdirTemp("", "gungnir-layer-")
	if err != nil {
		return Level{}, err
	}
	defer func() {
		left := os.RemoveAll(dir)
		for try := 0; left != nil && try < 50; try++ { // a child of git that was stopped may still write its last
			time.Sleep(10 * time.Millisecond)
			left = os.RemoveAll(dir)
		}
		if err == nil {
			err = left
		}
	}()
	limited, cancel := context.WithTimeout(ctx, s.whole)
	defer cancel()
	level, err = s.read(limited, dir, a, commit)
	if err != nil && ctx.Err() == nil && limited.Err() != nil {
		err = fmt.Errorf("it was not read within %s", s.whole)
	}
	return level, err
}

// read is Read in a folder that stays.
func (s *gitSource) read(ctx context.Context, dir string, a schema.Address, commit string) (Level, error) {
	level := Level{Name: a.Name(), Addr: a, Files: Files{}}
	what := commit
	switch {
	case commit == "":
		what = "HEAD"
	case wideID.MatchString(commit):
		return level, errors.New(wide)
	case !commitID.MatchString(commit):
		return level, fmt.Errorf("%q is not the ID of a commit", commit)
	}
	f := &layerFetch{gitSource: s, dir: dir, address: a}
	if _, err := f.local(ctx, "", "init", "-q", "--bare", "--template=", "--object-format=sha1"); err != nil {
		return level, err
	}
	if err := f.prepare(ctx); err != nil {
		return level, errors.New(userInfo.ReplaceAllString(err.Error(), "$1")) // it may repeat a setting
	}
	if err := f.fetch(ctx, what); err != nil {
		return level, err
	}
	id, err := f.local(ctx, "", "rev-parse", "--verify", "FETCH_HEAD^{commit}")
	if err != nil {
		return level, err
	}
	level.At = strings.TrimSpace(string(id))
	if commit != "" && level.At != commit {
		return level, fmt.Errorf("%s is not the ID of a commit", commit)
	}

	top, err := f.local(ctx, "", "ls-tree", "-z", level.At)
	if err != nil {
		return level, err
	}
	names, err := f.local(ctx, "", append([]string{"ls-tree", "-r", "-z", level.At, "--"}, atTop...)...)
	if err != nil {
		return level, err
	}
	blobs, err := level.list(string(top), string(names))
	if err != nil || len(blobs) == 0 {
		return level, err
	}
	if len(blobs) > mostFiles {
		return level, errors.New("holds more than 1,000 files that the check reads")
	}

	paths := sortedKeys(blobs)
	var ids []string
	for _, path := range paths {
		ids = append(ids, blobs[path])
	}
	slices.Sort(ids)
	ids = slices.Compact(ids) // two files may be one object
	if err := f.fetch(ctx, ids...); err != nil {
		return level, err
	}
	objects, err := f.objects(ctx, ids, paths, blobs)
	if err != nil {
		return level, err
	}
	for _, path := range paths {
		level.Files[path] = objects[blobs[path]]
	}
	level.Pins, err = f.pins(ctx, level)
	return level, err
}

// pins finds the commits of the submodules in the folders of the commit, which came with the first fetch. What is wrong
// with a .gitmodules is for resolver.children to say.
func (f *layerFetch) pins(ctx context.Context, level Level) (map[string]string, error) {
	submodules, err := f.submodules(ctx, level.Files[gitmodules])
	if e := (*gitError)(nil); errors.As(err, &e) && strings.HasPrefix(e.line, "bad config") || len(submodules) > mostChildren {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	var paths []string
	for _, values := range submodules {
		if len(values["path"]) == 1 && values["path"][0] != "" {
			at := path.Clean(values["path"][0])
			if !leadsUp(values["path"][0]) && !path.IsAbs(at) && !strings.HasPrefix(at, "-") {
				paths = append(paths, at)
			}
		}
	}
	if len(paths) == 0 { // with none, git lists everything
		return nil, nil
	}
	out, err := f.local(ctx, "", append([]string{"ls-tree", "-z", level.At, "--"}, paths...)...)
	if err != nil {
		return nil, err
	}
	pins := map[string]string{}
	for entry := range strings.SplitSeq(string(out), "\x00") {
		about, at, _ := strings.Cut(entry, "\t")
		if fields := strings.Fields(about); len(fields) == 3 && fields[0] == "160000" {
			pins[at] = fields[2]
		}
	}
	return pins, nil
}

// list takes the names of a commit: those at its top, and every one where the check reads. It returns the object of each
// file that the check reads, by path. All else becomes an Odd, as readTree makes them. git lists no folder, so a folder
// is found from what stands below it.
func (l *Level) list(top, names string) (map[string]string, error) {
	blobs := map[string]string{}
	seen := map[string]bool{}
	odd := func(path string, what What) {
		if !seen[path] {
			seen[path] = true
			l.Odd = append(l.Odd, Odd{Path: path, What: what})
		}
	}
	// git stops to look for a path where it should have come, so a tree that is not in order hides one from it. In a
	// tree a folder comes where its name with a slash would.
	there := map[string]bool{}
	last := ""
	for entry := range strings.SplitSeq(strings.TrimSuffix(top, "\x00"), "\x00") {
		info, path, ok := strings.Cut(entry, "\t")
		if !ok { // an empty tree
			continue
		}
		place := path
		if strings.HasPrefix(info, "040000 ") {
			place += "/"
		}
		if there[path] || strings.Contains(path, "/") || place <= last {
			return nil, fmt.Errorf("the folder at its top is damaged: %q holds a slash, is there twice or is out of order", path)
		}
		there[path], last = true, place
		if isNearTop(path) {
			odd(path, OtherName)
		}
	}
	for entry := range strings.SplitSeq(names, "\x00") {
		info, path, ok := strings.Cut(entry, "\t")
		if !ok { // the end
			continue
		}
		if len(path) > longestPath {
			return nil, errors.New("holds a path of more than 4,096 bytes")
		}
		folders := 0
		whole := false // a folder above the path says all that there is to say
		for i, c := range path {
			if c != '/' {
				continue
			}
			folders++
			switch folder := path[:i]; {
			case folders <= 2 && sameName(folder) == misplaced: // which has two parts
				odd(folder, OtherName)
				whole = true
			case isRead(folder):
				odd(folder, Folder)
				whole = whole || folder == gitmodules || folder == lintConfig
			}
		}
		fields := strings.Fields(info) // mode, type and object
		switch {
		case whole:
		case sameName(path) == misplaced:
			odd(path, OtherName)
		case len(fields) != 3:
			return nil, fmt.Errorf("git lists %q in a form that is not known", entry)
		case fields[0] == "120000":
			odd(path, Link)
		case fields[0] == "160000":
			odd(path, Submodule)
		case !isRead(path):
			odd(path, PlainFile)
		case blobs[path] != "":
			return nil, fmt.Errorf("holds %s twice", path)
		default:
			blobs[path] = fields[2]
		}
	}
	return blobs, nil
}

// objects reads the files, after their sizes: a small pack may hold a very large file.
func (f *layerFetch) objects(ctx context.Context, ids, paths []string, blobs map[string]string) (map[string][]byte, error) {
	wanted := strings.Join(ids, "\n") + "\n"
	out, err := f.local(ctx, wanted, "cat-file", "--batch-check")
	if err != nil {
		return nil, err
	}
	sizes := map[string]int{}
	for line := range strings.Lines(string(out)) {
		if fields := strings.Fields(line); len(fields) == 3 && fields[1] == "blob" {
			if sizes[fields[0]], err = strconv.Atoi(fields[2]); err != nil {
				return nil, err
			}
		}
	}
	all := 0
	for _, path := range paths {
		size, ok := sizes[blobs[path]]
		if !ok {
			return nil, fmt.Errorf("the host did not send %s", path)
		}
		if size > largest {
			return nil, fmt.Errorf("%s is larger than 1 MiB", path)
		}
		if all += size; all > mostBytes {
			return nil, errors.New("its files are larger than 10 MiB together")
		}
	}
	if out, err = f.git(ctx, call{dir: f.dir, gitDir: f.gitDir(), in: wanted, most: 2 * mostBytes}, "cat-file", "--batch"); err != nil {
		return nil, err
	}
	objects := map[string][]byte{}
	for _, id := range ids { // a line with the ID, the type and the size, the bytes, and a line end
		head, rest, _ := bytes.Cut(out, []byte("\n"))
		size := sizes[id]
		if string(head) != fmt.Sprintf("%s blob %d", id, size) || len(rest) < size+1 {
			return nil, fmt.Errorf("git gives the object %s in a form that is not known", id)
		}
		objects[id], out = rest[:size:size], rest[size+1:]
	}
	return objects, nil
}

func (f *layerFetch) gitDir() string { return filepath.Join(f.dir, "git") }

// local runs git on what was fetched, with no setting of the operator and no way to fetch more.
func (f *layerFetch) local(ctx context.Context, in string, args ...string) ([]byte, error) {
	return f.git(ctx, call{dir: f.dir, gitDir: f.gitDir(), in: in, most: mostBytes}, args...)
}

// asOperator runs git with the operator's settings and without a fetch.
func (f *layerFetch) asOperator(ctx context.Context, args ...string) ([]byte, error) {
	return f.git(ctx, call{dir: f.dir, gitDir: f.gitDir(), operator: true, most: mostBytes}, args...)
}

// prepare asks the operator's settings what the fetch has to know, before anything is sent: where the address leads, and
// which ssh is used. What has to weigh more than a setting of the operator goes into the config of the repository.
func (f *layerFetch) prepare(ctx context.Context) error {
	out, err := f.asOperator(ctx, "config", "-z", "--get-regexp", `^(core\.sshcommand|ssh\.variant|url\..*\.insteadof|hook\..*)$`)
	if err != nil && exitCode(err) != 1 { // 1: none is set
		return err
	}
	set := map[string]string{}
	rewrite, rewritten := "", false // the longest insteadOf that the address starts with, which is the one that git takes
	hooks := map[string]bool{}
	for entry := range strings.SplitSeq(string(out), "\x00") {
		key, value, _ := strings.Cut(entry, "\n")
		hook, isHook := strings.CutPrefix(key, "hook.")
		switch last := strings.LastIndex(hook, "."); {
		case isHook && last >= 0:
			hooks[hook[:last]] = true
		case strings.HasSuffix(key, ".insteadof"):
			if strings.HasPrefix(f.address.String(), value) && len(value) >= len(rewrite) {
				rewrite, rewritten = value, true
			}
		default:
			set[key] = value // the last one counts
		}
	}
	f.ssh = sshCommand(cmp.Or(os.Getenv("GIT_SSH_COMMAND"), set["core.sshcommand"]), os.Getenv("GIT_SSH"), cmp.Or(os.Getenv("GIT_SSH_VARIANT"), set["ssh.variant"]))

	if out, err = f.asOperator(ctx, "ls-remote", "--get-url", "--", f.address.String()); err != nil {
		return err
	}
	to := strings.TrimSuffix(string(out), "\n")
	if namesProgram.MatchString(to) {
		return errors.New("git's settings turn this address into one that starts with https:: or ssh::, which the check does not take. Write it there without that word")
	}
	if rewritten && choosesTheHost(f.address.String(), rewrite, to) {
		return fmt.Errorf("git's setting insteadOf = %q lets this address choose the host that a user or a password goes to. Write it for one host, and end both sides with a /", rewrite)
	}
	scheme, rest, _ := strings.Cut(to, "://")

	var config strings.Builder
	quote := strings.NewReplacer(`\`, `\\`, `"`, `\"`)
	// core.hooksPath does not stop a hook that a setting names, and git has no setting that stops them all.
	for _, name := range sortedKeys(hooks) {
		fmt.Fprintf(&config, "[hook \"%s\"]\n\tenabled = false\n", quote.Replace(name))
	}
	if scheme == "https" {
		// A setting of the operator for this host weighs more than one of run for every host, so name the whole address, with
		// the user, since one with the user weighs more again. The password stays out. A token that stands in the place of
		// the user does not: it is in this file, which only the operator can read, until the folder is removed.
		host, path, _ := strings.Cut(rest, "/")
		user := ""
		if i := strings.LastIndex(host, "@"); i >= 0 {
			user, _, _ = strings.Cut(host[:i], ":")
			user, host = user+"@", host[i+1:]
		}
		_, port, _ := strings.Cut(host[strings.LastIndex(host, "]")+1:], ":") // an IPv6 host stands in brackets
		if strings.Trim(port, "0123456789") == "" {                           // else no host, but a password with a / in it
			fmt.Fprintf(&config, "[http \"%s\"]\n\tfollowRedirects = false\n\tpostBuffer = 1m\n", quote.Replace("https://"+strings.TrimPrefix(user, "@")+host+"/"+path))
		}
	}
	return appendTo(filepath.Join(f.gitDir(), "config"), config.String())
}

// choosesTheHost reports whether a rewrite of git leaves a part of the host to the address. git takes the value of an
// insteadOf for the start of a text, so that https://host also counts for https://host.other.example, and what stands
// in its place, with a password or without, goes there.
func choosesTheHost(address, value, to string) bool {
	start, end := 0, 0 // of the host with its port
	if i := strings.Index(address, "://"); i >= 0 {
		start = i + 3
		end = start + strings.IndexByte(address[start:]+"/", '/')
	} else {
		end = strings.IndexByte(address+":", ':')
	}
	start += strings.LastIndexByte(address[start:end], '@') + 1
	if n := len(value); n > start && n < end {
		return true
	}
	rest := address[len(value):]
	base := strings.TrimSuffix(to, rest)
	scheme, authority, ok := strings.Cut(base, "://")
	open := ok && !strings.Contains(authority, "/") || !ok && !strings.ContainsAny(base, ":/") // the host may go on in the rest
	if !open || strings.HasPrefix(rest, "/") {
		return false
	}
	// Before the host stands what the operator wrote for every host. That is no harm for ssh, where it is a user alone.
	return len(value) >= end || scheme == "https" && strings.Contains(authority, "@")
}

func appendTo(path, text string) error {
	file, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	_, err = file.WriteString(text)
	return errors.Join(err, file.Close())
}

// sshCommand is the operator's ssh, chosen as git chooses it, with the options that keep it from asking and from lending
// the agent. It is "" for a program that is not OpenSSH, which has no such options.
func sshCommand(command, path, variant string) string {
	program := firstWord(command)
	if command == "" {
		program = cmp.Or(path, "ssh")
		command = inShell(program)
	}
	if variant == "" || variant == "auto" {
		variant = strings.TrimSuffix(strings.ToLower(filepath.Base(program)), ".exe")
		if variant == "simple" { // a name that says nothing
			variant = ""
		}
	}
	switch variant {
	case "plink", "putty", "tortoiseplink", "simple":
		return ""
	}
	return command + " -o BatchMode=yes -o ForwardAgent=no"
}

// firstWord is the first word of a command, without its quotes.
func firstWord(command string) string {
	var word strings.Builder
	quote := rune(0)
	escaped := false
	for _, r := range strings.TrimLeft(command, " \t\n") {
		switch {
		case escaped:
			word.WriteRune(r)
			escaped = false
		case r == '\\' && quote != '\'':
			escaped = true
		case r == quote:
			quote = 0
		case quote == 0 && (r == '\'' || r == '"'):
			quote = r
		case quote == 0 && strings.ContainsRune(" \t\n", r):
			return word.String()
		default:
			word.WriteRune(r)
		}
	}
	return word.String()
}

// fetch fetches a commit without its files, or files by their IDs.
func (f *layerFetch) fetch(ctx context.Context, what ...string) error {
	c := call{dir: f.dir, gitDir: f.gitDir(), operator: true, words: filepath.Join(f.dir, "words")}
	if f.ssh != "" {
		c.env = []string{"GIT_SSH_COMMAND=" + f.ssh}
	}
	_, err := f.git(ctx, c, append([]string{
		"-c", "core.askPass=", "-c", "credential.interactive=false",
		"-c", "http.extraHeader=", "-c", "http.cookieFile=", "-c", "http.followRedirects=false",
		"-c", "fetch.uriProtocols=", "-c", "fetch.bundleURI=", "-c", "transfer.bundleURI=false", // no second host gives a part
		"fetch", "--quiet", "--depth", "1", "--filter=blob:none", "--no-tags", "--no-recurse-submodules", "--", f.address.String()}, what...)...)
	// The limit of the shell stops git in the middle of a file. Where sh counts in larger units, the size alone tells.
	tooLarge := false
	walked := filepath.WalkDir(filepath.Join(f.gitDir(), "objects"), func(_ string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil || d.IsDir() {
			return walkErr
		}
		info, infoErr := d.Info()
		if infoErr == nil && (info.Size() > mostBytes || err != nil && info.Size() == mostBytes) {
			tooLarge = true
		}
		return infoErr
	})
	switch {
	case tooLarge && ctx.Err() == nil:
		return errors.New("a fetch of more than 10 MiB")
	case err == nil:
		return walked
	}
	if e := (*gitError)(nil); errors.As(err, &e) {
		return fetchFailure(f.address, e.said)
	}
	return err
}

// reached is how git starts a line on a request that failed.
const reached = `^fatal: unable to access '.*': `

// knownFailures are the ways of a fetch to fail that are told in words of the check. No text of git's lines is repeated
// but numbers, since a host's own words stand in many of them, and a host over ssh can write any line it likes. The first
// form that is found counts.
var knownFailures = []struct {
	form *regexp.Regexp
	say  string
}{
	{regexp.MustCompile(`(?m)The requested URL returned error: 30[0-9]$`), "the host redirects this address, and no redirect is followed. Write the address it leads to; often it is this one with .git at the end"},
	{regexp.MustCompile(`(?m)^fatal: mismatched algorithms: `), wide},
	{regexp.MustCompile(`(?m)^(?:fatal|error): (attempting to allocate [0-9]{1,20} over limit [0-9]{1,20})$`), "git needs more memory: $1"},
	{regexp.MustCompile(`(?m)^fatal: transport '.*' not allowed$`), "git's settings lead this address to a transport that is not https or ssh"},
	{regexp.MustCompile(`(?m)^fatal: Authentication failed for `), "the host does not take the user or the password that git's settings give"},
	{regexp.MustCompile(`(?m)^fatal: (?:could not read (?:Username|Password) for |unable to get password from user$)`), "the host wants a user and a password, and git's settings give none"},
	{regexp.MustCompile(`(?m)^fatal: repository '.*' not found$`), "the host has no such repository, or does not show it"},
	{regexp.MustCompile(`(?m)The requested URL returned error: ([1-5][0-9]{2})$`), "the host answered with the HTTP status $1"},
	{regexp.MustCompile(`(?m)` + reached + `.*(?:certificate|SSL peer)`), "the certificate of the host is not trusted"},
	{regexp.MustCompile(`(?m)(?:` + reached + `|^ssh: )Could not resolve `), "the name of the host is not known"},
	{regexp.MustCompile(`(?m)(?:` + reached + `|^ssh: connect to host ).*(?:timed out|Timeout was reached)`), "the host did not answer in time"},
	{regexp.MustCompile(`(?m)(?:` + reached + `Failed to connect to |^ssh: connect to host )`), "no connection to the host"},
	{regexp.MustCompile(`(?m)^Host key verification failed\.`), "the ssh key of the host is not known here, or it is another one than before"},
	{regexp.MustCompile(`(?m)^[^ ]*: Permission denied \(`), "the host does not take the ssh key or the user"},
	{regexp.MustCompile(`(?m)^error: cannot run .*: No such file or directory$`), "git cannot start the ssh program"},
	{regexp.MustCompile(`(?m)^git: 'remote-https' is not a git command`), "the git of this machine has no https"},
	{regexp.MustCompile(`(?m)^error: Server does not allow request for unadvertised object `), "the host does not give a file by its ID. It has to take git's protocol 2, and an ssh server the variable GIT_PROTOCOL"},
	{regexp.MustCompile(`(?m)^fatal: couldn't find remote ref HEAD$`), "the repository has no commit at its HEAD"},
	{regexp.MustCompile(`(?m)^fatal: fsck error in packed object$|^error: object [0-9a-f]{40}: `), "git's setting fsckObjects refuses an object of this repository"},
}

// fetchFailure tells why a fetch failed, from what git and its programs said on their standard error.
func fetchFailure(a schema.Address, said string) error {
	for _, known := range knownFailures {
		if found := known.form.FindStringSubmatchIndex(said); found != nil {
			return errors.New(string(known.form.ExpandString(nil, known.say, said, found)))
		}
	}
	return fmt.Errorf("the fetch failed. To see what the host says, run: git ls-remote %s", inShell(a.String()))
}

// inShell writes a text as one word for a shell.
func inShell(text string) string { return "'" + strings.ReplaceAll(text, "'", `'\''`) + "'" }

// index lists the index of the repository whose top is at the folder, as ls-files -s -z does, for the paths or for all. It
// and tracked are the calls that keep GIT_INDEX_FILE: a hook has the index of the commit in the making there.
func (s *gitSource) index(ctx context.Context, top string, paths ...string) ([]byte, error) {
	c, err := checkedRepository(top)
	if err != nil {
		return nil, err
	}
	if file, ok := os.LookupEnv("GIT_INDEX_FILE"); ok {
		c.env = []string{"GIT_INDEX_FILE=" + file}
	}
	return s.git(ctx, c, append([]string{"ls-files", "-s", "-z", "--"}, paths...)...)
}

// listing is what one index holds, as ls-files -s -z prints it.
type listing struct {
	text      string
	hook      bool // it is that of GIT_INDEX_FILE
	elsewhere bool // and may belong to another repository
}

// tracked asks which paths are tracked. The index of GIT_INDEX_FILE alone answers when it stands beside the repository's
// own: it is that of the commit in the making, and may hold a removal that the own index does not have yet. Any other may
// belong to another repository, whose hook runs the check, and one that is not there says nothing, so the own index is
// asked too. The paths are patterns.
func (s *gitSource) tracked(ctx context.Context, top string, paths ...string) ([]listing, error) {
	c, err := checkedRepository(top)
	if err != nil {
		return nil, err
	}
	c.env = []string{"GIT_LITERAL_PATHSPECS=0"}
	args := append([]string{"ls-files", "-s", "-z", "--"}, paths...)
	var all []listing
	if file, ok := os.LookupEnv("GIT_INDEX_FILE"); ok {
		hook := c
		hook.env = append(slices.Clone(c.env), "GIT_INDEX_FILE="+file)
		out, err := s.git(ctx, hook, args...)
		if err != nil {
			return nil, fmt.Errorf("the index that GIT_INDEX_FILE names cannot be read: %w", err)
		}
		text := string(out)
		if out, err = s.git(ctx, c, "rev-parse", "--absolute-git-dir"); err != nil {
			return nil, err
		}
		if !filepath.IsAbs(file) {
			file = filepath.Join(c.dir, file) // as git does
		}
		at, err := filepath.EvalSymlinks(filepath.Dir(file))
		own, ownErr := filepath.EvalSymlinks(strings.TrimSuffix(string(out), "\n"))
		elsewhere := err != nil || ownErr != nil || at != own
		all = append(all, listing{text: text, hook: true, elsewhere: elsewhere})
		if _, err := os.Stat(file); err == nil && !elsewhere {
			return all, nil
		}
	}
	out, err := s.git(ctx, c, args...)
	return append(all, listing{text: string(out)}), err
}

// exactly is the pattern for one path, without what is below it, which may be very long.
func exactly(path string) string {
	pattern := []byte(":(top,glob)")
	for _, b := range []byte(path) {
		if b != '/' {
			pattern = append(pattern, '\\')
		}
		pattern = append(pattern, b)
	}
	return string(pattern)
}

// submoduleAt is the path of the submodule that stands at a path or at a folder above it, or "".
func (s *gitSource) submoduleAt(ctx context.Context, top, path string) (string, error) {
	var patterns []string
	for ; path != "."; path = filepath.Dir(path) {
		patterns = append(patterns, exactly(path))
	}
	all, err := s.tracked(ctx, top, patterns...)
	for _, l := range all {
		for entry := range strings.SplitSeq(l.text, "\x00") {
			if about, at, _ := strings.Cut(entry, "\t"); strings.HasPrefix(about, "160000 ") {
				return at, err
			}
		}
	}
	return "", err
}

// topAt is the top of the working tree that git finds from a folder, itself or one above it.
func (s *gitSource) topAt(ctx context.Context, dir string) (string, error) {
	c, err := checkedRepository(dir)
	if err != nil {
		return "", err
	}
	out, err := s.git(ctx, c, "rev-parse", "--show-toplevel")
	return strings.TrimSuffix(string(out), "\n"), err
}

// origin holds the addresses of the remote origin of the repository whose top is at the folder.
func (s *gitSource) origin(ctx context.Context, top string) ([]string, error) {
	c, err := checkedRepository(top)
	if err != nil {
		return nil, err
	}
	if _, err := s.git(ctx, c, "rev-parse", "--git-dir"); err != nil { // else a folder in no repository has no origin
		return nil, err
	}
	out, err := s.git(ctx, c, "config", "-z", "--get-all", "remote.origin.url")
	if exitCode(err) == 1 {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00"), nil
}

// checkedRepository is a call on the repository that is checked. The operator's own safe.directory is not read, so the
// call names this one folder, without links: an older git compares the path as it is. Nothing that its settings name runs: see git.
func checkedRepository(top string) (call, error) {
	top, err := filepath.EvalSymlinks(top)
	if err != nil {
		return call{}, err
	}
	if top, err = filepath.Abs(top); err != nil {
		return call{}, err
	}
	return call{dir: top, safe: top, most: mostBytes}, nil
}

// call says how one git command runs.
type call struct {
	dir      string   // where
	gitDir   string   // the repository, or "" for the one that git finds from dir
	safe     string   // a folder that may belong to someone else
	operator bool     // with the operator's settings, and the transports https and ssh; else with neither
	env      []string // besides that of every call
	in       string
	most     int    // bytes of output
	words    string // a file for what git says on its standard error; "" for none
}

// tiedAtLeast are the variables that tie git to one repository, as git 2.56 prints them. A hook sets some for the
// repository that is being committed.
var tiedAtLeast = []string{"GIT_ALTERNATE_OBJECT_DIRECTORIES", "GIT_CONFIG", "GIT_CONFIG_PARAMETERS", "GIT_CONFIG_COUNT",
	"GIT_OBJECT_DIRECTORY", "GIT_DIR", "GIT_WORK_TREE", "GIT_IMPLICIT_WORK_TREE", "GIT_GRAFT_FILE", "GIT_INDEX_FILE",
	"GIT_NO_REPLACE_OBJECTS", "GIT_REPLACE_REF_BASE", "GIT_PREFIX", "GIT_SHALLOW_FILE", "GIT_COMMON_DIR"}

// notForGit are the programs that would ask a person, and the credentials that Gungnir and Odin know by name.
var notForGit = []string{"GIT_ASKPASS", "SSH_ASKPASS", "CLAUDE_CODE_OAUTH_TOKEN", "OPENROUTER_API_KEY", "YGG_TRACKER_TOKEN"}

// without is the environment without some variables.
func without(names ...string) []string {
	return slices.DeleteFunc(os.Environ(), func(entry string) bool {
		name, _, _ := strings.Cut(entry, "=")
		return slices.Contains(names, name)
	})
}

// tiedNames are the variables that tie this git to a repository.
func (s *gitSource) tiedNames(ctx context.Context) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.tied == nil {
		out, err := s.run(ctx, call{most: mostBytes}, without(slices.Concat(tiedAtLeast, notForGit)...), "rev-parse", "--local-env-vars")
		if err != nil {
			return nil, err
		}
		s.tied = append(strings.Fields(string(out)), tiedAtLeast...)
	}
	return s.tied, nil
}

func (s *gitSource) git(ctx context.Context, c call, args ...string) ([]byte, error) {
	tied, err := s.tiedNames(ctx)
	if err != nil {
		return nil, err
	}
	return s.run(ctx, c, without(slices.Concat(tied, notForGit)...), args...)
}

// run runs one git command in a session of its own: what it starts ends with it, and none of it has a terminal.
func (s *gitSource) run(ctx context.Context, c call, env []string, args ...string) ([]byte, error) {
	limited, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	settings := []string{
		"-c", "core.hooksPath=/dev/null", "-c", "core.fsmonitor=false",
		"-c", "protocol.version=2", // an older one gives no file by its ID
		"-c", "fetch.unpackLimit=1", "-c", "transfer.unpackLimit=1", // one pack for each fetch, which the limit then holds for
		"-c", "core.bigFileThreshold=1m", // a larger file is never whole in git's memory
		"-c", "http.postBuffer=1m", // git's own size; it takes the whole buffer at once, under the limit on memory below
		"-c", "maintenance.auto=false", "-c", "gc.auto=0", // nothing goes on in the background
	}
	if c.gitDir != "" {
		settings = append(settings, "--git-dir="+c.gitDir)
	}
	if c.safe != "" {
		settings = append(settings, "-c", "safe.directory="+c.safe)
	}
	cmd := exec.CommandContext(limited, "sh", slices.Concat([]string{"-c", `ulimit -f "$1" || exit 125; shift; exec git "$@"`, "sh", strconv.Itoa(s.blocks)}, settings, args)...)
	cmd.Dir = c.dir
	cmd.Env = append(env, "LC_ALL=C", "GIT_TERMINAL_PROMPT=0", "SSH_ASKPASS_REQUIRE=never", "GIT_NO_REPLACE_OBJECTS=1",
		"GIT_ALLOC_LIMIT=64m", // of memory for one object: a small pack may hold a commit with a very long message
		// A path is that path, whatever the operator's shell says of patterns.
		"GIT_LITERAL_PATHSPECS=1", "GIT_GLOB_PATHSPECS=0", "GIT_NOGLOB_PATHSPECS=0", "GIT_ICASE_PATHSPECS=0")
	if c.operator {
		cmd.Env = append(cmd.Env, "GIT_ALLOW_PROTOCOL=https:ssh")
	} else {
		// A git with no GIT_NO_LAZY_FETCH finds no transport that it may use.
		cmd.Env = append(cmd.Env, "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1", "GIT_NO_LAZY_FETCH=1", "GIT_ALLOW_PROTOCOL=none")
	}
	cmd.Env = append(cmd.Env, c.env...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = time.Second // for a child that holds git's output
	cmd.Stdin = strings.NewReader(c.in)
	out, said := &capped{most: c.most}, &bytes.Buffer{}
	if c.words == "" {
		cmd.Stdout, cmd.Stderr = out, said
	} else {
		// A file and no pipe: a connection that ssh keeps open for later would hold a pipe open too.
		words, err := os.Create(c.words)
		if err != nil {
			return nil, err
		}
		defer words.Close()
		cmd.Stderr = words
	}

	err := cmd.Run()
	if cmd.Process != nil {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) // what git left running, if anything
	}
	switch {
	case ctx.Err() != nil:
		return nil, ctx.Err()
	case limited.Err() != nil:
		return nil, fmt.Errorf("git did not end within %s", s.timeout)
	case out.over:
		return nil, errors.New("the list of its files is larger than 10 MiB")
	case err != nil:
		if c.words != "" {
			if words, openErr := os.Open(c.words); openErr == nil {
				_, _ = io.CopyN(said, words, 64<<10)
				words.Close()
			}
		}
		return nil, &gitError{command: commandOf(args), line: failure(said.String(), err), said: said.String(), err: err}
	}
	return out.text.Bytes(), nil
}

// gitError is a git command that failed.
type gitError struct {
	command, line string
	said          string // all of its standard error, up to 64 KiB
	err           error
}

func (e *gitError) Error() string { return "git " + e.command + ": " + e.line }
func (e *gitError) Unwrap() error { return e.err }

// exitCode is the exit code of a git command that failed, and 0 for any other error or none.
func exitCode(err error) int {
	if e := (*exec.ExitError)(nil); errors.As(err, &e) {
		return e.ExitCode()
	}
	return 0
}

// commandOf is the git command in the arguments, after the settings.
func commandOf(args []string) string {
	for len(args) > 2 && args[0] == "-c" {
		args = args[2:]
	}
	return args[0]
}

// capped keeps what a command prints, and stops the command at more than the most bytes.
type capped struct {
	text bytes.Buffer
	most int
	over bool
}

func (c *capped) Write(b []byte) (int, error) {
	if c.text.Len()+len(b) > c.most {
		c.over = true
		return 0, errors.New("too much")
	}
	return c.text.Write(b)
}

// failure is the line that says what failed: git's own, else the last one, such as that of sh when there is no git, else
// err. It is for a call that reaches no host.
func failure(words string, err error) string {
	lines := strings.Split(strings.TrimSpace(words), "\n")
	for _, start := range []string{"fatal: ", "error: "} {
		for _, line := range lines {
			if line, ok := strings.CutPrefix(line, start); ok {
				return line
			}
		}
	}
	if last := lines[len(lines)-1]; last != "" {
		return last
	}
	return err.Error()
}
