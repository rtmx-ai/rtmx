package results

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"regexp"
	"strings"
)

// Format names accepted by ParseAny / verify --results (REQ-MONO-080).
const (
	FormatRTMX   = "rtmx"
	FormatJUnit  = "junit"
	FormatCTRF   = "ctrf"
	FormatGoJSON = "go-json"
)

var reqIDInText = regexp.MustCompile(`REQ-[A-Za-z0-9]+(?:-[A-Za-z0-9]+)+`)

// ParseAny reads a results file that may be native RTMX JSON, JUnit XML,
// CTRF JSON, or a go test -json NDJSON stream (REQ-MONO-080). Industry
// formats are converted to the internal Result shape so they stay on the
// results-file authority path (REQ-MONO-069e).
func ParseAny(r io.Reader) ([]Result, string, error) {
	raw, err := io.ReadAll(r)
	if err != nil {
		return nil, "", fmt.Errorf("failed to read results: %w", err)
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil, "", fmt.Errorf("results file is empty")
	}

	switch detectFormat(trimmed) {
	case FormatJUnit:
		out, err := parseJUnit(trimmed)
		return out, FormatJUnit, err
	case FormatCTRF:
		out, err := parseCTRF(trimmed)
		return out, FormatCTRF, err
	case FormatGoJSON:
		out, err := parseGoTestJSON(trimmed)
		return out, FormatGoJSON, err
	default:
		out, err := Parse(bytes.NewReader(trimmed))
		return out, FormatRTMX, err
	}
}

func detectFormat(raw []byte) string {
	s := string(bytes.TrimSpace(raw))
	if strings.HasPrefix(s, "<?xml") || strings.HasPrefix(s, "<testsuites") || strings.HasPrefix(s, "<testsuite") {
		return FormatJUnit
	}
	// go test -json is NDJSON: one object per line, typically with "Action".
	if bytes.Contains(raw, []byte("\n")) {
		first := bytes.TrimSpace(bytes.SplitN(raw, []byte("\n"), 2)[0])
		var probe map[string]any
		if json.Unmarshal(first, &probe) == nil {
			if _, ok := probe["Action"]; ok {
				return FormatGoJSON
			}
		}
	}
	var top map[string]any
	if json.Unmarshal(raw, &top) == nil {
		if results, ok := top["results"].(map[string]any); ok {
			if _, hasTests := results["tests"]; hasTests {
				return FormatCTRF
			}
		}
	}
	return FormatRTMX
}

// --- JUnit XML -------------------------------------------------------------

type junitSuites struct {
	XMLName   xml.Name     `xml:"testsuites"`
	TestCases []junitCase  `xml:"testcase"`
	Suites    []junitSuite `xml:"testsuite"`
}

type junitSuite struct {
	TestCases []junitCase  `xml:"testcase"`
	Suites    []junitSuite `xml:"testsuite"`
	Props     []junitProp  `xml:"properties>property"`
}

type junitCase struct {
	ClassName string       `xml:"classname,attr"`
	Name      string       `xml:"name,attr"`
	File      string       `xml:"file,attr"`
	Time      float64      `xml:"time,attr"`
	Props     []junitProp  `xml:"properties>property"`
	Failures  []junitFault `xml:"failure"`
	Errors    []junitFault `xml:"error"`
	Skipped   []junitFault `xml:"skipped"`
}

type junitProp struct {
	Name  string `xml:"name,attr"`
	Value string `xml:"value,attr"`
}

type junitFault struct {
	Message string `xml:"message,attr"`
}

func parseJUnit(raw []byte) ([]Result, error) {
	var suites junitSuites
	if err := xml.Unmarshal(raw, &suites); err != nil {
		var one junitSuite
		if err2 := xml.Unmarshal(raw, &one); err2 != nil {
			return nil, fmt.Errorf("failed to parse JUnit XML: %w", err)
		}
		suites.Suites = []junitSuite{one}
	}
	cases := flattenJUnit(suites)
	if len(cases) == 0 {
		return nil, fmt.Errorf("JUnit report has no test cases")
	}
	out := make([]Result, 0, len(cases))
	for _, tc := range cases {
		reqID := propValue(tc.Props, "req_id", "requirement_id", "rtmx.req_id")
		if reqID == "" {
			reqID = firstReqID(tc.Name, tc.ClassName)
		}
		if reqID == "" {
			return nil, fmt.Errorf("JUnit case %q: missing req_id property (or REQ-* in name)", tc.Name)
		}
		file := tc.File
		if file == "" {
			file = strings.ReplaceAll(tc.ClassName, ".", "/") + ".xml"
		}
		res := Result{
			Marker: Marker{
				ReqID:    reqID,
				TestName: tc.Name,
				TestFile: file,
			},
			Duration: tc.Time * 1000,
		}
		switch {
		case len(tc.Skipped) > 0:
			res.Skipped = true
		case len(tc.Failures) > 0 || len(tc.Errors) > 0:
			res.Passed = false
			if len(tc.Failures) > 0 {
				res.Error = tc.Failures[0].Message
			} else {
				res.Error = tc.Errors[0].Message
			}
		default:
			res.Passed = true
		}
		out = append(out, res)
	}
	return out, nil
}

func flattenJUnit(root junitSuites) []junitCase {
	var out []junitCase
	out = append(out, root.TestCases...)
	var walk func(junitSuite)
	walk = func(s junitSuite) {
		out = append(out, s.TestCases...)
		for _, child := range s.Suites {
			walk(child)
		}
	}
	for _, s := range root.Suites {
		walk(s)
	}
	return out
}

func propValue(props []junitProp, names ...string) string {
	want := map[string]bool{}
	for _, n := range names {
		want[strings.ToLower(n)] = true
	}
	for _, p := range props {
		if want[strings.ToLower(p.Name)] && strings.TrimSpace(p.Value) != "" {
			return strings.TrimSpace(p.Value)
		}
	}
	return ""
}

// --- CTRF ------------------------------------------------------------------

type ctrfDocument struct {
	Results ctrfResults `json:"results"`
}

type ctrfResults struct {
	Tests []ctrfTest `json:"tests"`
}

type ctrfTest struct {
	Name     string         `json:"name"`
	Status   string         `json:"status"`
	Duration float64        `json:"duration"`
	FilePath string         `json:"filePath"`
	Tags     []string       `json:"tags"`
	Extra    map[string]any `json:"extra"`
}

func parseCTRF(raw []byte) ([]Result, error) {
	var doc ctrfDocument
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("failed to parse CTRF JSON: %w", err)
	}
	if len(doc.Results.Tests) == 0 {
		return nil, fmt.Errorf("CTRF report has no tests")
	}
	out := make([]Result, 0, len(doc.Results.Tests))
	for _, t := range doc.Results.Tests {
		reqID := ctrfReqID(t)
		if reqID == "" {
			return nil, fmt.Errorf("CTRF test %q: missing extra.req_id (or REQ-* tag/name)", t.Name)
		}
		file := t.FilePath
		if file == "" {
			file = "ctrf-report.json"
		}
		res := Result{
			Marker: Marker{
				ReqID:    reqID,
				TestName: t.Name,
				TestFile: file,
			},
			Duration: t.Duration,
		}
		switch strings.ToLower(t.Status) {
		case "passed":
			res.Passed = true
		case "skipped", "pending":
			res.Skipped = true
		default:
			res.Passed = false
			res.Error = t.Status
		}
		out = append(out, res)
	}
	return out, nil
}

func ctrfReqID(t ctrfTest) string {
	if t.Extra != nil {
		for _, key := range []string{"req_id", "requirement_id", "rtmx.req_id"} {
			if v, ok := t.Extra[key]; ok {
				if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
					return strings.TrimSpace(s)
				}
			}
		}
	}
	for _, tag := range t.Tags {
		if id := firstReqID(tag); id != "" {
			return id
		}
	}
	return firstReqID(t.Name)
}

// --- go test -json ---------------------------------------------------------

type goTestEvent struct {
	Action  string  `json:"Action"`
	Package string  `json:"Package"`
	Test    string  `json:"Test"`
	Elapsed float64 `json:"Elapsed"`
	Output  string  `json:"Output"`
}

func parseGoTestJSON(raw []byte) ([]Result, error) {
	type agg struct {
		pkg, test string
		passed    bool
		failed    bool
		skipped   bool
		elapsed   float64
		output    strings.Builder
	}
	byKey := map[string]*agg{}
	lines := bytes.Split(raw, []byte("\n"))
	for _, line := range lines {
		line = bytes.TrimSpace(line)
		if len(line) == 0 {
			continue
		}
		var ev goTestEvent
		if err := json.Unmarshal(line, &ev); err != nil || ev.Test == "" {
			continue
		}
		key := ev.Package + "/" + ev.Test
		a := byKey[key]
		if a == nil {
			a = &agg{pkg: ev.Package, test: ev.Test}
			byKey[key] = a
		}
		switch ev.Action {
		case "pass":
			a.passed = true
			a.elapsed = ev.Elapsed
		case "fail":
			a.failed = true
			a.elapsed = ev.Elapsed
		case "skip":
			a.skipped = true
			a.elapsed = ev.Elapsed
		case "output":
			a.output.WriteString(ev.Output)
		}
	}
	if len(byKey) == 0 {
		return nil, fmt.Errorf("go test -json stream has no test events")
	}
	out := make([]Result, 0, len(byKey))
	for _, a := range byKey {
		reqID := firstReqID(a.output.String(), a.test)
		if reqID == "" {
			return nil, fmt.Errorf("go test %q: missing REQ-* marker in output or test name", a.test)
		}
		file := a.pkg
		if file == "" {
			file = "go-test.json"
		}
		res := Result{
			Marker: Marker{
				ReqID:    reqID,
				TestName: a.test,
				TestFile: file,
			},
			Duration: a.elapsed * 1000,
		}
		switch {
		case a.skipped:
			res.Skipped = true
		case a.failed:
			res.Passed = false
		default:
			res.Passed = a.passed
		}
		out = append(out, res)
	}
	return out, nil
}

func firstReqID(parts ...string) string {
	for _, p := range parts {
		if m := reqIDInText.FindString(p); m != "" {
			return m
		}
	}
	return ""
}
