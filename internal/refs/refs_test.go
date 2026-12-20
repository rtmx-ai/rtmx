package refs

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/rtmx-ai/rtmx/internal/database"
	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

func write(t *testing.T, root, rel, body string) {
	t.Helper()
	p := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func row(status database.Status, module, fn string) *database.Requirement {
	return &database.Requirement{ReqID: "REQ-T-001", Status: status, TestModule: module, TestFunction: fn}
}

// languages maps each supported language to a file with one defined test.
var languages = []struct {
	name, file, body, fn string
}{
	{"go", "a_test.go", "package a\n\nfunc TestDefined(t *testing.T) {}\n", "TestDefined"},
	{"go-subtest", "b_test.go", "package a\n\nfunc TestParent(t *testing.T) {}\n", "TestParent/case"},
	{"python", "test_a.py", "def test_defined():\n    pass\n", "test_defined"},
	{"python-class", "test_b.py", "class TestX:\n    def test_m(self):\n        pass\n", "TestX::test_m"},
	{"typescript", "a.test.ts", "describe('suite', () => {\n  it('does the thing', () => {});\n});\n", "does the thing"},
	{"javascript-fn", "a.test.js", "function checkThing() {}\n", "checkThing"},
	{"rust", "lib.rs", "#[test]\nfn test_defined() {}\n", "tests::test_defined"},
	{"java", "ATest.java", "class ATest {\n  @Test\n  public void testDefined() {}\n}\n", "testDefined"},
	{"gherkin", "a.feature", "Feature: f\n  Scenario: user logs in\n    Given x\n", "user logs in"},
}

func TestResolveFindsDefinedFunctionInEachLanguage(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072a")

	for _, l := range languages {
		t.Run(l.name, func(t *testing.T) {
			root := t.TempDir()
			write(t, root, l.file, l.body)
			got := Resolver{Root: root}.Resolve(row(database.StatusComplete, l.file, l.fn))
			if got.Class != ClassResolved {
				t.Fatalf("class = %s (%s), want resolved", got.Class, got.Detail)
			}
		})
	}
}

func TestResolveFunctionMissingInEachLanguage(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072a")

	for _, l := range languages {
		t.Run(l.name, func(t *testing.T) {
			root := t.TempDir()
			write(t, root, l.file, l.body)
			got := Resolver{Root: root}.Resolve(row(database.StatusComplete, l.file, "NoSuchThing"))
			if got.Class != ClassFunctionMissing {
				t.Fatalf("class = %s, want function_missing", got.Class)
			}
		})
	}
}

func TestResolveFileMissing(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072a")

	got := Resolver{Root: t.TempDir()}.Resolve(row(database.StatusComplete, "tests/gone.py", "test_x"))
	if got.Class != ClassFileMissing {
		t.Fatalf("class = %s, want file_missing", got.Class)
	}
}

func TestResolveFileMissingInEachLanguage(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072a")

	for _, l := range languages {
		t.Run(l.name, func(t *testing.T) {
			root := t.TempDir()
			got := Resolver{Root: root}.Resolve(row(database.StatusComplete, "missing/"+l.file, l.fn))
			if got.Class != ClassFileMissing {
				t.Fatalf("class = %s, want file_missing", got.Class)
			}
		})
	}
}

func TestResolveUnknownInEachLanguage(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072a")

	for _, l := range languages {
		t.Run(l.name, func(t *testing.T) {
			root := t.TempDir()
			mod := l.name + ".unsupported"
			write(t, root, mod, "not a supported test language\n")
			got := Resolver{Root: root}.Resolve(row(database.StatusComplete, mod, l.fn))
			if got.Class != ClassUnknown {
				t.Fatalf("class = %s, want unknown", got.Class)
			}
		})
	}
}

func TestResolveUnsupportedLanguageIsUnknownNotResolved(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072a")

	root := t.TempDir()
	write(t, root, "spec.cobol", "IDENTIFICATION DIVISION.\n")
	got := Resolver{Root: root}.Resolve(row(database.StatusComplete, "spec.cobol", "WHATEVER"))
	if got.Class != ClassUnknown {
		t.Fatalf("class = %s, want unknown", got.Class)
	}
}

func TestResolveUnresolvedOnNotYetBuiltRowIsPlanned(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072a")

	root := t.TempDir()
	for _, st := range []database.Status{database.StatusMissing, database.StatusNotStarted} {
		got := Resolver{Root: root}.Resolve(row(st, "tests/future.py", "test_x"))
		if got.Class != ClassPlanned {
			t.Fatalf("%s: class = %s, want planned", st, got.Class)
		}
	}
	// PARTIAL is in flight: unresolved is a real finding, not a plan.
	if got := (Resolver{Root: root}).Resolve(row(database.StatusPartial, "tests/future.py", "test_x")); got.Class != ClassFileMissing {
		t.Fatalf("PARTIAL: class = %s, want file_missing", got.Class)
	}
}

func TestResolveNoReference(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072a")

	r := Resolver{Root: t.TempDir()}
	for _, req := range []*database.Requirement{row(database.StatusComplete, "", ""), row(database.StatusComplete, "a.py", ""), row(database.StatusComplete, "", "f")} {
		if got := r.Resolve(req); got.Class != ClassNone {
			t.Fatalf("%q|%q: class = %s, want none", req.TestModule, req.TestFunction, got.Class)
		}
	}
}

func TestResolveModuleListsDirectoriesAndGlobs(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072a")

	root := t.TempDir()
	write(t, root, "tests/test_a.py", "def test_a():\n    pass\n")
	write(t, root, "tests/test_b.py", "def test_b():\n    pass\n")
	r := Resolver{Root: root}

	cases := []struct {
		name, module, fn string
		want             Class
	}{
		{"list all present", "tests/test_a.py|tests/test_b.py", "test_a", ClassResolved},
		{"list one member missing", "tests/test_a.py|tests/gone.py", "test_a", ClassFileMissing},
		{"directory", "tests", "test_b", ClassResolved},
		{"glob", "tests/test_*.py", "test_b", ClassResolved},
		{"glob matching nothing", "tests/nope_*.py", "test_a", ClassFileMissing},
		{"function list all defined", "tests", "test_a|test_b", ClassResolved},
		{"function list one undefined", "tests", "test_a|test_z", ClassFunctionMissing},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := r.Resolve(row(database.StatusComplete, c.module, c.fn)); got.Class != c.want {
				t.Fatalf("class = %s (%s), want %s", got.Class, got.Detail, c.want)
			}
		})
	}
}

func TestResolveDoesNotDependOnWorkingDirectory(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072a")

	root := t.TempDir()
	write(t, root, "tests/test_a.py", "def test_a():\n    pass\n")
	r := Resolver{Root: root}
	req := row(database.StatusComplete, "tests/test_a.py", "test_a")

	old, _ := os.Getwd()
	defer func() { _ = os.Chdir(old) }()
	for _, dir := range []string{root, filepath.Join(root, "tests"), t.TempDir()} {
		if err := os.Chdir(dir); err != nil {
			t.Fatal(err)
		}
		if got := r.Resolve(req); got.Class != ClassResolved {
			t.Fatalf("cwd %s: class = %s, want resolved", dir, got.Class)
		}
	}
}

func TestResolveRejectsPathsEscapingRoot(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072a")

	outer := t.TempDir()
	root := filepath.Join(outer, "proj")
	write(t, outer, "secret_test.py", "def test_x():\n    pass\n")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	got := Resolver{Root: root}.Resolve(row(database.StatusComplete, "../secret_test.py", "test_x"))
	if got.Class == ClassResolved {
		t.Fatal("a reference outside the project root must not resolve")
	}
}

func TestSummarizeCountsEveryClass(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072b")

	root := t.TempDir()
	write(t, root, "ok_test.go", "package a\nfunc TestOK(t *testing.T) {}\n")
	db := database.NewDatabase()
	add := func(id string, st database.Status, m, f string) {
		_ = db.Add(&database.Requirement{ReqID: id, Status: st, TestModule: m, TestFunction: f})
	}
	add("R1", database.StatusComplete, "ok_test.go", "TestOK")
	add("R2", database.StatusComplete, "ok_test.go", "TestNope")
	add("R3", database.StatusComplete, "gone_test.go", "TestX")
	add("R4", database.StatusMissing, "future_test.go", "TestY")
	add("R5", database.StatusComplete, "", "")
	s := Resolver{Root: root}.Summarize(db)
	if s.Declared != 4 || s.Resolved != 1 || s.FunctionMissing != 1 || s.FileMissing != 1 || s.Planned != 1 || s.None != 1 {
		t.Fatalf("summary = %+v", s)
	}
	if len(s.Findings) != 3 {
		t.Fatalf("findings = %d, want 3 (R2, R3, R4: declared but not resolved)", len(s.Findings))
	}
}

// Playwright (--grep) and Jest (-t) select tests by substring of the title, so
// a row may cite part of a title (or of a describe block's title).
func TestResolveJSNameMatchesSubstringOfTestOrDescribeTitle(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072a")

	root := t.TempDir()
	write(t, root, "a.spec.ts", "test.describe('dashboard auth gate (SITE-101)', () => {\n  test('redirects anonymous visitors', async () => {});\n});\n")
	r := Resolver{Root: root}
	for _, fn := range []string{"dashboard auth gate", "redirects anonymous visitors", "anonymous"} {
		if got := r.Resolve(row(database.StatusComplete, "a.spec.ts", fn)); got.Class != ClassResolved {
			t.Errorf("%q: class = %s, want resolved", fn, got.Class)
		}
	}
	for _, fn := range []string{"dashboard live updates", "connect-monday (SITE-155)"} {
		if got := r.Resolve(row(database.StatusComplete, "a.spec.ts", fn)); got.Class != ClassFunctionMissing {
			t.Errorf("%q: class = %s, want function_missing", fn, got.Class)
		}
	}
}

func TestResolveJSNameInCommentOrCodeOutsideTitleDoesNotResolve(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072a")

	root := t.TempDir()
	write(t, root, "b.spec.ts", "// voice REQ-SITE-159: trial then install\nconst id = 'connect-monday';\ntest('something else', () => {});\n")
	r := Resolver{Root: root}
	for _, fn := range []string{"voice REQ-SITE-159", "connect-monday"} {
		if got := r.Resolve(row(database.StatusComplete, "b.spec.ts", fn)); got.Class != ClassFunctionMissing {
			t.Errorf("%q: class = %s, want function_missing (not inside a test title)", fn, got.Class)
		}
	}
}

func TestResolveFallsBackToEnclosingWorkspaceRoot(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072a")

	ws := t.TempDir()
	proj := filepath.Join(ws, "proj")
	if err := os.MkdirAll(proj, 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, ws, "sibling/tests/x_test.go", "package a\nfunc TestX(t *testing.T) {}\n")
	req := row(database.StatusComplete, "sibling/tests/x_test.go", "TestX")

	if got := (Resolver{Root: proj}).Resolve(req); got.Class != ClassFileMissing {
		t.Fatalf("without a workspace root: class = %s, want file_missing", got.Class)
	}
	if got := (Resolver{Root: proj, Fallbacks: []string{ws}}).Resolve(req); got.Class != ClassResolved {
		t.Fatalf("with workspace root: class = %s (%s), want resolved", got.Class, got.Detail)
	}
	// Function check still applies through the fallback.
	if got := (Resolver{Root: proj, Fallbacks: []string{ws}}).Resolve(row(database.StatusComplete, "sibling/tests/x_test.go", "TestNope")); got.Class != ClassFunctionMissing {
		t.Fatalf("class = %s, want function_missing", got.Class)
	}
	// Escaping every root is still rejected.
	write(t, filepath.Dir(ws), "outside_test.go", "package a\nfunc TestO(t *testing.T) {}\n")
	if got := (Resolver{Root: proj, Fallbacks: []string{ws}}).Resolve(row(database.StatusComplete, "../../outside_test.go", "TestO")); got.Class == ClassResolved {
		t.Fatal("a path outside every root must not resolve")
	}
}

func TestResolveWorkspaceMemberRootMatchesProjectRootAndSubdir(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072a")

	ws := t.TempDir()
	member := filepath.Join(ws, "member")
	sub := filepath.Join(ws, "deep", "dir")
	if err := os.MkdirAll(member, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, member, "ok_test.go", "package a\nfunc TestOK(t *testing.T) {}\n")
	req := row(database.StatusComplete, "ok_test.go", "TestOK")

	fromRoot := Resolver{Root: ws, Fallbacks: []string{member}}.Resolve(req)
	fromMember := Resolver{Root: member, Fallbacks: []string{ws}}.Resolve(req)
	fromSub := Resolver{Root: ws, Fallbacks: []string{member}}.Resolve(req)
	if fromRoot.Class != ClassResolved || fromMember.Class != ClassResolved || fromSub.Class != ClassResolved {
		t.Fatalf("root=%s member=%s sub=%s, want resolved", fromRoot.Class, fromMember.Class, fromSub.Class)
	}
	if fromRoot.Class != fromMember.Class || fromRoot.Class != fromSub.Class {
		t.Fatal("workspace member resolution must match project root and subdirectory")
	}
}
