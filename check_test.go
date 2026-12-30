package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func ok(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
func mustGit(t *testing.T, g git, args ...string) string {
	t.Helper()
	v, err := g.text("", args...)
	ok(t, err)
	return v
}

func snapshot(t *testing.T, root string) map[string]string {
	t.Helper()
	files := map[string]string{}
	ok(t, filepath.WalkDir(root, func(p string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		b, err := os.ReadFile(p)
		files[p] = string(b)
		return err
	}))
	return files
}

func TestRealGitEveryPermutation(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	repo, base, names, err := fixture(ctx, root)
	ok(t, err)
	before := snapshot(t, repo)
	r, err := simulate(ctx, repo, base, names, true, false)
	ok(t, err)
	if !reflect.DeepEqual(before, snapshot(t, repo)) {
		t.Fatal("source repository changed")
	}
	if r.Clean != 4 || len(r.Routes) != 6 || len(r.Trees) != 2 || r.strictStatus() != 4 {
		t.Fatalf("unexpected outcomes: %+v", r)
	}
	if len(r.Comparisons) != 1 || !reflect.DeepEqual(r.Comparisons[0].Paths, []string{"tools.list"}) || !strings.Contains(r.Comparisons[0].Patch, "+metrics") {
		t.Fatal(r.Comparisons)
	}
	ids := map[string]string{}
	for _, tip := range r.Tips {
		ids[tip.Name] = tip.Commit
	}
	// Actual worktree merges are confined to brand new test repositories.
	for i, route := range r.Routes {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			dir := t.TempDir()
			g := isolated(ctx, dir, dir)
			mustGit(t, g, "init", "-q", "--template=", ".")
			g.env = append(g.env, "GIT_ALTERNATE_OBJECT_DIRECTORIES="+filepath.Join(repo, "objects"))
			mustGit(t, g, "checkout", "--detach", "-q", r.Base.Commit)
			blocked := false
			for _, step := range route.Steps {
				if blocked {
					if step.State != "skipped" {
						t.Fatal("ran past conflict")
					}
					continue
				}
				prior := mustGit(t, g, "rev-parse", "HEAD")
				_, code, err := g.command("", true, "merge", "--no-ff", "--no-edit", "--no-stat", "--no-gpg-sign", ids[step.Branch])
				ok(t, err)
				if code == 1 {
					paths := mustGit(t, g, "diff", "--name-only", "--diff-filter=U")
					if step.State != "conflict" || strings.Join(step.Paths, "\n") != paths || paths != "policy.txt" {
						t.Fatalf("unexpected conflict: %s %+v", paths, step)
					}
					blocked = true
					continue
				}
				head := mustGit(t, g, "rev-parse", "HEAD")
				if (prior == head) != (step.State == "included") {
					t.Fatalf("ancestry mismatch: %+v", step)
				}
				if step.Tree != mustGit(t, g, "rev-parse", "HEAD^{tree}") {
					t.Fatalf("step tree mismatch at %s", step.Branch)
				}
			}
			if blocked != (route.Tree == "") {
				t.Fatal("wrong route outcome")
			}
			if !blocked && mustGit(t, g, "write-tree") != route.Tree {
				t.Fatal("final tree mismatch")
			}
		})
	}
}

func TestDirtySourceAndOptInDiff(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	repo, base, names, err := fixture(ctx, root)
	ok(t, err)
	dir := filepath.Join(root, "dirty worktree")
	ok(t, os.Mkdir(dir, 0700))
	g := isolated(ctx, dir, root)
	mustGit(t, g, "init", "-q", "--template=", "--initial-branch=main", ".")
	original := isolated(ctx, repo, root)
	ok(t, os.WriteFile(filepath.Join(dir, ".git", "objects", "info", "alternates"), []byte(filepath.ToSlash(filepath.Join(repo, "objects"))+"\n"), 0600))
	for _, name := range append(names, base) {
		mustGit(t, g, "update-ref", "refs/heads/"+name, mustGit(t, original, "rev-parse", name))
	}
	mustGit(t, g, "read-tree", "HEAD")
	ok(t, os.WriteFile(filepath.Join(dir, "local.txt"), []byte("staged"), 0600))
	mustGit(t, g, "add", "local.txt")
	ok(t, os.WriteFile(filepath.Join(dir, "local.txt"), []byte("unstaged"), 0600))
	ok(t, os.WriteFile(filepath.Join(dir, "note.txt"), []byte("untracked"), 0600))
	before := snapshot(t, dir)
	t.Setenv("GIT_DIR", filepath.Join(root, "unrelated"))
	t.Setenv("GIT_INDEX_FILE", filepath.Join(root, "unrelated-index"))
	r, err := simulate(ctx, dir, base, names, false, false)
	ok(t, err)
	if r.Clean != 4 || len(r.Comparisons) != 1 || r.Comparisons[0].Patch != "" {
		t.Fatal("expected filenames only")
	}
	if !reflect.DeepEqual(before, snapshot(t, dir)) {
		t.Fatal("source files, index or Git metadata changed")
	}
}

func TestRefErrors(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	repo, base, names, err := fixture(ctx, root)
	ok(t, err)
	g := isolated(ctx, repo, root)
	for _, refs := range [][]string{{names[0], base}, {names[1], names[1]}, {names[2], "absent"}} {
		if _, err := simulate(ctx, repo, base, refs, false, false); err == nil {
			t.Fatal("accepted", refs)
		}
	}
	mustGit(t, g, "update-ref", "refs/tags/"+names[0], mustGit(t, g, "rev-parse", "main"))
	if _, err := g.resolve(names[0]); err == nil {
		t.Fatal("ambiguous name")
	}
	_, err = g.resolve("refs/heads/" + names[0])
	ok(t, err)
	for _, name := range []string{"", "--all", "A..B", "bad name", "a:b", "x^{tree}"} {
		if _, err := g.resolve(name); err == nil {
			t.Fatal(name)
		}
	}
}

func TestUnrelatedAndShallow(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	repo, base, names, err := fixture(ctx, root)
	ok(t, err)
	g := isolated(ctx, repo, root)
	lone, err := g.id("separate", "commit-tree", mustGit(t, g, "rev-parse", "main^{tree}"))
	ok(t, err)
	if _, err := simulate(ctx, repo, base, []string{lone, names[0]}, false, false); err == nil {
		t.Fatal("accepted unrelated tips")
	}
	ok(t, os.WriteFile(filepath.Join(repo, "shallow"), []byte(mustGit(t, g, "rev-parse", "main")+"\n"), 0600))
	if _, err := simulate(ctx, repo, base, names, false, false); err == nil || !strings.Contains(err.Error(), "shallow") {
		t.Fatal(err)
	}
}

func TestNumericalLimits(t *testing.T) {
	for _, n := range []int{0, 1, 5} {
		if _, err := simulate(context.Background(), ".", "", make([]string, n), false, false); err == nil {
			t.Fatal(n)
		}
	}
}

func TestAllOrdersAndPrefixReuse(t *testing.T) {
	r := Report{Tips: []Ref{{Name: "a"}, {Name: "b"}, {Name: "c"}, {Name: "d"}}}
	calls := 0
	ok(t, r.explore("root", func(head, tree string, tip Ref, more bool) (Step, string, error) {
		calls++
		next := head + tip.Name
		if more != (len(next) < 4) {
			t.Fatal("incorrect parent requirement")
		}
		return Step{Branch: tip.Name, State: "merged", Tree: "same"}, next, nil
	}))
	orders := map[string]bool{}
	for _, route := range r.Routes {
		var order string
		for _, step := range route.Steps {
			order += step.Branch
		}
		orders[order] = true
	}
	if calls != 64 || len(orders) != 24 || r.Clean != 24 || len(r.Trees) != 1 || r.strictStatus() != 0 {
		t.Fatal(calls, len(orders), r.Clean)
	}
}

func TestEveryConflictPattern(t *testing.T) {
	// Independent enumerator for every subset of the 15 nonempty prefixes.
	alphabet := "abc"
	orders := []string{"abc", "acb", "bac", "bca", "cab", "cba"}
	bits := map[string]int{}
	for _, order := range orders {
		for j := 1; j <= 3; j++ {
			if bits[order[:j]] == 0 {
				bits[order[:j]] = 1 << len(bits)
			}
		}
	}
	for mask := 0; mask < 1<<len(bits); mask++ {
		r := Report{}
		for _, c := range alphabet {
			r.Tips = append(r.Tips, Ref{Name: string(c)})
		}
		ok(t, r.explore("", func(h, tree string, tip Ref, more bool) (Step, string, error) {
			key := h + tip.Name
			if mask&bits[key] != 0 {
				return Step{Branch: tip.Name, State: "conflict"}, "", nil
			}
			return Step{Branch: tip.Name, State: "merged", Tree: key}, key, nil
		}))
		count := 0
		for i, order := range orders {
			stopped := false
			for j := range order {
				expected := "merged"
				if stopped {
					expected = "skipped"
				} else if mask&bits[order[:j+1]] != 0 {
					expected = "conflict"
					stopped = true
				}
				step := r.Routes[i].Steps[j]
				if step.Branch != order[j:j+1] || step.State != expected {
					t.Fatal(mask, order, j, step)
				}
			}
			if !stopped {
				count++
				if r.Routes[i].Tree != order {
					t.Fatal(order)
				}
			}
		}
		if count != r.Clean {
			t.Fatal(mask)
		}
	}
}

func TestBackendFailureIsNotAConflict(t *testing.T) {
	cause := errors.New("git error")
	r := Report{Tips: []Ref{{Name: "tip"}}}
	err := r.explore("", func(string, string, Ref, bool) (Step, string, error) { return Step{}, "", cause })
	if !errors.Is(err, cause) || len(r.Routes) != 0 {
		t.Fatal(err)
	}
}

func TestMergeTreeRecords(t *testing.T) {
	for _, n := range []int{40, 64} {
		id := strings.Repeat("f", n) + "\x00"
		_, p, err := decodeMerge([]byte(id), true)
		ok(t, err)
		if len(p) > 0 {
			t.Fatal(p)
		}
		_, p, err = decodeMerge([]byte(id+"one\ntwo\x00a b\x00"), true)
		ok(t, err)
		if !reflect.DeepEqual(p, []string{"one\ntwo", "a b"}) {
			t.Fatal(p)
		}
		if _, _, err := decodeMerge([]byte(id+"x\x00"), false); err == nil {
			t.Fatal("unexpected path accepted")
		}
		if _, _, err := decodeMerge([]byte(id+"\xff\x00"), true); err == nil {
			t.Fatal("invalid UTF-8")
		}
	}
	for _, s := range []string{"", "bad\x00", "a"} {
		if _, _, err := decodeMerge([]byte(s), true); err == nil {
			t.Fatal(s)
		}
	}
}

func TestBoundedPatch(t *testing.T) {
	var out preview
	for range 3 {
		n, err := out.Write(bytes.Repeat([]byte{'x'}, 9101))
		ok(t, err)
		if n != 9101 {
			t.Fatal(n)
		}
	}
	if !out.cut || len(out.String()) != 16384 {
		t.Fatal("preview not capped")
	}
}

func TestCheckExitCodes(t *testing.T) {
	for _, c := range []struct{ clean, groups, code int }{{0, 0, 3}, {3, 1, 1}, {4, 2, 4}, {6, 2, 4}, {6, 1, 0}} {
		r := Report{Clean: c.clean, Routes: make([]Route, 6), Trees: make([]string, c.groups)}
		if r.strictStatus() != c.code {
			t.Fatal(c)
		}
	}
}

func TestCLIAndHTML(t *testing.T) {
	var out, log bytes.Buffer
	ctx := context.Background()
	for _, args := range [][]string{{"one"}, {"-unknown"}, {"-demo", "branch"}} {
		if run(ctx, args, &out, &log) != 2 || out.Len() != 0 {
			t.Fatal(args)
		}
	}
	if run(ctx, []string{"-help"}, &out, &log) != 0 {
		t.Fatal("help")
	}
	file := filepath.Join(t.TempDir(), "site.html")
	if run(ctx, []string{"-demo", "-check", "-html", file}, &out, &log) != 4 {
		t.Fatal(log.String())
	}
	var report Report
	ok(t, json.Unmarshal(out.Bytes(), &report))
	prior, err := os.ReadFile(file)
	ok(t, err)
	if writeHTML(file, report) == nil || writeHTML(file+".txt", report) == nil {
		t.Fatal("overwrite or extension accepted")
	}
	now, err := os.ReadFile(file)
	ok(t, err)
	if !bytes.Equal(prior, now) {
		t.Fatal("report replaced")
	}
	report.Base.Name = "</script><script>alert(1)</script>"
	page, err := render(report)
	ok(t, err)
	if bytes.Contains(page, []byte(report.Base.Name)) || !bytes.Contains(page, []byte("const report = JSON.parse")) {
		t.Fatal("invalid embedded page")
	}
}
