package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

func shuffle[T any](rng *rand.Rand, s []T) {
	rng.Shuffle(len(s), func(i, j int) { s[i], s[j] = s[j], s[i] })
}

func shuffleSequences(rng *rand.Rand, n *yaml.Node) {
	if n.Kind == yaml.MappingNode {
		for i := 0; i+1 < len(n.Content); i += 2 {
			switch n.Content[i].Value {
			case "containers", "initContainers", "args", "volumes", "volumeMounts", "volumeClaimTemplates":
				if v := n.Content[i+1]; v.Kind == yaml.SequenceNode {
					shuffle(rng, v.Content)
				}
			}
		}
	}
	for _, c := range n.Content {
		shuffleSequences(rng, c)
	}
}

func shuffleRendered(t *testing.T, rng *rand.Rand, data []byte) []byte {
	t.Helper()
	dec := yaml.NewDecoder(bytes.NewReader(data))
	var docs []*yaml.Node
	for {
		var n yaml.Node
		if err := dec.Decode(&n); err == io.EOF {
			break
		} else if err != nil {
			t.Fatal(err)
		}
		shuffleSequences(rng, &n)
		docs = append(docs, &n)
	}
	shuffle(rng, docs)
	var out bytes.Buffer
	enc := yaml.NewEncoder(&out)
	for _, d := range docs {
		if err := enc.Encode(d); err != nil {
			t.Fatal(err)
		}
	}
	if err := enc.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func writeJSON(t *testing.T, path string, v any) {
	t.Helper()
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func readJSON(t *testing.T, path string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(readFile(t, path)), &m); err != nil {
		t.Fatal(err)
	}
	return m
}

// Returns a map from every original index digest to its shuffled digest.
func shuffledRelease(t *testing.T, rng *rand.Rand, base, name string) (string, map[string]string) {
	t.Helper()
	dir := copyRelease(t, base, name)
	rendered := filepath.Join(dir, "rendered.yaml")
	if err := os.WriteFile(rendered, shuffleRendered(t, rng, []byte(readFile(t, rendered))), 0o644); err != nil {
		t.Fatal(err)
	}
	release := readJSON(t, filepath.Join(dir, "release.json"))
	images := release["images"].([]any)
	digests := map[string]string{}
	for _, img := range images {
		img := img.(map[string]any)
		path := filepath.Join(dir, img["index"].(string))
		index := readJSON(t, path)
		if entries, ok := index["manifests"].([]any); ok {
			shuffle(rng, entries)
		}
		writeJSON(t, path, index)
		sum := sha256.Sum256([]byte(readFile(t, path)))
		updated := "sha256:" + hex.EncodeToString(sum[:])
		digests[img["digest"].(string)] = updated
		img["digest"] = updated
	}
	shuffle(rng, images)
	writeJSON(t, filepath.Join(dir, "release.json"), release)
	return dir, digests
}

func TestShuffledInputGivesIdenticalOutput(t *testing.T) {
	for _, c := range allCases(t) {
		for _, format := range []string{"json", "terminal", "markdown"} {
			for _, strict := range []bool{false, true} {
				_, want, _ := invoke(t, fixedNow, checkArgs(c, format, strict)...)
				for seed := uint64(1); seed <= 4; seed++ {
					rng := rand.New(rand.NewPCG(seed, seed*7919))
					cand, candDigests := shuffledRelease(t, rng, c.Root, strings.TrimPrefix(c.Candidate, "releases/"))
					base, baseDigests := shuffledRelease(t, rng, c.Root, strings.TrimPrefix(c.Baseline, "releases/"))
					changed := 0
					args := checkArgs(c, format, strict)
					args[1], args[3] = cand, base
					code, got, stderr := invoke(t, fixedNow, args...)
					if stderr != "" {
						t.Fatalf("%s seed %d: exit %d: %s", c.Name, seed, code, stderr)
					}
					for _, m := range []map[string]string{candDigests, baseDigests} {
						for old, updated := range m {
							if old != updated {
								changed++
								got = strings.ReplaceAll(got, updated, old)
							}
						}
					}
					if indexed := len(candDigests) + len(baseDigests); indexed > 0 && changed == 0 {
						t.Errorf("%s seed %d: no index digest changed", c.Name, seed)
					}
					if got != want {
						t.Errorf("%s %s strict=%v seed %d: output differs", c.Name, format, strict, seed)
					}
				}
			}
		}
	}
}
