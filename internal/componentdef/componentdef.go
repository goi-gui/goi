// Package componentdef is the single list of Material 3 component kinds and
// the properties each one accepts. tree builds its property tables from it and
// schema validates against it, so the two cannot drift apart.
package componentdef

import "math"

// Kind is one component element name.
type Kind struct {
	Name string
	// Container marks components that take child nodes.
	Container bool
}

// Kinds lists every Material 3 component, in the order the docs group them.
var Kinds = []Kind{
	// Layout and structure.
	{"Divider", false},
	// Content: components that are plain nodes with behaviour.
	{"Icon", false},
	{"Kbd", false},
	{"Code", false},
	{"Terminal", false},
	{"WebView", false},
	{"Markdown", false},
	{"QRCode", false},
	{"Barcode", false},
	{"Map", true},
	{"Geom", false},
	{"Point", true},
	{"Path", false},
	// Actions.
	{"Button", true},
	{"IconButton", false},
	{"FAB", false},
	{"FABMenu", true},
	{"ButtonGroup", true},
	{"SplitButton", false},
	{"SegmentedButton", false},
	{"Chip", false},
	{"Toolbar", true},
	// Selection controls.
	{"Checkbox", false},
	{"RadioButton", false},
	{"Switch", false},
	{"Slider", false},
	{"Rating", false},
	// Text input.
	{"TextField", false},
	{"NumberField", false},
	{"OTPField", false},
	{"SearchBar", false},
	{"TextArea", false},
	{"RichTextEditor", false},
	{"Select", false},
	{"TransferList", false},
	// Containment.
	{"Card", true},
	{"Accordion", true},
	{"Dialog", true},
	{"BottomSheet", true},
	{"SideSheet", true},
	{"List", true},
	{"ListItem", false},
	{"TreeItem", true},
	{"Menu", true},
	{"MenuItem", false},
	{"Menubar", true},
	{"MenuButton", true},
	{"Popover", true},
	{"CommandPalette", true},
	{"Snackbar", false},
	{"Banner", false},
	{"Tooltip", true},
	{"Table", true},
	{"TreeTable", true},
	{"TableColumn", false},
	{"TableRow", true},
	{"TableCell", true},
	{"Carousel", true},
	{"CarouselItem", true},
	// Navigation.
	{"TopAppBar", false},
	{"NavigationBar", true},
	{"NavigationRail", true},
	{"NavigationDrawer", true},
	{"NavigationItem", false},
	{"Breadcrumb", true},
	{"Pagination", false},
	{"Stepper", true},
	{"Step", false},
	{"Timeline", true},
	{"TimelineItem", false},
	{"Tabs", true},
	{"Tab", false},
	// Status and progress.
	{"Badge", false},
	{"LinearProgress", false},
	{"CircularProgress", true},
	{"LoadingIndicator", false},
	{"Skeleton", false},
	// Date and time.
	{"DatePicker", true},
	{"DateRangePicker", true},
	{"TimePicker", true},
	{"ColorPicker", false},
	// Diagrams.
	{"Mermaid", false},
	// Charts.
	{"LineChart", false},
	{"AreaChart", false},
	{"BarChart", false},
	{"PieChart", false},
	{"ScatterChart", false},
	{"RadarChart", false},
	{"GaugeChart", false},
	{"CandlestickChart", false},
	{"HeatmapChart", false},
	{"FunnelChart", false},
	{"TreemapChart", false},
	{"SankeyChart", false},
}

var byName = func() map[string]Kind {
	m := make(map[string]Kind, len(Kinds))
	for _, k := range Kinds {
		m[k.Name] = k
	}
	return m
}()

// Lookup returns the kind definition.
func Lookup(name string) (Kind, bool) {
	k, ok := byName[name]
	return k, ok
}

// props is the property list per kind, beyond the common box properties.
var props = map[string][]string{
	"Button":           {"label", "gap", "leadingIcon", "trailingIcon", "filledIcon", "filledLeadingIcon", "filledTrailingIcon", "leadingIconColor", "trailingIconColor", "leadingIconSize", "trailingIconSize", "variant", "color", "disabled", "role", "fontSize", "weight", "fontWeight", "fontStyle", "align", "wrap", "truncate", "maxLines", "decoration", "decorationStyle", "decorationThickness", "decorationColor"},
	"Icon":             {"icon", "filledIcon", "color"},
	"Kbd":              {"keys"},
	"IconButton":       {"icon", "filledIcon", "variant", "disabled", "selected", "iconColor", "iconSize", "iconWidth", "iconHeight"},
	"FAB":              {"label", "icon", "filledIcon", "variant", "disabled"},
	"FABMenu":          {"icon", "filledIcon", "variant", "disabled", "expanded"},
	"ButtonGroup":      {},
	"SplitButton":      {"label", "leadingIcon", "trailingIcon", "filledIcon", "filledLeadingIcon", "filledTrailingIcon", "variant", "disabled", "expanded"},
	"SegmentedButton":  {"label", "leadingIcon", "filledIcon", "filledLeadingIcon", "variant", "disabled", "selected"},
	"Chip":             {"label", "leadingIcon", "trailingIcon", "filledIcon", "filledLeadingIcon", "filledTrailingIcon", "variant", "disabled", "selected", "labelColor", "leadingIconColor", "trailingIconColor"},
	"Badge":            {"label"},
	"Checkbox":         {"label", "disabled", "readOnly", "checked"},
	"RadioButton":      {"label", "disabled", "readOnly", "checked"},
	"Switch":           {"label", "labelColor", "role", "fontSize", "weight", "fontWeight", "fontStyle", "align", "wrap", "truncate", "maxLines", "decoration", "decorationStyle", "decorationThickness", "decorationColor", "disabled", "readOnly", "checked", "icon", "iconOn", "iconOff", "filledIcon"},
	"Slider":           {"variant", "orientation", "disabled", "readOnly", "value", "end", "center", "min", "max", "step", "showTooltip", "leadingIcon", "trailingIcon", "filledLeadingIcon", "filledTrailingIcon"},
	"Rating":           {"value", "stars", "readOnly", "disabled"},
	"TextField":        {"label", "text", "placeholder", "supporting", "error", "leadingIcon", "leadingIconColor", "leadingIconSize", "leadingIconWidth", "leadingIconHeight", "trailingIcon", "trailingIconColor", "trailingIconSize", "trailingIconWidth", "trailingIconHeight", "filledIcon", "filledLeadingIcon", "filledTrailingIcon", "variant", "color", "disabled", "readOnly", "type", "mask", "obscureText", "keyboardType", "autoFocus", "autofill"},
	"NumberField":      {"label", "placeholder", "supporting", "error", "variant", "disabled", "readOnly", "value", "min", "max", "step", "autoFocus", "autofill"},
	"OTPField":         {"length", "value", "supporting", "error", "disabled", "readOnly", "autoFocus", "autofill"},
	"SearchBar":        {"label", "text", "placeholder", "trailingIcon", "filledIcon", "filledTrailingIcon", "disabled", "readOnly", "keyboardType", "autoFocus", "autofill"},
	"Tooltip":          {"text"},
	"Card":             {"label", "supporting", "variant", "disabled"},
	"Accordion":        {"label", "supporting", "leadingIcon", "trailingIcon", "filledIcon", "filledLeadingIcon", "filledTrailingIcon", "expanded", "disabled"},
	"Dialog":           {"label", "supporting", "leadingIcon", "filledIcon", "filledLeadingIcon"},
	"BottomSheet":      {"label"},
	"SideSheet":        {"label"},
	"Divider":          {"variant"},
	"List":             {},
	"ListItem":         {"label", "supporting", "leadingIcon", "trailingIcon", "filledIcon", "filledLeadingIcon", "filledTrailingIcon", "leadingIconColor", "trailingIconColor", "labelColor", "supportingColor", "disabled", "selected"},
	"TreeItem":         {"label", "leadingIcon", "trailingIcon", "filledIcon", "filledLeadingIcon", "filledTrailingIcon", "leadingIconColor", "trailingIconColor", "labelColor", "disabled", "selected", "expanded"},
	"Table":            {"variant", "striped", "showHeader", "stickyHeader", "rowHeight", "headerHeight", "sortColumn", "sortAscending", "selectable", "selectedRow", "selectionColor", "resizable", "filter", "groupBy", "frozenColumns"},
	"TreeTable":        {"variant", "striped", "showHeader", "stickyHeader", "rowHeight", "headerHeight", "selectable", "selectedRow"},
	"TableColumn":      {"label", "icon", "filledIcon", "columnKey", "align", "sortable", "numeric"},
	"TableRow":         {"selected", "disabled", "expanded"},
	"TableCell":        {"value", "icon", "filledIcon", "align", "editable"},
	"Menu":             {},
	"MenuItem":         {"label", "leadingIcon", "trailingIcon", "filledIcon", "filledLeadingIcon", "filledTrailingIcon", "disabled", "selected", "open"},
	"Menubar":          {},
	"MenuButton":       {"label", "open"},
	"Popover":          {"align", "show"},
	"CommandPalette":   {"placeholder", "open"},
	"Snackbar":         {"label", "action"},
	"Banner":           {"label", "supporting", "action", "icon", "variant"},
	"TopAppBar":        {"label", "leadingIcon", "trailingIcon", "filledIcon", "filledLeadingIcon", "filledTrailingIcon"},
	"NavigationBar":    {"variant", "animation"},
	"NavigationRail":   {"animation"},
	"NavigationDrawer": {"label", "animation"},
	"NavigationItem":   {"label", "leadingIcon", "filledIcon", "filledLeadingIcon", "disabled", "selected", "labelColor", "selectedLabelColor", "iconColor", "selectedIconColor", "selectedContainerColor"},
	"Breadcrumb":       {"separator", "separatorColor", "separatorSize"},
	"Pagination":       {"page", "pages"},
	"Stepper":          {"active", "orientation", "linear"},
	"Step":             {"label", "supporting", "error", "disabled"},
	"Timeline":         {"lineColor"},
	"TimelineItem":     {"label", "supporting", "time", "icon", "color", "error"},
	"Tabs":             {"variant"},
	"Tab":              {"label", "leadingIcon", "filledIcon", "filledLeadingIcon", "disabled", "selected"},
	"LinearProgress":   {"variant", "value", "min", "max", "thickness"},
	"CircularProgress": {"variant", "value", "min", "max", "thickness"},
	"LoadingIndicator": {"color"},
	"Skeleton":         {"variant", "color", "highlight", "animated"},
	"DatePicker":       {"label", "text", "readOnly"},
	"DateRangePicker":  {"label", "start", "end", "readOnly"},
	"TimePicker":       {"label", "text", "readOnly", "variant", "hourFormat"},
	"ColorPicker":      {"label", "text", "readOnly"},
	"Carousel":         {"shrink"},
	"CarouselItem":     {"label", "supporting", "labelColor", "supportingColor"},
	"Toolbar":          {},
	"TextArea":         {"label", "text", "placeholder", "supporting", "error", "variant", "disabled", "readOnly", "keyboardType", "autoFocus", "autofill"},
	"RichTextEditor":   {"text", "placeholder", "disabled", "readOnly", "keyboardType", "autoFocus"},
	"Select":           {"label", "placeholder", "options", "selectedIndex", "selectedIndices", "multiple", "searchable", "open", "supporting", "error", "variant", "disabled", "readOnly", "leadingIcon", "filledIcon", "filledLeadingIcon"},
	"TransferList":     {"options", "selectedIndices", "sourceLabel", "targetLabel"},
	"Code":             {"text", "language", "variant", "showCopy", "editable", "lineNumbers", "highlightCurrentLine", "tabSize", "insertSpaces", "wordWrap", "fontSize"},
	"Terminal":         {"fontSize", "scrollback", "foreground"},
	"WebView":          {"src", "html", "baseURL", "userAgent", "zoom", "devtools", "keepAlive"},
	"Markdown":         {"text"},
	"QRCode":           {"data", "errorCorrection", "foreground"},
	"Barcode":          {"data", "foreground"},
	"Mermaid":          {"data"},
	"Map":              {"tiles", "attribution", "center", "zoom", "bbox", "disablePan", "disableZoom"},
	"Geom":             {"data", "lineColor", "fillColor"},
	"Point":            {"coordinate"},
	"Path":             {"coordinates", "lineColor"},
	"LineChart":        {"grid", "axis", "legend", "categories", "textColor", "gridColor", "values", "smooth", "points", "zoomable", "brushable", "min", "max"},
	"AreaChart":        {"grid", "axis", "legend", "categories", "textColor", "gridColor", "values", "smooth", "points", "stacked", "zoomable", "brushable", "min", "max"},
	"BarChart":         {"grid", "axis", "legend", "categories", "textColor", "gridColor", "values", "stacked", "horizontal", "barRadius", "barGap", "barBorderThickness", "barBorderColor", "zoomable", "brushable", "min", "max"},
	"PieChart":         {"grid", "axis", "legend", "categories", "textColor", "gridColor", "values", "innerRadius", "startAngle", "min", "max"},
	"ScatterChart":     {"grid", "axis", "legend", "categories", "textColor", "gridColor", "values", "points", "zoomable", "brushable", "min", "max"},
	"RadarChart":       {"grid", "axis", "legend", "categories", "textColor", "gridColor", "values", "points", "min", "max"},
	"GaugeChart":       {"textColor", "gridColor", "min", "max", "startAngle"},
	"CandlestickChart": {"grid", "axis", "categories", "textColor", "gridColor", "zoomable", "brushable", "min", "max"},
	"HeatmapChart":     {"grid", "axis", "values", "categories", "textColor", "gridColor", "zoomable", "brushable", "min", "max"},
	"FunnelChart":      {"values", "categories", "textColor"},
	"TreemapChart":     {"grid", "values", "categories", "textColor"},
	"SankeyChart":      {"textColor", "values"},
}

// Chart reports whether kind draws a chart, which is what tells a zero `max`
// ("follow the data") from a progress bar's 1.
func Chart(kind string) bool {
	switch kind {
	case "LineChart", "AreaChart", "BarChart", "PieChart", "ScatterChart", "RadarChart", "GaugeChart",
		"CandlestickChart", "HeatmapChart", "FunnelChart", "TreemapChart":
		return true
	}
	return false
}

// Flow lists containers that accept the row/column layout properties.
func Flow(kind string) bool {
	switch kind {
	case "ButtonGroup", "Toolbar", "Carousel", "FABMenu", "Tabs",
		"NavigationBar", "NavigationRail", "NavigationDrawer", "Breadcrumb", "List", "Menu", "Menubar",
		"Card", "Dialog", "BottomSheet", "SideSheet", "DatePicker", "TimePicker",
		"Tooltip", "Popover":
		return true
	}
	return false
}

// Props returns the component-specific property names for a kind.
func Props(kind string) []string {
	base := props[kind]
	if !Flow(kind) {
		return base
	}
	out := make([]string, 0, len(base)+4)
	out = append(out, base...)
	return append(out, "spacing", "gap", "crossAxisAlign", "mainAxisAlign")
}

// PropType is the literal type a component property needs.
type PropType int

// Property types.
const (
	String PropType = iota
	Enum
	Bool
	Number
	// Scalar is a value that may be written as a string, number or bool.
	Scalar
	// Color is a theme role or a CSS colour, which is what a chart's text and
	// grid take.
	Color
	// List is a list literal, `[1, 2, 3]`, whose items ListElem types.
	List
	// Coords is a list of [lon, lat] pairs, which a Path's coordinates take.
	Coords
)

// defaults are the component properties whose initial value is not the Go zero
// value. The schema applies them, so the builder and the validator agree on
// what a property means before the design writes it.
var defaults = map[string]any{
	// Charts draw their chrome by default, except the legend and the value
	// labels, which most panels leave off.
	"grid":          true,
	"axis":          true,
	"points":        true,
	"legend":        false,
	"values":        false,
	"showHeader":    true,
	"rowHeight":     48.0,
	"headerHeight":  40.0,
	"sortColumn":    -1.0,
	"sortAscending": true,
	"selectable":    "none",
	// A select starts with no choice; -1 shows its placeholder.
	"selectedIndex": -1.0,
	// A pagination starts on its first page out of one.
	"page":  0.0,
	"pages": 1.0,
	// A rating has five stars.
	"stars": 5.0,
	// A code block offers its copy button until the design says otherwise.
	"showCopy":    true,
	"selectedRow": -1.0,
	// A skeleton shimmers until the design says otherwise.
	"animated": true,
	// A bar takes its corner from the chart's own radius unless the design
	// names one, the way radiusTop falls back to radius.
	"barRadius": -1.0,
	// A map starts on the whole world, drawn from OpenStreetMap, and credits
	// it until the design says otherwise.
	"zoom": 2.0,
	// A breadcrumb's separator is the chevron every file manager uses, at the
	// 18dp an icon beside a label takes.
	"separator":     "chevron_right",
	"separatorSize": 20.0,
	"tiles":         "https://tile.openstreetmap.org/{z}/{x}/{y}.png",
	"attribution":   "© OpenStreetMap contributors",
	// A terminal draws a readable grid unless the design names a size and a
	// scrollback depth.
	"fontSize":   13.0,
	"scrollback": 1000.0,
}

// kindDefaults are defaults that belong to one kind, for a property name that
// means different things elsewhere: a Slider's `center` is a number, a Map's is
// a position string, and neither can take the other's default.
var kindDefaults = map[string]map[string]any{
	"Button":         {"fontSize": 0.0, "gap": 8.0},
	"WebView":        {"zoom": 1.0},
	"Slider":         {"center": math.NaN()},
	"Tabs":           {"variant": "secondary"},
	"Popover":        {"align": "start"},
	"CommandPalette": {"placeholder": "Type a command…"},
	"NumberField":    {"step": 1.0},
	"OTPField":       {"length": 6.0},
	"Breadcrumb":     {"spacing": 32.0},
	// A skeleton's variant picks the way it says "loading"; shimmer is the
	// band that sweeps, pulse breathes the block.
	"Skeleton":     {"variant": "shimmer"},
	"Stepper":      {"active": 0.0, "orientation": "horizontal", "linear": true},
	"TransferList": {"sourceLabel": "Available", "targetLabel": "Selected"},
	"QRCode":       {"errorCorrection": "medium"},
	"Code":         {"tabSize": 4.0, "insertSpaces": true, "wordWrap": false, "fontSize": 13.0},
}

// slots lists the child slots a built-in component declares, by bare name. A
// slot is written `$popover { … }`, the way a fragment writes a named slot, but
// it belongs to the component and needs no caller above it.
var slots = map[string][]string{
	"Button":        {"leading", "trailing"},
	"Popover":       {"popover"},
	"ListItem":      {"leading", "trailing"},
	"TextField":     {"leading", "trailing"},
	"SearchBar":     {"leading", "trailing"},
	"TreeItem":      {"leading", "trailing"},
	"MenuButton":    {"menu"},
	"MenuItem":      {"menu"},
	"ContextMenu":   {"menu"},
	"DrawerWrapper": {"leading", "trailing"},
}

// Slots returns the child slots a kind declares, without the `$`.
func Slots(kind string) []string { return slots[kind] }

// SlotOwner names the kind that declares `$name`, "" when no built-in does.
func SlotOwner(name string) string {
	owner := ""
	for kind, names := range slots {
		for _, s := range names {
			if "$"+s == name && (owner == "" || kind < owner) {
				owner = kind
			}
		}
	}
	return owner
}

// Slot reports whether a kind declares the child slot `$name`.
func Slot(kind, name string) bool {
	for _, s := range slots[kind] {
		if "$"+s == name {
			return true
		}
	}
	return false
}

// Default returns the initial value of a component property, when it is not the
// zero value for its type.
func Default(kind, name string) (any, bool) {
	if d, ok := kindDefaults[kind]; ok {
		if v, ok := d[name]; ok {
			return v, true
		}
	}
	v, ok := defaults[name]
	return v, ok
}

// TypeOfFor is TypeOf narrowed per component where one name means two types:
// a `value` is a number on a Slider and the sort string on a TableCell.
func TypeOfFor(kind, name string) PropType {
	if kind == "TableCell" && name == "value" {
		return Scalar
	}
	// A select or slider value is a number; an OTP field's is the code string.
	if kind == "OTPField" && name == "value" {
		return String
	}
	// The two ends of a date range are ISO dates, not the slider's end number.
	if kind == "DateRangePicker" && (name == "start" || name == "end") {
		return String
	}
	// A Mermaid chart's `data` is source text; a Geom's is coordinate pairs.
	if kind == "Mermaid" && name == "data" {
		return String
	}
	// A QRCode's and Barcode's `data` is the payload text to encode.
	if (kind == "QRCode" || kind == "Barcode") && name == "data" {
		return String
	}
	// A Slider's center is a number; a Map's is a `lat,lon` string.
	if kind == "Map" && name == "center" {
		return String
	}
	return TypeOf(name)
}

// TypeOf returns the literal type of a component property.
func TypeOf(name string) PropType {
	switch name {
	case "disabled", "readOnly", "checked", "selected", "expanded", "show", "showCopy", "showTooltip", "animated", "lineNumbers", "highlightCurrentLine", "insertSpaces", "wordWrap", "obscureText", "autoFocus", "resizable", "wrap", "truncate", "devtools", "error", "open", "multiple", "searchable", "editable",
		"filledIcon", "filledLeadingIcon", "filledTrailingIcon", "linear", "zoomable", "brushable",
		"sortable", "numeric", "striped", "showHeader", "stickyHeader", "sortAscending",
		"grid", "axis", "legend", "values", "stacked", "horizontal", "smooth", "points",
		"disablePan", "disableZoom", "keepAlive":
		return Bool
	case "value", "end", "center", "min", "max", "step", "length", "spacing", "gap", "size", "hourFormat", "separatorSize",
		"rowHeight", "headerHeight", "sortColumn", "selectedRow", "shrink", "frozenColumns", "active",
		"innerRadius", "startAngle", "thickness", "zoom",
		"barRadius", "barGap", "barBorderThickness", "fontSize", "scrollback", "tabSize",
		"leadingIconSize", "leadingIconWidth", "leadingIconHeight",
		"trailingIconSize", "trailingIconWidth", "trailingIconHeight",
		"iconSize", "iconWidth", "iconHeight",
		"weight", "fontWeight", "decorationThickness", "maxLines", "selectedIndex",
		"page", "pages", "stars":
		return Number
	case "variant", "orientation", "animation", "crossAxisAlign", "mainAxisAlign", "align", "selectable",
		"role", "fontStyle", "decorationStyle", "keyboardType", "autofill", "errorCorrection":
		return Enum
	case "textColor", "gridColor", "color", "lineColor", "fillColor", "highlight", "barBorderColor",
		"leadingIconColor", "trailingIconColor", "labelColor", "supportingColor",
		"selectedLabelColor", "selectedIconColor", "selectedContainerColor", "selectionColor",
		"separatorColor", "iconColor", "foreground", "decorationColor":
		return Color
	case "categories", "bbox", "data", "coordinate", "coordinates", "options", "selectedIndices":
		return List
	}
	return String
}

// ListElem is the type of one item of a list property, which is what the
// checker reads each entry as: a chart's categories are labels, a map's bbox is
// four numbers.
func ListElem(name string) PropType {
	switch name {
	case "bbox", "coordinate", "selectedIndices":
		return Number
	case "data", "coordinates":
		return Coords
	}
	return String
}

// variantValues narrows the shared variant union where a component paints only
// a few styles, so completion and the checker do not offer a word the painter
// would ignore.
var variantValues = map[string][]string{
	"Button":           {"filled", "tonal", "elevated", "outlined", "text"},
	"Card":             {"elevated", "filled", "outlined"},
	"Chip":             {"assist", "filter", "input", "suggestion"},
	"Code":             {"outlined", "filled"},
	"Divider":          {"horizontal", "vertical"},
	"FAB":              {"primary", "secondary", "tertiary", "small", "large", "extended"},
	"FABMenu":          {"primary", "secondary", "tertiary"},
	"IconButton":       {"standard", "text", "filled", "tonal", "outlined"},
	"NavigationBar":    {"compact", "medium"},
	"SegmentedButton":  {"single", "multi"},
	"Skeleton":         {"shimmer", "pulse"},
	"SplitButton":      {"filled", "tonal", "elevated", "outlined", "text"},
	"TextArea":         {"filled", "outlined"},
	"Select":           {"filled", "outlined"},
	"Banner":           {"info", "success", "warning", "error"},
	"TextField":        {"filled", "outlined"},
	"Tabs":             {"primary", "secondary"},
	"Table":            {"outlined", "filled", "plain"},
	"TreeTable":        {"outlined", "filled", "plain"},
	"TimePicker":       {"dial", "input"},
	"Slider":           {"standard", "centered", "range"},
	"LinearProgress":   {"normal", "wavy"},
	"CircularProgress": {"normal", "wavy"},
}

// EnumValuesFor is EnumValues narrowed to the values one component implements.
func EnumValuesFor(kind, name string) []string {
	if name == "variant" {
		if v, ok := variantValues[kind]; ok {
			return v
		}
	}
	if name == "orientation" && (kind == "Slider" || kind == "Stepper") {
		return orientationValues
	}
	if name == "selectable" && (kind == "Table" || kind == "TreeTable") {
		return tableSelectableValues
	}
	return EnumValues(name)
}

// EnumValues returns the accepted identifiers for an enum property. It is a
// union: a variant that does not apply to a component is simply unused, unless
// that component narrows the list with EnumValuesFor.
// The enum value lists are shared, not rebuilt per node: a component with a
// variant used to copy twenty values into its own cell table.
var (
	alignValues           = []string{"start", "center", "end"}
	crossAxisValues       = []string{"start", "center", "end", "stretch"}
	mainAxisValues        = []string{"start", "center", "end", "spaceBetween", "spaceAround", "spaceEvenly"}
	tableSelectableValues = []string{"none", "single", "multiple"}
	orientationValues     = []string{"horizontal", "vertical"}
	textRoleValues        = []string{
		"displayLarge", "displayMedium", "displaySmall",
		"headlineLarge", "headlineMedium", "headlineSmall",
		"titleLarge", "titleMedium", "titleSmall",
		"bodyLarge", "bodyMedium", "bodySmall",
		"labelLarge", "labelMedium", "labelSmall",
	}
	fontStyleValues = []string{"normal", "italic"}
	// keyboardTypeValues is Flutter's TextInputType vocabulary: the shape of the
	// on-screen keyboard, not the characters the field accepts (that is `type`).
	keyboardTypeValues = []string{
		"text", "multiline", "number", "phone", "datetime",
		"emailAddress", "url", "visiblePassword", "name", "streetAddress",
	}
	// autofillValues are the credential hints a password manager understands.
	// Empty is automatic (password for an obscured field); off disables it.
	autofillValues = []string{
		"off", "name", "username", "newUsername", "email", "phone",
		"password", "newPassword", "oneTimeCode", "address", "postalCode",
		"creditCardNumber", "creditCardSecurityCode", "creditCardExpiration",
	}
	decorationStyleValues   = []string{"solid", "wavy", "dotted", "double", "dashed"}
	navAnimationValues      = []string{"slide", "fade", "none"}
	qrErrorCorrectionValues = []string{"low", "medium", "quartile", "high"}
	variantUnion            = []string{
		"filled", "tonal", "elevated", "outlined", "text", "plain", "standard",
		"primary", "secondary", "tertiary", "small", "large", "extended",
		"assist", "filter", "input", "suggestion", "horizontal", "vertical",
		"single", "multi",
	}
)

func EnumValues(name string) []string {
	switch name {
	case "crossAxisAlign":
		return crossAxisValues
	case "align":
		return alignValues
	case "mainAxisAlign":
		return mainAxisValues
	case "animation":
		return navAnimationValues
	case "role":
		return textRoleValues
	case "fontStyle":
		return fontStyleValues
	case "decorationStyle":
		return decorationStyleValues
	case "keyboardType":
		return keyboardTypeValues
	case "autofill":
		return autofillValues
	case "errorCorrection":
		return qrErrorCorrectionValues
	}
	return variantUnion
}

// SemanticRoles are the accessible roles `semanticsRole` accepts. A role is a
// hint for a screen reader; a design that writes none gets the role its kind
// already has.
var SemanticRoles = []string{
	"button", "link", "text", "heading", "image", "textbox", "checkbox",
	"radio", "switch", "slider", "combobox", "list", "listitem", "tree",
	"treeitem", "menu", "menubar", "menuitem", "tab", "tablist", "table",
	"row", "cell", "columnheader", "dialog", "alert", "progressbar",
	"separator", "group", "navigation",
}
