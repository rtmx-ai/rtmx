package refs

import (
	"fmt"
	"sort"
	"strings"

	"github.com/rtmx-ai/rtmx/internal/database"
)

// Excluded is a COMPLETE row that readers must not count because its test
// reference does not resolve (REQ-MONO-072c).
type Excluded struct {
	ReqID  string `json:"req_id"`
	Reason string `json:"reason"`
	Class  Class  `json:"class"`
	Detail string `json:"detail"`
}

// ClassDerived marks a parent whose COMPLETE was withdrawn because a child is
// not COMPLETE (REQ-MONO-072n).
const ClassDerived Class = "derived"

// ViewResult is the outcome of the reference view.
type ViewResult struct {
	// Excluded lists COMPLETE rows readers must not count, ordered by ID.
	Excluded []Excluded
	// Derived lists parent rows shown COMPLETE because every child is,
	// ordered by ID. Their CSV status may still say PARTIAL.
	Derived []string
}

// ApplyView rewrites, in memory, every COMPLETE row that is not backed by a
// test to PARTIAL, and returns the excluded rows ordered by requirement ID.
// A row is excluded when its reference names a missing file or an undefined
// function, when it has no test reference (manual rows stay PARTIAL until a
// test verifies them), or when its reference is in a language rtmx cannot
// check and no override is recorded (REQ-MONO-072k). Parent rows are judged by
// their children instead (REQ-MONO-072n). Callers must use it only on read-only
// paths: never before db.Save.
func (r Resolver) ApplyView(db *database.Database) []Excluded {
	return r.ApplyViewDetailed(db).Excluded
}

// ApplyViewDetailed is ApplyView plus the parent rows that were derived COMPLETE.
func (r Resolver) ApplyViewDetailed(db *database.Database) ViewResult {
	var res ViewResult
	staleParent := map[string]bool{}
	for _, req := range db.All() {
		if req.Status != database.StatusComplete {
			continue
		}
		rr := r.Resolve(req)
		detail, excluded := excludedDetail(rr, req)
		if !excluded {
			continue
		}
		req.Status = database.StatusPartial
		if IsParent(req) {
			staleParent[req.ReqID] = true
		}
		res.Excluded = append(res.Excluded, Excluded{ReqID: req.ReqID, Reason: provenanceTag, Class: rr.Class, Detail: detail})
	}
	d := deriveParents(db, staleParent)
	res.Excluded = append(res.Excluded, d.withdrawn...)
	res.Derived = d.promoted
	sort.Slice(res.Excluded, func(i, j int) bool { return res.Excluded[i].ReqID < res.Excluded[j].ReqID })
	sort.Strings(res.Derived)
	return res
}

// Refuse reports why req must not be recorded COMPLETE or attested: its test
// reference names a file that does not exist or a function that is not defined
// (REQ-MONO-072d). A planned row is judged by the underlying cause. A
// reference in a language rtmx cannot check is refused unless allowUnknown is
// set; the override never rescues a missing file or function. It returns nil
// for resolved references and for rows with no reference.
func (r Resolver) Refuse(req *database.Requirement, allowUnknown bool) error {
	res := r.Resolve(req)
	class := res.Class
	if class == ClassPlanned {
		class = res.Cause
	}
	switch class {
	case ClassNone:
		if IsParent(req) {
			return fmt.Errorf("a parent row has no test of its own; it is COMPLETE when every child is COMPLETE (rtmx verify --update derives it)")
		}
		return fmt.Errorf("%s; manual validation keeps the row PARTIAL", noReferenceDetail)
	case ClassFileMissing, ClassFunctionMissing:
		return fmt.Errorf("test reference does not resolve (%s); fix the reference or run `rtmx audit refs --fix`", res.Detail)
	case ClassUnknown:
		if allowUnknown {
			return nil
		}
		return fmt.Errorf("test reference cannot be checked (%s); re-run with --allow-unknown-reference to record it in provenance", res.Detail)
	}
	return nil
}

// overrideNote marks a COMPLETE recorded with --allow-unknown-reference.
const overrideNote = "unchecked_test_reference"

// excludedDetail reports whether a COMPLETE row must not count as COMPLETE and
// why. Non-COMPLETE rows are never excluded here.
func excludedDetail(res Result, req *database.Requirement) (string, bool) {
	if req.Status != database.StatusComplete {
		return "", false
	}
	switch res.Class {
	case ClassFileMissing, ClassFunctionMissing:
		return res.Detail, true
	case ClassNone, ClassUnknown:
		// A parent has no test of its own; its children decide (REQ-MONO-072n).
		if IsParent(req) {
			return "", false
		}
	}
	switch res.Class {
	case ClassNone:
		return noReferenceDetail, true
	case ClassUnknown:
		if strings.Contains(req.Notes, overrideNote) {
			return "", false
		}
		return res.Detail + "; no recorded override", true
	}
	return "", false
}

// noReferenceDetail is shown for a COMPLETE row with no test reference.
const noReferenceDetail = "no test reference: COMPLETE requires a test that verifies it"

// Excluded reports whether a COMPLETE row must not count as COMPLETE, and the
// reason. The planner uses the same rule as the status view.
func (r Resolver) Excluded(req *database.Requirement) (string, bool) {
	return excludedDetail(r.Resolve(req), req)
}

// parentValidation is the validation method of a row whose closure is derived.
const parentValidation = "Child Requirements"

// IsParent reports whether req is closed by its children rather than by a test:
// validation method "Child Requirements" with at least one dependency
// (REQ-MONO-072n).
func IsParent(req *database.Requirement) bool {
	return strings.EqualFold(strings.TrimSpace(req.ValidationMethod), parentValidation) && len(req.Dependencies) > 0
}

type derivation struct {
	promoted  []string
	withdrawn []Excluded
}

// deriveParents sets each parent COMPLETE when every child is COMPLETE after the
// per-row view, and withdraws a COMPLETE it cannot justify. A missing child, an
// excluded child, a cycle, or a parent whose own reference is stale never
// counts as complete. Parents whose children are not all COMPLETE and whose
// status is not COMPLETE are left as they are.
func deriveParents(db *database.Database, stale map[string]bool) derivation {
	var d derivation
	state := map[string]int{} // 0 new, 1 in progress, 2 done
	var resolve func(p *database.Requirement) database.Status
	resolve = func(p *database.Requirement) database.Status {
		switch state[p.ReqID] {
		case 2:
			return p.Status
		case 1:
			return database.StatusPartial // cycle
		}
		state[p.ReqID] = 1
		children := make([]string, 0, len(p.Dependencies))
		for dep := range p.Dependencies {
			children = append(children, dep)
		}
		sort.Strings(children)
		why := ""
		for _, id := range children {
			c := db.Get(id)
			switch {
			case c == nil:
				why = "child " + id + " does not exist"
			case IsParent(c):
				if resolve(c) != database.StatusComplete {
					why = "child " + id + " is not COMPLETE"
				}
			case c.Status != database.StatusComplete:
				why = "child " + id + " is " + string(c.Status)
			}
			if why != "" {
				break
			}
		}
		state[p.ReqID] = 2
		switch {
		case stale[p.ReqID]:
			// Already PARTIAL and reported for its own reference.
		case why == "":
			if p.Status != database.StatusComplete {
				d.promoted = append(d.promoted, p.ReqID)
			}
			p.Status = database.StatusComplete
		case p.Status == database.StatusComplete:
			p.Status = database.StatusPartial
			d.withdrawn = append(d.withdrawn, Excluded{ReqID: p.ReqID, Reason: "derived_incomplete", Class: ClassDerived, Detail: why})
		}
		return p.Status
	}
	for _, req := range db.All() {
		if IsParent(req) {
			resolve(req)
		}
	}
	return d
}

// ParentUpdate is a change to a parent row's stored status that verify writes.
type ParentUpdate struct {
	ReqID     string
	Previous  database.Status
	NewStatus database.Status
	Detail    string
}

// PlanParentUpdates computes how parent rows change once pending (the statuses a
// verify run is about to write) is applied: a parent whose children are all
// COMPLETE becomes COMPLETE, and a COMPLETE parent with a child that is not
// becomes PARTIAL (REQ-MONO-072n). It works on a copy and never mutates db.
func (r Resolver) PlanParentUpdates(db *database.Database, pending map[string]database.Status) []ParentUpdate {
	shadow := database.NewDatabase()
	for _, req := range db.All() {
		c := req.Clone()
		if st, ok := pending[req.ReqID]; ok {
			c.Status = st
		}
		_ = shadow.Add(c)
	}
	res := r.ApplyViewDetailed(shadow)
	var out []ParentUpdate
	for _, id := range res.Derived {
		out = append(out, ParentUpdate{ReqID: id, Previous: db.Get(id).Status, NewStatus: database.StatusComplete, Detail: "every child is COMPLETE"})
	}
	for _, e := range res.Excluded {
		if e.Class == ClassDerived {
			out = append(out, ParentUpdate{ReqID: e.ReqID, Previous: db.Get(e.ReqID).Status, NewStatus: database.StatusPartial, Detail: e.Detail})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ReqID < out[j].ReqID })
	return out
}
