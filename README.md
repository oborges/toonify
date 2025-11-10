# TOONIFY — JSON to TOON Converter

TOONIFY is a small command-line program that converts **JSON** into **TOON (Token‑Oriented Object Notation)**.  
It is intended to be simple, portable, and script‑friendly.

This is free software. See the file `LICENSE` for copying conditions. There is **NO WARRANTY**, to the extent permitted by law.

---

## 1. Overview

- **Input:** JSON from a file or standard input.  
- **Output:** TOON text to a file or standard output.  
- **Parser:** streaming JSON decoder that preserves object key order.  
- **Emitter:** writes TOON with configurable indentation and array formatting.  
- **Stats:** prints basic counts (see §7).

The program is written in Go. It builds and runs on GNU/Linux, macOS, and Windows.

---

## 2. Building

You need a recent Go toolchain.

```sh
# Build
go build toonify.go
```

This will produce a `toonify` (or `toonify.exe`) binary in the current directory.

> If you keep a `go.mod` file, initialize it as usual (`go mod init …`) before building.

---

## 3. Installation

Place the resulting binary in a directory on your `PATH`, for example:

```sh
install -m 0755 toonify /usr/local/bin/
```

(Administrative privileges may be required.)

---

## 4. Invocation

```
toonify [OPTIONS]

  -i FILE           Read JSON from FILE (default: stdin)
  -o FILE           Write TOON to FILE (default: stdout)
  -indent N         Indentation in spaces: 0, 2, or 4 (default: 2)
  -array-style S    Primitive array layout: 'list' (default) or 'inline'
```

### Exit Status
- `0` — success  
- non‑zero — an error occurred (invalid JSON, I/O failures, etc.)

---

## 5. Input and Output Formats

### 5.1 Objects
JSON objects become TOON key blocks. Scalars are rendered inline:

```
title: Example
type: object
properties:
  name:
    type: string
```

### 5.2 Primitive Arrays (default “list” style)
A primitive array is rendered with a header that records the item count, followed by items as a list:

```
required: items[3]:
    - a
    - b
    - c
```

### 5.3 Primitive Arrays (optional “inline” style)
With `-array-style inline`, the same array is rendered as:

```
required[3]: a,b,c
```

### 5.4 Arrays of Uniform Primitive Objects
If an array contains objects that all have the **same set of primitive fields**, it is rendered in a compact tabular form:

```
items[2]{first,last}:
  Alice,Smith
  Bob,Jones
```

### 5.5 Mixed or Nested Arrays
Arrays containing non‑uniform or nested structures are rendered as lists with nested blocks.

---

## 6. Examples

Convert from a file to stdout:

```sh
./toonify -i schema.json
```

Convert using a pipe:

```sh
cat schema.json | ./toonify > schema.toon
```

Write to a file with 4‑space indentation:

```sh
./toonify -i schema.json -o schema.toon -indent 4
```

Inline rendering of primitive arrays:

```sh
./toonify -i data.json -o data.toon -array-style inline
```

---

## 7. Statistics

After conversion, the program prints a short summary:

```
JSON Tokens: 77
TOON Tokens: 34
Saved: 27%
```

- **JSON Tokens** — count of tokens read by the streaming JSON decoder.  
- **TOON Tokens** — count of emitted TOON lines (each key/value or list item increments the count).  
- **Saved** — percentage reduction in **bytes** when `-o` is used and the output file is smaller than the input file. If output is not sent to a file, “Saved” may be reported as `0%`.

> These figures are **implementation‑oriented** and are not intended to match third‑party “LLM tokenizer” tools. Online tools that report “tokens” typically use a language‑model‑specific byte‑pair encoding and optional whitespace normalization, so their numbers will differ.

---

## 8. Environment

TOONIFY reads from standard input and writes to standard output by default.  
It reports errors to standard error and returns a non‑zero exit status upon failure.

---

## 9. Reporting Bugs

Please include:
- the exact command line,
- the input JSON (or a minimal reproducer),
- the observed output and exit status,
- your platform and Go version.

---

## 10. Contributing

Contribution is always welcome.

Guidelines:
- keep the code portable and dependency‑light,
- preserve stable output formatting,
- run `go fmt` before submitting,
- accompany changes with sample inputs or tests demonstrating behavior.

---

## 11. See Also

- **TOON format:** https://github.com/toon-format/toon  
- Utilities: `jq(1)` can help prepare or minify JSON before conversion.

---

## 12. Copying

This is free software. See `LICENSE` for copying conditions.  
There is **NO WARRANTY**, to the extent permitted by law.

---

## 13. Maintainer

Project author/maintainer: *Olavo Borges*.
