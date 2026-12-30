package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

type Ref struct {
	Name   string `json:"name"`
	Commit string `json:"commit"`
}
type Step struct {
	Branch string   `json:"branch"`
	State  string   `json:"state"`
	Tree   string   `json:"tree,omitempty"`
	Paths  []string `json:"paths,omitempty"`
}
type Route struct {
	Steps []Step `json:"steps"`
	Tree  string `json:"tree,omitempty"`
}
type Comparison struct {
	Left      string   `json:"left"`
	Right     string   `json:"right"`
	Count     int      `json:"count"`
	Paths     []string `json:"paths"`
	Patch     string   `json:"patch,omitempty"`
	Truncated bool     `json:"truncated,omitempty"`
}
type Report struct {
	Base        Ref          `json:"base"`
	Tips        []Ref        `json:"tips"`
	Routes      []Route      `json:"routes"`
	Clean       int          `json:"clean"`
	Trees       []string     `json:"trees"`
	Comparisons []Comparison `json:"comparisons"`
}

type advanceFunc func(string, string, Ref, bool) (Step, string, error)

// Share only exact ordered prefixes. Identical file trees may have different
// merge bases, so a tree ID alone cannot identify a search state.
func (r *Report) explore(tree string, advance advanceFunc) error {
	seen := make(map[string]bool)
	var visit func(string, string, []Step, []Ref, bool) error
	visit = func(head, tree string, prefix []Step, remaining []Ref, blocked bool) error {
		if len(remaining) == 0 {
			route := Route{Steps: append([]Step(nil), prefix...)}
			if !blocked {
				r.Clean++
				route.Tree = tree
				if !seen[tree] {
					r.Trees = append(r.Trees, tree)
					seen[tree] = true
				}
			}
			r.Routes = append(r.Routes, route)
			return nil
		}
		for i, tip := range remaining {
			step := Step{Branch: tip.Name, State: "skipped"}
			var next string
			if !blocked {
				result, commit, err := advance(head, tree, tip, len(remaining) > 1)
				if err != nil {
					return fmt.Errorf("merge %s: %w", tip.Name, err)
				}
				step, next = result, commit
			}
			rest := append(append([]Ref(nil), remaining[:i]...), remaining[i+1:]...)
			if err := visit(next, step.Tree, append(prefix, step), rest, blocked || step.State == "conflict"); err != nil {
				return err
			}
		}
		return nil
	}
	return visit(r.Base.Commit, tree, nil, r.Tips, false)
}

func simulate(ctx context.Context, repo, base string, names []string, patch, demo bool) (Report, error) {
	var blank Report
	if !demo && (len(names) < 2 || len(names) > 4) {
		return blank, errors.New("provide two to four branch tips")
	}
	root, err := os.MkdirTemp("", "merge-prism-*")
	if err != nil {
		return blank, err
	}
	defer os.RemoveAll(root)
	if demo {
		repo, base, names, err = fixture(ctx, root)
		if err != nil {
			return blank, err
		}
		patch = true
	}
	repo, err = filepath.Abs(repo)
	if err != nil {
		return blank, err
	}
	source := isolated(ctx, repo, root)
	g, err := scratch(source, root)
	if err != nil {
		return blank, err
	}
	start, err := source.resolve(base)
	if err != nil {
		return blank, err
	}
	report := Report{Base: start, Trees: []string{}, Comparisons: []Comparison{}}
	known := map[string]string{start.Commit: base}
	for _, name := range names {
		tip, err := source.resolve(name)
		if err != nil {
			return blank, err
		}
		if old, ok := known[tip.Commit]; ok {
			return blank, fmt.Errorf("%s and %s point to the same commit", old, name)
		}
		known[tip.Commit] = name
		report.Tips = append(report.Tips, tip)
	}
	tree, err := g.id("", "rev-parse", "--verify", start.Commit+"^{tree}")
	if err != nil {
		return blank, err
	}
	if err = report.explore(tree, g.advance); err != nil {
		return blank, err
	}
	for i := 1; i < len(report.Trees); i++ {
		delta, err := g.compare(report.Trees[0], report.Trees[i], patch)
		if err != nil {
			return blank, err
		}
		report.Comparisons = append(report.Comparisons, delta)
	}
	return report, nil
}

func (r Report) strictStatus() int {
	if r.Clean == 0 {
		return 3
	}
	if len(r.Trees) > 1 {
		return 4
	}
	if r.Clean < len(r.Routes) {
		return 1
	}
	return 0
}
