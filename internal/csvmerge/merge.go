// Package csvmerge performs a req_id-keyed 3-way merge of RTM CSV files.
package csvmerge

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"os"
	"strings"
)

// ConflictError reports req_id rows that could not be merged automatically.
type ConflictError struct {
	ReqIDs []string
}

func (e *ConflictError) Error() string {
	return fmt.Sprintf("CSV merge conflict for req_id %s", strings.Join(e.ReqIDs, ", "))
}

// MalformedError reports CSV that must not be rewritten.
type MalformedError struct {
	Path   string
	Reason string
}

func (e *MalformedError) Error() string {
	if e.Path == "" {
		return "malformed CSV: " + e.Reason
	}
	return fmt.Sprintf("malformed CSV %s: %s", e.Path, e.Reason)
}

type table struct {
	header []string
	order  []string
	rows   map[string]map[string]string
}

// MergeFiles reads ancestor, ours, and theirs CSV paths and returns the merged CSV.
func MergeFiles(basePath, oursPath, theirsPath string) ([]byte, error) {
	base, err := readTable(basePath)
	if err != nil {
		return nil, err
	}
	ours, err := readTable(oursPath)
	if err != nil {
		return nil, err
	}
	theirs, err := readTable(theirsPath)
	if err != nil {
		return nil, err
	}
	merged, err := mergeTables(base, ours, theirs)
	if err != nil {
		return nil, err
	}
	return writeTable(merged)
}

func readTable(path string) (*table, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	return parseTable(path, data)
}

func parseTable(path string, data []byte) (*table, error) {
	if len(bytes.TrimSpace(data)) == 0 {
		// Git uses an empty ancestor when a path is added on both sides.
		return &table{rows: map[string]map[string]string{}}, nil
	}
	reader := csv.NewReader(bytes.NewReader(data))
	reader.FieldsPerRecord = -1
	records, err := reader.ReadAll()
	if err != nil {
		return nil, &MalformedError{Path: path, Reason: err.Error()}
	}
	if len(records) == 0 {
		return nil, &MalformedError{Path: path, Reason: "missing header"}
	}
	header := make([]string, len(records[0]))
	reqIdx := -1
	seenCol := map[string]int{}
	for i, col := range records[0] {
		name := strings.TrimSpace(col)
		if name == "" {
			return nil, &MalformedError{Path: path, Reason: "empty column name"}
		}
		if _, dup := seenCol[name]; dup {
			return nil, &MalformedError{Path: path, Reason: "duplicate column " + name}
		}
		seenCol[name] = i
		header[i] = name
		if name == "req_id" {
			reqIdx = i
		}
	}
	if reqIdx < 0 {
		return nil, &MalformedError{Path: path, Reason: "missing req_id column"}
	}

	t := &table{
		header: header,
		rows:   make(map[string]map[string]string),
	}
	for i, rec := range records[1:] {
		if len(rec) == 1 && strings.TrimSpace(rec[0]) == "" {
			continue
		}
		if reqIdx >= len(rec) {
			return nil, &MalformedError{Path: path, Reason: fmt.Sprintf("row %d missing req_id", i+2)}
		}
		id := strings.TrimSpace(rec[reqIdx])
		if id == "" {
			return nil, &MalformedError{Path: path, Reason: fmt.Sprintf("row %d has empty req_id", i+2)}
		}
		if _, dup := t.rows[id]; dup {
			return nil, &MalformedError{Path: path, Reason: "duplicate req_id " + id}
		}
		row := make(map[string]string, len(header))
		for c, name := range header {
			if c < len(rec) {
				row[name] = rec[c]
			} else {
				row[name] = ""
			}
		}
		t.rows[id] = row
		t.order = append(t.order, id)
	}
	return t, nil
}

func mergeTables(base, ours, theirs *table) (*table, error) {
	header := unionHeader(ours.header, theirs.header, base.header)
	ids := unionIDs(ours.order, theirs.order, base.order)

	out := &table{
		header: header,
		rows:   make(map[string]map[string]string),
	}
	var conflicts []string
	for _, id := range ids {
		bRow, bOK := base.rows[id]
		oRow, oOK := ours.rows[id]
		tRow, tOK := theirs.rows[id]
		merged, keep, conflict := mergeRow(header, bRow, bOK, oRow, oOK, tRow, tOK)
		if conflict {
			conflicts = append(conflicts, id)
			continue
		}
		if keep {
			out.rows[id] = merged
			out.order = append(out.order, id)
		}
	}
	if len(conflicts) > 0 {
		return nil, &ConflictError{ReqIDs: conflicts}
	}
	return out, nil
}

func mergeRow(header []string, base map[string]string, baseOK bool, ours map[string]string, oursOK bool, theirs map[string]string, theirsOK bool) (map[string]string, bool, bool) {
	switch {
	case !oursOK && !theirsOK:
		return nil, false, false
	case oursOK && !theirsOK:
		if !baseOK {
			return cloneAligned(header, ours), true, false
		}
		if rowsEqual(header, ours, base) {
			// theirs deleted; ours unchanged
			return nil, false, false
		}
		// modify vs delete
		return nil, false, true
	case !oursOK && theirsOK:
		if !baseOK {
			return cloneAligned(header, theirs), true, false
		}
		if rowsEqual(header, theirs, base) {
			return nil, false, false
		}
		return nil, false, true
	default:
		if rowsEqual(header, ours, theirs) {
			return cloneAligned(header, ours), true, false
		}
		oursChanged := !baseOK || !rowsEqual(header, ours, base)
		theirsChanged := !baseOK || !rowsEqual(header, theirs, base)
		switch {
		case !oursChanged && theirsChanged:
			return cloneAligned(header, theirs), true, false
		case oursChanged && !theirsChanged:
			return cloneAligned(header, ours), true, false
		default:
			// Both sides changed the same req_id. Even edits to different
			// fields conflict: Git CSV merge must not silently combine a row.
			return nil, false, true
		}
	}
}

func field(row map[string]string, present bool, col string) string {
	if !present || row == nil {
		return ""
	}
	return row[col]
}

func rowsEqual(header []string, a, b map[string]string) bool {
	for _, col := range header {
		if field(a, a != nil, col) != field(b, b != nil, col) {
			return false
		}
	}
	return true
}

func cloneAligned(header []string, row map[string]string) map[string]string {
	out := make(map[string]string, len(header))
	for _, col := range header {
		out[col] = field(row, row != nil, col)
	}
	return out
}

func unionHeader(parts ...[]string) []string {
	seen := map[string]bool{}
	var header []string
	for _, part := range parts {
		for _, col := range part {
			if col == "" || seen[col] {
				continue
			}
			seen[col] = true
			header = append(header, col)
		}
	}
	return header
}

func unionIDs(parts ...[]string) []string {
	seen := map[string]bool{}
	var ids []string
	for _, part := range parts {
		for _, id := range part {
			if seen[id] {
				continue
			}
			seen[id] = true
			ids = append(ids, id)
		}
	}
	return ids
}

func writeTable(t *table) ([]byte, error) {
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	w.UseCRLF = false
	if err := w.Write(t.header); err != nil {
		return nil, err
	}
	for _, id := range t.order {
		row := t.rows[id]
		rec := make([]string, len(t.header))
		for i, col := range t.header {
			rec[i] = row[col]
		}
		if err := w.Write(rec); err != nil {
			return nil, err
		}
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
