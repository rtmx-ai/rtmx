# RTMX Go API

RTMX is a Go CLI. The supported public Go packages are `pkg/rtmx` for test
markers and `internal/database` for loading and updating the RTM CSV.

## Test markers: `github.com/rtmx-ai/rtmx/pkg/rtmx`

Mark a Go test with a requirement ID:

```go
import "github.com/rtmx-ai/rtmx/pkg/rtmx"

func TestLogin(t *testing.T) {
    rtmx.Req(t, "REQ-AUTH-001")
}
```

Optional marker fields:

```go
rtmx.Req(t, "REQ-AUTH-001",
    rtmx.Scope("integration"),
    rtmx.Technique("nominal"),
    rtmx.Env("simulation"),
)
```

Table-driven tests can use a struct tag:

```go
tests := []struct {
    name string
    rtmx string `rtmx:"REQ-MATH-001"`
    input int
}{
    {"positive", "", 5},
}
for _, tt := range tests {
    t.Run(tt.name, func(t *testing.T) {
        rtmx.FromTag(t, tt)
    })
}
```

Write results from `TestMain`:

```go
func TestMain(m *testing.M) {
    code := m.Run()
    _ = rtmx.WriteResultsJSON("rtmx-results.json")
    os.Exit(code)
}
```

## Database: `github.com/rtmx-ai/rtmx/internal/database`

```go
db, err := database.Load("docs/rtm_database.csv")
if err != nil {
    return err
}
if err := db.Update("REQ-AUTH-001", map[string]interface{}{"status": "COMPLETE"}); err != nil {
    return err
}
return db.Save("docs/rtm_database.csv")
```

CLI users can run `rtmx status`, `rtmx verify --update`, and `rtmx from-tests`
without importing these packages.
