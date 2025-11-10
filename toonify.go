package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"strconv"
	"strings"

	"github.com/pkoukk/tiktoken-go"
)

/*
 toonify.go – JSON → TOON with GPT-token stats

 - Indentation: 2 (default; supports 0/2/4 via --indent)
 - Primitive arrays (strings/numbers/bools/null):
     required: items[N]:
       - a
       - b
 - Uniform array of objects with primitive fields:
     items[N]{a,b}:
       v1a,v1b
       v2a,v2b
 - Mixed arrays:
     key[N]:
       - ...
 - Stats:
     JSON Tokens = GPT tokens of original JSON text
     TOON Tokens = GPT tokens of emitted TOON text
     Saved = max(0, 1 - toon/json) * 100 (rounded)

 Build:
   go mod init toonify
   go get github.com/pkoukk/tiktoken-go@latest
   go build toonify.go
*/

// ---------- CLI flags ----------
var (
	inPath     string
	outPath    string
	indent     int
	arrayStyle string // "list" (default) | "inline" for primitive arrays
)

// ---------- Ordered JSON tree ----------
type nodeKind int

const (
	kindNull nodeKind = iota
	kindBool
	kindNumber
	kindString
	kindObject
	kindArray
)

type node struct {
	kind    nodeKind
	str     string
	boolean bool

	keys  []string
	objs  map[string]*node
	items []*node
}

// ---------- Streaming parser (preserves key order) ----------
type parser struct {
	dec *json.Decoder
}

func (p *parser) nextToken() (json.Token, error) { return p.dec.Token() }

func (p *parser) parseValue() (*node, error) {
	tok, err := p.nextToken()
	if err != nil {
		return nil, err
	}
	switch v := tok.(type) {
	case json.Delim:
		switch v {
		case '{':
			return p.parseObject()
		case '[':
			return p.parseArray()
		default:
			return nil, fmt.Errorf("unexpected delimiter: %q", string(v))
		}
	case string:
		return &node{kind: kindString, str: v}, nil
	case json.Number:
		return &node{kind: kindNumber, str: v.String()}, nil
	case bool:
		return &node{kind: kindBool, boolean: v}, nil
	case nil:
		return &node{kind: kindNull}, nil
	default:
		return nil, fmt.Errorf("unsupported token type: %T", v)
	}
}

func (p *parser) parseObject() (*node, error) {
	n := &node{kind: kindObject, objs: make(map[string]*node)}
	for {
		tok, err := p.nextToken()
		if err != nil {
			return nil, err
		}
		if d, ok := tok.(json.Delim); ok && d == '}' {
			return n, nil
		}
		key, ok := tok.(string)
		if !ok {
			return nil, fmt.Errorf("expected string key, got %T", tok)
		}
		val, err := p.parseValue()
		if err != nil {
			return nil, err
		}
		n.keys = append(n.keys, key)
		n.objs[key] = val
	}
}

func (p *parser) parseArray() (*node, error) {
	n := &node{kind: kindArray}
	for {
		tok, err := p.nextToken()
		if err != nil {
			return nil, err
		}
		if d, ok := tok.(json.Delim); ok && d == ']' {
			return n, nil
		}
		val, err := p.valueFromFirst(tok)
		if err != nil {
			return nil, err
		}
		n.items = append(n.items, val)
	}
}

func (p *parser) valueFromFirst(first json.Token) (*node, error) {
	switch v := first.(type) {
	case json.Delim:
		switch v {
		case '{':
			return p.parseObject()
		case '[':
			return p.parseArray()
		default:
			return nil, fmt.Errorf("unexpected delim in array: %q", string(v))
		}
	case string:
		return &node{kind: kindString, str: v}, nil
	case json.Number:
		return &node{kind: kindNumber, str: v.String()}, nil
	case bool:
		return &node{kind: kindBool, boolean: v}, nil
	case nil:
		return &node{kind: kindNull}, nil
	default:
		return nil, fmt.Errorf("unsupported token in array: %T", v)
	}
}

// ---------- Helpers ----------
func isPrimitive(n *node) bool {
	return n.kind == kindString || n.kind == kindNumber || n.kind == kindBool || n.kind == kindNull
}
func objectAllPrimitive(n *node) bool {
	if n.kind != kindObject {
		return false
	}
	for _, k := range n.keys {
		if !isPrimitive(n.objs[k]) {
			return false
		}
	}
	return true
}
func uniformPrimitiveObjectArray(n *node) (bool, []string) {
	if n.kind != kindArray || len(n.items) == 0 {
		return false, nil
	}
	first := n.items[0]
	if first.kind != kindObject || !objectAllPrimitive(first) {
		return false, nil
	}
	fieldSet := make(map[string]struct{}, len(first.keys))
	fields := append([]string(nil), first.keys...)
	for _, f := range fields {
		fieldSet[f] = struct{}{}
	}
	for _, it := range n.items {
		if it.kind != kindObject || !objectAllPrimitive(it) {
			return false, nil
		}
		if len(it.keys) != len(fields) {
			return false, nil
		}
		seen := 0
		for _, f := range it.keys {
			if _, ok := fieldSet[f]; !ok {
				return false, nil
			}
			if !isPrimitive(it.objs[f]) {
				return false, nil
			}
			seen++
		}
		if seen != len(fields) {
			return false, nil
		}
	}
	return true, fields
}
func quoteIfNeeded(s string) string {
	if s == "" {
		return `""`
	}
	if strings.HasPrefix(s, " ") || strings.HasSuffix(s, " ") {
		return strconv.Quote(s)
	}
	if strings.ContainsAny(s, "\n\r\t") {
		return strconv.Quote(s)
	}
	return s
}
func scalarText(n *node) string {
	switch n.kind {
	case kindString:
		return quoteIfNeeded(n.str) // URLs stay unquoted
	case kindNumber:
		return n.str
	case kindBool:
		if n.boolean {
			return "true"
		}
		return "false"
	case kindNull:
		return "null"
	default:
		return ""
	}
}

// ---------- Emitter (writes to io.Writer) ----------
type emitter struct {
	w          *bufio.Writer
	indent     int
	toonLines  int // line count (for reference; token stats come from GPT tokenizer)
}

func (e *emitter) flush() error { return e.w.Flush() }
func (e *emitter) ind(depth int) error {
	if e.indent <= 0 || depth <= 0 { return nil }
	_, err := e.w.WriteString(strings.Repeat(" ", e.indent*depth))
	return err
}
func (e *emitter) emitKV(depth int, key, val string) error {
	if err := e.ind(depth); err != nil { return err }
	if _, err := e.w.WriteString(key + ": " + val + "\n"); err != nil { return err }
	e.toonLines++
	return nil
}
func (e *emitter) emitHeader(depth int, text string) error {
	if err := e.ind(depth); err != nil { return err }
	if _, err := e.w.WriteString(text + "\n"); err != nil { return err }
	e.toonLines++
	return nil
}
func (e *emitter) emitValue(n *node, depth int, key string) error {
	switch n.kind {
	case kindObject:
		if key != "" {
			if err := e.emitHeader(depth, key+":"); err != nil { return err }
		}
		for _, k := range n.keys {
			v := n.objs[k]
			if v.kind == kindObject || v.kind == kindArray {
				if err := e.emitValue(v, depth+1, k); err != nil { return err }
			} else {
				if err := e.emitKV(depth+1, k, scalarText(v)); err != nil { return err }
			}
		}

	case kindArray:
		// Primitive arrays → preferred list style: "key: items[N]:" then items at depth+2
		if key != "" {
			allPrim := true
			for _, it := range n.items {
				if !isPrimitive(it) { allPrim = false; break }
			}
			if allPrim {
				if strings.EqualFold(arrayStyle, "inline") {
					vals := make([]string, len(n.items))
					for i, it := range n.items { vals[i] = scalarText(it) }
					return e.emitKV(depth, key+"["+strconv.Itoa(len(n.items))+"]", strings.Join(vals, ","))
				}
				if err := e.emitHeader(depth, key+": items["+strconv.Itoa(len(n.items))+"]:" ); err != nil { return err }
				for _, it := range n.items {
					if err := e.ind(depth + 2); err != nil { return err } // depth+2 exactly as requested
					if _, err := e.w.WriteString("- " + scalarText(it) + "\n"); err != nil { return err }
					e.toonLines++
				}
				return nil
			}
		}
		// Uniform objects → tabular
		if ok, fields := uniformPrimitiveObjectArray(n); ok && key != "" {
			if err := e.emitHeader(depth, key+"["+strconv.Itoa(len(n.items))+"]{"+strings.Join(fields, ",")+"}:" ); err != nil { return err }
			for _, it := range n.items {
				row := make([]string, len(fields))
				for i, f := range fields { row[i] = scalarText(it.objs[f]) }
				if err := e.ind(depth + 1); err != nil { return err }
				if _, err := e.w.WriteString(strings.Join(row, ",") + "\n"); err != nil { return err }
				e.toonLines++
			}
			return nil
		}
		// Mixed / nested arrays → list with header
		header := key
		if header == "" { header = "[" + strconv.Itoa(len(n.items)) + "]" }
		if err := e.emitHeader(depth, header+"["+strconv.Itoa(len(n.items))+"]:" ); err != nil { return err }
		for _, it := range n.items {
			if isPrimitive(it) {
				if err := e.ind(depth + 1); err != nil { return err }
				if _, err := e.w.WriteString("- " + scalarText(it) + "\n"); err != nil { return err }
				e.toonLines++
			} else {
				if err := e.ind(depth + 1); err != nil { return err }
				if _, err := e.w.WriteString("-\n"); err != nil { return err }
				e.toonLines++
				if err := e.emitValue(it, depth+2, ""); err != nil { return err }
			}
		}

	case kindString, kindNumber, kindBool, kindNull:
		if key != "" {
			return e.emitKV(depth, key, scalarText(n))
		}
		if err := e.ind(depth); err != nil { return err }
		if _, err := e.w.WriteString(scalarText(n) + "\n"); err != nil { return err }
		e.toonLines++
	}
	return nil
}

// ---------- GPT token counting ----------
func tokenCount(text string) int {
	// Prefer o200k (GPT-4o family). Fallback to cl100k.
	enc, err := tiktoken.GetEncoding("o200k_base")
	if err != nil || enc == nil {
		enc, _ = tiktoken.GetEncoding("cl100k_base")
	}
	if enc == nil {
		// very last resort fallback (won't match expected numbers)
		return len(strings.Fields(text))
	}
	toks := enc.Encode(text, nil, nil)
	return len(toks)
}

// ---------- Main ----------
func main() {
	flag.StringVar(&inPath, "i", "", "input JSON file (default: stdin)")
	flag.StringVar(&outPath, "o", "", "output TOON file (default: stdout)")
	flag.IntVar(&indent, "indent", 2, "indent spaces: 0, 2 or 4")
	flag.StringVar(&arrayStyle, "array-style", "list", "primitive array style: list (default) | inline")
	flag.Parse()

	if indent != 0 && indent != 2 && indent != 4 {
		fail("indent must be 0, 2 or 4")
	}

	// Read input JSON text (as-is, so tokenizer matches what you feed it)
	var inputBytes []byte
	if inPath != "" {
		b, err := os.ReadFile(inPath)
		if err != nil { fail("cannot read input: " + err.Error()) }
		inputBytes = b
	} else {
		b, err := io.ReadAll(os.Stdin)
		if err != nil { fail("stdin read error: " + err.Error()) }
		inputBytes = b
	}
	inputText := string(inputBytes)

	// Parse
	dec := json.NewDecoder(strings.NewReader(inputText))
	dec.UseNumber()
	p := &parser{dec: dec}
	root, err := p.parseValue()
	if err != nil {
		fail("JSON parse error: " + err.Error())
	}

	// Emit TOON into a buffer first (so we can tokenize & then write)
	var sb bytes.Buffer
	bw := bufio.NewWriter(&sb)
	em := &emitter{w: bw, indent: indent}

	if root.kind == kindObject {
		for _, k := range root.keys {
			v := root.objs[k]
			if v.kind == kindObject || v.kind == kindArray {
				if err := em.emitValue(v, 0, k); err != nil { fail("write error: " + err.Error()) }
			} else {
				if err := em.emitKV(0, k, scalarText(v)); err != nil { fail("write error: " + err.Error()) }
			}
		}
	} else {
		if err := em.emitValue(root, 0, ""); err != nil { fail("write error: " + err.Error()) }
	}
	if err := em.flush(); err != nil { fail("flush error: " + err.Error()) }

	toonText := sb.String()

	// Token-based stats
	jsonTokens := tokenCount(inputText)
	toonTokens := tokenCount(toonText)
	saved := 0
	if jsonTokens > 0 && toonTokens < jsonTokens {
		saved = int(math.Round((1.0 - float64(toonTokens)/float64(jsonTokens)) * 100.0))
	}

	// Write output
	if outPath != "" {
		if err := os.WriteFile(outPath, []byte(toonText), 0644); err != nil {
			fail("cannot write output: " + err.Error())
		}
	} else {
		// stdout
		os.Stdout.Write([]byte(toonText))
	}

	// Human summary (as requested)
	fmt.Print("JSON Tokens: ")
	fmt.Println(jsonTokens)
	fmt.Print("TOON Tokens: ")
	fmt.Println(toonTokens)
	fmt.Print("Saved: ")
	fmt.Printf("%d%%\n", saved)
}

func fail(msg string) {
	fmt.Fprintln(os.Stderr, "Error:", msg)
	os.Exit(1)
}

