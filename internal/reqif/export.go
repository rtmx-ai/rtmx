package reqif

import (
	"archive/zip"
	"encoding/xml"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// ExportObject is one RTM row emitted as a SPEC-OBJECT.
type ExportObject struct {
	Identifier string
	ForeignID  string
	LongName   string
	Text       string
}

// ExportRelation is one SPEC-RELATION.
type ExportRelation struct {
	Identifier string
	TypeName   string
	Source     string
	Target     string
}

// WriteFile writes a .reqif or .reqifz document.
func WriteFile(path string, objects []ExportObject, relations []ExportRelation) error {
	if strings.EqualFold(filepath.Ext(path), ".reqifz") {
		return writeZip(path, objects, relations)
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	return Write(f, objects, relations)
}

func writeZip(path string, objects []ExportObject, relations []ExportRelation) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	zw := zip.NewWriter(f)
	w, err := zw.Create("export.reqif")
	if err != nil {
		_ = zw.Close()
		return err
	}
	if err := Write(w, objects, relations); err != nil {
		_ = zw.Close()
		return err
	}
	return zw.Close()
}

// Write emits ReqIF 1.2 XML.
func Write(w interface{ Write([]byte) (int, error) }, objects []ExportObject, relations []ExportRelation) error {
	var b strings.Builder
	now := time.Now().UTC().Format(time.RFC3339)
	b.WriteString(xml.Header)
	b.WriteString(`<REQ-IF xmlns="http://www.omg.org/spec/ReqIF/20110401/reqif.xsd">` + "\n")
	b.WriteString("  <THE-HEADER>\n")
	b.WriteString(`    <REQ-IF-HEADER IDENTIFIER="rtmx-export">` + "\n")
	fmt.Fprintf(&b, "      <CREATION-TIME>%s</CREATION-TIME>\n", xmlEscape(now))
	b.WriteString("      <REQ-IF-TOOL-ID>rtmx</REQ-IF-TOOL-ID>\n")
	b.WriteString("      <REQ-IF-VERSION>1.0</REQ-IF-VERSION>\n")
	b.WriteString("      <SOURCE-TOOL-ID>rtmx</SOURCE-TOOL-ID>\n")
	b.WriteString("      <TITLE>rtmx ReqIF export</TITLE>\n")
	b.WriteString("    </REQ-IF-HEADER>\n")
	b.WriteString("  </THE-HEADER>\n")
	b.WriteString("  <CORE-CONTENT>\n    <REQ-IF-CONTENT>\n")
	b.WriteString("      <DATATYPES>\n")
	b.WriteString(`        <DATATYPE-DEFINITION-STRING IDENTIFIER="dt-string" LONG-NAME="String" MAX-LENGTH="32000"/>` + "\n")
	b.WriteString("      </DATATYPES>\n")
	b.WriteString("      <SPEC-TYPES>\n")
	b.WriteString(`        <SPEC-OBJECT-TYPE IDENTIFIER="sot-req" LONG-NAME="Requirement">` + "\n")
	b.WriteString("          <SPEC-ATTRIBUTES>\n")
	b.WriteString(`            <ATTRIBUTE-DEFINITION-STRING IDENTIFIER="ad-foreign" LONG-NAME="FOREIGN-ID"><TYPE><DATATYPE-DEFINITION-STRING-REF>dt-string</DATATYPE-DEFINITION-STRING-REF></TYPE></ATTRIBUTE-DEFINITION-STRING>` + "\n")
	b.WriteString(`            <ATTRIBUTE-DEFINITION-STRING IDENTIFIER="ad-text" LONG-NAME="ReqIF.Text"><TYPE><DATATYPE-DEFINITION-STRING-REF>dt-string</DATATYPE-DEFINITION-STRING-REF></TYPE></ATTRIBUTE-DEFINITION-STRING>` + "\n")
	b.WriteString("          </SPEC-ATTRIBUTES>\n")
	b.WriteString("        </SPEC-OBJECT-TYPE>\n")
	seenTypes := map[string]string{}
	for _, rel := range relations {
		typeID := relationTypeID(rel.TypeName)
		seenTypes[typeID] = rel.TypeName
	}
	if _, ok := seenTypes["srt-hier"]; !ok {
		seenTypes["srt-hier"] = "SPEC-HIERARCHY"
	}
	typeIDs := make([]string, 0, len(seenTypes))
	for id := range seenTypes {
		typeIDs = append(typeIDs, id)
	}
	sort.Strings(typeIDs)
	for _, id := range typeIDs {
		fmt.Fprintf(&b, `        <SPEC-RELATION-TYPE IDENTIFIER="%s" LONG-NAME="%s"/>`+"\n", xmlEscape(id), xmlEscape(seenTypes[id]))
	}
	b.WriteString("      </SPEC-TYPES>\n")
	b.WriteString("      <SPEC-OBJECTS>\n")
	for _, obj := range objects {
		fmt.Fprintf(&b, `        <SPEC-OBJECT IDENTIFIER="%s" LONG-NAME="%s">`+"\n", xmlEscape(obj.Identifier), xmlEscape(obj.LongName))
		b.WriteString("          <VALUES>\n")
		fmt.Fprintf(&b, `            <ATTRIBUTE-VALUE-STRING THE-VALUE="%s"><DEFINITION><ATTRIBUTE-DEFINITION-STRING-REF>ad-foreign</ATTRIBUTE-DEFINITION-STRING-REF></DEFINITION></ATTRIBUTE-VALUE-STRING>`+"\n", xmlEscape(obj.ForeignID))
		fmt.Fprintf(&b, `            <ATTRIBUTE-VALUE-STRING THE-VALUE="%s"><DEFINITION><ATTRIBUTE-DEFINITION-STRING-REF>ad-text</ATTRIBUTE-DEFINITION-STRING-REF></DEFINITION></ATTRIBUTE-VALUE-STRING>`+"\n", xmlEscape(obj.Text))
		b.WriteString("          </VALUES>\n")
		b.WriteString("          <TYPE><SPEC-OBJECT-TYPE-REF>sot-req</SPEC-OBJECT-TYPE-REF></TYPE>\n")
		b.WriteString("        </SPEC-OBJECT>\n")
	}
	b.WriteString("      </SPEC-OBJECTS>\n")
	if len(relations) > 0 {
		b.WriteString("      <SPEC-RELATIONS>\n")
		for _, rel := range relations {
			fmt.Fprintf(&b, `        <SPEC-RELATION IDENTIFIER="%s">`+"\n", xmlEscape(rel.Identifier))
			fmt.Fprintf(&b, "          <SOURCE><SPEC-OBJECT-REF>%s</SPEC-OBJECT-REF></SOURCE>\n", xmlEscape(rel.Source))
			fmt.Fprintf(&b, "          <TARGET><SPEC-OBJECT-REF>%s</SPEC-OBJECT-REF></TARGET>\n", xmlEscape(rel.Target))
			fmt.Fprintf(&b, "          <TYPE><SPEC-RELATION-TYPE-REF>%s</SPEC-RELATION-TYPE-REF></TYPE>\n", xmlEscape(relationTypeID(rel.TypeName)))
			b.WriteString("        </SPEC-RELATION>\n")
		}
		b.WriteString("      </SPEC-RELATIONS>\n")
	}
	b.WriteString("    </REQ-IF-CONTENT>\n  </CORE-CONTENT>\n</REQ-IF>\n")
	_, err := w.Write([]byte(b.String()))
	return err
}

func relationTypeID(name string) string {
	if IsHierarchy(name) {
		return "srt-hier"
	}
	clean := strings.ToLower(strings.TrimSpace(name))
	if clean == "" {
		clean = "relation"
	}
	var b strings.Builder
	b.WriteString("srt-")
	for _, r := range clean {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		} else {
			b.WriteByte('-')
		}
	}
	return b.String()
}

func xmlEscape(s string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}
