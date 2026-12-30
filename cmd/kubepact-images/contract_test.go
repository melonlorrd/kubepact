package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

func TestImagesJSONMatchesTheSchema(t *testing.T) {
	const name = "../../schemas/images.schema.json"
	f, err := os.Open(name)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	doc, err := jsonschema.UnmarshalJSON(f)
	if err != nil {
		t.Fatal(err)
	}
	c := jsonschema.NewCompiler()
	if err := c.AddResource(name, doc); err != nil {
		t.Fatal(err)
	}
	schema, err := c.Compile(name)
	if err != nil {
		t.Fatal(err)
	}
	for _, images := range [][]string{{ref, "ghcr.io/org/b:2"}, nil} {
		_, n := registryWith(t, map[string]image{"org/app:1": buildImage("1"), "org/b:2": buildImage("2")})
		s := newSetup(t)
		args := s.args(plainFile(t, s.dir, "new.yaml", images...))
		if images == nil {
			args = s.args(write(t, filepath.Join(s.dir, "cm.yaml"), "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: x\n"))
		}
		if r := runCLI(t, n, args...); r.code != 0 {
			t.Fatal(r)
		}
		data, err := os.ReadFile(filepath.Join(s.out, "images.json"))
		if err != nil {
			t.Fatal(err)
		}
		v, err := jsonschema.UnmarshalJSON(bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		if err := schema.Validate(v); err != nil {
			t.Errorf("%s: %v", data, err)
		}
	}
}

func TestCheckerDoesNotDependOnTheRegistryClient(t *testing.T) {
	out, err := exec.Command("go", "list", "-deps", "../kubepact").Output()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), "kubepact/internal/input") {
		t.Fatalf("the dependency list looks wrong:\n%s", out)
	}
	if strings.Contains(string(out), "kubepact/internal/registry") {
		t.Errorf("the checker depends on the registry client")
	}
}
