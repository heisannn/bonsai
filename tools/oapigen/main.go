// Command oapigen bundles a multi-file OpenAPI document into a single document
// and runs oapi-codegen on it to emit Echo v5 server code and models.
//
// oapi-codegen cannot consume the specs under docs/api directly: they split
// paths and components across files with relative $refs, and the bancho spec
// names both a schema and a response "ValidationError", which collide as Go
// type names.
package main

import (
	"flag"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/oapi-codegen/oapi-codegen/v2/pkg/codegen"
	"go.yaml.in/yaml/v4"
)

func main() {
	spec := flag.String("spec", "", "root OpenAPI YAML file")
	pkg := flag.String("package", "", "Go package name of the generated file")
	out := flag.String("out", "", "output Go file")
	flag.Parse()
	if *spec == "" || *pkg == "" || *out == "" {
		flag.Usage()
		os.Exit(2)
	}
	if err := run(*spec, *pkg, *out); err != nil {
		fmt.Fprintln(os.Stderr, "oapigen:", err)
		os.Exit(1)
	}
}

func run(spec, pkg, out string) error {
	code, err := Generate(spec, pkg)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return err
	}
	return os.WriteFile(out, []byte(code), 0o644)
}

// Generate bundles the spec at path and returns formatted Go source for pkg.
func Generate(path, pkg string) (string, error) {
	data, err := Bundle(path)
	if err != nil {
		return "", err
	}
	loader := openapi3.NewLoader()
	doc, err := loader.LoadFromData(data)
	if err != nil {
		return "", fmt.Errorf("load bundled spec %s: %w", path, err)
	}
	code, err := codegen.Generate(doc, codegen.Configuration{
		PackageName: pkg,
		Generate: codegen.GenerateOptions{
			Echo5Server: true,
			Models:      true,
		},
	})
	if err != nil {
		return "", fmt.Errorf("generate %s: %w", path, err)
	}
	return code, nil
}

type refKey struct {
	file    string // absolute path
	pointer string // JSON pointer without the leading '#'
}

type bundler struct {
	rootFile   string
	docs       map[string]*yaml.Node
	components map[refKey]string // external target -> "#/components/<section>/<name>"
	inlining   map[refKey]bool
}

// Bundle loads the OpenAPI document at path and returns it as one YAML
// document with no external $refs. A $ref to a file location that the root
// document registers under components becomes an internal
// "#/components/<section>/<name>" ref; any other external $ref is inlined.
// A response whose name is also a schema name gets x-go-name "<Name>Response".
func Bundle(path string) ([]byte, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	b := &bundler{
		rootFile:   abs,
		docs:       map[string]*yaml.Node{},
		components: map[refKey]string{},
		inlining:   map[refKey]bool{},
	}
	root, err := b.load(abs)
	if err != nil {
		return nil, err
	}

	// External refs registered under root components, keyed by where they point.
	registered := map[string]refKey{} // "#/components/<section>/<name>" -> target
	comps := mapGet(root, "components")
	for i := 0; comps != nil && i+1 < len(comps.Content); i += 2 {
		section, entries := comps.Content[i].Value, deref(comps.Content[i+1])
		for j := 0; entries != nil && entries.Kind == yaml.MappingNode && j+1 < len(entries.Content); j += 2 {
			name, entry := entries.Content[j].Value, deref(entries.Content[j+1])
			ref, ok := refOf(entry)
			if !ok || strings.HasPrefix(ref, "#") {
				continue
			}
			k, err := b.resolve(abs, ref)
			if err != nil {
				return nil, err
			}
			internal := "#/components/" + section + "/" + name
			if _, dup := b.components[k]; !dup {
				b.components[k] = internal
			}
			registered[internal] = k
		}
	}

	out, err := b.walk(root, abs)
	if err != nil {
		return nil, err
	}

	// Walking turned each registered entry into a ref to itself; inline the
	// definition there instead.
	for section, entries := range mappingPairs(mapGet(out, "components")) {
		for i := 0; i+1 < len(entries.Content); i += 2 {
			internal := "#/components/" + section + "/" + entries.Content[i].Value
			k, ok := registered[internal]
			if !ok {
				continue
			}
			def, err := b.inline(k)
			if err != nil {
				return nil, err
			}
			entries.Content[i+1] = def
		}
	}

	markResponseCollisions(out)
	return yaml.Marshal(out)
}

func markResponseCollisions(root *yaml.Node) {
	comps := mapGet(root, "components")
	schemas := mappingPairs(mapGet(comps, "schemas"))
	for name, resp := range mappingPairs(mapGet(comps, "responses")) {
		if _, clash := schemas[name]; !clash || resp.Kind != yaml.MappingNode {
			continue
		}
		if mapGet(resp, "x-go-name") != nil {
			continue
		}
		resp.Content = append(resp.Content, scalar("x-go-name"), scalar(name+"Response"))
	}
}

func (b *bundler) load(file string) (*yaml.Node, error) {
	if n, ok := b.docs[file]; ok {
		return n, nil
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("parse %s: %w", file, err)
	}
	if doc.Kind != yaml.DocumentNode || len(doc.Content) != 1 {
		return nil, fmt.Errorf("parse %s: expected a single YAML document", file)
	}
	b.docs[file] = doc.Content[0]
	return doc.Content[0], nil
}

func (b *bundler) resolve(fromFile, ref string) (refKey, error) {
	u, err := url.Parse(ref)
	if err != nil {
		return refKey{}, fmt.Errorf("%s: bad $ref %q: %w", fromFile, ref, err)
	}
	if u.Scheme != "" || u.Host != "" {
		return refKey{}, fmt.Errorf("%s: remote $ref %q is not supported", fromFile, ref)
	}
	file := fromFile
	if u.Path != "" {
		file = filepath.Join(filepath.Dir(fromFile), filepath.FromSlash(u.Path))
	}
	return refKey{file: file, pointer: u.Fragment}, nil
}

func (b *bundler) lookup(k refKey) (*yaml.Node, error) {
	n, err := b.load(k.file)
	if err != nil {
		return nil, err
	}
	if k.pointer == "" {
		return n, nil
	}
	if !strings.HasPrefix(k.pointer, "/") {
		return nil, fmt.Errorf("%s: unsupported JSON pointer %q", k.file, k.pointer)
	}
	for _, tok := range strings.Split(k.pointer[1:], "/") {
		tok = strings.NewReplacer("~1", "/", "~0", "~").Replace(tok)
		n = deref(n)
		switch n.Kind {
		case yaml.MappingNode:
			next := mapGet(n, tok)
			if next == nil {
				return nil, fmt.Errorf("%s#%s: %q not found", k.file, k.pointer, tok)
			}
			n = next
		case yaml.SequenceNode:
			i, err := strconv.Atoi(tok)
			if err != nil || i < 0 || i >= len(n.Content) {
				return nil, fmt.Errorf("%s#%s: bad index %q", k.file, k.pointer, tok)
			}
			n = n.Content[i]
		default:
			return nil, fmt.Errorf("%s#%s: cannot descend into scalar at %q", k.file, k.pointer, tok)
		}
	}
	return n, nil
}

func (b *bundler) inline(k refKey) (*yaml.Node, error) {
	if b.inlining[k] {
		return nil, fmt.Errorf("%s#%s: circular $ref that is not registered under root components", k.file, k.pointer)
	}
	target, err := b.lookup(k)
	if err != nil {
		return nil, err
	}
	b.inlining[k] = true
	defer delete(b.inlining, k)
	return b.walk(target, k.file)
}

// walk returns a deep copy of n (read from file) with every $ref rewritten.
func (b *bundler) walk(n *yaml.Node, file string) (*yaml.Node, error) {
	n = deref(n)
	if ref, ok := refOf(n); ok {
		if strings.HasPrefix(ref, "#") && file == b.rootFile {
			return copyNode(n), nil
		}
		k, err := b.resolve(file, ref)
		if err != nil {
			return nil, err
		}
		if internal, ok := b.components[k]; ok {
			return refNode(internal), nil
		}
		if k.file == b.rootFile && strings.HasPrefix(k.pointer, "/") {
			return refNode("#" + k.pointer), nil
		}
		return b.inline(k)
	}
	out := &yaml.Node{Kind: n.Kind, Style: n.Style, Tag: n.Tag, Value: n.Value}
	for _, c := range n.Content {
		cc, err := b.walk(c, file)
		if err != nil {
			return nil, err
		}
		out.Content = append(out.Content, cc)
	}
	return out, nil
}

func deref(n *yaml.Node) *yaml.Node {
	for n != nil && n.Kind == yaml.AliasNode {
		n = n.Alias
	}
	return n
}

func refOf(n *yaml.Node) (string, bool) {
	v := mapGet(n, "$ref")
	if v == nil || v.Kind != yaml.ScalarNode {
		return "", false
	}
	return v.Value, true
}

func mapGet(n *yaml.Node, key string) *yaml.Node {
	n = deref(n)
	if n == nil || n.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		if n.Content[i].Value == key {
			return deref(n.Content[i+1])
		}
	}
	return nil
}

func mappingPairs(n *yaml.Node) map[string]*yaml.Node {
	n = deref(n)
	if n == nil || n.Kind != yaml.MappingNode {
		return nil
	}
	m := make(map[string]*yaml.Node, len(n.Content)/2)
	for i := 0; i+1 < len(n.Content); i += 2 {
		m[n.Content[i].Value] = deref(n.Content[i+1])
	}
	return m
}

func copyNode(n *yaml.Node) *yaml.Node {
	out := &yaml.Node{Kind: n.Kind, Style: n.Style, Tag: n.Tag, Value: n.Value}
	for _, c := range n.Content {
		out.Content = append(out.Content, copyNode(deref(c)))
	}
	return out
}

func scalar(v string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: v}
}

func refNode(ref string) *yaml.Node {
	return &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", Content: []*yaml.Node{scalar("$ref"), scalar(ref)}}
}
