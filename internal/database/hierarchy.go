package database

import (
	"fmt"
	"sort"
	"strings"
)

// HierarchyIssue is a fail-closed allocation problem (REQ-MONO-078d).
type HierarchyIssue struct {
	ReqID   string
	Message string
}

func (i HierarchyIssue) Error() string {
	if i.ReqID == "" {
		return i.Message
	}
	return i.ReqID + ": " + i.Message
}

// ParentIDs returns the allocation parents of req. A pipe-separated parent_id
// is multi-parent reuse and is reported rather than collapsed.
func ParentIDs(req *Requirement) []string {
	if req == nil {
		return nil
	}
	raw := strings.TrimSpace(req.ParentID)
	if raw == "" && req.Extra != nil {
		raw = strings.TrimSpace(req.Extra["parent_id"])
	}
	if raw == "" {
		return nil
	}
	parts := strings.Split(raw, "|")
	out := make([]string, 0, len(parts))
	seen := map[string]struct{}{}
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if _, ok := seen[p]; ok {
			continue
		}
		seen[p] = struct{}{}
		out = append(out, p)
	}
	return out
}

// ValidateHierarchy fails closed on cycles and multi-parent reuse.
func (db *Database) ValidateHierarchy() error {
	for _, req := range db.All() {
		parents := ParentIDs(req)
		if len(parents) > 1 {
			return HierarchyIssue{ReqID: req.ReqID, Message: fmt.Sprintf("SPEC-OBJECT under multiple parents (%s); parent_id is not collapsed", strings.Join(parents, ", "))}
		}
		if len(parents) == 1 && parents[0] == req.ReqID {
			return HierarchyIssue{ReqID: req.ReqID, Message: "hierarchy cycle"}
		}
	}

	const (
		white = 0
		gray  = 1
		black = 2
	)
	color := map[string]int{}
	var visit func(id string) error
	visit = func(id string) error {
		switch color[id] {
		case gray:
			return HierarchyIssue{ReqID: id, Message: "hierarchy cycle"}
		case black:
			return nil
		}
		color[id] = gray
		req := db.Get(id)
		if req != nil {
			for _, p := range ParentIDs(req) {
				if err := visit(p); err != nil {
					return err
				}
			}
		}
		color[id] = black
		return nil
	}
	for _, req := range db.All() {
		if err := visit(req.ReqID); err != nil {
			return err
		}
	}
	return nil
}

// ChildrenByParent maps parent_id to child requirement IDs. Multi-parent rows
// are omitted; callers must ValidateHierarchy first.
func (db *Database) ChildrenByParent() map[string][]string {
	out := map[string][]string{}
	for _, req := range db.All() {
		parents := ParentIDs(req)
		if len(parents) != 1 {
			continue
		}
		out[parents[0]] = append(out[parents[0]], req.ReqID)
	}
	for p := range out {
		sort.Strings(out[p])
	}
	return out
}

// HierarchyRoots returns requirement IDs with no parent_id, sorted.
func (db *Database) HierarchyRoots() []string {
	var roots []string
	for _, req := range db.All() {
		if len(ParentIDs(req)) == 0 {
			roots = append(roots, req.ReqID)
		}
	}
	sort.Strings(roots)
	return roots
}

// Upstream walks parent_id from reqID toward roots, excluding reqID itself.
func (db *Database) Upstream(reqID string) ([]string, error) {
	if err := db.ValidateHierarchy(); err != nil {
		return nil, err
	}
	if db.Get(reqID) == nil {
		return nil, fmt.Errorf("requirement %q not found", reqID)
	}
	var out []string
	seen := map[string]struct{}{reqID: {}}
	cur := reqID
	for {
		req := db.Get(cur)
		parents := ParentIDs(req)
		if len(parents) == 0 {
			break
		}
		p := parents[0]
		if _, ok := seen[p]; ok {
			return nil, HierarchyIssue{ReqID: p, Message: "hierarchy cycle"}
		}
		seen[p] = struct{}{}
		out = append(out, p)
		cur = p
		if db.Get(cur) == nil {
			break
		}
	}
	return out, nil
}

// Downstream walks parent_id children of reqID, excluding reqID itself.
func (db *Database) Downstream(reqID string) ([]string, error) {
	if err := db.ValidateHierarchy(); err != nil {
		return nil, err
	}
	if db.Get(reqID) == nil {
		return nil, fmt.Errorf("requirement %q not found", reqID)
	}
	children := db.ChildrenByParent()
	var out []string
	var walk func(id string)
	walk = func(id string) {
		for _, child := range children[id] {
			out = append(out, child)
			walk(child)
		}
	}
	walk(reqID)
	return out, nil
}
