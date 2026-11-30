package schema

// bareStringProps are string properties whose value is a word rather than
// text: an icon name, a scheme, a language. They stay unquoted, and a bare
// name in any other string property reads a setup or loop variable instead.
var bareStringProps = map[string]bool{
	// Icon names, including the filled and on/off variants and the icon a
	// breadcrumb uses as its separator.
	"icon": true, "leadingIcon": true, "trailingIcon": true,
	"filledIcon": true, "filledLeadingIcon": true, "filledTrailingIcon": true,
	"iconOn": true, "iconOff": true, "separator": true,
	// A highlighter language, a text field's input kind, a window scheme and
	// the decoration strokes: words, not user text.
	"language": true, "type": true, "theme": true, "decoration": true,
}

// BareStringProp reports whether a string property takes a bare word, such as
// `icon: home` or `theme: dark`, instead of quoted text.
func BareStringProp(name string) bool { return bareStringProps[name] }
