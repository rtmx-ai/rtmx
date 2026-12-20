package reqif

import (
	"archive/zip"
	"encoding/xml"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Object is a ReqIF SPEC-OBJECT.
type Object struct {
	Identifier string
	LongName   string
	Attrs      map[string]string
}

// Relation is a ReqIF SPEC-RELATION.
type Relation struct {
	Identifier string
	TypeName   string
	Source     string
	Target     string
}

// Document is a parsed ReqIF 1.2 file.
type Document struct {
	Objects     []Object
	Relations   []Relation
	attrNames   map[string]string
	relTypeName map[string]string
}

// ParseFile loads a .reqif or .reqifz path.
func ParseFile(path string) (*Document, error) {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".reqifz":
		return parseZip(path)
	default:
		f, err := os.Open(path)
		if err != nil {
			return nil, err
		}
		defer func() { _ = f.Close() }()
		return Parse(f)
	}
}

func parseZip(path string) (*Document, error) {
	zr, err := zip.OpenReader(path)
	if err != nil {
		return nil, fmt.Errorf("open reqifz: %w", err)
	}
	defer func() { _ = zr.Close() }()
	for _, f := range zr.File {
		name := strings.ToLower(f.Name)
		if strings.Contains(name, "..") {
			continue
		}
		if !strings.HasSuffix(name, ".reqif") {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return nil, err
		}
		doc, err := Parse(rc)
		_ = rc.Close()
		return doc, err
	}
	return nil, fmt.Errorf("reqifz contains no .reqif entry")
}

// Parse reads ReqIF XML from r.
func Parse(r io.Reader) (*Document, error) {
	dec := xml.NewDecoder(r)
	doc := &Document{
		attrNames:   map[string]string{},
		relTypeName: map[string]string{},
	}
	var stack []string
	var obj *Object
	var rel *Relation
	var attrDefID, attrDefName string
	var valueText, valueRef string
	var xhtml strings.Builder
	inXHTML := false

	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("parse reqif: %w", err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			name := t.Name.Local
			stack = append(stack, name)
			switch name {
			case "ATTRIBUTE-DEFINITION-STRING", "ATTRIBUTE-DEFINITION-XHTML",
				"ATTRIBUTE-DEFINITION-INTEGER", "ATTRIBUTE-DEFINITION-BOOLEAN",
				"ATTRIBUTE-DEFINITION-ENUMERATION", "ATTRIBUTE-DEFINITION-DATE":
				attrDefID = attr(t, "IDENTIFIER")
				attrDefName = attr(t, "LONG-NAME")
			case "SPEC-OBJECT":
				obj = &Object{
					Identifier: attr(t, "IDENTIFIER"),
					LongName:   attr(t, "LONG-NAME"),
					Attrs:      map[string]string{},
				}
			case "SPEC-RELATION-TYPE":
				id := attr(t, "IDENTIFIER")
				doc.relTypeName[id] = attr(t, "LONG-NAME")
			case "SPEC-RELATION":
				rel = &Relation{Identifier: attr(t, "IDENTIFIER")}
			case "ATTRIBUTE-VALUE-STRING", "ATTRIBUTE-VALUE-INTEGER",
				"ATTRIBUTE-VALUE-BOOLEAN", "ATTRIBUTE-VALUE-DATE",
				"ATTRIBUTE-VALUE-ENUMERATION":
				valueText = attr(t, "THE-VALUE")
				valueRef = ""
			case "ATTRIBUTE-VALUE-XHTML":
				valueText = ""
				valueRef = ""
				xhtml.Reset()
				inXHTML = true
			case "SPEC-OBJECT-REF":
				if rel != nil {
					ref := ""
					// filled on CharData
					_ = ref
				}
			}
		case xml.CharData:
			text := strings.TrimSpace(string(t))
			if inXHTML {
				xhtml.WriteString(string(t))
			}
			if text == "" || len(stack) == 0 {
				continue
			}
			cur := stack[len(stack)-1]
			parent := ""
			if len(stack) >= 2 {
				parent = stack[len(stack)-2]
			}
			switch cur {
			case "ATTRIBUTE-DEFINITION-STRING-REF", "ATTRIBUTE-DEFINITION-XHTML-REF",
				"ATTRIBUTE-DEFINITION-INTEGER-REF", "ATTRIBUTE-DEFINITION-BOOLEAN-REF",
				"ATTRIBUTE-DEFINITION-ENUMERATION-REF", "ATTRIBUTE-DEFINITION-DATE-REF":
				valueRef = text
			case "SPEC-OBJECT-REF":
				if rel != nil && parent == "SOURCE" {
					rel.Source = text
				}
				if rel != nil && parent == "TARGET" {
					rel.Target = text
				}
			case "SPEC-RELATION-TYPE-REF":
				if rel != nil {
					rel.TypeName = doc.relTypeName[text]
					if rel.TypeName == "" {
						rel.TypeName = text
					}
				}
			}
		case xml.EndElement:
			name := t.Name.Local
			switch name {
			case "ATTRIBUTE-DEFINITION-STRING", "ATTRIBUTE-DEFINITION-XHTML",
				"ATTRIBUTE-DEFINITION-INTEGER", "ATTRIBUTE-DEFINITION-BOOLEAN",
				"ATTRIBUTE-DEFINITION-ENUMERATION", "ATTRIBUTE-DEFINITION-DATE":
				if attrDefID != "" {
					doc.attrNames[attrDefID] = attrDefName
				}
				attrDefID, attrDefName = "", ""
			case "ATTRIBUTE-VALUE-STRING", "ATTRIBUTE-VALUE-INTEGER",
				"ATTRIBUTE-VALUE-BOOLEAN", "ATTRIBUTE-VALUE-DATE",
				"ATTRIBUTE-VALUE-ENUMERATION":
				if obj != nil {
					key := doc.attrNames[valueRef]
					if key == "" {
						key = valueRef
					}
					if key != "" {
						obj.Attrs[key] = valueText
					}
				}
				valueText, valueRef = "", ""
			case "ATTRIBUTE-VALUE-XHTML":
				inXHTML = false
				if obj != nil {
					key := doc.attrNames[valueRef]
					if key == "" {
						key = valueRef
					}
					text := strings.TrimSpace(stripTags(xhtml.String()))
					if key != "" && text != "" {
						obj.Attrs[key] = text
					}
				}
				valueText, valueRef = "", ""
			case "SPEC-OBJECT":
				if obj != nil && obj.Identifier != "" {
					doc.Objects = append(doc.Objects, *obj)
				}
				obj = nil
			case "SPEC-RELATION":
				if rel != nil && rel.Identifier != "" {
					doc.Relations = append(doc.Relations, *rel)
				}
				rel = nil
			}
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
		}
	}
	if len(doc.Objects) == 0 {
		return nil, fmt.Errorf("reqif contains no SPEC-OBJECT entries")
	}
	return doc, nil
}

func attr(t xml.StartElement, name string) string {
	for _, a := range t.Attr {
		if a.Name.Local == name {
			return a.Value
		}
	}
	return ""
}

func stripTags(s string) string {
	var b strings.Builder
	in := false
	for _, r := range s {
		switch r {
		case '<':
			in = true
		case '>':
			in = false
		default:
			if !in {
				b.WriteRune(r)
			}
		}
	}
	return b.String()
}

// Attr looks up an attribute by LONG-NAME, ignoring case, spaces, and punctuation.
func (o Object) Attr(name string) string {
	want := normalizeName(name)
	for k, v := range o.Attrs {
		if normalizeName(k) == want {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func normalizeName(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// IsHierarchy reports whether a relation type is SPEC-HIERARCHY.
func IsHierarchy(typeName string) bool {
	n := normalizeName(typeName)
	return n == "spechierarchy" || strings.Contains(n, "hierarchy")
}
