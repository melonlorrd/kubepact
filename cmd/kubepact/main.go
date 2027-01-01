package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/melonlorrd/kubepact/internal/compare"
	"github.com/melonlorrd/kubepact/internal/input"
	"github.com/melonlorrd/kubepact/internal/model"
	"github.com/melonlorrd/kubepact/internal/policy"
	"github.com/melonlorrd/kubepact/internal/release"
	"github.com/melonlorrd/kubepact/internal/report"
	"github.com/melonlorrd/kubepact/internal/resolve"
)

const (
	usage   = "usage: kubepact check <candidate-dir|file> --profile <file> [--baseline <dir|file>] [--namespace <name>] [--images <dir>] [--baseline-images <dir>] [--upgrade] [--format terminal|json|markdown] [--as-of <UTC time>] [--strict]"
	timeout = 60 * time.Second
)

type options struct {
	baselineImages                                          string
	upgrade                                                 bool
	candidate, baseline, profile, format, namespace, images string
	asOf                                                    time.Time
	strict                                                  bool
}

type usageError struct{ error }

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr, time.Now))
}

func run(args []string, stdout, stderr io.Writer, now func() time.Time) (code int) {
	if len(args) == 1 && args[0] == "--version" {
		if _, err := io.WriteString(stdout, "kubepact "+release.Version+"\n"); err != nil {
			return 3
		}
		return 0
	}
	defer func() {
		if recover() != nil {
			fail(stderr, "internal error", false)
			code = 3
		}
	}()
	out, err := check(args, now)
	if err == nil {
		if _, err = stdout.Write(out.text); err == nil {
			return out.exitCode
		}
	}
	var u usageError
	fail(stderr, err.Error(), errors.As(err, &u))
	return 3
}

func fail(stderr io.Writer, msg string, withUsage bool) {
	text := "kubepact: " + report.Clean(msg) + "\n"
	if withUsage {
		text += usage + "\n"
	}
	io.WriteString(stderr, text)
}

type output struct {
	text     []byte
	exitCode int
}

func check(args []string, now func() time.Time) (output, error) {
	opts, err := parse(args, now)
	if err != nil {
		return output{}, usageError{err}
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	type response struct {
		out output
		err error
	}
	done := make(chan response, 1)
	go func() {
		var r response
		defer func() {
			if recover() != nil {
				r.err = errors.New("internal error")
			}
			done <- r
		}()
		r.out, r.err = evaluate(ctx, opts)
	}()
	select {
	case <-ctx.Done():
		return output{}, ctx.Err()
	case result := <-done:
		return result.out, result.err
	}
}

func evaluate(ctx context.Context, opts options) (output, error) {
	in, err := input.ReadWithOptions(opts.candidate, opts.baseline, opts.profile, input.Options{BaselineImages: opts.baselineImages, Upgrade: opts.upgrade, Namespace: opts.namespace, Images: opts.images})
	if err != nil {
		return output{}, err
	}
	res, err := resolve.Resolve(in)
	if err != nil {
		return output{}, err
	}
	evaluator, err := policy.New(ctx)
	if err != nil {
		return output{}, err
	}
	results, err := evaluator.Results(ctx, res.Candidate)
	if err != nil {
		return output{}, err
	}
	var baseline []model.Result
	var changes []model.Change
	if in.Baseline != nil {
		if baseline, err = evaluator.Results(ctx, res.Baseline); err != nil {
			return output{}, err
		}
		if changes, err = compare.Changes(baseline, results); err != nil {
			return output{}, err
		}
		stored, err := evaluator.Results(ctx, slices.Concat(res.Storage, res.Transitions))
		if err != nil {
			return output{}, err
		}
		results = append(results, stored...)
		slices.SortFunc(results, func(a, b model.Result) int { return a.Key.Compare(b.Key) })
	}
	r, err := report.Build(in, opts.asOf, res, results, changes, opts.strict)
	if err != nil {
		return output{}, err
	}
	var buf bytes.Buffer
	switch opts.format {
	case "json":
		data, err := model.Encode(r)
		if err != nil {
			return output{}, err
		}
		buf.Write(data)
	case "markdown":
		err = report.Markdown(&buf, r)
	default:
		err = report.Terminal(&buf, r, res, baseline)
	}
	if err != nil {
		return output{}, err
	}
	return output{buf.Bytes(), r.Gate.ExitCode}, nil
}

func parse(args []string, now func() time.Time) (options, error) {
	if len(args) == 0 || args[0] != "check" {
		return options{}, errors.New("missing or unknown command, want check")
	}
	var opts options
	var asOf string
	fs := flag.NewFlagSet("check", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.StringVar(&opts.baseline, "baseline", "", "")
	fs.StringVar(&opts.profile, "profile", "", "")
	fs.StringVar(&opts.namespace, "namespace", "", "")
	fs.StringVar(&opts.baselineImages, "baseline-images", "", "")
	fs.StringVar(&opts.images, "images", "", "")
	fs.StringVar(&opts.format, "format", "terminal", "")
	fs.StringVar(&asOf, "as-of", "", "")
	fs.BoolVar(&opts.upgrade, "upgrade", false, "")
	fs.BoolVar(&opts.strict, "strict", false, "")

	var positional []string
	rest := args[1:]
	for len(rest) > 0 {
		if err := fs.Parse(rest); err != nil {
			return options{}, err
		}
		consumed := len(rest) - fs.NArg()
		if consumed > 0 && rest[consumed-1] == "--" {
			positional = append(positional, fs.Args()...)
			break
		}
		if rest = fs.Args(); len(rest) > 0 {
			positional = append(positional, rest[0])
			rest = rest[1:]
		}
	}
	if len(positional) != 1 {
		return options{}, fmt.Errorf("want one candidate, got %d arguments", len(positional))
	}
	opts.candidate = positional[0]

	set := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { set[f.Name] = true })
	switch {
	case opts.profile == "":
		return options{}, errors.New("--profile is required and must not be empty")
	case set["baseline"] && opts.baseline == "":
		return options{}, errors.New("--baseline must not be empty")
	case set["namespace"] && opts.namespace == "":
		return options{}, errors.New("--namespace must not be empty")
	case set["baseline-images"] && opts.baselineImages == "":
		return options{}, errors.New("--baseline-images must not be empty")
	case set["images"] && opts.images == "":
		return options{}, errors.New("--images must not be empty")
	case opts.format != "terminal" && opts.format != "json" && opts.format != "markdown":
		return options{}, fmt.Errorf("unknown format %q, want terminal, json or markdown", opts.format)
	}
	if !set["as-of"] {
		opts.asOf = now().UTC().Truncate(time.Second)
		return opts, nil
	}
	t, err := time.Parse(time.RFC3339, asOf)
	if err != nil || !strings.HasSuffix(asOf, "Z") {
		return options{}, fmt.Errorf("--as-of %q must be an RFC 3339 time ending in Z", asOf)
	}
	opts.asOf = t.UTC()
	return opts, nil
}
