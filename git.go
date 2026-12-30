package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"
)

type git struct {
	ctx context.Context
	dir string
	env []string
}

var oidPattern = regexp.MustCompile("^(?:[0-9a-f]{40}|[0-9a-f]{64})$")
var refPattern = regexp.MustCompile("^[a-zA-Z0-9_][a-zA-Z0-9_/.+-]{0,199}$")

// Neither the owner's Git identity nor machine-specific drivers are used.
func isolated(ctx context.Context, dir, home string) git {
	var env []string
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		key = strings.ToUpper(key)
		if strings.HasPrefix(key, "GIT_") || key == "HOME" || key == "XDG_CONFIG_HOME" || key == "LC_ALL" {
			continue
		}
		env = append(env, entry)
	}
	env = append(env, "HOME="+home, "XDG_CONFIG_HOME="+home, "GIT_CONFIG_NOSYSTEM=1", "GIT_ATTR_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL="+filepath.Join(home, "no-global"), "GIT_NO_REPLACE_OBJECTS=1",
		"GIT_TERMINAL_PROMPT=0", "GIT_NO_LAZY_FETCH=1", "GIT_ALLOW_PROTOCOL=", "GIT_OPTIONAL_LOCKS=0", "LC_ALL=C",
		"GIT_AUTHOR_NAME=Merge Prism", "GIT_AUTHOR_EMAIL=simulation@example.invalid",
		"GIT_COMMITTER_NAME=Merge Prism", "GIT_COMMITTER_EMAIL=simulation@example.invalid",
		"GIT_AUTHOR_DATE=2001-01-01T00:00:00Z", "GIT_COMMITTER_DATE=2001-01-01T00:00:00Z")
	return git{ctx, dir, env}
}

func (g git) command(input string, allowOne bool, args ...string) ([]byte, int, error) {
	cmd := exec.CommandContext(g.ctx, "git", args...)
	cmd.Dir = g.dir
	cmd.Env = g.env
	cmd.Stdin = strings.NewReader(input)
	var errbuf bytes.Buffer
	cmd.Stderr = &errbuf
	out, err := cmd.Output()
	if err == nil {
		if strings.Contains(errbuf.String(), "is ambiguous") {
			return nil, -1, errors.New("ambiguous ref, use a fully qualified ref or commit ID")
		}
		return out, 0, nil
	}
	if g.ctx.Err() != nil {
		return nil, -1, g.ctx.Err()
	}
	var exit *exec.ExitError
	if allowOne && errors.As(err, &exit) && exit.ExitCode() == 1 {
		return out, 1, nil
	}
	return nil, -1, fmt.Errorf("git %s: %w %s", args[0], err, strings.TrimSpace(errbuf.String()))
}

func (g git) text(input string, args ...string) (string, error) {
	out, _, err := g.command(input, false, args...)
	return strings.TrimSuffix(strings.TrimSuffix(string(out), "\n"), "\r"), err
}

func (g git) id(input string, args ...string) (string, error) {
	result, err := g.text(input, args...)
	if err != nil {
		return "", err
	}
	if !oidPattern.MatchString(result) {
		return "", fmt.Errorf("expected an object ID from git %s", args[0])
	}
	return result, nil
}

func (g git) resolve(name string) (Ref, error) {
	if !refPattern.MatchString(name) || strings.Contains(name, "..") {
		return Ref{}, fmt.Errorf("use a simple ref or commit ID, got %q", name)
	}
	id, err := g.id("", "-c", "core.warnAmbiguousRefs=true", "rev-parse", "--verify", "--end-of-options", name+"^{commit}")
	if err != nil {
		return Ref{}, fmt.Errorf("resolve %s: %w", name, err)
	}
	return Ref{Name: name, Commit: id}, nil
}

// A private object database receives all synthetic trees and commits. Git
// consults the source object directory only as an alternate, never as a target.
func scratch(source git, root string) (git, error) {
	info, err := source.text("", "rev-parse", "--is-shallow-repository", "--show-object-format", "--path-format=absolute", "--git-path", "objects")
	if err != nil {
		return git{}, err
	}
	parts := strings.Split(strings.ReplaceAll(info, "\r\n", "\n"), "\n")
	if len(parts) != 3 || parts[0] != "false" || (parts[1] != "sha1" && parts[1] != "sha256") {
		return git{}, errors.New("expected a full local repository (shallow clones are unsupported)")
	}
	objects := parts[2]
	if !filepath.IsAbs(objects) || strings.ContainsRune(objects, os.PathListSeparator) {
		return git{}, errors.New("unsupported object directory path")
	}
	repo := filepath.Join(root, "scratch.git")
	init := isolated(source.ctx, root, root)
	if _, err = init.text("", "init", "-q", "--bare", "--template=", "--object-format="+parts[1], repo); err != nil {
		return git{}, err
	}
	init.dir = repo
	init.env = append(init.env, "GIT_ALTERNATE_OBJECT_DIRECTORIES="+objects)
	return init, nil
}

func decodeMerge(out []byte, conflict bool) (string, []string, error) {
	if len(out) == 0 || out[len(out)-1] != 0 {
		return "", nil, errors.New("expected NUL-terminated merge-tree output")
	}
	fields := strings.Split(string(out[:len(out)-1]), "\x00")
	if !oidPattern.MatchString(fields[0]) || (!conflict && len(fields) > 1) {
		return "", nil, errors.New("unexpected merge-tree output")
	}
	for _, path := range fields[1:] {
		if path == "" || !utf8.ValidString(path) {
			return "", nil, errors.New("expected nonempty UTF-8 conflict paths")
		}
	}
	return fields[0], fields[1:], nil
}

func (g git) advance(head, tree string, tip Ref, needParent bool) (Step, string, error) {
	step := Step{Branch: tip.Name}
	_, status, err := g.command("", true, "merge-base", "--is-ancestor", tip.Commit, head)
	if err != nil {
		return step, "", err
	}
	if status == 0 {
		step.State = "included"
		step.Tree = tree
		return step, head, nil
	}
	out, status, err := g.command("", true, "--attr-source="+head, "merge-tree", "--write-tree", "--name-only", "-z", "--no-messages", head, tip.Commit)
	if err != nil {
		return step, "", err
	}
	next, paths, err := decodeMerge(out, status == 1)
	if err != nil {
		return step, "", err
	}
	if status == 1 {
		// A conflicted merge may have no path records. Its exit code is decisive.
		step.State = "conflict"
		step.Paths = paths
		return step, "", nil
	}
	step.State = "merged"
	step.Tree = next
	if !needParent {
		return step, "", nil
	}
	commit, err := g.id("Synthetic merge\n", "commit-tree", next, "-p", head, "-p", tip.Commit)
	return step, commit, err
}

func (g git) compare(left, right string, patch bool) (Comparison, error) {
	delta := Comparison{Left: left, Right: right}
	args := []string{"diff-tree", "--no-commit-id", "-r", "--no-renames", "--no-ext-diff", "--no-textconv"}
	blob, _, err := g.command("", false, append(args, "--name-only", "-z", left, right)...)
	if err != nil {
		return delta, err
	}
	if !utf8.Valid(blob) || len(blob) == 0 || blob[len(blob)-1] != 0 {
		return delta, errors.New("could not read differing UTF-8 paths")
	}
	paths := strings.Split(string(blob[:len(blob)-1]), "\x00")
	delta.Count = len(paths)
	delta.Paths = paths[:min(100, len(paths))]
	if patch {
		// Limit the preview in memory even if the diff itself is large.
		cmd := exec.CommandContext(g.ctx, "git", append(args, "--no-color", "-p", left, right)...)
		cmd.Dir = g.dir
		cmd.Env = g.env
		data := &preview{}
		cmd.Stdout = data
		if err := cmd.Run(); err != nil {
			return delta, fmt.Errorf("diff preview: %w", err)
		}
		delta.Patch = strings.ToValidUTF8(data.String(), "�")
		delta.Truncated = data.cut
	}
	return delta, nil
}

type preview struct {
	buf bytes.Buffer
	cut bool
}

func (p *preview) String() string { return p.buf.String() }
func (p *preview) Write(b []byte) (int, error) {
	n := min(16384-p.buf.Len(), len(b))
	p.buf.Write(b[:n])
	if n < len(b) {
		p.cut = true
	}
	return len(b), nil
}
