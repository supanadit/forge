// Package topo performs deterministic topological level-sorting over a DAG.
package topo

import (
	"errors"
	"fmt"
	"sort"
)

var (
	// ErrDuplicateNode is returned when two nodes share the same name.
	ErrDuplicateNode = errors.New("duplicate node")
	// ErrUnknownDep is returned when a node depends on a missing node.
	ErrUnknownDep = errors.New("unknown dependency")
	// ErrCycle is returned when dependencies form a cycle.
	ErrCycle = errors.New("cycle detected")
)

// Node describes a named vertex and its prerequisite node names.
type Node struct {
	Name string
	Deps []string
}

// Plan holds the parallel execution levels and flattened topological order.
type Plan struct {
	Levels [][]string
	Order  []string
}

// Sort topologically sorts nodes using Kahn's algorithm, grouping independent
// nodes into deterministic sorted levels.
func Sort(nodes []Node) (Plan, error) {
	byName := make(map[string]Node, len(nodes))
	for _, n := range nodes {
		if _, dup := byName[n.Name]; dup {
			return Plan{}, fmt.Errorf("%w: %q", ErrDuplicateNode, n.Name)
		}
		byName[n.Name] = n
	}

	for _, n := range nodes {
		for _, dep := range n.Deps {
			if _, ok := byName[dep]; !ok {
				return Plan{}, fmt.Errorf("%w: step %q depends on unknown step %q", ErrUnknownDep, n.Name, dep)
			}
		}
	}

	indeg := make(map[string]int, len(nodes))
	dependents := make(map[string][]string, len(nodes))
	for _, n := range nodes {
		indeg[n.Name] = len(n.Deps)
		for _, dep := range n.Deps {
			dependents[dep] = append(dependents[dep], n.Name)
		}
	}

	var frontier []string
	for _, n := range nodes {
		if indeg[n.Name] == 0 {
			frontier = append(frontier, n.Name)
		}
	}
	sort.Strings(frontier)

	var plan Plan
	processed := 0
	for len(frontier) > 0 {
		plan.Levels = append(plan.Levels, frontier)
		var next []string
		for _, name := range frontier {
			plan.Order = append(plan.Order, name)
			processed++
			for _, dep := range dependents[name] {
				indeg[dep]--
				if indeg[dep] == 0 {
					next = append(next, dep)
				}
			}
		}
		sort.Strings(next)
		frontier = next
	}

	if processed != len(nodes) {
		return Plan{}, fmt.Errorf("%w: %d steps not schedulable", ErrCycle, len(nodes)-processed)
	}
	return plan, nil
}
