package main

import (
	"context"
	"fmt"
	"path/filepath"
)

// Construct actual Git commits without checking out files. The union driver
// makes both additions survive, in the order of integration.
func fixture(ctx context.Context, root string) (string, string, []string, error) {
	dir := filepath.Join(root, "sample.git")
	g := isolated(ctx, root, root)
	if _, err := g.text("", "init", "--bare", "-q", "--template=", "--initial-branch=main", dir); err != nil {
		return "", "", nil, err
	}
	g.dir = dir
	commits := map[string]string{}
	changes := []struct{ ref, parent, policy, tools string }{
		{"main", "", "local", "core"},
		{"agent/router", "main", "fast", "core"},
		{"agent/search", "main", "balanced", "core\nsearch"},
		{"agent/metrics", "agent/router", "balanced", "core\nmetrics"},
	}
	for _, c := range changes {
		var entries string
		for _, file := range []struct{ name, body string }{
			{".gitattributes", "tools.list merge=union"}, {"policy.txt", c.policy}, {"tools.list", c.tools},
		} {
			blob, err := g.id(file.body+"\n", "hash-object", "-w", "--stdin")
			if err != nil {
				return "", "", nil, err
			}
			entries += fmt.Sprintf("100644 blob %s\t%s\n", blob, file.name)
		}
		tree, err := g.id(entries, "mktree")
		if err != nil {
			return "", "", nil, err
		}
		args := []string{"commit-tree", tree}
		if c.parent != "" {
			args = append(args, "-p", commits[c.parent])
		}
		id, err := g.id(c.ref+"\n", args...)
		if err != nil {
			return "", "", nil, err
		}
		commits[c.ref] = id
		if _, err = g.text("", "update-ref", "refs/heads/"+c.ref, id); err != nil {
			return "", "", nil, err
		}
	}
	return dir, "main", []string{"agent/router", "agent/search", "agent/metrics"}, nil
}
