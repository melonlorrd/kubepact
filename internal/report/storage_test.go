package report

import (
	"os"
	"strings"
	"testing"

	"github.com/melonlorrd/kubepact/internal/model"
	"github.com/melonlorrd/kubepact/internal/resolve"
)

const storageSubject = "ns/Deployment/web/app/c"

type storageScene struct {
	path, claim string
	folder      *string // nil for a folder set by subPathExpr
	mounts      []string
	reason      model.ReasonCode
	omitMounts  bool
}

func storageKey(path string) model.Key {
	k := key("web")
	k.Pool, k.Assertion, k.Requirement = "_", resolve.StorageAssertion, path
	return k
}

func mountEntry(path string, folder *string) string {
	return resolve.StorageMount{Subject: subject("web"), Path: path, Folder: folder}.Entry()
}

func renderStorage(t *testing.T, sc storageScene) string {
	t.Helper()
	prefix := "baseline/" + storageSubject + "#storage[" + sc.path + "]."
	var facts []model.Fact
	var refs []string
	add := func(f model.Fact, err error) {
		facts = append(facts, mustFact(t, f, err))
		refs = append(refs, f.ID())
	}
	if sc.reason == model.ReasonAdmissionUnresolved {
		add(model.NewUnresolved("profile#admissionUnchanged", model.TypeStringList, model.StateMissing, "p.json#admissionUnchanged"))
	} else {
		add(model.NewString(prefix+"claim", sc.claim, "m#web"))
		if sc.folder == nil {
			add(model.NewUnresolved(prefix+"folder", model.TypeString, model.StateUnsupported, "m#web"))
		} else {
			add(model.NewString(prefix+"folder", *sc.folder, "m#web"))
		}
	}
	if !sc.omitMounts {
		id := "candidate/ns/" + sc.claim + "#mounts"
		if len(sc.mounts) == 0 {
			add(model.NewUnresolved(id, model.TypeStringList, model.StateAbsent, "m"))
		} else {
			add(model.NewStringList(id, sc.mounts, "m"))
		}
	}
	verdict := model.VerdictUnknown
	if sc.reason == model.ReasonStorageFolderChanged || sc.reason == model.ReasonStorageUnused {
		verdict = model.VerdictFail
	}
	x := model.Result{Key: storageKey(sc.path), Disposition: model.DispositionEvaluated, Verdict: verdict, ReasonCode: sc.reason, EvidenceRefs: refs}
	res := resolve.Resolution{Facts: facts}
	r, err := Build(inputs(true), asOf, res, []model.Result{x}, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	block, _, _ := strings.Cut(render(t, r, res, nil), "\n\nChecks\n")
	return block
}

func folder(s string) *string { return &s }

func TestStorageBlocks(t *testing.T) {
	tests := []struct {
		name string
		sc   storageScene
		want string
	}{
		{
			"folder changed",
			storageScene{path: "/var/spool/postfix", claim: "app-mail-*", folder: folder("/"), reason: model.ReasonStorageFolderChanged,
				mounts: []string{mountEntry("/var/spool/postfix", folder("/spool"))}},
			"FAIL   storage.continuity   ns/Deployment/web/app/c\n" +
				"       fail            STORAGE_FOLDER_CHANGED\n\n" +
				"       Path           /var/spool/postfix\n" +
				"       Baseline       claim app-mail-*\n                      folder /\n" +
				"       Candidate      ns/Deployment/web/app/c\n                      /var/spool/postfix, folder /spool",
		},
		{
			"unused",
			storageScene{path: "/data", claim: "data", folder: folder("/sub"), reason: model.ReasonStorageUnused},
			"FAIL   storage.continuity   ns/Deployment/web/app/c\n" +
				"       fail            STORAGE_UNUSED\n\n" +
				"       Path           /data\n" +
				"       Baseline       claim data\n                      folder /sub\n" +
				"       Candidate      claim not mounted",
		},
		{
			"path changed",
			storageScene{path: "/data", claim: "data", folder: folder("/sub"), reason: model.ReasonStoragePathChanged,
				mounts: []string{mountEntry("/other", folder("/sub"))}},
			"WARN   storage.continuity   ns/Deployment/web/app/c\n" +
				"       unknown         STORAGE_PATH_CHANGED\n\n" +
				"       Path           /data\n" +
				"       Baseline       claim data\n                      folder /sub\n" +
				"       Candidate      ns/Deployment/web/app/c\n                      /other, folder /sub",
		},
		{
			"subPathExpr in the baseline",
			storageScene{path: "/data", claim: "data", reason: model.ReasonStorageFolderUnresolved, omitMounts: true},
			"WARN   storage.continuity   ns/Deployment/web/app/c\n" +
				"       unknown         STORAGE_FOLDER_UNRESOLVED\n\n" +
				"       Path           /data\n" +
				"       Baseline       claim data\n                      folder set by subPathExpr",
		},
		{
			"subPathExpr in the candidate",
			storageScene{path: "/data", claim: "data", folder: folder("/sub"), reason: model.ReasonStorageFolderUnresolved,
				mounts: []string{mountEntry("/data", nil)}},
			"WARN   storage.continuity   ns/Deployment/web/app/c\n" +
				"       unknown         STORAGE_FOLDER_UNRESOLVED\n\n" +
				"       Path           /data\n" +
				"       Baseline       claim data\n                      folder /sub\n" +
				"       Candidate      ns/Deployment/web/app/c\n                      /data, folder set by subPathExpr",
		},
		{
			"subPathExpr on both sides",
			storageScene{path: "/data", claim: "data", reason: model.ReasonStorageFolderUnresolved,
				mounts: []string{mountEntry("/data", nil)}},
			"WARN   storage.continuity   ns/Deployment/web/app/c\n" +
				"       unknown         STORAGE_FOLDER_UNRESOLVED\n\n" +
				"       Path           /data\n" +
				"       Baseline       claim data\n                      folder set by subPathExpr\n" +
				"       Candidate      ns/Deployment/web/app/c\n                      /data, folder set by subPathExpr",
		},
		{
			"admission unresolved",
			storageScene{path: "/data", reason: model.ReasonAdmissionUnresolved, omitMounts: true},
			"WARN   storage.continuity   ns/Deployment/web/app/c\n" +
				"       unknown         ADMISSION_UNRESOLVED\n\n" +
				"       Path           /data",
		},
		{
			"several mounts",
			storageScene{path: "/data", claim: "data-web-*", folder: folder("/"), reason: model.ReasonStorageFolderChanged,
				mounts: []string{mountEntry("/data", folder("/a")), mountEntry("/other", folder("/b")), mountEntry("/x", nil)}},
			"FAIL   storage.continuity   ns/Deployment/web/app/c\n" +
				"       fail            STORAGE_FOLDER_CHANGED\n\n" +
				"       Path           /data\n" +
				"       Baseline       claim data-web-*\n                      folder /\n" +
				"       Candidate      ns/Deployment/web/app/c\n                      /data, folder /a\n" +
				"                      ns/Deployment/web/app/c\n                      /other, folder /b\n" +
				"                      ns/Deployment/web/app/c\n                      /x, folder set by subPathExpr",
		},
		{
			"escaped spaces and percent signs",
			storageScene{path: "/my data/50%", claim: "data", folder: folder("/a b/100%25"), reason: model.ReasonStorageFolderChanged,
				mounts: []string{mountEntry("/my data/50%", folder("/c d/%20"))}},
			"FAIL   storage.continuity   ns/Deployment/web/app/c\n" +
				"       fail            STORAGE_FOLDER_CHANGED\n\n" +
				"       Path           /my data/50%\n" +
				"       Baseline       claim data\n                      folder /a b/100%25\n" +
				"       Candidate      ns/Deployment/web/app/c\n                      /my data/50%, folder /c d/%20",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			want := tc.want + "\n" + strings.TrimSuffix(expectedAdvice(tc.sc.reason), "\n")
			if got := renderStorage(t, tc.sc); got != want {
				t.Errorf("got\n%s\nwant\n%s", got, want)
			}
		})
	}
}

func TestStorageBlockReplacesControlCharacters(t *testing.T) {
	evil := "/a\x1b[31m‮"
	out := renderStorage(t, storageScene{path: evil, claim: "data", folder: folder(evil), reason: model.ReasonStorageFolderChanged,
		mounts: []string{mountEntry(evil, folder(evil))}})
	if strings.ContainsAny(out, "\x1b‮") {
		t.Errorf("control characters in\n%q", out)
	}
	if !strings.Contains(out, "       Path           /a�[31m") {
		t.Errorf("path not replaced in\n%q", out)
	}
	if !strings.Contains(out, "                      /a�[31m�, folder /a�[31m�") {
		t.Errorf("candidate not replaced in\n%q", out)
	}
}

func TestStoragePassesAndInapplicableOnlyCounted(t *testing.T) {
	var results []model.Result
	for i, o := range []model.Outcome{model.OutcomePass, model.OutcomeInapplicable} {
		s := specs[o]
		results = append(results, model.Result{Key: storageKey("/" + string(rune('a'+i))), Disposition: s.disposition, Verdict: s.verdict, ReasonCode: s.reason})
	}
	res := resolve.Resolution{}
	r, err := Build(inputs(true), asOf, res, results, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	out := render(t, r, res, nil)
	if strings.Contains(out, "   storage.continuity   ") || !strings.Contains(out, "  storage.continuity   2 paths, pass 1, inapplicable 1\n") ||
		!strings.Contains(out, "pass 1, fail 0, unknown 0, blocked 0, inapplicable 1") {
		t.Errorf("output:\n%s", out)
	}
}

func TestDocumentedStorageBlock(t *testing.T) {
	data, err := os.ReadFile("../../testdata/storage/reports/mail.txt")
	if err != nil {
		t.Fatal(err)
	}
	if want := docBlock(t, "### Storage results"); !strings.HasPrefix(string(data), want+"\n\n") {
		t.Errorf("mail report differs from docs/mvp.md:\n%s\nwant prefix:\n%s", data, want)
	}
}
