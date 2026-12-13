package results

import (
	"strings"
	"testing"

	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

func TestParseAnyJUnitMapsReqIDProperty(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-080")
	xml := `<?xml version="1.0"?>
<testsuite name="suite">
  <testcase classname="auth" name="test_login" time="0.01">
    <properties>
      <property name="req_id" value="REQ-AUTH-001"/>
    </properties>
  </testcase>
</testsuite>`
	got, format, err := ParseAny(strings.NewReader(xml))
	if err != nil {
		t.Fatalf("ParseAny: %v", err)
	}
	if format != FormatJUnit {
		t.Fatalf("format = %q, want junit", format)
	}
	if len(got) != 1 || got[0].Marker.ReqID != "REQ-AUTH-001" || !got[0].Passed {
		t.Fatalf("got %#v", got)
	}
}

func TestParseAnyCTRFMapsExtraReqID(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-080")
	body := `{
  "results": {
    "tool": {"name": "pytest"},
    "summary": {"tests": 1, "passed": 1, "failed": 0, "pending": 0, "skipped": 0, "other": 0, "start": 0, "stop": 0},
    "tests": [
      {"name": "test_login", "status": "passed", "duration": 12, "filePath": "test_auth.py", "extra": {"req_id": "REQ-AUTH-001"}}
    ]
  }
}`
	got, format, err := ParseAny(strings.NewReader(body))
	if err != nil {
		t.Fatalf("ParseAny: %v", err)
	}
	if format != FormatCTRF {
		t.Fatalf("format = %q, want ctrf", format)
	}
	if len(got) != 1 || got[0].Marker.ReqID != "REQ-AUTH-001" || !got[0].Passed {
		t.Fatalf("got %#v", got)
	}
}

func TestParseAnyGoTestJSONMapsReqFromOutput(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-080")
	stream := strings.Join([]string{
		`{"Action":"run","Package":"example","Test":"TestLogin"}`,
		`{"Action":"output","Package":"example","Test":"TestLogin","Output":"REQ-AUTH-001\n"}`,
		`{"Action":"pass","Package":"example","Test":"TestLogin","Elapsed":0.01}`,
	}, "\n")
	got, format, err := ParseAny(strings.NewReader(stream))
	if err != nil {
		t.Fatalf("ParseAny: %v", err)
	}
	if format != FormatGoJSON {
		t.Fatalf("format = %q, want go-json", format)
	}
	if len(got) != 1 || got[0].Marker.ReqID != "REQ-AUTH-001" || !got[0].Passed {
		t.Fatalf("got %#v", got)
	}
}

func TestParseAnyNativeRTMXUnchanged(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-080")
	body := `[{"marker":{"req_id":"REQ-AUTH-001","test_name":"test_login","test_file":"t.py"},"passed":true}]`
	got, format, err := ParseAny(strings.NewReader(body))
	if err != nil {
		t.Fatalf("ParseAny: %v", err)
	}
	if format != FormatRTMX {
		t.Fatalf("format = %q, want rtmx", format)
	}
	if len(got) != 1 || !got[0].Passed {
		t.Fatalf("got %#v", got)
	}
}
