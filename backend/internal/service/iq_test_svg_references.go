package service

import (
	"encoding/xml"
	"strings"
)

const (
	iqSVGUseLimit           = 200
	iqSVGExpandedNodeLimit  = 20000
	iqSVGExpandedSizeLimit  = 2 << 20
	iqSVGExpandedDepthLimit = 100
)

type iqSVGReferences struct {
	ids  map[string]*iqSVGReferenceNode
	uses int
}

type iqSVGReferenceNode struct {
	children []*iqSVGReferenceNode
	target   string
	size     int
	drawable bool
}

func (r *iqSVGReferences) add(parent *iqSVGReferenceNode, element string, attrs []xml.Attr) *iqSVGReferenceNode {
	node := &iqSVGReferenceNode{size: 2 * len(element)}
	if parent != nil {
		parent.children = append(parent.children, node)
	}
	node.drawable = strings.Contains(" svg g symbol path rect circle ellipse line polyline polygon text tspan use ", " "+element+" ")
	var id, href string
	for _, attr := range attrs {
		node.size += len(attr.Name.Local) + len(attr.Value)
		switch attr.Name.Local {
		case "id":
			id = attr.Value
		case "href":
			href = attr.Value
		}
	}
	if id != "" {
		if _, duplicate := r.ids[id]; duplicate {
			// The browser may resolve duplicate IDs in a different order in an instance tree.
			r.ids[id] = nil
		} else {
			r.ids[id] = node
		}
	}
	if element == "use" {
		r.uses++
		node.target = strings.TrimPrefix(href, "#")
	}
	return node
}

// Count expanded instances as well as <use> elements in the source. Each walk
// is bounded, including through groups that themselves reference other groups.
func (r *iqSVGReferences) withinBudget(root *iqSVGReferenceNode) bool {
	if r.uses == 0 {
		return true
	}
	nodes, size := iqSVGExpandedNodeLimit, iqSVGExpandedSizeLimit
	active := make(map[*iqSVGReferenceNode]bool)
	var walk func(*iqSVGReferenceNode, int) bool
	walk = func(node *iqSVGReferenceNode, depth int) bool {
		nodes--
		size -= node.size
		if nodes < 0 || size < 0 || depth > iqSVGExpandedDepthLimit || active[node] {
			return false
		}
		active[node] = true
		if target, exists := r.ids[node.target]; exists && (target == nil || !target.drawable || !walk(target, depth+1)) {
			return false
		}
		for _, child := range node.children {
			if !walk(child, depth+1) {
				return false
			}
		}
		delete(active, node)
		return true
	}
	return walk(root, 0)
}
