package portfolio

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"io"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

var object = regexp.MustCompile(`(?m)(\d+)\s+\d+\s+obj\b([\s\S]*?)\bendobj\b`)
var pageType = regexp.MustCompile(`/Type\s*/Page\b`)
var catalogType = regexp.MustCompile(`/Type\s*/Catalog\b`)
var pageRoot = regexp.MustCompile(`/Pages\s+(\d+)\s+\d+\s+R`)
var children = regexp.MustCompile(`/Kids\s*\[([^]]*)\]`)
var contents = regexp.MustCompile(`/Contents\s*(\[[^]]*\]|\d+\s+\d+\s+R)`)
var reference = regexp.MustCompile(`(\d+)\s+\d+\s+R`)
var textObject = regexp.MustCompile(`\bBT\b([\s\S]*?)\bET\b`)
var operand = regexp.MustCompile(`\((?:\\[\s\S]|[^\\()])*\)|<[0-9a-fA-F\s]+>|\bT[jJ]\b`)

// Only decode page content streams and text-show operands. No action,
// annotation, attachment or external object is interpreted.
func pdfPages(ctx context.Context, b []byte, lim Limits) ([]string, error) {
	bad := errors.New("MALFORMED_PDF")
	if len(b) > lim.Document {
		return nil, errors.New("SIZE_LIMIT")
	}
	if !bytes.HasPrefix(b, []byte("%PDF-")) || !bytes.Contains(b, []byte("%%EOF")) {
		return nil, bad
	}
	if bytes.Contains(b, []byte("/Encrypt")) {
		return nil, errors.New("ENCRYPTED_PDF")
	}
	objects := map[string][]byte{}
	var pages [][]byte
	var top string
	for _, match := range object.FindAllSubmatch(b, 10001) {
		if ctx.Err() != nil {
			return nil, errors.New("CANCELLED")
		}
		id := string(match[1])
		if objects[id] != nil {
			return nil, bad
		}
		objects[id] = match[2]
		dict, _, _ := bytes.Cut(match[2], []byte("stream"))
		if catalogType.Match(dict) {
			m := pageRoot.FindSubmatch(dict)
			if m == nil || top != "" {
				return nil, bad
			}
			top = string(m[1])
		}
		if pageType.Match(dict) {
			pages = append(pages, match[2])
		}
	}
	if len(objects) > 10000 || len(pages) > lim.Pages {
		return nil, errors.New("PAGE_LIMIT")
	}
	if len(pages) == 0 {
		return nil, bad
	}
	// Physical object order may differ from the viewer's page order.
	if top != "" {
		pages = nil
		seen := map[string]bool{}
		var collect func(string, int) bool
		collect = func(id string, depth int) bool {
			if depth > 32 || seen[id] || ctx.Err() != nil {
				return false
			}
			seen[id] = true
			obj := objects[id]
			if pageType.Match(obj) {
				pages = append(pages, obj)
				return len(pages) <= lim.Pages
			}
			group := children.FindSubmatch(obj)
			if group == nil {
				return false
			}
			for _, child := range reference.FindAllSubmatch(group[1], 10001) {
				if !collect(string(child[1]), depth+1) {
					return false
				}
			}
			return true
		}
		if !collect(top, 0) || len(pages) == 0 {
			return nil, bad
		}
	}
	budget := lim.Document
	var out []string
	hasText := false
	for _, page := range pages {
		var text strings.Builder
		if m := contents.FindSubmatch(page); m != nil {
			for _, ref := range reference.FindAllSubmatch(m[1], 256) {
				if ctx.Err() != nil {
					return nil, errors.New("CANCELLED")
				}
				data := objects[string(ref[1])]
				head, body, ok := bytes.Cut(data, []byte("stream"))
				if !ok {
					return nil, bad
				}
				body, _, ok = bytes.Cut(body, []byte("endstream"))
				if !ok {
					return nil, bad
				}
				body = bytes.TrimPrefix(bytes.TrimPrefix(body, []byte("\r")), []byte("\n"))
				if bytes.Contains(head, []byte("/FlateDecode")) {
					r, e := zlib.NewReader(bytes.NewReader(body))
					if e != nil {
						return nil, bad
					}
					body, e = io.ReadAll(io.LimitReader(r, int64(budget+1)))
					r.Close()
					if e != nil {
						return nil, bad
					}
				} else if bytes.Contains(head, []byte("/Filter")) {
					return nil, errors.New("UNSUPPORTED_PDF")
				}
				budget -= len(body)
				if budget < 0 {
					return nil, errors.New("SIZE_LIMIT")
				}
				blocks := textObject.FindAllSubmatch(body, 50001)
				if len(blocks) > 50000 {
					return nil, errors.New("SIZE_LIMIT")
				}
				for _, bt := range blocks {
					var pending strings.Builder
					ops := operand.FindAll(bt[1], 50001)
					if len(ops) > 50000 {
						return nil, errors.New("SIZE_LIMIT")
					}
					for _, op := range ops {
						if op[0] == 'T' {
							text.WriteString(pending.String())
							text.WriteByte(' ')
							pending.Reset()
							continue
						}
						v := op[1 : len(op)-1]
						if op[0] == '<' {
							var e error
							v, e = hex.DecodeString(strings.Join(strings.Fields(string(v)), ""))
							if e != nil {
								return nil, bad
							}
						} else {
							var buf bytes.Buffer
							for i := 0; i < len(v); i++ {
								if v[i] == '\\' && i+1 < len(v) {
									i++
									if i+2 < len(v) {
										if n, e := strconv.ParseUint(string(v[i:i+3]), 8, 8); e == nil {
											buf.WriteByte(byte(n))
											i += 2
											continue
										}
									}
								}
								buf.WriteByte(v[i])
							}
							v = buf.Bytes()
						}
						if bytes.HasPrefix(v, []byte{254, 255}) {
							var units []uint16
							for i := 2; i+1 < len(v); i += 2 {
								units = append(units, binary.BigEndian.Uint16(v[i:]))
							}
							pending.WriteString(string(utf16.Decode(units)))
						} else if utf8.Valid(v) {
							pending.Write(v)
						} else {
							return nil, errors.New("UNSUPPORTED_PDF")
						}
					}
				}
			}
		}
		out = append(out, text.String())
		hasText = hasText || strings.TrimSpace(text.String()) != ""
	}
	if !hasText {
		return nil, errors.New("IMAGE_ONLY_PDF")
	}
	return out, nil
}
