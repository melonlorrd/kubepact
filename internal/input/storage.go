package input

import (
	"fmt"
	"math"
	"path"
	"regexp"
	"slices"
	"strings"
)

type Mount struct {
	ReadOnly bool
	Path     string
	Claim    string  // empty for every other volume type
	Folder   *string // nil when set by subPathExpr
}

var claimName = regexp.MustCompile(`^[a-z0-9]([-a-z0-9.]*[a-z0-9])?$`)

type volume struct {
	claim    string
	readOnly bool
}

type volumes map[string]volume

func (p *parser) volumes(spec any, spath string) (volumes, error) {
	vols := volumes{}
	list, _, err := p.list(spec, spath, "volumes")
	if err != nil {
		return nil, err
	}
	for i, item := range list {
		ipath := index(join(spath, "volumes"), i)
		if !isMap(item) {
			return nil, p.fail(ipath, "want an object")
		}
		name, err := p.text(item, ipath, "name")
		if err != nil {
			return nil, err
		}
		if _, dup := vols[name]; dup {
			return nil, p.fail(join(ipath, "name"), "duplicate volume name")
		}
		vols[name] = volume{}
		source, ok, err := p.object(item, ipath, "persistentVolumeClaim")
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		claimPath := join(ipath, "persistentVolumeClaim")
		if raw, ok := get(source, "readOnly"); ok && p.inv != nil {
			if _, valid := raw.(bool); !valid {
				return nil, p.fail(join(claimPath, "readOnly"), "want a boolean")
			}
		}
		claim, err := p.text(source, claimPath, "claimName")
		if err != nil {
			return nil, err
		}
		if !claimName.MatchString(claim) {
			return nil, p.fail(join(claimPath, "claimName"), "invalid name")
		}
		vols[name] = volume{claim: claim, readOnly: nested(source, "readOnly") == true}
	}
	return vols, nil
}

func (p *parser) claimTemplates(statefulSet any, spath, owner string, vols volumes) error {
	list, _, err := p.list(statefulSet, spath, "volumeClaimTemplates")
	if err != nil {
		return err
	}
	ordinal := func(obj any, key string, def int64) (int64, error) {
		raw, ok := get(obj, key)
		if !ok {
			return def, nil
		}
		n, ok := userID(raw)
		if !ok || n < 0 || n > math.MaxInt32 {
			return 0, p.fail(join(spath, key), "invalid ordinal or replica count")
		}
		return n, nil
	}
	ordinals, _, err := p.object(statefulSet, spath, "ordinals")
	if err != nil {
		return err
	}
	start, err := ordinal(ordinals, "start", 0)
	if err != nil {
		return err
	}
	replicas, err := ordinal(statefulSet, "replicas", 1)
	if err != nil {
		return err
	}
	suffix := fmt.Sprint(start)
	if replicas != 1 {
		suffix = fmt.Sprintf("[%d:%d]", start, start+replicas)
	}
	seen := map[string]bool{}
	for i, item := range list {
		ipath := index(join(spath, "volumeClaimTemplates"), i)
		if !isMap(item) {
			return p.fail(ipath, "want an object")
		}
		meta, mpath, err := p.descend(item, ipath, "metadata")
		if err != nil {
			return err
		}
		name, err := p.text(meta, mpath, "name")
		if err != nil {
			return err
		}
		if !claimName.MatchString(name) {
			return p.fail(join(mpath, "name"), "invalid name")
		}
		if seen[name] {
			return p.fail(join(mpath, "name"), "duplicate claim template name")
		}
		seen[name] = true
		vols[name] = volume{claim: name + "-" + owner + "-" + suffix}
	}
	return nil
}

func (p *parser) mounts(container any, cpath string, vols volumes) ([]Mount, error) {
	list, _, err := p.list(container, cpath, "volumeMounts")
	if err != nil {
		return nil, err
	}
	var mounts []Mount
	paths := map[string]bool{}
	for i, item := range list {
		ipath := index(join(cpath, "volumeMounts"), i)
		if !isMap(item) {
			return nil, p.fail(ipath, "want an object")
		}
		name, err := p.text(item, ipath, "name")
		if err != nil {
			return nil, err
		}
		mountPath, err := p.text(item, ipath, "mountPath")
		if err != nil {
			return nil, err
		}
		vol, found := vols[name]
		if !found {
			return nil, p.fail(join(ipath, "name"), "volume not found")
		}
		if raw, ok := get(item, "readOnly"); ok && p.inv != nil {
			if _, valid := raw.(bool); !valid {
				return nil, p.fail(join(ipath, "readOnly"), "want a boolean")
			}
		}
		subPath, _, err := p.str(item, ipath, "subPath")
		if err != nil {
			return nil, err
		}
		expr, _, err := p.str(item, ipath, "subPathExpr")
		if err != nil {
			return nil, err
		}
		if err := p.relative(subPath, join(ipath, "subPath")); err != nil {
			return nil, err
		}
		if err := p.relative(expr, join(ipath, "subPathExpr")); err != nil {
			return nil, err
		}
		if subPath != "" && expr != "" {
			return nil, p.fail(join(ipath, "subPathExpr"), "conflicts with subPath")
		}
		m := Mount{Path: path.Clean("/" + mountPath), Claim: vol.claim, ReadOnly: vol.readOnly || nested(item, "readOnly") == true}
		if paths[m.Path] {
			return nil, p.fail(join(ipath, "mountPath"), "duplicate mount path")
		}
		paths[m.Path] = true
		if expr == "" {
			folder := path.Clean("/" + subPath)
			m.Folder = &folder
		}
		mounts = append(mounts, m)
	}
	return mounts, nil
}

func (p *parser) relative(value, field string) error {
	switch {
	case strings.HasPrefix(value, "/"):
		return p.fail(field, "must be a relative path")
	case slices.Contains(strings.Split(value, "/"), ".."):
		return p.fail(field, "must not contain '..'")
	}
	return nil
}
