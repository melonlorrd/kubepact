package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unicode"

	"github.com/melonlorrd/kubepact/internal/imageref"
	"github.com/melonlorrd/kubepact/internal/input"
	"github.com/melonlorrd/kubepact/internal/model"
	"github.com/melonlorrd/kubepact/internal/registry"
	"github.com/melonlorrd/kubepact/internal/release"
)

const (
	usage        = "usage: kubepact-images (--list | --profile <file> --out <new-dir>) <file>..."
	imageTimeout = 2 * time.Minute
)

type options struct {
	list         bool
	profile, out string
	files        []string
}

type usageError struct{ error }

type imageEntry struct {
	Reference string `json:"reference"`
	Index     string `json:"index"`
	Digest    string `json:"digest"`
}

type imagesFile struct {
	APIVersion string             `json:"apiVersion"`
	Images     []imageEntry       `json:"images"`
	Blobs      string             `json:"blobs"`
	Failures   []imageref.Failure `json:"failures,omitempty"`
}

type outcome struct {
	preview  []string
	total    int
	failures []string
}

func main() {
	os.Exit(execute(os.Args[1:], os.Stdout, os.Stderr, registry.DefaultTransport(), imageTimeout))
}

func execute(args []string, stdout, stderr io.Writer, transport http.RoundTripper, timeout time.Duration) int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return run(ctx, args, stdout, stderr, registry.Client{Transport: transport, Timeout: timeout})
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer, client registry.Client) (code int) {
	if len(args) == 1 && args[0] == "--version" {
		if _, err := io.WriteString(stdout, "kubepact-images "+release.Version+"\n"); err != nil {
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
	res, err := collect(ctx, args, client)
	if err != nil {
		var u usageError
		fail(stderr, err.Error(), errors.As(err, &u))
		return 3
	}
	if res.preview != nil {
		for _, ref := range res.preview {
			fmt.Fprintln(stdout, imageref.Display(ref))
		}
		return 0
	}
	fmt.Fprintf(stdout, "%d of %d images have data\n", res.total-len(res.failures), res.total)
	for _, line := range res.failures {
		fmt.Fprintf(stderr, "kubepact-images: %s\n", line)
	}
	if len(res.failures) > 0 {
		return 2
	}
	return 0
}

func fail(stderr io.Writer, msg string, withUsage bool) {
	text := "kubepact-images: " + clean(msg) + "\n"
	if withUsage {
		text += usage + "\n"
	}
	io.WriteString(stderr, text)
}

func clean(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsPrint(r) {
			return r
		}
		return unicode.ReplacementChar
	}, s)
}

func parse(args []string) (options, error) {
	var opts options
	fs := flag.NewFlagSet("kubepact-images", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.BoolVar(&opts.list, "list", false, "")
	fs.StringVar(&opts.profile, "profile", "", "")
	fs.StringVar(&opts.out, "out", "", "")
	rest := args
	for len(rest) > 0 {
		if err := fs.Parse(rest); err != nil {
			return options{}, err
		}
		consumed := len(rest) - fs.NArg()
		if consumed > 0 && rest[consumed-1] == "--" {
			opts.files = append(opts.files, fs.Args()...)
			break
		}
		if rest = fs.Args(); len(rest) > 0 {
			opts.files = append(opts.files, rest[0])
			rest = rest[1:]
		}
	}
	switch {
	case opts.list && opts.out != "":
		return options{}, errors.New("--list cannot write --out")
	case !opts.list && opts.profile == "":
		return options{}, errors.New("--profile is required and must not be empty")
	case !opts.list && opts.out == "":
		return options{}, errors.New("--out is required and must not be empty")
	case len(opts.files) == 0:
		return options{}, errors.New("want at least one file")
	}
	opts.out = filepath.Clean(opts.out)
	return opts, nil
}

func collect(ctx context.Context, args []string, client registry.Client) (outcome, error) {
	opts, err := parse(args)
	if err != nil {
		return outcome{}, usageError{err}
	}
	if opts.list {
		refs, err := input.ImageReferences(opts.files)
		return outcome{preview: append([]string{}, refs...)}, err
	}
	platform, err := input.ReadPlatform(opts.profile)
	if err != nil {
		return outcome{}, err
	}
	references, err := input.ImageReferences(opts.files)
	if err != nil {
		return outcome{}, err
	}
	if len(references) > input.MaxImages {
		return outcome{}, errors.New("too many image references")
	}
	remaining := input.MaxEvidenceBytes
	if _, err := os.Lstat(opts.out); err == nil {
		return outcome{}, fmt.Errorf("--out: %s already exists", opts.out)
	} else if !errors.Is(err, os.ErrNotExist) {
		return outcome{}, err
	}
	tmp, err := os.MkdirTemp(filepath.Dir(opts.out), "."+filepath.Base(opts.out)+"-")
	if err != nil {
		return outcome{}, err
	}
	defer os.RemoveAll(tmp)
	blobs := filepath.Join(tmp, input.BlobsDirectory)
	if err := os.Mkdir(blobs, 0o700); err != nil {
		return outcome{}, err
	}

	snapshot := imagesFile{APIVersion: model.APIVersion, Images: []imageEntry{}, Blobs: input.BlobsDirectory}
	res := outcome{total: len(references)}
	for _, text := range references {
		if ctx.Err() != nil {
			return outcome{}, errors.New("interrupted")
		}
		digest, files, stage, err := collectImage(ctx, client, platform, text)
		if err != nil {
			why := reason(err)
			res.failures = append(res.failures, imageref.Display(text)+": "+why)
			if stage != "" {
				var request *registry.StageError
				if errors.As(err, &request) {
					stage = request.Stage
				}
				failure := imageref.Failure{Reference: text, Platform: platform.OS + "/" + platform.Architecture, Stage: stage, Reason: why}
				if err := failure.Validate(); err != nil {
					return outcome{}, err
				}
				snapshot.Failures = append(snapshot.Failures, failure)
			}
			continue
		}
		for name, data := range files {
			remaining -= len(data)
			if remaining < 0 {
				return outcome{}, errors.New("image data exceeds size limit")
			}
			if err := os.WriteFile(filepath.Join(blobs, name), data, 0o600); err != nil {
				return outcome{}, err
			}
		}
		snapshot.Images = append(snapshot.Images, imageEntry{Reference: text, Index: input.BlobsDirectory + "/" + strings.TrimPrefix(digest, "sha256:"), Digest: digest})
	}
	if ctx.Err() != nil {
		return outcome{}, errors.New("interrupted")
	}
	if err := writeImages(filepath.Join(tmp, "images.json"), snapshot); err != nil {
		return outcome{}, err
	}
	if err := os.Rename(tmp, opts.out); err != nil {
		return outcome{}, err
	}
	return res, nil
}

func writeImages(path string, snapshot imagesFile) error {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(snapshot); err != nil {
		return err
	}
	return os.WriteFile(path, b.Bytes(), 0o600)
}

// Returns the files of the image by hex digest, written only if the whole image was read.
func collectImage(ctx context.Context, client registry.Client, platform input.Platform, text string) (string, map[string][]byte, string, error) {
	ref, err := registry.Parse(text)
	if err != nil {
		return "", nil, "", err
	}
	session, stop := client.Open(ctx, ref)
	defer stop()
	index, digest, err := session.Manifest(ref.Target())
	if err != nil {
		return "", nil, "manifest", err
	}
	files := map[string][]byte{strings.TrimPrefix(digest, "sha256:"): index}
	stage := "validation"
	keep := func(operation string, fetch func(string) ([]byte, error)) func(string) ([]byte, error) {
		return func(d string) ([]byte, error) {
			data, err := fetch(d)
			if err == nil {
				files[strings.TrimPrefix(d, "sha256:")] = data
			} else {
				stage = operation
			}
			return data, err
		}
	}
	manifest := func(d string) ([]byte, error) {
		data, _, err := session.Manifest(d)
		return data, err
	}
	if err := input.WalkImage(index, digest, platform, keep("platformManifest", manifest), keep("config", session.Blob)); err != nil {
		return "", nil, stage, err
	}
	return digest, files, "", nil
}

func reason(err error) string {
	var r registry.Error
	switch {
	case errors.As(err, &r):
		return string(r)
	case input.IsUnsupportedContent(err):
		return string(registry.Unsupported)
	}
	return string(registry.InvalidContent)
}
