package setupcompile

import (
	"strings"

	"github.com/goi-gui/goi/internal/syntax"
)

// StoresVisible lists the stores a setup block may read: every global store
// plus the local store of the file it was written in.
func StoresVisible(stores []syntax.DataStore, src string) []syntax.DataStore {
	out := make([]syntax.DataStore, 0, len(stores))
	for _, st := range stores {
		if st.Global || st.Src == src {
			out = append(out, st)
		}
	}
	return out
}

// IDsBySrc lists the element ids of each file, so an inline body can call a
// node method such as spin.pause().
func IDsBySrc(f *syntax.File) map[string][]string {
	out := map[string][]string{}
	if f == nil {
		return out
	}
	seen := map[string]bool{}
	var walkMembers func([]syntax.Member)
	var walk func(*syntax.Element)
	walkMembers = func(members []syntax.Member) {
		for _, m := range members {
			switch x := m.(type) {
			case *syntax.Element:
				walk(x)
			case *syntax.Block:
				for _, br := range x.Branches {
					walkMembers(br.Members)
				}
			}
		}
	}
	walk = func(e *syntax.Element) {
		if e == nil {
			return
		}
		for _, p := range e.Props() {
			if p.Name != "id" {
				continue
			}
			name := ""
			switch v := p.Value.(type) {
			case *syntax.String:
				name = v.Val
			case *syntax.Ident:
				name = v.Val
			}
			key := e.Src + "\x00" + name
			if name != "" && !seen[key] && isGoName(name) {
				seen[key] = true
				out[e.Src] = append(out[e.Src], name)
			}
		}
		walkMembers(e.Members)
	}
	walk(f.Root)
	return out
}

func WriteNodeProxies(b *strings.Builder, pkg string) { writeNodeProxies(b, pkg) }

func WriteProxyVars(b *strings.Builder, taken map[string]bool, indent string) {
	writeProxyVars(b, taken, indent)
}

func GeneratedLocal(name string) bool { return generatedLocal(name) }

func IsGoName(s string) bool { return isGoName(s) }
