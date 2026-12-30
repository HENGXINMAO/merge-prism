package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"time"
)

func run(ctx context.Context, args []string, out, log io.Writer) int {
	fs := flag.NewFlagSet("merge-prism", flag.ContinueOnError)
	fs.SetOutput(log)
	base := fs.String("base", "HEAD", "base ref or commit")
	repo := fs.String("repo", ".", "path to a full local repository")
	demo := fs.Bool("demo", false, "simulate the bundled three-agent history with a patch preview")
	html := fs.String("html", "", "create a new offline report at this path")
	patch := fs.Bool("patch", false, "include up to 16 KiB of source diff per alternative tree")
	check := fs.Bool("check", false, "return a nonzero status for blocked or divergent orders")
	fs.Usage = func() {
		fmt.Fprintln(log, "Usage: merge-prism [options] branch-one branch-two [branch-three [branch-four]]\n       merge-prism -demo [-html review.html]")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if *demo && (fs.NArg() != 0 || *base != "HEAD" || *repo != ".") {
		fmt.Fprintln(log, "-demo cannot be combined with repository inputs")
		return 2
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	report, err := simulate(ctx, *repo, *base, fs.Args(), *patch, *demo)
	if err == nil && *html != "" {
		err = writeHTML(*html, report)
	}
	if err == nil {
		encoder := json.NewEncoder(out)
		encoder.SetIndent("", "  ")
		err = encoder.Encode(report)
	}
	if err != nil {
		fmt.Fprintln(log, "merge-prism:", err)
		return 2
	}
	if *check {
		return report.strictStatus()
	}
	return 0
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	code := run(ctx, os.Args[1:], os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}
