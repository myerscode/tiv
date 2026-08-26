// Package graph owns the canonical Terraform dependency graph format,
// parsed from the DOT output of `terraform graph`. It consumes DOT input
// from files or streams and normalizes it into Graph.
package graph

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
)

// DefaultFileName is the graph file looked for in the current working
// directory when no explicit source is provided.
const DefaultFileName = "graph.dot"

// Graph is the canonical dependency graph of Terraform resources.
type Graph struct {
	Nodes []Node `json:"nodes"`
	Edges []Edge `json:"edges"`
}

// Node is a resource in the dependency graph.
type Node struct {
	// ID is the full resource address, e.g. "module.web.aws_instance.app".
	ID string `json:"id"`
	// Type is the resource type, e.g. "aws_instance".
	Type string `json:"type"`
	// Name is the resource name, e.g. "app".
	Name string `json:"name"`
	// Mode is "managed" for resources or "data" for data sources.
	Mode string `json:"mode"`
}

// Edge is a dependency between two resources, from dependent to dependency.
type Edge struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// Read consumes DOT graph output from r and parses it.
func Read(r io.Reader) (*Graph, error) {
	content, err := io.ReadAll(r)
	if err != nil {
		return nil, fmt.Errorf("reading graph input: %w", err)
	}
	return Parse(content)
}

// ReadFile consumes DOT graph output from a file and parses it.
func ReadFile(path string) (*Graph, error) {
	content, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading graph file: %w", err)
	}
	return Parse(content)
}

// trailingAnnotation matches helper suffixes terraform graph appends to
// node IDs, e.g. "aws_instance.app (expand)" or "... (EachMode fixup)".
var trailingAnnotation = regexp.MustCompile(`\s+\([^)]*\)$`)

// Parse converts DOT output from `terraform graph` into the canonical Graph.
// Only resources and data sources are kept. Helper nodes (providers,
// variables, outputs, locals, module boundaries) are dropped.
func Parse(content []byte) (*Graph, error) {
	content = bytes.TrimSpace(content)
	if len(content) == 0 {
		return nil, fmt.Errorf("graph input is empty")
	}
	if !bytes.Contains(content, []byte("digraph")) {
		return nil, fmt.Errorf(
			"input is not DOT graph output; generate it with:\n" +
				"  terraform graph > graph.dot\n" +
				"or pipe it directly:\n" +
				"  terraform graph | tiv graph")
	}

	graph := &Graph{Nodes: []Node{}, Edges: []Edge{}}
	seenNodes := map[string]bool{}
	seenEdges := map[Edge]bool{}

	addNode := func(address string) {
		if seenNodes[address] {
			return
		}
		node, ok := resourceNode(address)
		if !ok {
			return
		}
		seenNodes[address] = true
		graph.Nodes = append(graph.Nodes, node)
	}

	for rawLine := range strings.SplitSeq(string(content), "\n") {
		line := strings.TrimSpace(rawLine)

		// Node and edge statements start with a quoted ID. Anything else
		// (digraph header, subgraph, attribute lines) is preamble.
		if !strings.HasPrefix(line, `"`) {
			continue
		}

		if from, to, isEdge := splitEdge(line); isEdge {
			fromID, okFrom := cleanAddress(from)
			toID, okTo := cleanAddress(to)
			if !okFrom || !okTo {
				continue
			}

			// Nodes may only appear in edge statements in some
			// terraform versions, so register them here too.
			addNode(fromID)
			addNode(toID)

			if !seenNodes[fromID] || !seenNodes[toID] {
				continue // one side is a helper node
			}

			edge := Edge{From: fromID, To: toID}
			if !seenEdges[edge] {
				seenEdges[edge] = true
				graph.Edges = append(graph.Edges, edge)
			}
			continue
		}

		if id, ok := firstQuoted(line); ok {
			if address, ok := cleanAddress(id); ok {
				addNode(address)
			}
		}
	}

	return graph, nil
}

// splitEdge splits a DOT edge statement on "->" and returns the raw quoted
// IDs of both endpoints.
func splitEdge(line string) (from, to string, ok bool) {
	before, after, found := strings.Cut(line, "->")
	if !found {
		return "", "", false
	}

	from, okFrom := firstQuoted(before)
	to, okTo := firstQuoted(after)
	if !okFrom || !okTo {
		return "", "", false
	}
	return from, to, true
}

// firstQuoted returns the content of the first double-quoted string in s.
// Using only the first quoted string avoids swallowing DOT attributes such
// as [label = "...", shape = "box"].
func firstQuoted(s string) (string, bool) {
	start := strings.Index(s, `"`)
	if start == -1 {
		return "", false
	}
	end := strings.Index(s[start+1:], `"`)
	if end == -1 {
		return "", false
	}
	return s[start+1 : start+1+end], true
}

// cleanAddress strips terraform graph decorations from a node ID: the
// "[root] " prefix and trailing annotations like "(expand)" or "(close)".
func cleanAddress(id string) (string, bool) {
	id = strings.TrimPrefix(id, "[root] ")
	id = trailingAnnotation.ReplaceAllString(id, "")
	id = strings.TrimSpace(id)
	if id == "" {
		return "", false
	}
	return id, true
}

// resourceNode builds a Node from a resource address, reporting whether the
// address refers to a resource or data source rather than a helper node.
func resourceNode(address string) (Node, bool) {
	parts := strings.Split(address, ".")

	// Skip module prefix pairs: module.<name>[.module.<name>...]
	i := 0
	for i+1 < len(parts) && parts[i] == "module" {
		i += 2
	}
	rest := parts[i:]

	mode := "managed"
	if len(rest) > 0 && rest[0] == "data" {
		mode = "data"
		rest = rest[1:]
	}

	// A resource address needs at least type and name, and the type must
	// not be a non-resource keyword.
	if len(rest) < 2 {
		return Node{}, false
	}
	switch rest[0] {
	case "var", "output", "local", "provider", "meta", "root", "module":
		return Node{}, false
	}
	if strings.Contains(rest[0], "provider[") || strings.HasPrefix(address, "provider") {
		return Node{}, false
	}

	return Node{
		ID:   address,
		Type: rest[0],
		Name: strings.Join(rest[1:], "."),
		Mode: mode,
	}, true
}
