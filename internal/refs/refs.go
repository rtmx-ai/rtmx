// Package refs resolves RTM test references. A row's test_module and
// test_function are claims; this package checks them against the project's
// files instead of trusting that the strings are present (REQ-MONO-072a).
package refs

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"

	"github.com/rtmx-ai/rtmx/internal/database"
)

// Class is the outcome of resolving one reference.
type Class string

const (
	// ClassResolved: every module member exists and every function is defined.
	ClassResolved Class = "resolved"
	// ClassFileMissing: a module member does not exist (or escapes the root).
	ClassFileMissing Class = "file_missing"
	// ClassFunctionMissing: the files exist but a named function is not defined.
	ClassFunctionMissing Class = "function_missing"
	// ClassPlanned: unresolved on a MISSING/NOT_STARTED row: an intended future
	// test. It is never coverage and never an error.
	ClassPlanned Class = "planned"
	// ClassUnknown: the language is not supported, so existence of the function
	// cannot be checked. Reported as unknown, never as resolved.
	ClassUnknown Class = "unknown"
	// ClassNone: the row declares no test reference.
	ClassNone Class = "none"
)

// Result is the resolution of one row.
type Result struct {
	ReqID    string          `json:"req_id"`
	Status   database.Status `json:"status"`
	Class    Class           `json:"class"`
	Module   string          `json:"test_module,omitempty"`
	Function string          `json:"test_function,omitempty"`
	Detail   string          `json:"detail,omitempty"`
	// Cause is the underlying unresolved class when Class is planned.
	Cause Class `json:"cause,omitempty"`
}

// Summary aggregates a database's references.
type Summary struct {
	// Declared counts rows with both a module and a function.
	Declared        int `json:"declared"`
	Resolved        int `json:"resolved"`
	Planned         int `json:"planned"`
	FileMissing     int `json:"file_missing"`
	FunctionMissing int `json:"function_missing"`
	Unknown         int `json:"unknown"`
	// None counts rows with no reference at all.
	None int `json:"none"`
	// Findings holds every declared reference that did not resolve.
	Findings []Result `json:"findings,omitempty"`
}

// Resolver resolves references against Root, the directory of the RTMX
// configuration. The process working directory is never consulted.
type Resolver struct {
	Root string
	// Fallbacks are enclosing workspace roots: a module that does not exist
	// under Root may exist under one of these. Escaping every root is rejected.
	Fallbacks []string

	// cache, when set, memoizes file reads; Summarize and PlanFix enable it.
	cache *fileCache
}

type fileCache struct {
	mu    sync.Mutex
	files map[string]cachedFile
}

type cachedFile struct {
	body string
	ok   bool
}

// cached returns a copy of r that memoizes file reads.
func (r Resolver) cached() Resolver {
	if r.cache == nil {
		r.cache = &fileCache{files: map[string]cachedFile{}}
	}
	return r
}

// read returns a source file's contents, or false when it is unreadable or
// larger than maxFileBytes.
func (r Resolver) read(path string) (string, bool) {
	if r.cache != nil {
		r.cache.mu.Lock()
		cf, hit := r.cache.files[path]
		r.cache.mu.Unlock()
		if hit {
			return cf.body, cf.ok
		}
	}
	body, ok := "", false
	if st, err := os.Stat(path); err == nil && st.Size() <= maxFileBytes {
		if b, err := os.ReadFile(path); err == nil {
			body, ok = string(b), true
		}
	}
	if r.cache != nil {
		r.cache.mu.Lock()
		r.cache.files[path] = cachedFile{body, ok}
		r.cache.mu.Unlock()
	}
	return body, ok
}

const maxFileBytes = 4 << 20

// Resolve resolves one row.
func (r Resolver) Resolve(req *database.Requirement) Result {
	res := Result{ReqID: req.ReqID, Status: req.Status, Module: req.TestModule, Function: req.TestFunction}
	module, fn := strings.TrimSpace(req.TestModule), strings.TrimSpace(req.TestFunction)
	if module == "" || fn == "" {
		res.Class = ClassNone
		return res
	}

	files, detail, ok := r.expandModule(module)
	if !ok {
		return r.unresolved(res, ClassFileMissing, detail)
	}

	if class, detail := r.checkFunctions(files, fn); class != ClassResolved {
		return r.unresolved(res, class, detail)
	}
	res.Class = ClassResolved
	return res
}

// unresolved applies the planned rule: not-yet-built rows plan their tests.
func (r Resolver) unresolved(res Result, class Class, detail string) Result {
	res.Class, res.Detail = class, detail
	if class != ClassUnknown && (res.Status == database.StatusMissing || res.Status == database.StatusNotStarted) {
		res.Cause = class
		res.Class = ClassPlanned
	}
	return res
}

// Summarize resolves every row of db.
func (r Resolver) Summarize(db *database.Database) Summary {
	r = r.cached()
	var s Summary
	for _, req := range db.All() {
		res := r.Resolve(req)
		switch res.Class {
		case ClassNone:
			s.None++
			continue
		case ClassResolved:
			s.Resolved++
		case ClassPlanned:
			s.Planned++
		case ClassFileMissing:
			s.FileMissing++
		case ClassFunctionMissing:
			s.FunctionMissing++
		case ClassUnknown:
			s.Unknown++
		}
		s.Declared++
		if res.Class != ClassResolved {
			s.Findings = append(s.Findings, res)
		}
	}
	sort.Slice(s.Findings, func(i, j int) bool { return s.Findings[i].ReqID < s.Findings[j].ReqID })
	return s
}

// inRoot reports whether abs lies within root.
func inRoot(root, abs string) bool {
	root, err := filepath.Abs(root)
	if err != nil {
		return false
	}
	rel, err := filepath.Rel(root, abs)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// expandModule resolves a `|`-separated module list to files. Directories
// contribute their supported source files; globs must match something. Any
// member that cannot be resolved makes the whole reference unresolved.
func (r Resolver) expandModule(module string) ([]string, string, bool) {
	var files []string
	for _, part := range strings.Split(module, "|") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		var found []string
		var firstDetail string
		for i, root := range append([]string{r.Root}, r.Fallbacks...) {
			got, detail, ok := expandPart(root, part)
			if ok {
				found = got
				break
			}
			if i == 0 {
				firstDetail = detail
			}
		}
		if found == nil {
			return nil, firstDetail, false
		}
		files = append(files, found...)
	}
	if len(files) == 0 {
		return nil, "empty test_module", false
	}
	return files, "", true
}

// expandPart resolves one module member under one root.
func expandPart(root, part string) ([]string, string, bool) {
	abs := part
	if !filepath.IsAbs(abs) {
		abs = filepath.Join(root, filepath.FromSlash(part))
	}
	abs = filepath.Clean(abs)
	if !inRoot(root, abs) {
		return nil, fmt.Sprintf("%s is outside the project root", part), false
	}
	if strings.ContainsAny(part, "*?[") {
		matches, _ := filepath.Glob(abs)
		if len(matches) == 0 {
			return nil, fmt.Sprintf("%s matches no files", part), false
		}
		var files []string
		for _, m := range matches {
			if st, err := os.Stat(m); err == nil && st.IsDir() {
				files = append(files, walkSources(m)...)
			} else {
				files = append(files, m)
			}
		}
		return files, "", true
	}
	st, err := os.Stat(abs)
	if err != nil {
		return nil, fmt.Sprintf("%s does not exist", part), false
	}
	if st.IsDir() {
		found := walkSources(abs)
		if len(found) == 0 {
			return nil, fmt.Sprintf("%s contains no recognized test sources", part), false
		}
		return found, "", true
	}
	return []string{abs}, "", true
}

func walkSources(dir string) []string {
	var out []string
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			switch d.Name() {
			case ".git", "node_modules", "vendor", "target", "__pycache__":
				return filepath.SkipDir
			}
			return nil
		}
		if languageOf(p) != "" {
			out = append(out, p)
		}
		return nil
	})
	return out
}

func languageOf(path string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".go":
		return "go"
	case ".py":
		return "python"
	case ".ts", ".tsx", ".js", ".jsx", ".mjs", ".cjs":
		return "js"
	case ".rs":
		return "rust"
	case ".java", ".kt":
		return "java"
	case ".feature":
		return "gherkin"
	}
	return ""
}

// checkFunctions requires every `|`-separated function to be defined in at
// least one file. Files in an unsupported language make an otherwise
// unfound function unknown rather than missing.
func (r Resolver) checkFunctions(files []string, fn string) (Class, string) {
	type src struct{ lang, body string }
	var sources []src
	unsupported := false
	for _, f := range files {
		lang := languageOf(f)
		if lang == "" {
			unsupported = true
			continue
		}
		body, ok := r.read(f)
		if !ok {
			unsupported = true
			continue
		}
		sources = append(sources, src{lang, body})
	}
	for _, name := range strings.Split(fn, "|") {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		found := false
		for _, s := range sources {
			if defines(s.lang, s.body, name) {
				found = true
				break
			}
		}
		if found {
			continue
		}
		if unsupported {
			return ClassUnknown, fmt.Sprintf("cannot check %q: unsupported language", name)
		}
		return ClassFunctionMissing, fmt.Sprintf("%q is not defined", name)
	}
	return ClassResolved, ""
}

// candidates returns the identifiers a test_function may denote in a language.
func candidates(lang, fn string) []string {
	out := []string{fn}
	add := func(s string) {
		if s != "" && s != fn {
			out = append(out, s)
		}
	}
	switch lang {
	case "go":
		if i := strings.Index(fn, "/"); i > 0 {
			add(fn[:i])
		}
	case "python":
		add(afterLast(fn, "::"))
		add(afterLast(fn, "."))
	case "rust":
		add(afterLast(fn, "::"))
	case "java":
		add(afterLast(fn, "#"))
		add(afterLast(fn, "."))
		add(afterLast(fn, "::"))
	case "js":
		add(afterLast(fn, "::"))
	}
	return out
}

func afterLast(s, sep string) string {
	if i := strings.LastIndex(s, sep); i >= 0 {
		return s[i+len(sep):]
	}
	return ""
}

func defines(lang, body, fn string) bool {
	for _, name := range candidates(lang, fn) {
		if definesName(lang, body, regexp.QuoteMeta(name)) {
			return true
		}
	}
	return false
}

func definesName(lang, body, q string) bool {
	var patterns []string
	switch lang {
	case "go":
		patterns = []string{`(?m)^func\s+(\([^)]*\)\s*)?` + q + `\s*[\(\[]`}
	case "python":
		patterns = []string{`(?m)^\s*(async\s+)?def\s+` + q + `\s*\(`, `(?m)^\s*class\s+` + q + `\b`}
	case "rust":
		patterns = []string{`\bfn\s+` + q + `\s*[<(]`}
	case "java":
		patterns = []string{
			`\b(void|public|private|protected|static|fun)\s+(?:[\w<>\[\],.? ]+\s+)?` + q + `\s*\(`,
			"\\bfun\\s+`" + q + "`\\s*\\(",
		}
	case "js":
		patterns = []string{
			// Runners select by substring of the title (playwright --grep,
			// jest -t), so the name may be part of a test or describe title.
			`\b(test|it|describe|specify)(\.\w+)*\s*\(\s*(?:'[^'\n]*` + q + `[^'\n]*'|"[^"\n]*` + q + `[^"\n]*"|` + "`[^`\\n]*" + q + "[^`\\n]*`)",
			`\bfunction\s+` + q + `\s*\(`,
			`\b(const|let|var)\s+` + q + `\s*=`,
			`(?m)^\s*(async\s+)?` + q + `\s*\(`,
		}
	case "gherkin":
		patterns = []string{`(?m)^\s*(Scenario Outline|Scenario|Example|Feature|Rule|Background)\s*:\s*` + q + `\s*$`}
	}
	for _, p := range patterns {
		if compiled(p).MatchString(body) {
			return true
		}
	}
	return false
}

var regexCache sync.Map

// compiled memoizes pattern compilation: a database can have thousands of
// rows, each checked against a handful of patterns.
func compiled(p string) *regexp.Regexp {
	if re, ok := regexCache.Load(p); ok {
		return re.(*regexp.Regexp)
	}
	re := regexp.MustCompile(p)
	regexCache.Store(p, re)
	return re
}
