package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"

	"go.yaml.in/yaml/v3"
)

type deployment struct {
	APIVersion string `yaml:"apiVersion"`
	Kind       string
	Metadata   struct {
		Name, Namespace string
		Annotations     map[string]string `json:"-"`
	}
	Spec struct {
		Selector map[string]any
		Template struct {
			Metadata struct{ Labels map[string]string }
		}
	}
}

func reduce(r io.Reader) (map[string]deployment, error) {
	items := map[string]deployment{}
	d := yaml.NewDecoder(r)
	for {
		var doc yaml.Node
		if err := d.Decode(&doc); err == io.EOF {
			break
		} else if err != nil {
			return nil, fmt.Errorf("invalid render")
		}
		var identity struct{ Kind string }
		if doc.Decode(&identity) != nil || identity.Kind != "Deployment" {
			continue
		}
		var item deployment
		if doc.Decode(&item) != nil {
			return nil, fmt.Errorf("invalid Deployment")
		}
		if item.APIVersion != "apps/v1" || item.Metadata.Annotations["helm.sh/hook"] != "" {
			continue
		}
		ns := item.Metadata.Namespace
		if ns == "" {
			ns = "apps"
		}
		name := ns + "/" + item.Metadata.Name
		if _, dup := items[name]; dup || item.Metadata.Name == "" {
			return nil, fmt.Errorf("ambiguous Deployment")
		}
		items[name] = item
	}
	return items, nil
}

func (d deployment) render() []byte {
	type obj = map[string]any
	manifest := obj{"apiVersion": "apps/v1", "kind": "Deployment", "metadata": obj{"name": "sample"},
		"spec": obj{"replicas": 0, "selector": d.Spec.Selector,
			"template": obj{"metadata": obj{"labels": d.Spec.Template.Metadata.Labels},
				"spec": obj{"automountServiceAccountToken": false, "containers": []obj{{"name": "app", "image": "example.invalid/holdout:1", "imagePullPolicy": "Never"}}}}}}
	b, err := json.Marshal(manifest)
	if err != nil {
		panic("cannot encode selector")
	}
	return b
}

func main() {
	if len(os.Args) == 1 {
		items, err := reduce(os.Stdin)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		if err := json.NewEncoder(os.Stdout).Encode(items); err != nil {
			panic(err)
		}
		return
	}
	if len(os.Args) != 5 {
		panic("expected OLD NEW BUNDLE PAIR")
	}
	read := func(path string) map[string]deployment {
		file, err := os.Open(path)
		if err != nil {
			panic(err)
		}
		defer file.Close()
		var data map[string]deployment
		if json.NewDecoder(file).Decode(&data) != nil {
			panic("invalid projection")
		}
		return data
	}
	old, new := read(os.Args[1]), read(os.Args[2])
	var names []string
	for name := range old {
		if _, ok := new[name]; ok {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	for i, name := range names {
		id := fmt.Sprintf("pair%s-%02d", os.Args[4], i+1)
		dir := filepath.Join(os.Args[3], id)
		if err := os.Mkdir(dir, 0700); err != nil {
			panic(err)
		}
		for file, item := range map[string]deployment{"old": old[name], "new": new[name]} {
			if err := os.WriteFile(filepath.Join(dir, file+".yaml"), item.render(), 0600); err != nil {
				panic(err)
			}
		}
		fmt.Printf("%s\t%s\n", id, name)
	}
}
