package filetree

import (
	"os"
	"path/filepath"
	"sort"

	"github.com/paradise-runner/toast/internal/messages"
)

type TreeNode struct {
	Name      string
	Path      string
	IsDir     bool
	Children  []*TreeNode // nil = not loaded; [] = loaded, empty
	Expanded  bool
	GitStatus messages.GitStatus
}

func (n *TreeNode) Loaded() bool { return n.Children != nil }

// LoadChildren reads the directory listing into Children. Entries that were
// already present keep their node (and so their expansion and loaded subtree);
// a name that changed between file and directory gets a fresh node.
func (n *TreeNode) LoadChildren(ignoredPatterns []string) error {
	entries, err := os.ReadDir(n.Path)
	if err != nil {
		return err
	}
	existing := make(map[string]*TreeNode, len(n.Children))
	for _, c := range n.Children {
		existing[c.Name] = c
	}
	var children []*TreeNode
	for _, e := range entries {
		if isIgnored(e.Name(), ignoredPatterns) {
			continue
		}
		if c, ok := existing[e.Name()]; ok && c.IsDir == e.IsDir() {
			children = append(children, c)
			continue
		}
		children = append(children, &TreeNode{
			Name:  e.Name(),
			Path:  filepath.Join(n.Path, e.Name()),
			IsDir: e.IsDir(),
		})
	}
	sort.SliceStable(children, func(i, j int) bool {
		if children[i].IsDir != children[j].IsDir {
			return children[i].IsDir
		}
		return children[i].Name < children[j].Name
	})
	n.Children = children
	return nil
}

func isIgnored(name string, patterns []string) bool {
	for _, p := range patterns {
		if matched, _ := filepath.Match(p, name); matched {
			return true
		}
	}
	return false
}
