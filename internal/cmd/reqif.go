package cmd

import (
	"encoding/csv"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"

	"github.com/rtmx-ai/rtmx/internal/config"
	"github.com/rtmx-ai/rtmx/internal/database"
	"github.com/rtmx-ai/rtmx/internal/reqif"
	"github.com/spf13/cobra"
)

var reqifCmd = &cobra.Command{
	Use:   "reqif",
	Short: "Import or export ReqIF 1.2 interchange files",
	Long: `ReqIF 1.2 file interchange for Jama/DOORS exit.

reqif import is a one-shot bootstrap path. It is not rtmx sync
(ongoing collaboration) and not rtmx migrate (Python-to-Go compatibility).`,
}

var reqifImportCmd = &cobra.Command{
	Use:   "import <file.reqif|file.reqifz>",
	Short: "Import ReqIF 1.2 SPEC-OBJECTs into the RTM",
	Args:  cobra.ExactArgs(1),
	RunE:  runReqIFImport,
}

var reqifExportCmd = &cobra.Command{
	Use:   "export <file.reqif|file.reqifz>",
	Short: "Export the RTM as ReqIF 1.2",
	Args:  cobra.ExactArgs(1),
	RunE:  runReqIFExport,
}

func init() {
	reqifCmd.AddCommand(reqifImportCmd)
	reqifCmd.AddCommand(reqifExportCmd)
	rootCmd.AddCommand(reqifCmd)
}

func runReqIFImport(cmd *cobra.Command, args []string) error {
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	cfg, err := config.LoadFromDir(cwd)
	if err != nil {
		cfg = config.DefaultConfig()
	}
	return importReqIF(cmd, cwd, cfg, args[0])
}

func importReqIF(cmd *cobra.Command, cwd string, cfg *config.Config, path string) error {
	if !filepath.IsAbs(path) {
		path = filepath.Join(cwd, path)
	}
	doc, err := reqif.ParseFile(path)
	if err != nil {
		return err
	}

	dbPath := cfg.DatabasePath(cwd)
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		return err
	}
	var db *database.Database
	if _, err := os.Stat(dbPath); err == nil {
		db, err = database.Load(dbPath)
		if err != nil {
			return err
		}
	} else {
		db = database.NewDatabase()
		db.SetPath(dbPath)
	}

	idByObject := map[string]string{}
	created, updated := 0, 0
	for _, obj := range doc.Objects {
		key := stableALMKey(obj, cfg.RTMX.ReqIFStableAttribute)
		req := findByALMKey(db, key, obj.Identifier)
		text := objectText(obj)
		if req == nil {
			reqID := mintReqIFID(key)
			if db.Exists(reqID) {
				reqID = mintReqIFID(obj.Identifier)
			}
			req = database.NewRequirement(reqID)
			req.Category = "REQIF"
			req.RequirementText = text
			req.Status = database.StatusMissing
			req.Extra["alm_object_id"] = key
			if err := db.Add(req); err != nil {
				return err
			}
			created++
		} else {
			if text != "" {
				req.RequirementText = text
			}
			if req.Extra == nil {
				req.Extra = map[string]string{}
			}
			req.Extra["alm_object_id"] = key
			updated++
		}
		idByObject[obj.Identifier] = req.ReqID
	}

	links := make([][]string, 0)
	for _, rel := range doc.Relations {
		src := idByObject[rel.Source]
		dst := idByObject[rel.Target]
		if src == "" || dst == "" {
			continue
		}
		if reqif.IsHierarchy(rel.TypeName) {
			child := db.Get(dst)
			if child == nil {
				continue
			}
			existing := strings.TrimSpace(child.ParentID)
			if existing == "" && child.Extra != nil {
				existing = strings.TrimSpace(child.Extra["parent_id"])
			}
			if existing != "" && existing != src {
				cmd.Printf("  warning: %s has multiple SPEC-HIERARCHY parents; parent_id left unchanged\n", child.ReqID)
				child.ParentID = ""
				if child.Extra != nil {
					delete(child.Extra, "parent_id")
				}
				continue
			}
			child.ParentID = src
			if child.Extra != nil {
				delete(child.Extra, "parent_id")
			}
			continue
		}
		links = append(links, []string{src, dst, rel.TypeName, rel.Identifier})
	}

	if err := db.Save(dbPath); err != nil {
		return err
	}
	if err := writeTypedLinks(cwd, links); err != nil {
		return err
	}
	cmd.Printf("Imported %d ReqIF objects (%d created, %d updated)\n", len(doc.Objects), created, updated)
	return nil
}

func stableALMKey(obj reqif.Object, configured string) string {
	if v := obj.Attr("FOREIGN-ID"); v != "" {
		return v
	}
	if v := obj.Attr("ReqIF.ForeignID"); v != "" {
		return v
	}
	if configured != "" {
		if v := obj.Attr(configured); v != "" {
			return v
		}
	}
	return obj.Identifier
}

func objectText(obj reqif.Object) string {
	for _, name := range []string{"ReqIF.Text", "ReqIF.Description", "DESCRIPTION", "TEXT"} {
		if v := obj.Attr(name); v != "" {
			return v
		}
	}
	if obj.LongName != "" {
		return obj.LongName
	}
	return obj.Identifier
}

func findByALMKey(db *database.Database, key, identifier string) *database.Requirement {
	minted := mintReqIFID(key)
	identMinted := mintReqIFID(identifier)
	for _, req := range db.All() {
		if req.Extra != nil && req.Extra["alm_object_id"] == key {
			return req
		}
		if req.ReqID == key || req.ReqID == minted || req.ReqID == identifier || req.ReqID == identMinted {
			return req
		}
	}
	return nil
}

var reqIFIDSanitizer = regexp.MustCompile(`[^A-Z0-9]+`)

func mintReqIFID(key string) string {
	upper := strings.ToUpper(strings.TrimSpace(key))
	if matched, _ := regexp.MatchString(`^REQ-[A-Z0-9]+(?:-[A-Z0-9]+)*$`, upper); matched {
		return upper
	}
	clean := reqIFIDSanitizer.ReplaceAllString(upper, "-")
	clean = strings.Trim(clean, "-")
	if clean == "" {
		clean = "OBJECT"
	}
	if unicode.IsDigit(rune(clean[0])) {
		clean = "N" + clean
	}
	return "REQ-ALM-" + clean
}

func runReqIFExport(cmd *cobra.Command, args []string) error {
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	cfg, err := config.LoadFromDir(cwd)
	if err != nil {
		cfg = config.DefaultConfig()
	}
	return exportReqIF(cmd, cwd, cfg, args[0])
}

func exportReqIF(cmd *cobra.Command, cwd string, cfg *config.Config, path string) error {
	if !filepath.IsAbs(path) {
		path = filepath.Join(cwd, path)
	}
	dbPath := cfg.DatabasePath(cwd)
	db, err := database.Load(dbPath)
	if err != nil {
		return err
	}

	idByReq := map[string]string{}
	objects := make([]reqif.ExportObject, 0, db.Len())
	dirty := false
	for _, row := range db.All() {
		key := ""
		if row.Extra != nil {
			key = strings.TrimSpace(row.Extra["alm_object_id"])
		}
		if key == "" {
			key = row.ReqID
			if row.Extra == nil {
				row.Extra = map[string]string{}
			}
			row.Extra["alm_object_id"] = key
			dirty = true
		}
		idByReq[row.ReqID] = key
		name := row.RequirementText
		if name == "" {
			name = row.ReqID
		}
		objects = append(objects, reqif.ExportObject{
			Identifier: key,
			ForeignID:  key,
			LongName:   name,
			Text:       row.RequirementText,
		})
	}

	relations := make([]reqif.ExportRelation, 0)
	for _, row := range db.All() {
		parent := strings.TrimSpace(row.ParentID)
		if parent == "" && row.Extra != nil {
			parent = strings.TrimSpace(row.Extra["parent_id"])
		}
		if parent == "" {
			continue
		}
		src := idByReq[parent]
		dst := idByReq[row.ReqID]
		if src == "" || dst == "" {
			continue
		}
		relations = append(relations, reqif.ExportRelation{
			Identifier: "rel-hier-" + row.ReqID,
			TypeName:   "SPEC-HIERARCHY",
			Source:     src,
			Target:     dst,
		})
	}
	linksPath := filepath.Join(cwd, ".rtmx", "reqif_links.csv")
	if f, err := os.Open(linksPath); err == nil {
		r := csv.NewReader(f)
		rows, readErr := r.ReadAll()
		_ = f.Close()
		if readErr == nil && len(rows) > 1 {
			for i, rec := range rows[1:] {
				if len(rec) < 3 {
					continue
				}
				src := idByReq[rec[0]]
				dst := idByReq[rec[1]]
				if src == "" || dst == "" {
					continue
				}
				relID := fmtRelID(rec, i)
				relations = append(relations, reqif.ExportRelation{
					Identifier: relID,
					TypeName:   rec[2],
					Source:     src,
					Target:     dst,
				})
			}
		}
	}

	if dirty {
		if err := db.Save(dbPath); err != nil {
			return err
		}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if err := reqif.WriteFile(path, objects, relations); err != nil {
		return err
	}
	cmd.Printf("Exported %d requirements to %s\n", len(objects), path)
	return nil
}

func fmtRelID(rec []string, i int) string {
	if len(rec) >= 4 && strings.TrimSpace(rec[3]) != "" {
		return rec[3]
	}
	return "rel-typed-" + strings.TrimSpace(rec[0]) + "-" + strings.TrimSpace(rec[1]) + "-" + string(rune('a'+i%26))
}

func writeTypedLinks(cwd string, links [][]string) error {
	dir := filepath.Join(cwd, ".rtmx")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	path := filepath.Join(dir, "reqif_links.csv")
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	w := csv.NewWriter(f)
	if err := w.Write([]string{"source_req_id", "target_req_id", "relation_type", "alm_relation_id"}); err != nil {
		return err
	}
	for _, row := range links {
		if err := w.Write(row); err != nil {
			return err
		}
	}
	w.Flush()
	return w.Error()
}
