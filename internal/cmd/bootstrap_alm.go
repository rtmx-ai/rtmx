package cmd

import (
	"encoding/csv"
	"fmt"
	"html"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/rtmx-ai/rtmx/internal/config"
	"github.com/spf13/cobra"
)

type almCSVRow struct {
	ID         string
	Title      string
	Body       string
	ExternalID string
	Source     string
	Warnings   []string
	ImageRefs  []string
}

var (
	htmlTagRe   = regexp.MustCompile(`(?is)<[^>]+>`)
	htmlImgRe   = regexp.MustCompile(`(?is)<img[^>]+src=["']([^"']+)["'][^>]*>`)
	mdImgRe     = regexp.MustCompile(`!\[[^\]]*\]\(([^)]+)\)`)
	oleHintRe   = regexp.MustCompile(`(?i)(<object\b|classid\s*=\s*["']?clsid:|\.ole\b|ole object)`)
	tableHintRe = regexp.MustCompile(`(?i)<table\b`)
	boldRe      = regexp.MustCompile(`(?is)</?(b|strong)>`)
	italicRe    = regexp.MustCompile(`(?is)</?(i|em)>`)
	breakRe     = regexp.MustCompile(`(?is)<br\s*/?>`)
	paraOpenRe  = regexp.MustCompile(`(?is)<p[^>]*>`)
	paraCloseRe = regexp.MustCompile(`(?is)</p>`)
)

func importALMCSV(cmd *cobra.Command, cwd string, cfg *config.Config, source, csvPath string) error {
	rows, warnings, err := parseALMCSV(source, csvPath)
	if err != nil {
		return err
	}
	for _, w := range warnings {
		cmd.Printf("  warning: %s\n", w)
	}

	reqDir := filepath.Join(cwd, "docs", "requirements")
	assetDir := filepath.Join(cwd, "docs", "assets")
	if !bootstrapDryRun {
		if err := os.MkdirAll(reqDir, 0o755); err != nil {
			return err
		}
		if err := os.MkdirAll(assetDir, 0o755); err != nil {
			return err
		}
	}

	csvDir := filepath.Dir(csvPath)
	if !filepath.IsAbs(csvDir) {
		csvDir = filepath.Join(cwd, csvDir)
	}

	reqs := make([]BootstrapRequirement, 0, len(rows))
	for _, row := range rows {
		for _, w := range row.Warnings {
			cmd.Printf("  warning: %s\n", w)
		}
		body := htmlToMarkdown(row.Body)
		if !bootstrapDryRun {
			copied, copyWarns := copyALMImages(csvDir, assetDir, row.ImageRefs, body)
			for _, w := range copyWarns {
				cmd.Printf("  warning: %s\n", w)
			}
			body = copied
			mdPath := filepath.Join(reqDir, sanitizeALMFileName(row.ID)+".md")
			content := fmt.Sprintf("# %s: %s\n\n%s\n", row.ID, row.Title, strings.TrimSpace(body))
			if err := os.WriteFile(mdPath, []byte(content), 0o644); err != nil {
				return err
			}
		}
		text := strings.TrimSpace(row.Title)
		if text == "" {
			text = strings.TrimSpace(stripMarkdownNoise(body))
		}
		reqs = append(reqs, BootstrapRequirement{
			ID:         row.ID,
			Category:   strings.ToUpper(source),
			Text:       text,
			Source:     source,
			ExternalID: row.ExternalID,
		})
	}

	cmd.Printf("  Found %d %s CSV rows\n", len(reqs), source)
	if bootstrapDryRun {
		return nil
	}
	if err := writeBootstrapRequirements(cwd, cfg, reqs, bootstrapMerge); err != nil {
		return err
	}
	cmd.Printf("Created %d requirements and Markdown files under docs/requirements/\n", len(reqs))
	return nil
}

func parseALMCSV(source, csvPath string) ([]almCSVRow, []string, error) {
	f, err := os.Open(csvPath)
	if err != nil {
		return nil, nil, fmt.Errorf("open %s CSV: %w", source, err)
	}
	defer func() { _ = f.Close() }()

	reader := csv.NewReader(f)
	reader.FieldsPerRecord = -1
	records, err := reader.ReadAll()
	if err != nil {
		return nil, nil, fmt.Errorf("parse %s CSV: %w", source, err)
	}
	if len(records) < 2 {
		return nil, nil, fmt.Errorf("%s CSV has no data rows", source)
	}
	idx := map[string]int{}
	for i, col := range records[0] {
		idx[normalizeALMHeader(col)] = i
	}

	var rows []almCSVRow
	var warnings []string
	for n, rec := range records[1:] {
		row, rowWarns, ok := mapALMRecord(source, idx, rec)
		if !ok {
			warnings = append(warnings, fmt.Sprintf("%s CSV row %d skipped: missing identifier", source, n+2))
			continue
		}
		rows = append(rows, row)
		warnings = append(warnings, rowWarns...)
	}
	if len(rows) == 0 {
		return nil, warnings, fmt.Errorf("%s CSV produced no requirement rows", source)
	}
	return rows, warnings, nil
}

func mapALMRecord(source string, idx map[string]int, rec []string) (almCSVRow, []string, bool) {
	get := func(keys ...string) string {
		for _, key := range keys {
			if i, ok := idx[key]; ok && i < len(rec) {
				return strings.TrimSpace(rec[i])
			}
		}
		return ""
	}

	var id, title, body, ext string
	switch source {
	case "jama":
		id = get("documentkey", "globalid", "id")
		title = get("name", "title")
		body = get("description", "text")
		ext = get("globalid", "id", "documentkey")
	default:
		id = get("objectidentifier", "identifier", "id")
		title = get("objectheading", "heading", "title", "name")
		body = get("objecttext", "text", "description")
		ext = id
	}
	if id == "" {
		return almCSVRow{}, nil, false
	}
	if title == "" {
		title = id
	}

	var warnings []string
	if oleHintRe.MatchString(body) {
		warnings = append(warnings, fmt.Sprintf("%s %s contains OLE content that was not converted", source, id))
	}
	if tableHintRe.MatchString(body) {
		warnings = append(warnings, fmt.Sprintf("%s %s contains a complex table that was not fully converted", source, id))
	}

	return almCSVRow{
		ID:         id,
		Title:      title,
		Body:       body,
		ExternalID: ext,
		Source:     source,
		Warnings:   warnings,
		ImageRefs:  collectImageRefs(body),
	}, nil, true
}

func normalizeALMHeader(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.ReplaceAll(s, " ", "")
	s = strings.ReplaceAll(s, "_", "")
	s = strings.ReplaceAll(s, "-", "")
	return s
}

func collectImageRefs(body string) []string {
	seen := map[string]bool{}
	var refs []string
	for _, m := range htmlImgRe.FindAllStringSubmatch(body, -1) {
		ref := strings.TrimSpace(m[1])
		if ref != "" && !seen[ref] {
			seen[ref] = true
			refs = append(refs, ref)
		}
	}
	for _, m := range mdImgRe.FindAllStringSubmatch(body, -1) {
		ref := strings.TrimSpace(m[1])
		if ref != "" && !seen[ref] {
			seen[ref] = true
			refs = append(refs, ref)
		}
	}
	return refs
}

func htmlToMarkdown(body string) string {
	if strings.TrimSpace(body) == "" {
		return ""
	}
	out := body
	out = htmlImgRe.ReplaceAllStringFunc(out, func(tag string) string {
		m := htmlImgRe.FindStringSubmatch(tag)
		if len(m) < 2 {
			return ""
		}
		src := m[1]
		base := filepath.Base(src)
		return fmt.Sprintf("![image](../assets/%s)", base)
	})
	out = breakRe.ReplaceAllString(out, "\n")
	out = paraOpenRe.ReplaceAllString(out, "")
	out = paraCloseRe.ReplaceAllString(out, "\n\n")
	out = boldRe.ReplaceAllString(out, "**")
	out = italicRe.ReplaceAllString(out, "*")
	out = htmlTagRe.ReplaceAllString(out, "")
	out = html.UnescapeString(out)
	return strings.TrimSpace(out)
}

func copyALMImages(csvDir, assetDir string, refs []string, body string) (string, []string) {
	var warnings []string
	for _, ref := range refs {
		if strings.Contains(ref, "://") {
			warnings = append(warnings, "skipped remote image "+ref)
			continue
		}
		src := ref
		if !filepath.IsAbs(src) {
			src = filepath.Join(csvDir, ref)
		}
		data, err := os.ReadFile(src)
		if err != nil {
			warnings = append(warnings, "image not found: "+ref)
			continue
		}
		dst := filepath.Join(assetDir, filepath.Base(ref))
		if err := os.WriteFile(dst, data, 0o644); err != nil {
			warnings = append(warnings, "failed to write asset "+filepath.Base(ref))
		}
	}
	return body, warnings
}

func sanitizeALMFileName(id string) string {
	id = strings.TrimSpace(id)
	repl := strings.NewReplacer("/", "-", "\\", "-", " ", "-", ":", "-")
	return repl.Replace(id)
}

func stripMarkdownNoise(s string) string {
	s = htmlTagRe.ReplaceAllString(s, "")
	return strings.TrimSpace(s)
}
