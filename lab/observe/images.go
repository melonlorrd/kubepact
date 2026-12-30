package main

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"strings"
	"sync/atomic"
	"time"
)

type artifact struct {
	body   []byte
	digest string
	media  string
}

func load(file, media string) (artifact, error) {
	b, err := os.ReadFile(file)
	return artifact{b, fmt.Sprintf("sha256:%x", sha256.Sum256(b)), media}, err
}

type registry struct {
	server                *http.Server
	current               atomic.Pointer[artifact]
	original, replacement artifact
}

func startRegistry() (*registry, error) {
	var r registry
	files := map[string]artifact{}
	layer, err := load("layer.gz", "application/octet-stream")
	if err != nil {
		return nil, err
	}
	files["blobs/"+layer.digest] = layer
	for dir, target := range map[string]*artifact{"original": &r.original, "replacement": &r.replacement} {
		*target, err = load(dir+"/index", "application/vnd.oci.image.index.v1+json")
		if err != nil {
			return nil, err
		}
		files["manifests/"+target.digest] = *target
		blobs, err := os.ReadDir(dir + "/blobs")
		if err != nil {
			return nil, err
		}
		for _, entry := range blobs {
			a, err := load(dir+"/blobs/"+entry.Name(), "application/octet-stream")
			if err != nil {
				return nil, err
			}
			var doc struct{ MediaType string }
			if json.Unmarshal(a.body, &doc) != nil || a.digest != "sha256:"+entry.Name() {
				return nil, errors.New("bad registry artifact")
			}
			if doc.MediaType != "" {
				a.media = doc.MediaType
				files["manifests/"+a.digest] = a
			} else {
				files["blobs/"+a.digest] = a
			}
		}
	}
	r.current.Store(&r.original)
	files["manifests/next"] = r.replacement
	handler := http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path == "/v2/" {
			w.WriteHeader(200)
			return
		}
		path, ok := strings.CutPrefix(req.URL.Path, "/v2/lab/marker/")
		if !ok {
			http.NotFound(w, req)
			return
		}
		item, found := files[path]
		if path == "manifests/stable" {
			item, found = *r.current.Load(), true
		}
		if !found {
			http.NotFound(w, req)
			return
		}
		w.Header().Set("Content-Type", item.media)
		w.Header().Set("Docker-Content-Digest", item.digest)
		w.Header().Set("Content-Length", fmt.Sprint(len(item.body)))
		if req.Method != "HEAD" {
			_, _ = w.Write(item.body)
		}
	})
	listener, err := net.Listen("tcp4", "127.0.0.1:5000")
	if err != nil {
		return nil, err
	}
	r.server = &http.Server{Handler: handler, ReadHeaderTimeout: 5 * time.Second}
	go r.server.Serve(listener)
	return &r, nil
}

func (r *registry) publish(ns string) {
	if ns == "republished" || ns == "moved" {
		r.current.Store(&r.replacement)
	}
}

func identity(ns, resource string, expected *artifact) (string, error) {
	id, err := kc(ns, "get", resource, "-o", "jsonpath={.status.containerStatuses[0].imageID}")
	if err != nil || !strings.HasSuffix(id, "@"+expected.digest) {
		return "", errors.New("unexpected pulled image identity")
	}
	return expected.digest, nil
}

func dataPath(ns string) (string, any, error) {
	r, err := startRegistry()
	if err != nil {
		return "", nil, err
	}
	defer r.server.Close()
	evidence := map[string]string{}
	for _, step := range []string{"write", "restart", "upgrade"} {
		file := "old.yaml"
		if step != "write" {
			if _, err := kc(ns, "delete", "pod", "db", "--timeout=25s"); err != nil {
				return "", evidence, errors.New("Pod deletion failed")
			}
		}
		if step == "upgrade" {
			r.publish(ns)
			file = "new.yaml"
		}
		if apply(ns, file) != nil {
			return "", evidence, errors.New("PVC or Pod setup failed")
		}
		if _, err := kc(ns, "wait", "--for=condition=Ready", "pod/db", "--timeout=45s"); err != nil {
			return "", evidence, errors.New("marker Pod unavailable")
		}
		digest, err := identity(ns, "pod/db", r.current.Load())
		if err != nil {
			return "", evidence, err
		}
		evidence[step+"Digest"] = digest
		got, err := kc(ns, "exec", "pod/db", "--", "/marker", step)
		if err != nil || (got != "present\npresent" && got != "missing\npresent") {
			return "", evidence, errors.New("marker read failed or original data unavailable")
		}
		evidence[step] = strings.Split(got, "\n")[0]
		if step != "upgrade" && evidence[step] != "present" {
			return "", evidence, errors.New("marker lost before upgrade")
		}
	}
	evidence["originalPathAfterUpgrade"] = "present"
	if evidence["upgrade"] == "present" {
		return "persisted", evidence, nil
	}
	return "outside", evidence, nil
}

func rollback(ns string) (string, any, error) {
	r, err := startRegistry()
	if err != nil {
		return "", nil, err
	}
	defer r.server.Close()
	evidence := map[string]string{}
	for _, step := range []string{"install", "upgrade", "rollback"} {
		args := []string{step, "app", "rollback", "--set", "tag=stable"}
		want := &r.original
		switch step {
		case "upgrade":
			args[4] = "tag=next"
			want = &r.replacement
		case "rollback":
			r.publish(ns)
			args = []string{"rollback", "app", "1"}
			want = r.current.Load()
		}
		if helm(ns, args...) != nil || rollout(ns, "app") != nil {
			return "", evidence, fmt.Errorf("Helm %s failed", step)
		}
		pod, err := kc(ns, "get", "pods", "-l", "app=marker", "--field-selector=status.phase=Running", "-o", "jsonpath={.items[0].metadata.name}")
		if err != nil || pod == "" {
			return "", evidence, errors.New("missing rollout Pod")
		}
		id, err := identity(ns, "pod/"+pod, want)
		if err != nil {
			return "", evidence, err
		}
		evidence[step] = id
	}
	if evidence["install"] == evidence["rollback"] {
		return "original", evidence, nil
	}
	return "replacement", evidence, nil
}
