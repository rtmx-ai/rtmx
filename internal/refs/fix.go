package refs

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/rtmx-ai/rtmx/internal/database"
)

// Binding is a test located by a requirement marker.
type Binding struct {
	Module   string `json:"test_module"`
	Function string `json:"test_function"`
}

// Action is what the fix planner proposes for one stale row.
type Action string

const (
	// ActionRebind: a requirement marker names a test that exists.
	ActionRebind Action = "rebind"
	// ActionRelocate: the named function exists, in exactly one other file.
	ActionRelocate Action = "relocate"
	// ActionDemote: no test can be found; COMPLETE becomes PARTIAL.
	ActionDemote Action = "demote"
	// ActionLeave: an in-progress row with no discoverable test; a human decides.
	ActionLeave Action = "leave"
)

// provenanceTag marks notes written by the fixer; a PARTIAL row carrying it has
// already been triaged and is not reported again as "leave".
const provenanceTag = "stale_test_reference"

// unverifiedTag marks a COMPLETE row demoted because no verifying test
// reference exists (REQ-MONO-072m).
const unverifiedTag = "unverified_completion"

// Change is one proposed edit to a requirement row.
type Change struct {
	ReqID       string          `json:"req_id"`
	Status      database.Status `json:"status"`
	Action      Action          `json:"action"`
	OldModule   string          `json:"old_test_module"`
	OldFunction string          `json:"old_test_function"`
	NewModule   string          `json:"new_test_module,omitempty"`
	NewFunction string          `json:"new_test_function,omitempty"`
	Source      string          `json:"source,omitempty"`
	// Reason is the provenance tag written for a demotion: unverifiedTag for a
	// COMPLETE row the status view excludes (REQ-MONO-072m), else empty.
	Reason string `json:"reason,omitempty"`
}

var markerSkipDirs = map[string]bool{
	".git": true, "node_modules": true, "vendor": true, "target": true,
	"__pycache__": true, "dist": true, "build": true,
}

// walkAll lists recognized source files under root, skipping vendored and
// hidden directories.
func walkAll(root string) []string {
	var out []string
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if p != root && (markerSkipDirs[d.Name()] || strings.HasPrefix(d.Name(), ".")) {
				return filepath.SkipDir
			}
			return nil
		}
		if languageOf(p) != "" {
			out = append(out, p)
		}
		return nil
	})
	sort.Strings(out)
	return out
}

var (
	goMarker = regexp.MustCompile(`rtmx\.Req\(\s*\w+\s*,\s*"(REQ-[A-Za-z0-9_-]+)"\s*\)`)
	goFunc   = regexp.MustCompile(`(?m)^func\s+(?:\([^)]*\)\s*)?(\w+)\s*[\(\[]`)
	pyMarker = regexp.MustCompile(`@pytest\.mark\.req\(\s*["'](REQ-[A-Za-z0-9_-]+)["']`)
	pyDef    = regexp.MustCompile(`(?m)^[ \t]*(?:async\s+)?(?:def|class)\s+(\w+)`)
	jsMarker = regexp.MustCompile(`//\s*@req\s+(REQ-[A-Za-z0-9_-]+)`)
	jsTest   = regexp.MustCompile("\\b(?:test|it)(?:\\.\\w+)*\\s*\\(\\s*(?:'([^'\\n]+)'|\"([^\"\\n]+)\"|`([^`\\n]+)`)")
	lineMark = regexp.MustCompile(`(?:\/\/|%|#)\s*rtmx:req\s+(REQ-[A-Za-z0-9_-]+)`)
	rustFn   = regexp.MustCompile(`\bfn\s+(\w+)`)
	javaFn   = regexp.MustCompile(`\b(?:void|fun)\s+` + "`?" + `(\w+)`)
)

// FindMarkers scans root for requirement markers and returns, per requirement
// ID, the tests that carry them (requirement-markers-v1 styles: rtmx.Req,
// @pytest.mark.req, // @req, // rtmx:req).
func FindMarkers(root string) (map[string][]Binding, error) {
	out := map[string][]Binding{}
	seen := map[string]bool{}
	add := func(id, module, fn string) {
		key := id + "\x00" + module + "\x00" + fn
		if fn == "" || seen[key] {
			return
		}
		seen[key] = true
		out[id] = append(out[id], Binding{Module: module, Function: fn})
	}
	for _, f := range walkAll(root) {
		st, err := os.Stat(f)
		if err != nil || st.Size() > maxFileBytes {
			continue
		}
		raw, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		body := string(raw)
		rel, err := filepath.Rel(root, f)
		if err != nil {
			continue
		}
		rel = filepath.ToSlash(rel)
		switch languageOf(f) {
		case "go":
			funcs := goFunc.FindAllStringSubmatchIndex(body, -1)
			for _, m := range goMarker.FindAllStringSubmatchIndex(body, -1) {
				id := body[m[2]:m[3]]
				name := ""
				for _, fi := range funcs {
					if fi[0] < m[0] {
						name = body[fi[2]:fi[3]]
					}
				}
				add(id, rel, name)
			}
		case "python":
			for _, m := range pyMarker.FindAllStringSubmatchIndex(body, -1) {
				if d := pyDef.FindStringSubmatch(body[m[1]:]); d != nil {
					add(body[m[2]:m[3]], rel, d[1])
				}
			}
		case "js":
			for _, m := range jsMarker.FindAllStringSubmatchIndex(body, -1) {
				if d := jsTest.FindStringSubmatch(body[m[1]:]); d != nil {
					title := d[1] + d[2] + d[3]
					add(body[m[2]:m[3]], rel, title)
				}
			}
		case "rust":
			for _, m := range lineMark.FindAllStringSubmatchIndex(body, -1) {
				if d := rustFn.FindStringSubmatch(body[m[1]:]); d != nil {
					add(body[m[2]:m[3]], rel, d[1])
				}
			}
		case "java":
			for _, m := range lineMark.FindAllStringSubmatchIndex(body, -1) {
				if d := javaFn.FindStringSubmatch(body[m[1]:]); d != nil {
					add(body[m[2]:m[3]], rel, d[1])
				}
			}
		}
	}
	for id := range out {
		sort.Slice(out[id], func(i, j int) bool {
			a, b := out[id][i], out[id][j]
			if a.Module != b.Module {
				return a.Module < b.Module
			}
			return a.Function < b.Function
		})
	}
	return out, nil
}

// PlanFix proposes edits for rows whose reference is file_missing or
// function_missing. Rows that resolve, are planned, or are unknown are never
// touched. Nothing is guessed: relocation needs exactly one defining file.
func (r Resolver) PlanFix(db *database.Database) ([]Change, error) {
	rr := r.cached()
	var stale []*database.Requirement
	for _, req := range db.All() {
		c := rr.Resolve(req)
		if c.Class == ClassFileMissing || c.Class == ClassFunctionMissing {
			stale = append(stale, req)
			continue
		}
		// COMPLETE rows that status excludes: no test reference, or an unchecked
		// language without an override (REQ-MONO-072m).
		if _, excluded := excludedDetail(c, req); excluded {
			stale = append(stale, req)
		}
	}
	if len(stale) == 0 {
		return nil, nil
	}
	sort.Slice(stale, func(i, j int) bool { return stale[i].ReqID < stale[j].ReqID })

	markers, err := FindMarkers(r.Root)
	if err != nil {
		return nil, err
	}
	files := walkAll(r.Root)

	var changes []Change
	for _, req := range stale {
		ch := Change{ReqID: req.ReqID, Status: req.Status, OldModule: req.TestModule, OldFunction: req.TestFunction}

		if b, ok := rr.pickMarker(req, markers[req.ReqID]); ok {
			ch.Action, ch.NewModule, ch.NewFunction, ch.Source = ActionRebind, b.Module, b.Function, "marker"
			changes = append(changes, ch)
			continue
		}
		if mod, ok := rr.uniqueDefinition(req, files); ok {
			ch.Action, ch.NewModule, ch.NewFunction, ch.Source = ActionRelocate, mod, req.TestFunction, "function-found"
			changes = append(changes, ch)
			continue
		}
		if req.Status == database.StatusComplete {
			ch.Action = ActionDemote
			if c := rr.Resolve(req); c.Class == ClassNone || c.Class == ClassUnknown {
				ch.Reason = unverifiedTag
			}
			changes = append(changes, ch)
			continue
		}
		if !strings.Contains(req.Notes, provenanceTag) {
			ch.Action = ActionLeave
			changes = append(changes, ch)
		}
	}
	return changes, nil
}

// pickMarker chooses the marker bindings for a stale row. Only bindings that
// resolve are considered. A binding with the row's own function name wins.
// Otherwise the module is the row's current one if marked, else the module
// holding the most markers, and the row is bound to every marked test in it
// (a `|` list), so a requirement does not silently lose tests that claim it.
func (r Resolver) pickMarker(req *database.Requirement, cands []Binding) (Binding, bool) {
	var ok []Binding
	for _, b := range cands {
		probe := *req
		probe.TestModule, probe.TestFunction = b.Module, b.Function
		if r.Resolve(&probe).Class == ClassResolved {
			ok = append(ok, b)
		}
	}
	if len(ok) == 0 {
		return Binding{}, false
	}
	for _, b := range ok {
		if b.Function == req.TestFunction {
			return b, true
		}
	}
	byModule := map[string][]string{}
	var modules []string
	for _, b := range ok {
		if _, seen := byModule[b.Module]; !seen {
			modules = append(modules, b.Module)
		}
		byModule[b.Module] = append(byModule[b.Module], b.Function)
	}
	sort.Strings(modules)
	chosen := modules[0]
	for _, m := range modules {
		if m == req.TestModule {
			chosen = m
			break
		}
		if len(byModule[m]) > len(byModule[chosen]) {
			chosen = m
		}
	}
	fns := byModule[chosen]
	sort.Strings(fns)
	return Binding{Module: chosen, Function: strings.Join(fns, "|")}, true
}

// uniqueDefinition finds the one file that defines the row's (single)
// function, for single-module rows only.
func (r Resolver) uniqueDefinition(req *database.Requirement, files []string) (string, bool) {
	fn := strings.TrimSpace(req.TestFunction)
	mod := strings.TrimSpace(req.TestModule)
	if fn == "" || strings.Contains(fn, "|") || strings.Contains(mod, "|") {
		return "", false
	}
	lang := languageOf(mod)
	var hit []string
	for _, f := range files {
		l := languageOf(f)
		if l == "" || (lang != "" && l != lang) {
			continue
		}
		body, ok := r.read(f)
		if ok && defines(l, body, fn) {
			hit = append(hit, f)
		}
	}
	if len(hit) != 1 {
		return "", false
	}
	rel, err := filepath.Rel(r.Root, hit[0])
	if err != nil {
		return "", false
	}
	return filepath.ToSlash(rel), true
}

// ApplyChanges edits db in memory. It never removes a row; every edit leaves a
// provenance note. date is recorded in the note (YYYY-MM-DD).
func ApplyChanges(db *database.Database, changes []Change, date string) {
	for _, c := range changes {
		req := db.Get(c.ReqID)
		if req == nil {
			continue
		}
		var note string
		switch c.Action {
		case ActionRebind, ActionRelocate:
			if c.Reason == unverifiedTag {
				note = fmt.Sprintf("%s: bound to %s::%s (%s) on %s; status stays PARTIAL until rtmx verify runs it",
					unverifiedTag, c.NewModule, c.NewFunction, c.Source, date)
				req.TestModule, req.TestFunction = c.NewModule, c.NewFunction
				break
			}
			note = fmt.Sprintf("%s: %s %s::%s -> %s::%s (%s) on %s",
				provenanceTag, c.Action, c.OldModule, c.OldFunction, c.NewModule, c.NewFunction, c.Source, date)
			req.TestModule, req.TestFunction = c.NewModule, c.NewFunction
		case ActionDemote:
			if c.Reason == unverifiedTag {
				note = fmt.Sprintf("%s: demoted to PARTIAL on %s; %s", unverifiedTag, date, unverifiedDescription(c))
			} else {
				note = fmt.Sprintf("%s: demoted to PARTIAL on %s; %s::%s does not exist and no marker or unique definition was found",
					provenanceTag, date, c.OldModule, c.OldFunction)
			}
			req.Status = database.StatusPartial
			req.CompletedDate = ""
		default:
			continue
		}
		if req.Notes != "" {
			req.Notes += "; "
		}
		req.Notes += note
	}
}

// unverifiedDescription says why an unverified COMPLETE row was demoted.
func unverifiedDescription(c Change) string {
	if c.OldModule == "" && c.OldFunction == "" {
		return "no test reference; COMPLETE requires a test that verifies it"
	}
	return fmt.Sprintf("reference %s::%s is not checkable and has no recorded override", c.OldModule, c.OldFunction)
}

// PlanUnverifiedDemotions proposes only demotions for COMPLETE rows the status
// view excludes for want of a verifying test reference (REQ-MONO-072m). It does
// not rebind or relocate, so it is the reviewed-by-decision migration: rows that
// a marker could rebind are demoted now and can be rebound later.
func (r Resolver) PlanUnverifiedDemotions(db *database.Database) []Change {
	rr := r.cached()
	var out []Change
	for _, req := range db.All() {
		if req.Status != database.StatusComplete {
			continue
		}
		c := rr.Resolve(req)
		if c.Class != ClassNone && c.Class != ClassUnknown {
			continue
		}
		if _, excluded := excludedDetail(c, req); !excluded {
			continue
		}
		out = append(out, Change{
			ReqID: req.ReqID, Status: req.Status, Action: ActionDemote,
			OldModule: req.TestModule, OldFunction: req.TestFunction, Reason: unverifiedTag,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ReqID < out[j].ReqID })
	return out
}

// PlanUnverifiedBindings proposes marker (or unique-definition) bindings for rows this migration
// demoted (PARTIAL with the unverified_completion provenance) that still have no
// checkable test reference. A binding is evidence, not closure: the row stays
// PARTIAL until `rtmx verify` runs the test and promotes it (REQ-MONO-072m).
func (r Resolver) PlanUnverifiedBindings(db *database.Database) ([]Change, error) {
	rr := r.cached()
	var rows []*database.Requirement
	for _, req := range db.All() {
		if req.Status == database.StatusComplete || !strings.Contains(req.Notes, unverifiedTag) {
			continue
		}
		if c := rr.Resolve(req); c.Class == ClassNone || c.Class == ClassUnknown {
			rows = append(rows, req)
		}
	}
	if len(rows) == 0 {
		return nil, nil
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].ReqID < rows[j].ReqID })
	markers, err := FindMarkers(r.Root)
	if err != nil {
		return nil, err
	}
	files := walkAll(r.Root)
	var out []Change
	for _, req := range rows {
		ch := Change{ReqID: req.ReqID, Status: req.Status, OldModule: req.TestModule, OldFunction: req.TestFunction, Reason: unverifiedTag}
		if bd, ok := rr.pickMarker(req, markers[req.ReqID]); ok {
			ch.Action, ch.NewModule, ch.NewFunction, ch.Source = ActionRebind, bd.Module, bd.Function, "marker"
			out = append(out, ch)
			continue
		}
		// The row names a test function that exists in exactly one source file.
		if mod, ok := rr.uniqueDefinition(req, files); ok {
			ch.Action, ch.NewModule, ch.NewFunction, ch.Source = ActionRelocate, mod, req.TestFunction, "function-found"
			out = append(out, ch)
		}
	}
	return out, nil
}
