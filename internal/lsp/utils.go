package lsp

import (
	"github.com/goi-gui/goi/internal/componentdef"
)

func isWordByte(c byte) bool {
	return c == '_' || c == '$' || c == '#' ||
		(c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
}

func lastIndexByte(b []byte, c byte) int {
	for i := len(b) - 1; i >= 0; i-- {
		if b[i] == c {
			return i
		}
	}
	return -1
}

// childElement is the one element a data-carrying parent accepts as a child, or
// "" when a parent takes any element. It mirrors the checker's own rule.
func childElement(parent string) string {
	switch {
	case parent == "RichText":
		return "Text"
	case parent == "SankeyChart":
		return "SankeyLink"
	case parent == "CommandPalette":
		return "Command"
	case componentdef.Chart(parent):
		return "ChartSeries"
	}
	return ""
}

// declItems lists what a .goi file may declare before its window: an import, a
// props or store block, a row type. They are the only words legal outside an
// element, so they complete there and nowhere else.
func declItems() []completionResult {
	return []completionResult{
		{
			Label: "import", Kind: kindKeyword, Detail: "fragment",
			Snippet: "import ${1:Alias} \"./${2:File}.goi\"$0",
			Documentation: &doc{Kind: "markdown", Value: "**import Alias \"./File.goi\"**\n\n" +
				"Pulls a fragment into this file. The alias is the element name the file uses for it, " +
				"so `import Card \"./Card.goi\"` lets the design write `Card { … }`."},
		},
		{
			Label: "props", Kind: kindKeyword, Detail: "declaration",
			Snippet: "props {\n\t$0\n}",
			Documentation: &doc{Kind: "markdown", Value: "**props { Name string }**\n\n" +
				"Declares the values a fragment expects from the file that instantiates it. Go reads " +
				"one as `props.Name` in a value, and an event reads a handler here."},
		},
		{
			Label: "store", Kind: kindKeyword, Detail: "declaration",
			Snippet: "store ${1:Name} {\n\t$0\n}",
			Documentation: &doc{Kind: "markdown", Value: "**store Auth { username string }**\n\n" +
				"Declares a named store. Go sets a field with `window.Store(\"Auth\").SetData(…)` and " +
				"registers a handler with `SetHandler`; a design reads one as `store.Auth.username`. " +
				"A store in a `*.store.goi` file is global; one in a page file is local to that page."},
		},
		{
			Label: "type", Kind: kindKeyword, Detail: "declaration",
			Snippet: "type ${1:Name} struct {\n\t$0\n}",
			Documentation: &doc{Kind: "markdown", Value: "**type Row struct { title string }**\n\n" +
				"Declares the shape of one row a `for … range` loop walks. A store field of this " +
				"type becomes `[]Row`."},
		},
	}
}

// modifierItems lists the three blocks any value may open. Their keys are the
// breakpoints for `responsive`, the element state for `state`, and an ordinary
// condition for `conditional`, so each snippet writes the first entry.
func modifierItems() []completionResult {
	return []completionResult{
		{
			Label: "responsive", Kind: kindKeyword, Detail: "modifier",
			InsertText: "responsive ",
			Snippet:    "responsive {\n\tbase: $0\n}",
			Documentation: &doc{Kind: "markdown", Value: "**responsive { base: 8 md: 16 }**\n\n" +
				"One value per window size class: `base`, `sm`, `md`, `lg`, `xl`. The layout picks " +
				"the entry for the current width and falls back to `base`."},
		},
		{
			Label: "conditional", Kind: kindKeyword, Detail: "modifier",
			InsertText: "conditional ",
			Documentation: &doc{Kind: "markdown", Value: "**conditional { store.Auth.isWide: 10 default: 4 }**\n\n" +
				"The first true condition picks the value, and `default` is the fallback when none " +
				"is true. Write entries as `condition: value`."},
		},
		{
			Label: "state", Kind: kindKeyword, Detail: "modifier",
			InsertText: "state ",
			Snippet:    "state {\n\tdefault: $0\n}",
			Documentation: &doc{Kind: "markdown", Value: "**state { hover: #ff0000 active: #0000ff }**\n\n" +
				"One value per interaction state: `default`, `hover`, `active`, `focus`, " +
				"`disabled`, `enabled`, `checked`, `unchecked`, `selected`, `expanded`, " +
				"`collapsed`. The last matching entry wins."},
		},
	}
}

// switchArmItems lists what a switch body holds. An arm is a keyword, not an
// element, so a body that completes elements would offer nothing legal.
func switchArmItems() []completionResult {
	return []completionResult{
		{
			Label: "case", Kind: kindKeyword, Detail: "switch arm",
			Snippet: "case $0:",
			Documentation: &doc{Kind: "markdown", Value: "**case a, b: …**\n\n" +
				"Shows the arm when the subject equals one of the values. A comma separates them, " +
				"and the arm holds elements and blocks, not properties."},
		},
		{
			Label: "default", Kind: kindKeyword, Detail: "switch arm",
			Snippet: "default:",
			Documentation: &doc{Kind: "markdown", Value: "**default: …**\n\n" +
				"Shows when no case matches. A switch has at most one, and it is written last."},
		},
	}
}
