package main

import (
	"bytes"
	"errors"
	"fmt"
	"os/exec"
	"strings"
)

// repo reads git objects at a given commit. It caches file reads, because one
// run asks for the same DESIGN.md and migration files many times.
type repo struct {
	dir   string
	files map[string]fileEntry
}

type fileEntry struct {
	data []byte
	ok   bool
}

func newRepo(dir string) *repo {
	return &repo{dir: dir, files: map[string]fileEntry{}}
}

func (r *repo) git(args ...string) ([]byte, error) {
	cmd := exec.Command("git", append([]string{"-C", r.dir}, args...)...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git %s: %v: %s", args[0], err, strings.TrimSpace(stderr.String()))
	}
	return out, nil
}

// commit resolves ref to a full commit sha.
func (r *repo) commit(ref string) (string, error) {
	out, err := r.git("rev-parse", "--verify", "--quiet", ref+"^{commit}")
	if err != nil {
		return "", fmt.Errorf("%s is not a commit", ref)
	}
	return strings.TrimSpace(string(out)), nil
}

// isAncestor reports whether a is an ancestor of b (or equal to it).
func (r *repo) isAncestor(a, b string) (bool, error) {
	cmd := exec.Command("git", "-C", r.dir, "merge-base", "--is-ancestor", a, b)
	err := cmd.Run()
	if err == nil {
		return true, nil
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) && ee.ExitCode() == 1 {
		return false, nil
	}
	return false, fmt.Errorf("merge-base %s %s: %v", a, b, err)
}

// file returns the content of path at sha. ok is false when the path does not exist there.
func (r *repo) file(sha, path string) ([]byte, bool, error) {
	key := sha + ":" + path
	if e, done := r.files[key]; done {
		return e.data, e.ok, nil
	}
	if err := exec.Command("git", "-C", r.dir, "cat-file", "-e", key).Run(); err != nil {
		r.files[key] = fileEntry{}
		return nil, false, nil
	}
	data, err := r.git("cat-file", "blob", key)
	if err != nil {
		return nil, false, err
	}
	r.files[key] = fileEntry{data: data, ok: true}
	return data, true, nil
}

// listFiles lists every file under dir at sha.
func (r *repo) listFiles(sha, dir string) ([]string, error) {
	out, err := r.git("ls-tree", "-r", "-z", "--name-only", sha, "--", dir)
	if err != nil {
		return nil, err
	}
	return nonEmptySplit(string(out), "\x00"), nil
}

// diff lists the files under specs that differ over revs: "a b" is a two-commit
// diff, "a...b" the changes on b since it forked from a.
func (r *repo) diff(revs []string, specs []string) ([]string, error) {
	if len(specs) == 0 {
		return nil, nil
	}
	args := append(append([]string{"diff", "--name-only", "-z"}, revs...), "--")
	out, err := r.git(append(args, specs...)...)
	if err != nil {
		return nil, err
	}
	return nonEmptySplit(string(out), "\x00"), nil
}

func nonEmptySplit(s, sep string) []string {
	var out []string
	for _, p := range strings.Split(s, sep) {
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}
