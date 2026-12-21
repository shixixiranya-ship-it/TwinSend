package main

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
)

var errOffice = errors.New("无法预览该 Office 文件，请用 transfer 取回原件。支持未加密的常规 DOCX 正文和 XLSX 的 sheet1.xml")

// Extract only fixed XML parts in memory. Do not unpack files, follow external
// relationships, evaluate formulas or load embedded media.
func officeText(name string, data []byte) ([]byte, string, error) {
	z, e := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if e != nil || len(z.File) > 2048 {
		return nil, "", errOffice
	}
	var out bytes.Buffer
	var table []string
	const maxXML = 8 << 20
	scan := func(part string, optional bool) error {
		f, err := z.Open(part)
		if err != nil {
			if optional && errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return errOffice
		}
		defer f.Close()
		raw, err := io.ReadAll(io.LimitReader(f, maxXML+1))
		if err != nil || len(raw) > maxXML {
			return errOffice
		}
		d := xml.NewDecoder(bytes.NewReader(raw))
		var cell strings.Builder
		var ref, typ string
		reading, inCell := false, false
		depth := 0
		for {
			token, err := d.Token()
			if err == io.EOF {
				break
			}
			if err != nil || out.Len() > maxXML || depth > 128 {
				return errOffice
			}
			switch v := token.(type) {
			case xml.StartElement:
				depth++
				switch v.Name.Local {
				case "t", "v":
					reading = true
				case "tab":
					out.WriteByte('\t')
				case "br":
					out.WriteByte('\n')
				case "si", "c":
					cell.Reset()
					inCell = true
					ref = ""
					typ = ""
					for _, a := range v.Attr {
						if a.Name.Local == "r" {
							ref = a.Value
						}
						if a.Name.Local == "t" {
							typ = a.Value
						}
					}
				}
			case xml.CharData:
				if reading {
					if inCell {
						cell.Write(v)
					} else {
						out.Write(v)
					}
				}
			case xml.EndElement:
				depth--
				switch v.Name.Local {
				case "t", "v":
					reading = false
				case "tc":
					out.WriteByte('\t')
				case "row", "p":
					out.WriteByte('\n')
				case "si":
					if len(table) >= 100000 {
						return errOffice
					}
					table = append(table, cell.String())
					inCell = false
				case "c":
					val := cell.String()
					if typ == "s" {
						i, e := strconv.Atoi(val)
						if e != nil || i < 0 || i >= len(table) {
							return errOffice
						}
						val = table[i]
					}
					if out.Len()+len(ref)+len(val) > maxXML {
						return errOffice
					}
					out.WriteString(ref)
					out.WriteByte('=')
					out.WriteString(val)
					out.WriteByte('\t')
					inCell = false
				}
			}
		}
		return nil
	}
	source := "DOCX body (plain text, no layout)"
	if strings.EqualFold(filepath.Ext(name), ".docx") {
		e = scan("word/document.xml", false)
	} else {
		source = "XLSX sheet1.xml only (raw cached values, may include hidden cells, no formatting or recalculation)"
		if e = scan("xl/sharedStrings.xml", true); e == nil {
			e = scan("xl/worksheets/sheet1.xml", false)
		}
	}
	if e != nil || out.Len() == 0 || out.Len() > maxXML {
		return nil, "", errOffice
	}
	return out.Bytes(), source, nil
}
