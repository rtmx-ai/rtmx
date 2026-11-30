package cmd

import (
	"strings"
	"testing"

	"github.com/rtmx-ai/rtmx/internal/database"
	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

// REQ-MONO-072k: health reports COMPLETE rows that have no test reference, because
// status excludes them. It is a warning here, not a blocking failure.
func TestHealthWarnsOnCompleteWithoutTestReference(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072k")

	root := t.TempDir()
	db := database.NewDatabase()
	must(t, db.Add(&database.Requirement{ReqID: "REQ-MANUAL-001", Category: "C", RequirementText: "manual", Status: database.StatusComplete, Priority: database.PriorityHigh, Phase: 1}))
	must(t, db.Add(&database.Requirement{ReqID: "REQ-MANUAL-002", Category: "C", RequirementText: "manual", Status: database.StatusPartial, Priority: database.PriorityHigh, Phase: 1}))

	result := &HealthResult{}
	checkTestReferences(db, root, result)

	var check *HealthCheck
	for i := range result.Checks {
		if result.Checks[i].Name == "test_references" {
			check = &result.Checks[i]
		}
	}
	if check == nil {
		t.Fatal("no test_references check")
	}
	if check.IsBlocking || check.Status != CheckWarn {
		t.Fatalf("status = %v blocking=%v, want a non-blocking warning", check.Status, check.IsBlocking)
	}
	if !strings.Contains(check.Message, "1 COMPLETE requirement(s) have no test reference") ||
		!strings.Contains(check.Message, "REQ-MANUAL-001") {
		t.Fatalf("message = %q", check.Message)
	}
	if strings.Contains(check.Message, "REQ-MANUAL-002") {
		t.Fatalf("PARTIAL rows without a reference are not in this warning: %q", check.Message)
	}
}

// REQ-MONO-072n: a parent row has no test of its own, so its missing reference is
// not a finding; its children decide.
func TestHealthDoesNotFlagParentRowsForMissingTestReference(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072n")

	db := database.NewDatabase()
	parent := &database.Requirement{ReqID: "REQ-P-001", Category: "C", RequirementText: "parent", Status: database.StatusComplete,
		Priority: database.PriorityHigh, Phase: 1, ValidationMethod: "Child Requirements", Dependencies: database.StringSet{"REQ-P-001a": {}}}
	must(t, db.Add(parent))
	must(t, db.Add(&database.Requirement{ReqID: "REQ-P-001a", Category: "C", RequirementText: "child", Status: database.StatusComplete, Priority: database.PriorityHigh, Phase: 1}))

	result := &HealthResult{}
	checkTestReferences(db, t.TempDir(), result)
	var msg string
	for _, c := range result.Checks {
		if c.Name == "test_references" {
			msg = c.Message
		}
	}
	if !strings.Contains(msg, "1 COMPLETE requirement(s) have no test reference") || !strings.HasSuffix(msg, ": REQ-P-001a") {
		t.Fatalf("only the child (a leaf without a test) should be flagged: %q", msg)
	}
}
