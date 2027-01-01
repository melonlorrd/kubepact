package model

import (
	"bytes"
	"encoding"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"time"
	"unicode"
)

const APIVersion = "kubepact.dev/v1alpha1"

type Run struct {
	EvaluatorID     string    `json:"evaluatorID"`
	ReleaseID       string    `json:"releaseID"`
	BaselineID      string    `json:"baselineID,omitempty"`
	ProfileID       string    `json:"profileID"`
	ProfileRevision string    `json:"profileRevision"`
	AsOf            time.Time `json:"asOf"`
	PolicyID        string    `json:"policyID"`
	Assumptions     []string  `json:"assumptions"`
}

type Result struct {
	Key                   Key         `json:"key"`
	Disposition           Disposition `json:"disposition"`
	Verdict               Verdict     `json:"verdict,omitempty"`
	ReasonCode            ReasonCode  `json:"reasonCode"`
	EvidenceRefs          []string    `json:"evidenceRefs"`
	BlockingPrerequisites []Key       `json:"blockingPrerequisites"`
}

func (r Result) Outcome() (Outcome, error) {
	switch r.Disposition {
	case DispositionEvaluated:
		switch r.Verdict {
		case VerdictPass:
			return OutcomePass, nil
		case VerdictFail:
			return OutcomeFail, nil
		case VerdictUnknown:
			return OutcomeUnknown, nil
		}
		return 0, fmt.Errorf("evaluated result has verdict %s", r.Verdict)
	case DispositionBlocked:
		return OutcomeBlocked, nil
	case DispositionInapplicable:
		return OutcomeInapplicable, nil
	}
	return 0, fmt.Errorf("result has disposition %s", r.Disposition)
}

type Change struct {
	Key          Key      `json:"key"`
	From         Outcome  `json:"from"`
	To           Outcome  `json:"to"`
	EvidenceRefs []string `json:"evidenceRefs"`
}

type Unassessed struct {
	Subject   Target `json:"subject"`
	Location  string `json:"location"`
	Reference string `json:"reference"`
}

func (u Unassessed) validate() error {
	if err := u.Subject.Validate(); err != nil {
		return err
	}
	if u.Subject.Container != nil && u.Location != "args" {
		return fmt.Errorf("location %q of a container must be args", u.Location)
	}
	if u.Subject.Resource != nil &&
		(!strings.HasPrefix(u.Location, "spec.") || len(u.Location) == len("spec.") ||
			strings.IndexFunc(u.Location, unicode.IsSpace) >= 0) {
		return fmt.Errorf("location %q of a resource must be a field path starting with spec.", u.Location)
	}
	if u.Reference == "" {
		return errors.New("reference is empty")
	}
	return nil
}

func (u Unassessed) compare(o Unassessed) int {
	if c := strings.Compare(u.Subject.String(), o.Subject.String()); c != 0 {
		return c
	}
	if c := strings.Compare(u.Location, o.Location); c != 0 {
		return c
	}
	return strings.Compare(u.Reference, o.Reference)
}

type Coverage struct {
	CollectionFailures []CollectionFailure `json:"collectionFailures,omitempty"`
	Pass               int                 `json:"pass"`
	Fail               int                 `json:"fail"`
	Unknown            int                 `json:"unknown"`
	Blocked            int                 `json:"blocked"`
	Inapplicable       int                 `json:"inapplicable"`
	Unassessed         []Unassessed        `json:"unassessed"`
}

type Gate struct {
	Strict   bool `json:"strict"`
	ExitCode int  `json:"exitCode"`
}

type Report struct {
	APIVersion string   `json:"apiVersion"`
	Run        Run      `json:"run"`
	Facts      []Fact   `json:"facts"`
	Results    []Result `json:"results"`
	Changes    []Change `json:"changes"`
	Coverage   Coverage `json:"coverage"`
	Gate       Gate     `json:"gate"`
	Errors     []string `json:"errors"`
}

func (r Report) Validate() error {
	if r.APIVersion != APIVersion {
		return fmt.Errorf("apiVersion %q, want %q", r.APIVersion, APIVersion)
	}
	if err := r.Run.validate(); err != nil {
		return fmt.Errorf("run: %w", err)
	}
	ids := map[string]bool{}
	for i, f := range r.Facts {
		if err := f.valid(); err != nil {
			return fmt.Errorf("facts[%d]: %w", i, err)
		}
		if ids[f.id] {
			return fmt.Errorf("facts[%d]: duplicate fact id %q", i, f.id)
		}
		if i > 0 && r.Facts[i-1].id > f.id {
			return fmt.Errorf("facts[%d]: facts not sorted by id", i)
		}
		ids[f.id] = true
	}
	var counts [7]int
	for i, res := range r.Results {
		if err := res.validate(ids); err != nil {
			return fmt.Errorf("results[%d]: %w", i, err)
		}
		if i > 0 {
			if c := r.Results[i-1].Key.Compare(res.Key); c == 0 {
				return fmt.Errorf("results[%d]: duplicate result key", i)
			} else if c > 0 {
				return fmt.Errorf("results[%d]: results not sorted by key", i)
			}
		}
		o, _ := res.Outcome()
		counts[o]++
	}
	if r.Run.BaselineID == "" && len(r.Changes) > 0 {
		return errors.New("changes present without a baseline")
	}
	for i, c := range r.Changes {
		if err := c.validate(ids); err != nil {
			return fmt.Errorf("changes[%d]: %w", i, err)
		}
		if i > 0 {
			if d := r.Changes[i-1].Key.Compare(c.Key); d == 0 {
				return fmt.Errorf("changes[%d]: duplicate change key", i)
			} else if d > 0 {
				return fmt.Errorf("changes[%d]: changes not sorted by key", i)
			}
		}
	}
	cv := r.Coverage
	if cv.Pass != counts[OutcomePass] || cv.Fail != counts[OutcomeFail] ||
		cv.Unknown != counts[OutcomeUnknown] || cv.Blocked != counts[OutcomeBlocked] ||
		cv.Inapplicable != counts[OutcomeInapplicable] {
		return errors.New("coverage counts do not match results")
	}
	if cv.CollectionFailures != nil && len(cv.CollectionFailures) == 0 {
		return errors.New("empty collection failure list")
	}
	for i, f := range cv.CollectionFailures {
		if err := f.validate(r.Run.BaselineID != ""); err != nil {
			return fmt.Errorf("coverage.collectionFailures[%d]: %w", i, err)
		}
		if i > 0 && cv.CollectionFailures[i-1].Compare(f) >= 0 {
			return errors.New("duplicate or unsorted collection failures")
		}
	}
	for i, u := range cv.Unassessed {
		if err := u.validate(); err != nil {
			return fmt.Errorf("coverage.unassessed[%d]: %w", i, err)
		}
		if i > 0 {
			if c := cv.Unassessed[i-1].compare(u); c == 0 {
				return fmt.Errorf("coverage.unassessed[%d]: duplicate unassessed entry", i)
			} else if c > 0 {
				return fmt.Errorf("coverage.unassessed[%d]: unassessed not sorted", i)
			}
		}
	}
	if r.Gate.ExitCode < 0 || r.Gate.ExitCode > 3 {
		return fmt.Errorf("gate exitCode %d outside 0..3", r.Gate.ExitCode)
	}
	for i, e := range r.Errors {
		if e == "" {
			return fmt.Errorf("errors[%d] is empty", i)
		}
	}
	if (r.Gate.ExitCode == 3) != (len(r.Errors) > 0) {
		return errors.New("errors must be nonempty exactly when exitCode is 3")
	}
	return nil
}

func (r Run) validate() error {
	for _, p := range []struct{ name, v string }{
		{"evaluatorID", r.EvaluatorID}, {"releaseID", r.ReleaseID}, {"profileID", r.ProfileID},
		{"profileRevision", r.ProfileRevision}, {"policyID", r.PolicyID},
	} {
		if p.v == "" {
			return fmt.Errorf("%s is empty", p.name)
		}
	}
	if r.AsOf.IsZero() || r.AsOf.Location() != time.UTC {
		return errors.New("asOf must be a nonzero UTC time")
	}
	if slices.Contains(r.Assumptions, "") {
		return errors.New("assumption is empty")
	}
	return nil
}

func checkRefs(refs []string, ids map[string]bool) error {
	for _, ref := range refs {
		if !ids[ref] {
			return fmt.Errorf("evidenceRef %q names no fact", ref)
		}
	}
	return nil
}

var reasonOutcome = map[ReasonCode]Outcome{
	ReasonHelmTestHook:         OutcomeInapplicable,
	ReasonAdmissionUnresolved:  OutcomeUnknown,
	ReasonPlacementUnsupported: OutcomeUnknown,
	ReasonIndexMissing:         OutcomeUnknown,
	ReasonIndexUnsupported:     OutcomeUnknown,
	ReasonPlatformMatch:        OutcomePass,
	ReasonPlatformAmbiguous:    OutcomeUnknown,
	ReasonPlatformMissing:      OutcomeFail,
	ReasonNonrootNotRequired:   OutcomeInapplicable,
	ReasonRuntimeUnsupported:   OutcomeUnknown,
	ReasonRunAsRoot:            OutcomeFail,
	ReasonNonrootUID:           OutcomePass,
	ReasonImageConfigMissing:   OutcomeUnknown,
	ReasonImageUnselected:      OutcomeUnknown,
	ReasonImageUserRoot:        OutcomeFail,
	ReasonImageUserNamed:       OutcomeFail,
	ReasonImageUserInvalid:     OutcomeFail,

	ReasonStorageKept:                OutcomePass,
	ReasonStoragePathChanged:         OutcomeUnknown,
	ReasonStorageFolderUnresolved:    OutcomeUnknown,
	ReasonStorageFolderChanged:       OutcomeFail,
	ReasonStorageUnused:              OutcomeFail,
	ReasonStorageOrdinalsUnresolved:  OutcomeUnknown,
	ReasonServiceCompatible:          OutcomePass,
	ReasonServiceTransitionGap:       OutcomeUnknown,
	ReasonServiceBackendLost:         OutcomeFail,
	ReasonServiceUnresolved:          OutcomeUnknown,
	ReasonHookReady:                  OutcomePass,
	ReasonHookTooLate:                OutcomeFail,
	ReasonHookUnresolved:             OutcomeUnknown,
	ReasonSelectorStable:             OutcomePass,
	ReasonSelectorImmutable:          OutcomeFail,
	ReasonSelectorUnresolved:         OutcomeUnknown,
	ReasonConfigRefreshed:            OutcomePass,
	ReasonConfigStale:                OutcomeUnknown,
	ReasonConfigUnresolved:           OutcomeUnknown,
	ReasonDataPathCovered:            OutcomePass,
	ReasonDataPathMoved:              OutcomeUnknown,
	ReasonDataPathUncovered:          OutcomeUnknown,
	ReasonDataPathMasked:             OutcomeUnknown,
	ReasonDataPathUnresolved:         OutcomeUnknown,
	ReasonRollbackDigestMatch:        OutcomePass,
	ReasonRollbackDigestChanged:      OutcomeFail,
	ReasonRollbackUnresolved:         OutcomeUnknown,
	ReasonSameNodeCovered:            OutcomePass,
	ReasonSameNodeGap:                OutcomeFail,
	ReasonSameNodeUnresolved:         OutcomeUnknown,
	ReasonWriterSerialized:           OutcomePass,
	ReasonWriterOverlap:              OutcomeFail,
	ReasonWriterUnresolved:           OutcomeUnknown,
	ReasonStatefulSetStable:          OutcomePass,
	ReasonStatefulSetImmutable:       OutcomeFail,
	ReasonStatefulSetUnresolved:      OutcomeUnknown,
	ReasonRetentionStable:            OutcomePass,
	ReasonRetentionDelete:            OutcomeUnknown,
	ReasonRetentionUnresolved:        OutcomeUnknown,
	ReasonPVCUnchanged:               OutcomePass,
	ReasonPVCClassImmutable:          OutcomeFail,
	ReasonPVCExpansionDisabled:       OutcomeFail,
	ReasonPVCExpansionUnverified:     OutcomeUnknown,
	ReasonPVCRequestReduced:          OutcomeUnknown,
	ReasonPVCUpdateUnresolved:        OutcomeUnknown,
	ReasonWriterSinglePod:            OutcomeFail,
	ReasonRollbackClaimKept:          OutcomePass,
	ReasonRollbackClaimPruned:        OutcomeFail,
	ReasonRollbackClaimNew:           OutcomeUnknown,
	ReasonRollbackClaimUnresolved:    OutcomeUnknown,
	ReasonRollbackHookReady:          OutcomePass,
	ReasonRollbackHookBlocked:        OutcomeFail,
	ReasonRollbackHookUnresolved:     OutcomeUnknown,
	ReasonRollbackConfigMutable:      OutcomePass,
	ReasonRollbackConfigFrozen:       OutcomeFail,
	ReasonRollbackConfigUnresolved:   OutcomeUnknown,
	ReasonRollbackFormatReadable:     OutcomePass,
	ReasonRollbackFormatIncompatible: OutcomeFail,
	ReasonRollbackFormatUnresolved:   OutcomeUnknown,
	ReasonUpgradeFormatReadable:      OutcomePass,
	ReasonUpgradeFormatIncompatible:  OutcomeFail,
	ReasonUpgradeFormatUnresolved:    OutcomeUnknown,
	ReasonSchemaFeaturePresent:       OutcomePass,
	ReasonUpgradeSchemaMissing:       OutcomeFail,
	ReasonRollbackSchemaMissing:      OutcomeFail,
	ReasonSchemaUnresolved:           OutcomeUnknown,
	ReasonVolumeModePreserved:        OutcomePass,
	ReasonVolumeModeRestored:         OutcomePass,
	ReasonVolumeModeConflict:         OutcomeFail,
	ReasonVolumeModeUnresolved:       OutcomeUnknown,
}

func (r Result) validate(ids map[string]bool) error {
	if err := r.Key.Validate(); err != nil {
		return err
	}
	if _, err := r.Disposition.MarshalText(); err != nil {
		return err
	}
	if _, err := r.ReasonCode.MarshalText(); err != nil {
		return err
	}
	if r.Disposition == DispositionEvaluated {
		if _, err := r.Verdict.MarshalText(); err != nil {
			return fmt.Errorf("evaluated result requires a verdict: %w", err)
		}
	} else if r.Verdict != 0 {
		return errors.New("verdict set on a result that is not evaluated")
	}
	if r.Disposition != DispositionBlocked {
		if o, err := r.Outcome(); err != nil {
			return err
		} else if want := reasonOutcome[r.ReasonCode]; o != want {
			return fmt.Errorf("reason code %s belongs to outcome %s, result is %s", r.ReasonCode, want, o)
		}
	}
	if (r.Disposition == DispositionBlocked) != (len(r.BlockingPrerequisites) > 0) {
		return errors.New("blockingPrerequisites must be nonempty exactly when blocked")
	}
	for _, k := range r.BlockingPrerequisites {
		if err := k.Validate(); err != nil {
			return fmt.Errorf("blocking prerequisite: %w", err)
		}
	}
	return checkRefs(r.EvidenceRefs, ids)
}

func (c Change) validate(ids map[string]bool) error {
	if err := c.Key.Validate(); err != nil {
		return err
	}
	if _, err := c.From.MarshalText(); err != nil {
		return err
	}
	if _, err := c.To.MarshalText(); err != nil {
		return err
	}
	if c.From == c.To {
		return errors.New("change from and to are equal")
	}
	return checkRefs(c.EvidenceRefs, ids)
}

func (r Report) normalized() Report {
	r.Run.Assumptions = nonNil(r.Run.Assumptions)
	r.Facts = nonNil(r.Facts)
	r.Results = nonNil(slices.Clone(r.Results))
	for i := range r.Results {
		r.Results[i].EvidenceRefs = nonNil(r.Results[i].EvidenceRefs)
		r.Results[i].BlockingPrerequisites = nonNil(r.Results[i].BlockingPrerequisites)
	}
	r.Changes = nonNil(slices.Clone(r.Changes))
	for i := range r.Changes {
		r.Changes[i].EvidenceRefs = nonNil(r.Changes[i].EvidenceRefs)
	}
	r.Coverage.Unassessed = nonNil(r.Coverage.Unassessed)
	r.Errors = nonNil(r.Errors)
	return r
}

func nonNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

func (r Report) MarshalJSON() ([]byte, error) {
	if err := r.Validate(); err != nil {
		return nil, fmt.Errorf("invalid report: %w", err)
	}
	type plain Report
	return encodeJSON(plain(r.normalized()))
}

func encodeJSON(v any) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(b.Bytes(), []byte("\n")), nil
}

func Encode(r Report) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(r); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

func Decode(data []byte) (Report, error) {
	var r Report
	if err := DecodeStrict(data, &r); err != nil {
		return Report{}, err
	}
	if err := r.Validate(); err != nil {
		return Report{}, fmt.Errorf("invalid report: %w", err)
	}
	return r, nil
}

func DecodeStrict(data []byte, v any) error {
	rv := reflect.ValueOf(v)
	if rv.Kind() != reflect.Pointer || rv.IsNil() {
		return errors.New("decode target must be a non-nil pointer")
	}
	if err := checkDuplicateKeys(data); err != nil {
		return err
	}
	if err := checkShape(data, rv.Type().Elem(), "$"); err != nil {
		return err
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	return dec.Decode(v)
}

var (
	jsonUnmarshaler = reflect.TypeOf((*json.Unmarshaler)(nil)).Elem()
	textUnmarshaler = reflect.TypeOf((*encoding.TextUnmarshaler)(nil)).Elem()
)

// Types with their own unmarshaler validate themselves.
func checkShape(raw json.RawMessage, t reflect.Type, path string) error {
	pt := reflect.PointerTo(t)
	if pt.Implements(jsonUnmarshaler) || pt.Implements(textUnmarshaler) {
		return nil
	}
	switch t.Kind() {
	case reflect.Struct:
		var m map[string]json.RawMessage
		if err := json.Unmarshal(raw, &m); err != nil || m == nil {
			return fmt.Errorf("%s: want an object", path)
		}
		known := map[string]bool{}
		for i := 0; i < t.NumField(); i++ {
			f := t.Field(i)
			name, opts, _ := strings.Cut(f.Tag.Get("json"), ",")
			known[name] = true
			v, ok := m[name]
			if !ok {
				if opts != "omitempty" {
					return fmt.Errorf("%s: missing required field %q", path, name)
				}
				continue
			}
			if string(v) == "null" {
				return fmt.Errorf("%s.%s: null", path, name)
			}
			if opts == "omitempty" && string(v) == `""` {
				return fmt.Errorf("%s.%s: empty", path, name)
			}
			if err := checkShape(v, f.Type, path+"."+name); err != nil {
				return err
			}
		}
		for k := range m {
			if !known[k] {
				return fmt.Errorf("%s: unknown field %q", path, k)
			}
		}
	case reflect.Slice:
		var l []json.RawMessage
		if err := json.Unmarshal(raw, &l); err != nil || l == nil {
			return fmt.Errorf("%s: want an array", path)
		}
		for i, v := range l {
			p := fmt.Sprintf("%s[%d]", path, i)
			if string(v) == "null" {
				return fmt.Errorf("%s: null", p)
			}
			if err := checkShape(v, t.Elem(), p); err != nil {
				return err
			}
		}
	}
	return nil
}
