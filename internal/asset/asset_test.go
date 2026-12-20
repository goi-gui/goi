package asset

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/goi-gui/goi/internal/schema"
	"github.com/goi-gui/goi/internal/setup"
	"github.com/goi-gui/goi/internal/syntax"
	"github.com/goi-gui/goi/internal/tree"
)

// design writes a set of files into a temp dir and returns an FS over it.
func design(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, body := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// load runs the whole pipeline the UI uses: expand, validate, build.
func load(t *testing.T, dir, entry string) (*tree.Tree, error) {
	t.Helper()
	b, diag := Load(os.DirFS(dir), entry)
	if !diag.Empty() {
		return nil, &errText{diag.FormatFiles(entry, b.Sources[entry], b.Sources)}
	}
	if _, diag := schema.Validate(b.File); !diag.Empty() {
		return nil, &errText{diag.FormatFiles(entry, b.Sources[entry], b.Sources)}
	}
	scopes, err := setup.NewFile(b.File)
	if err != nil {
		return nil, err
	}
	tr, err := tree.Build(b.File, &tree.Hooks{Setup: scopes.For, SetupHas: scopes.Has})
	if err != nil {
		return nil, err
	}
	scopes.Bind(tr)
	return tr, nil
}

type errText struct{ s string }

func (e *errText) Error() string { return e.s }

func TestImportExpandsToFragmentRoot(t *testing.T) {
	dir := design(t, map[string]string{
		"Main.goi": `import Sidebar "./Sidebar.goi"
Window {
	Row {
		Sidebar { }
	}
}`,
		"Sidebar.goi": `Column {
	width: 200
	Text { text: "Mail" }
}`,
	})
	tr, err := load(t, dir, "Main.goi")
	if err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, n := range tr.All() {
		if n.Kind() == "Column" && n.Base().Width() == 200 {
			found = true
		}
	}
	if !found {
		t.Fatalf("fragment root did not replace the instance:\n%s", dump(tr))
	}
}

// TestImportPassesParams is the core feature: values flow from the instance into
// the fragment.
func TestImportPassesProps(t *testing.T) {
	dir := design(t, map[string]string{
		"Main.goi": `import Sidebar "./Sidebar.goi"
Window {
	Sidebar { title: "Inbox" }
}`,
		"Sidebar.goi": `props { title string }
Column {
	Text { text: props.title }
}`,
	})
	tr, err := load(t, dir, "Main.goi")
	if err != nil {
		t.Fatal(err)
	}
	got := textOf(tr)
	if got != "Inbox" {
		t.Fatalf("text = %q, want the prop value", got)
	}
}

func TestPropIsZeroWhenNotPassed(t *testing.T) {
	dir := design(t, map[string]string{
		"Main.goi": `import Sidebar "./Sidebar.goi"
Window {
	Sidebar { }
}`,
		"Sidebar.goi": `props { title string }
Column { Text { text: props.title } }`,
	})
	tr, err := load(t, dir, "Main.goi")
	if err != nil {
		t.Fatal(err)
	}
	if got := textOf(tr); got != "" {
		t.Fatalf("text = %q, want the string zero value", got)
	}
}

// TestPropWithoutDefaultGetsZeroValue is the contract for a prop the instance
// leaves out: Go's zero value for the declared type, so the fragment never has
// to guard for a missing value.
func TestPropWithoutDefaultGetsZeroValue(t *testing.T) {
	dir := design(t, map[string]string{
		"Main.goi": `import Part "./Part.goi"
Window {
	Column {
		Part { id: one label: "set" show: true }
		Part { id: none }
	}
}`,
		"Part.goi": `props {
	label string
	show bool
}
Column {
	Text { id: t text: props.label }
	Rectangle { id: box visible: props.show }
}`,
	})
	tr, err := load(t, dir, "Main.goi")
	if err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]string{"one.t": "set", "none.t": ""} {
		n, ok := tr.ByID(id)
		if !ok {
			t.Fatalf("%q is not registered:\n%s", id, dump(tr))
		}
		if got := n.(*tree.Text).Text.Get(); got != want {
			t.Fatalf("%s text = %q, want %q", id, got, want)
		}
	}
	one, _ := tr.ByID("one.box")
	none, _ := tr.ByID("none.box")
	if !shown(one) {
		t.Fatal("the passed bool was not used")
	}
	if shown(none) {
		t.Fatal("the missing bool prop is not the zero value")
	}
}

// TestInstancePropsOverrideFragmentProps checks `Sidebar { width: 300 }` wins
// over the fragment's own width without producing a duplicate property.
func TestInstancePropsOverrideFragmentProps(t *testing.T) {
	dir := design(t, map[string]string{
		"Main.goi": `import Sidebar "./Sidebar.goi"
Window {
	Sidebar { width: 300 }
}`,
		"Sidebar.goi": `Column { width: 100 }
`,
	})
	tr, err := load(t, dir, "Main.goi")
	if err != nil {
		t.Fatal(err)
	}
	if got := tr.Root.Base().Kids()[0].Width(); got != 300 {
		t.Fatalf("width = %v, want the instance's 300", got)
	}
}

func TestParamInsideResponsiveMap(t *testing.T) {
	dir := design(t, map[string]string{
		"Main.goi": `import Sidebar "./Sidebar.goi"
Window {
	Sidebar { accent: #FF0000 }
}`,
		"Sidebar.goi": `props { accent color}
Column {
	Text { text: "x" color: { base: props.accent, md: props.accent } }
}`,
	})
	tr, err := load(t, dir, "Main.goi")
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range tr.All() {
		if n.Kind() == "Text" {
			if got := n.(*tree.Text).Color.Get(); got != 0xFF0000FF {
				t.Fatalf("color = %08x, want the prop value", got)
			}
			return
		}
	}
	t.Fatal("no text")
}

func TestTwoInstancesDoNotShareNodes(t *testing.T) {
	dir := design(t, map[string]string{
		"Main.goi": `import Part "./Part.goi"
Window {
	Column {
		Part { label: "one" }
		Part { label: "two" }
	}
}`,
		"Part.goi": `props { label string }
Text { text: props.label }`,
	})
	tr, err := load(t, dir, "Main.goi")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, n := range tr.All() {
		if n.Kind() == "Text" {
			got = append(got, n.(*tree.Text).Text.Get())
		}
	}
	if len(got) != 2 || got[0] != "one" || got[1] != "two" {
		t.Fatalf("texts = %v, want one and two", got)
	}
}

func TestNestedImport(t *testing.T) {
	dir := design(t, map[string]string{
		"Main.goi": `import Page "./parts/Page.goi"
Window { Page { } }`,
		"parts/Page.goi": `import Card "./Card.goi"
Column { Card { } }`,
		"parts/Card.goi": `Rectangle { width: 10 height: 10 }`,
	})
	tr, err := load(t, dir, "Main.goi")
	if err != nil {
		t.Fatal(err)
	}
	var rects int
	for _, n := range tr.All() {
		if n.Kind() == "Rectangle" {
			rects++
		}
	}
	if rects != 1 {
		t.Fatalf("rectangles = %d, want 1 (import paths are relative to the importing file)", rects)
	}
}

func TestImportCycleIsReported(t *testing.T) {
	dir := design(t, map[string]string{
		"Main.goi": `import A "./A.goi"
Window { A { } }`,
		"A.goi": `import B "./B.goi"
Column { B { } }`,
		"B.goi": `import A "./A.goi"
Row { A { } }`,
	})
	_, err := load(t, dir, "Main.goi")
	if err == nil || !strings.Contains(err.Error(), "import cycle") {
		t.Fatalf("err = %v, want an import cycle", err)
	}
}

func TestMissingImportPointsAtTheImport(t *testing.T) {
	dir := design(t, map[string]string{
		"Main.goi": `import Nope "./Nope.goi"
Window { Nope { } }`,
	})
	_, err := load(t, dir, "Main.goi")
	if err == nil {
		t.Fatal("expected an error")
	}
	// The message names the missing file and points into Main.goi.
	if !strings.Contains(err.Error(), "Nope.goi") || !strings.Contains(err.Error(), "Main.goi:1:") {
		t.Fatalf("err = %v", err)
	}
}

func TestImportOutsideRootIsRejected(t *testing.T) {
	dir := design(t, map[string]string{
		"Main.goi": `import Evil "../evil.goi"
Window { Evil { } }`,
	})
	_, err := load(t, dir, "Main.goi")
	if err == nil || !strings.Contains(err.Error(), "outside the asset root") {
		t.Fatalf("err = %v, want a rejection", err)
	}
}

func TestUnknownPropIsReported(t *testing.T) {
	dir := design(t, map[string]string{
		"Main.goi": `import Part "./Part.goi"
Window { Part { } }`,
		"Part.goi": `Column { Text { text: props.nope } }`,
	})
	_, err := load(t, dir, "Main.goi")
	if err == nil || !strings.Contains(err.Error(), "has no prop") {
		t.Fatalf("err = %v, want an unknown prop", err)
	}
}

// TestUnknownInstancePropertyIsReported is the typo path: `Sidebar { widht: 1 }`
// must fail against the fragment root's schema.
func TestUnknownInstancePropertyIsReported(t *testing.T) {
	dir := design(t, map[string]string{
		"Main.goi": `import Part "./Part.goi"
Window { Part { widht: 10 } }`,
		"Part.goi": `Column { }`,
	})
	_, err := load(t, dir, "Main.goi")
	if err == nil || !strings.Contains(err.Error(), `unknown property "widht"`) {
		t.Fatalf("err = %v, want an unknown property", err)
	}
	// The position belongs to the instance, not to the fragment.
	if !strings.Contains(err.Error(), "Main.goi:") {
		t.Fatalf("err = %v, want a Main.goi position", err)
	}
}

func TestDuplicateIDAcrossInstancesIsReported(t *testing.T) {
	dir := design(t, map[string]string{
		"Main.goi": `import Part "./Part.goi"
Window {
	Column {
		Part { }
		Part { }
	}
}`,
		"Part.goi": `Text { id: same text: "x" }`,
	})
	_, err := load(t, dir, "Main.goi")
	if err == nil || !strings.Contains(err.Error(), "duplicate id") {
		t.Fatalf("err = %v, want a duplicate id", err)
	}
}

func TestDataOnlyValuesInFragment(t *testing.T) {
	dir := design(t, map[string]string{
		"Main.goi": `import Part "./Part.goi"
Window { Part { label: "x" } }`,
		"Part.goi": `props { label string }
Column { Text { text: props.label } }`,
	})
	// A quoted value reaches the fragment's prop as the string it was
	// written as, like every other string property.
	tr, err := load(t, dir, "Main.goi")
	if err != nil {
		t.Fatal(err)
	}
	if got := textOf(tr); got != "x" {
		t.Fatalf("text = %q", got)
	}
}

// TestFragmentDataMergesIntoTheEntry lets a fragment own the `data` block and
// the shape its {#each} walks; the app still sets it by name from the entry.
func TestFragmentDataMergesIntoTheEntry(t *testing.T) {
	dir := design(t, map[string]string{
		"Main.goi": `import List "./List.goi"
Window {
	List { }
}`,
		"List.goi": `store Test {
	rows []row
}

type row struct {
	title string
}

Column {
	for _, row := range store.Test.rows {
		Text { text: row.title }
	}
}`,
	})
	tr, err := load(t, dir, "Main.goi")
	if err != nil {
		t.Fatal(err)
	}
	tr.SetStoreData("Test", "rows", []map[string]any{{"title": "one"}, {"title": "two"}})
	tr.ApplyExpressions()
	var texts []string
	for _, n := range tr.All() {
		if tx, ok := n.(*tree.Text); ok {
			texts = append(texts, tx.Text.Get())
		}
	}
	if strings.Join(texts, ",") != "one,two" {
		t.Fatalf("texts = %v, want [one two]", texts)
	}
}

func textOf(tr *tree.Tree) string {
	for _, n := range tr.All() {
		if n.Kind() == "Text" {
			return n.(*tree.Text).Text.Get()
		}
	}
	return ""
}

func dump(tr *tree.Tree) string {
	var b strings.Builder
	for _, n := range tr.All() {
		b.WriteString(n.Kind())
		b.WriteByte('\n')
	}
	return b.String()
}

// TestChildrenLandAtTheSlot is the point of `$children`: the instance's child
// elements replace the marker, and they resolve their own imports in the file
// they were written in, not in the fragment.
func TestChildrenLandAtTheSlot(t *testing.T) {
	dir := design(t, map[string]string{
		"Main.goi": `import Card "./Card.goi"
import Stripe "./Stripe.goi"
Window {
	Card {
		width: 300
		Stripe { }
	}
}`,
		"Card.goi": `Column {
	$children
}`,
		"Stripe.goi": `Row {
	height: 40
}`,
	})
	tr, err := load(t, dir, "Main.goi")
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range tr.All() {
		if n.Kind() != "Row" || n.Base().Height() != 40 {
			continue
		}
		p := n.Base().Parent()
		if p == nil || p.Kind() != "Column" || p.Base().Width() != 300 {
			t.Fatalf("child was not placed inside the Card root:\n%s", dump(tr))
		}
		return
	}
	t.Fatalf("the child element did not land at the slot:\n%s", dump(tr))
}

// TestChildrenWithoutASlotIsAnError keeps a wrong call from being silently
// dropped, and points at the children in the file that passed them.
func TestChildrenWithoutASlotIsAnError(t *testing.T) {
	dir := design(t, map[string]string{
		"Main.goi": `import Card "./Card.goi"
Window {
	Card { Text { text: "x" } }
}`,
		"Card.goi": `Column {
	width: 100
}`,
	})
	b, diag := Load(os.DirFS(dir), "Main.goi")
	if diag.Empty() {
		t.Fatalf("children were accepted by a fragment with no slot")
	}
	got := diag.FormatFiles("Main.goi", b.Sources["Main.goi"], b.Sources)
	if !strings.Contains(got, "Card does not take children") || !strings.Contains(got, "Main.goi:3") {
		t.Fatalf("diagnostic = %s", got)
	}
}

// TestSlotWithoutChildrenDrawsNothing lets a fragment be previewed on its own:
// the slot is a hole, not an error.
func TestSlotWithoutChildrenDrawsNothing(t *testing.T) {
	dir := design(t, map[string]string{
		"Card.goi": `Column {
	width: 100
	$children
}`,
	})
	b, diag := Load(os.DirFS(dir), "Card.goi")
	if !diag.Empty() {
		t.Fatalf("a fragment with a slot failed to load: %s", diag.FormatFiles("Card.goi", b.Sources["Card.goi"], b.Sources))
	}
	if !b.File.IsFragment() {
		t.Fatal("a file with $children is not treated as a fragment")
	}
	if _, diag := schema.Validate(b.File); !diag.Empty() {
		t.Fatalf("a fragment with a slot is not valid on its own: %v", diag)
	}
}

// TestBlockSurvivesImportExpansion guards the copy path: a control block inside
// a fragment must reach the tree, with its arms, props and slots intact.
func TestBlockSurvivesImportExpansion(t *testing.T) {
	dir := design(t, map[string]string{
		"Main.goi": `import Card "./Card.goi"
Window {
	Card {
		mode: "fancy"
		Text { id: passed text: "passed" }
	}
}`,
		"Card.goi": `props { mode string}
Column {
	if props.mode == "fancy" {
		Text { id: fancy text: "fancy" }
	} else {
		Column {
			$children
		}
	}
}`,
	})
	tr, err := load(t, dir, "Main.goi")
	if err != nil {
		t.Fatal(err)
	}
	// Both arms reach the tree; the prop decides which one is shown.
	fancy, ok := tr.ByID("fancy")
	if !ok {
		t.Fatalf("the if arm was dropped:\n%s", dump(tr))
	}
	passed, ok := tr.ByID("passed")
	if !ok {
		t.Fatalf("the slot inside the else arm was not filled:\n%s", dump(tr))
	}
	if !shown(fancy) || shown(passed) {
		t.Fatal("the prop did not pick the if arm")
	}
}

// shown reports whether n is drawn: a hidden ancestor hides it too.
func shown(n tree.Node) bool {
	for n != nil {
		if !n.Base().Visible() {
			return false
		}
		n = n.Base().Parent()
	}
	return true
}

// TestPropNamedIDOwnsTheInstanceProperty pins the one name that two features
// share: a fragment that declares an `id` prop takes the instance's `id:` as
// that value, so instance-id scoping stays off for it.
func TestPropNamedIDOwnsTheInstanceProperty(t *testing.T) {
	dir := design(t, map[string]string{
		"Main.goi": `import Card "./Card.goi"
Window {
	Column {
		Card { id: "one" }
	}
}`,
		"Card.goi": `props { id string }
Column {
	Text { id: title text: props.id }
}`,
	})
	tr, err := load(t, dir, "Main.goi")
	if err != nil {
		t.Fatal(err)
	}
	n, ok := tr.ByID("title")
	if !ok {
		t.Fatalf("the inner id was scoped by a prop:\n%s", dump(tr))
	}
	if got := n.(*tree.Text).Text.Get(); got != "one" {
		t.Fatalf("text = %q, want the prop value", got)
	}
}

// TestPropCanCarryAList makes a fragment declare `props { rows []ticket }` and
// the instance pass a bridge list, which its {#each} then walks.
func TestPropCanCarryAList(t *testing.T) {
	dir := design(t, map[string]string{
		"Main.goi": `import List "./List.goi"
store Test { rows []ticket }
type ticket struct { title string }
Window {
	Column {
		List { rows: store.Test.rows }
	}
}`,
		"List.goi": `props { rows []ticket }
Column {
	for _, row := range props.rows {
		Text { text: row.title }
	}
}`,
	})
	tr, err := load(t, dir, "Main.goi")
	if err != nil {
		t.Fatal(err)
	}
	tr.SetStoreData("Test", "rows", []map[string]any{{"title": "one"}, {"title": "two"}})
	tr.ApplyExpressions()
	var got []string
	for _, n := range tr.All() {
		if n.Kind() == "Text" {
			got = append(got, n.(*tree.Text).Text.Get())
		}
	}
	if strings.Join(got, ",") != "one,two" {
		t.Fatalf("texts = %v, want the two rows", got)
	}
}

// TestPropCanCarryAHandler lets the instance decide which handler a fragment's
// event calls.
func TestPropCanCarryAHandler(t *testing.T) {
	dir := design(t, map[string]string{
		"Main.goi": `import Row "./Row.goi"
store Test { onOpen func(id string) }
Window {
	Column {
		Row { onOpen: store.Test.onOpen }
	}
}`,
		"Row.goi": `props { onOpen func(id string) }
Text { id: row text: "row" onClick: func() { props.onOpen("7") } }`,
	})
	tr, err := load(t, dir, "Main.goi")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	if err := tr.SetStoreHandler("Test.onOpen", func(id string) { got = append(got, id) }); err != nil {
		t.Fatal(err)
	}
	n, ok := tr.ByID("row")
	if !ok {
		t.Fatalf("no row:\n%s", dump(tr))
	}
	n.Base().Click.Emit(tree.ClickEvent{})
	if len(got) != 1 || got[0] != "7" {
		t.Fatalf("handler calls = %v, want one with 7", got)
	}
}

// TestFragmentTakesAValueAndAHandler is the shape the bridge example uses: one
// fragment receives a bridge value and a bridge handler as props, shows the
// value and calls the handler, and never names `bridge` itself.
func TestFragmentTakesAValueAndAHandler(t *testing.T) {
	dir := design(t, map[string]string{
		"Main.goi": `import Counter "./Counter.goi"
store Test {
	Step   int
	onStep func(delta int)
}
Window {
	Column {
		Counter { Label: "Clicks" Count: store.Test.Step OnStep: store.Test.onStep }
	}
}`,
		"Counter.goi": `props {
	Label  string
	Count  int
	OnStep func(delta int)
}
Card {
	Column {
		Text { id: label text: formatf("%s: %d", props.Label, props.Count) }
		Button { id: plus label: "+1" onClick: func() { props.OnStep(1) } }
		Button { id: minus label: "-1" onClick: func() { props.OnStep(-1) } }
	}
}`,
	})
	tr, err := load(t, dir, "Main.goi")
	if err != nil {
		t.Fatal(err)
	}
	tr.SetStoreData("Test", "Step", 3)
	tr.ApplyExpressions()
	label, ok := tr.ByID("label")
	if !ok {
		t.Fatalf("no label:\n%s", dump(tr))
	}
	if got := label.(*tree.Text).Text.Get(); got != "Clicks: 3" {
		t.Fatalf("label = %q, want the prop value", got)
	}

	var got []int
	if err := tr.SetStoreHandler("Test.onStep", func(d int) { got = append(got, d) }); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"plus", "minus"} {
		n, ok := tr.ByID(id)
		if !ok {
			t.Fatalf("no %s:\n%s", id, dump(tr))
		}
		n.Base().Click.Emit(tree.ClickEvent{})
	}
	if len(got) != 2 || got[0] != 1 || got[1] != -1 {
		t.Fatalf("calls = %v, want [1 -1]", got)
	}

	// Go writes the value the fragment shows; the design follows.
	tr.SetStoreData("Test", "Step", 10)
	tr.ApplyExpressions()
	if got := label.(*tree.Text).Text.Get(); got != "Clicks: 10" {
		t.Fatalf("label after SetData = %q", got)
	}
}

// TestUnnamedImportExpands: a path on its own names the fragment from the file
// base, so `Sidebar {}` resolves without an alias in the import.
func TestUnnamedImportExpands(t *testing.T) {
	dir := design(t, map[string]string{
		"Main.goi": `import "./Sidebar.goi"
Window {
	Sidebar { }
}`,
		"Sidebar.goi": `Column {
	width: 200
	Text { text: "Mail" }
}`,
	})
	tr, err := load(t, dir, "Main.goi")
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range tr.All() {
		if n.Kind() == "Column" && n.Base().Width() == 200 {
			return
		}
	}
	t.Fatalf("the unnamed import did not expand:\n%s", dump(tr))
}

// TestContainerAndRelativeImports: a fragment can be named from the container
// root with goi://, and a relative path can cross directories under it.
func TestContainerAndRelativeImports(t *testing.T) {
	dir := design(t, map[string]string{
		"ui/Main.goi": `import "goi://shared/Other.goi"
import "../parts/Card.goi"
Window {
	Other {}
	Card {}
}`,
		"shared/Other.goi": `Column { Text { text: "other" } }`,
		"parts/Card.goi":   `Row { Text { text: "card" } }`,
	})
	tr, err := load(t, dir, "ui/Main.goi")
	if err != nil {
		t.Fatal(err)
	}
	var seen []string
	for _, n := range tr.All() {
		if t, ok := n.(*tree.Text); ok {
			seen = append(seen, t.Text.Get())
		}
	}
	if strings.Join(seen, ",") != "other,card" {
		t.Fatalf("imports did not expand: %v", seen)
	}
}

// TestBridgeDuplicatesAcrossPagesMerge lets the entry and a fragment declare the
// same bridge name with the same type: it is one value and one handler, so
// SetData/SetHandler reach both pages.
func TestStoreDuplicatesAcrossPages(t *testing.T) {
	dir := design(t, map[string]string{
		"Main.goi": `import Page "./Page.goi"
store Test { activePage string }
Window { Page {} }`,
		"Page.goi": `store Test { activePage string }
Column { }`,
	})
	if _, err := load(t, dir, "Main.goi"); err == nil || !strings.Contains(err.Error(), "already declared") {
		t.Fatalf("duplicate store: err = %v", err)
	}
}

func TestShapeDuplicatesAcrossPagesMerge(t *testing.T) {
	dir := design(t, map[string]string{
		"Main.goi": `import Page "./Page.goi"
Window { Page {} }`,
		"Page.goi": `Column {
	for _, row := range store.Test.rows {
		Text { text: row.id }
	}
}`,
		"Test.store.goi": `store Test { rows []row }
type row struct { id string }`,
	})
	tr, err := load(t, dir, "Main.goi")
	if err != nil {
		t.Fatal(err)
	}
	tr.SetStoreData("Test", "rows", []map[string]any{{"id": "one"}, {"id": "two"}})
	tr.ApplyExpressions()
	var texts []string
	for _, n := range tr.All() {
		if tx, ok := n.(*tree.Text); ok {
			texts = append(texts, tx.Text.Get())
		}
	}
	if strings.Join(texts, ",") != "one,two" {
		t.Fatalf("texts = %v", texts)
	}
}

func TestShapeDuplicateFieldsMustMatch(t *testing.T) {
	dir := design(t, map[string]string{
		"Main.goi": `import Page "./Page.goi"
store Test { rows []row }
type row struct { id string }
Window { Page {} }`,
		"Page.goi": `store Test { rows []row }
type row struct { id int }
Column { }`,
	})
	if _, err := load(t, dir, "Main.goi"); err == nil || !strings.Contains(err.Error(), "row type") {
		t.Fatalf("err = %v", err)
	}
}

// TestSetupsStayWithTheirFile keeps a setup block attached to the file that
// wrote it when imports are expanded into one design.
func TestSetupsStayWithTheirFile(t *testing.T) {
	dir := design(t, map[string]string{
		"Main.goi": `import Part "./Part.goi"

setup {
	var name = "main"
}

Window { Part { title: "x" } }`,
		"Part.goi": `props {
	title string
}

setup {
	var name = "part"
}

Column { Text { text: props.title } }`,
	})
	b, diag := Load(os.DirFS(dir), "Main.goi")
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	if len(b.File.Setups) != 2 {
		t.Fatalf("setups = %d, want one per file", len(b.File.Setups))
	}
	seen := map[string]bool{}
	for _, st := range b.File.Setups {
		seen[st.Src] = true
	}
	if !seen["Main.goi"] || !seen["Part.goi"] {
		t.Fatalf("setup sources = %v", seen)
	}
}

// TestCopyValueKeepsFieldPath keeps the fields a bridge value is walked through
// when an imported fragment's values are copied during expansion.
func TestCopyValueKeepsFieldPath(t *testing.T) {
	in := &syntax.Ref{ID: "store", Prop: "Test", Path: []string{"device", "Name"}}
	out, ok := copyValue(in).(*syntax.Ref)
	if !ok {
		t.Fatal("copyValue returned another value type")
	}
	if out.Text() != "store.Test.device.Name" {
		t.Fatalf("copy = %q", out.Text())
	}
	out.Path[0] = "Other"
	if in.Path[0] != "device" {
		t.Fatal("copy shares the path slice with the original")
	}
}

// TestNestedPropBecomesANestedReference turns `props.device.Name` into the
// caller's value followed by the same field, so a fragment reads inside the
// shape the caller passed.
func TestNestedPropBecomesANestedReference(t *testing.T) {
	dir := design(t, map[string]string{
		"Main.goi": `import Part "./Part.goi"

store Test {
	selectedDevice Device
}

type Device struct { Name string }

Window { Part { device: store.Test.selectedDevice } }`,
		"Part.goi": `props {
	device Device
}

type Device struct { Name string }

Column { Text { text: props.device.Name } }`,
	})
	b, diag := Load(os.DirFS(dir), "Main.goi")
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	var got string
	syntax.WalkElements(b.File.Root, func(e *syntax.Element) {
		if e.Name != "Text" {
			return
		}
		for _, p := range e.Props() {
			if p.Name != "text" {
				continue
			}
			if r, ok := p.Value.(*syntax.Ref); ok {
				got = r.Text()
			}
		}
	})
	if got != "store.Test.selectedDevice.Name" {
		t.Fatalf("text reference = %q", got)
	}
}

// TestWalkValueKeepsASetupName walks a value the caller names in its own setup
// block, which is not a bridge reference but still holds fields.
func TestWalkValueKeepsASetupName(t *testing.T) {
	got, _, diag := walkValue(
		&syntax.Ident{Val: "settings"},
		&syntax.Ref{ID: "props", Prop: "device", Path: []string{"Name", "ID"}},
		"Part.goi", "Main.goi", "Main.goi", nil)
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	ref, ok := got.(*syntax.Ref)
	if !ok || ref.Text() != "settings.Name.ID" {
		t.Fatalf("walked value = %#v", got)
	}
}

// TestPropHandlerIsAValue: a fragment can call a handler prop in a property,
// a condition and a range, not only in an event. The instance supplies a bridge
// handler, which the expansion points the calls at.
func TestPropHandlerIsAValue(t *testing.T) {
	dir := design(t, map[string]string{
		"Main.goi": `import Part "./Part.goi"
store Test { getTitle() string getRows() []string ready() bool }
Window { Part { title: store.Test.getTitle rows: store.Test.getRows ready: store.Test.ready } }`,
		"Part.goi": `props { title() string rows() []string ready() bool }
Column {
	Text { id: title text: props.title() }
	if props.ready() {
		Text { id: shown text: "shown" }
	}
	for _, v := range props.rows() {
		Text { text: v }
	}
}`,
	})
	tr, err := load(t, dir, "Main.goi")
	if err != nil {
		t.Fatal(err)
	}
	if err := tr.SetStoreHandler("Test.getTitle", func() string { return "T" }); err != nil {
		t.Fatal(err)
	}
	if err := tr.SetStoreHandler("Test.getRows", func() []string { return []string{"a"} }); err != nil {
		t.Fatal(err)
	}
	if err := tr.SetStoreHandler("Test.ready", func() bool { return true }); err != nil {
		t.Fatal(err)
	}
	tr.RefreshLoops()
	tr.ApplyExpressions()
	if n, ok := tr.ByID("title"); !ok {
		t.Fatal("no title")
	} else if v, _ := n.Base().PropValue("text"); v != "T" {
		t.Fatalf("title = %#v", v)
	}
	if n, ok := tr.ByID("shown"); !ok || !n.Base().Visible() {
		t.Fatal("the bool prop handler did not show the arm")
	}
	texts := 0
	for _, n := range tr.All() {
		if n.Kind() == "Text" {
			texts++
		}
	}
	if texts != 3 {
		t.Fatalf("texts = %d, want title, shown and the one row", texts)
	}
}

// TestSetupCallsAPropHandler: a fragment's setup calls a handler prop, and the
// instance's bridge handler runs with the arguments setup passes.
func TestSetupCallsAPropHandler(t *testing.T) {
	dir := design(t, map[string]string{
		"Main.goi": `import Part "./Part.goi"
store Test { onPick(id string) string }
Window { Part { onPick: store.Test.onPick } }`,
		"Part.goi": `props { onPick func(id string) string }
setup {
	func label() string { return props.onPick("x") }
}
Column { Text { id: label text: label() } }`,
	})
	b, diag := Load(os.DirFS(dir), "Main.goi")
	if !diag.Empty() {
		t.Fatal(diag)
	}
	scopes, err := setup.NewFile(b.File)
	if err != nil {
		t.Fatal(err)
	}
	tr, err := tree.Build(b.File, &tree.Hooks{Setup: scopes.For})
	if err != nil {
		t.Fatal(err)
	}
	scopes.Bind(tr)
	if err := tr.SetStoreHandler("Test.onPick", func(id string) string { return "P:" + id }); err != nil {
		t.Fatal(err)
	}
	tr.ApplyExpressions()
	n, ok := tr.ByID("label")
	if !ok {
		t.Fatal("no label")
	}
	if v, _ := n.Base().PropValue("text"); v != "P:x" {
		t.Fatalf("text = %#v", v)
	}
}

// TestSetupFunctionAsPropHandler: a fragment instance may pass a setup function
// as a handler prop, and both the fragment's design value and its setup call it
// in the caller's scope.
func TestSetupFunctionAsPropHandler(t *testing.T) {
	dir := design(t, map[string]string{
		"Main.goi": `import Part "./Part.goi"
setup {
	var got = ""
	func picked(id string) string { return "S:" + id }
	func pickedEvent(id string) { got = id }
}
Window { Part { onPick: picked onEvent: pickedEvent } Text { id: out text: got } }`,
		"Part.goi": `props { onPick func(id string) string onEvent func(id string) }
setup {
	func label() string { return props.onPick("setup") }
}
Column {
	Text { id: tag text: label() }
	Text { id: hit text: "x" onClick: func() { props.onEvent("event") } }
}`,
	})
	b, diag := Load(os.DirFS(dir), "Main.goi")
	if !diag.Empty() {
		t.Fatal(diag)
	}
	if _, vd := schema.ValidateEntry(b.File); !vd.Empty() {
		t.Fatalf("validate: %v", vd.FormatFiles("Main.goi", b.Sources["Main.goi"], b.Sources))
	}
	scopes, err := setup.NewFile(b.File)
	if err != nil {
		t.Fatal(err)
	}
	tr, err := tree.Build(b.File, &tree.Hooks{Setup: scopes.For})
	if err != nil {
		t.Fatal(err)
	}
	scopes.Bind(tr)
	tr.ApplyExpressions()
	tag, _ := tr.ByID("tag")
	if v, _ := tag.Base().PropValue("text"); v != "S:setup" {
		t.Fatalf("setup call = %#v", v)
	}
	hit, _ := tr.ByID("hit")
	hit.Base().Click.Emit(tree.ClickEvent{})
	tr.ApplyExpressions()
	out, _ := tr.ByID("out")
	if v, _ := out.Base().PropValue("text"); v != "event" {
		t.Fatalf("event call = %#v", v)
	}
}

// TestSetupFunctionValueAsPropHandler: a function-valued setup variable, not
// only a declared func, can be passed as a fragment's handler prop.
func TestSetupFunctionValueAsPropHandler(t *testing.T) {
	dir := design(t, map[string]string{
		"Main.goi": `import Part "./Part.goi"
setup {
	var picked = func(id string) string { return "V:" + id }
	var pickedEvent = func(id string) { last = id }
	var last = ""
}
Window { Part { onPick: picked onEvent: pickedEvent } Text { id: out text: last } }`,
		"Part.goi": `props { onPick func(id string) string onEvent func(id string) }
setup { func label() string { return props.onPick("setup") } }
Column {
	Text { id: tag text: label() }
	Text { id: hit text: "x" onClick: func() { props.onEvent("event") } }
}`,
	})
	b, diag := Load(os.DirFS(dir), "Main.goi")
	if !diag.Empty() {
		t.Fatal(diag)
	}
	if _, vd := schema.ValidateEntry(b.File); !vd.Empty() {
		t.Fatalf("validate: %v", vd.FormatFiles("Main.goi", b.Sources["Main.goi"], b.Sources))
	}
	scopes, err := setup.NewFile(b.File)
	if err != nil {
		t.Fatal(err)
	}
	tr, err := tree.Build(b.File, &tree.Hooks{Setup: scopes.For})
	if err != nil {
		t.Fatal(err)
	}
	scopes.Bind(tr)
	tr.ApplyExpressions()
	tag, _ := tr.ByID("tag")
	if v, _ := tag.Base().PropValue("text"); v != "V:setup" {
		t.Fatalf("setup call = %#v", v)
	}
	hit, _ := tr.ByID("hit")
	hit.Base().Click.Emit(tree.ClickEvent{})
	tr.ApplyExpressions()
	out, _ := tr.ByID("out")
	if v, _ := out.Base().PropValue("text"); v != "event" {
		t.Fatalf("event call = %#v", v)
	}
}

// TestHandlerPropSignature: a handler prop must match the passed setup
// function or bridge handler exactly, even when the fragment's calls would
// otherwise let a mismatched return type through.
func TestHandlerPropSignature(t *testing.T) {
	part := `props { onPick func(id string) string }
Column { Text { text: props.onPick("x") } }`
	bad := map[string]string{
		"Part.goi": part,
		"Main.goi": `import Part "./Part.goi"
setup { func wrong(n int) int { return n } }
Window { Part { onPick: wrong } }`,
	}
	dir := design(t, bad)
	b, diag := Load(os.DirFS(dir), "Main.goi")
	if diag.Empty() || !strings.Contains(diag.FormatFiles("Main.goi", b.Sources["Main.goi"], b.Sources), "takes func(id string) string") {
		t.Fatalf("diagnostics = %v", diag)
	}

	good := map[string]string{
		"Part.goi": part,
		"Main.goi": `import Part "./Part.goi"
setup { func picked(id string) string { return id } }
Window { Part { onPick: picked } }`,
	}
	dir = design(t, good)
	if _, diag := Load(os.DirFS(dir), "Main.goi"); !diag.Empty() {
		t.Fatalf("a matching handler was rejected: %v", diag)
	}
}

// TestLoadStoreReadsAGlobalStore: a *.store.goi file has no root, and its store
// is marked global so every page may read it.
func TestLoadStoreReadsAGlobalStore(t *testing.T) {
	fsys := fstest.MapFS{
		"Auth.store.goi": {Data: []byte(`store Auth {
	username string
	login    func()
}

type Post struct { title string }`)},
	}
	b, diag := LoadStore(fsys, "Auth.store.goi")
	if !diag.Empty() {
		t.Fatal(diag)
	}
	if b.File == nil || len(b.File.Stores) != 1 {
		t.Fatalf("stores = %+v", b.File)
	}
	st := b.File.Stores[0]
	if st.Name != "Auth" || !st.Global || st.Src != "Auth.store.goi" {
		t.Fatalf("store = %+v", st)
	}
	if len(b.File.Shapes) != 1 || b.File.Shapes[0].Name != "Post" {
		t.Fatalf("shapes = %+v", b.File.Shapes)
	}
}

// TestStoreFileNameMustMatch: the file name is part of the global store's
// identity, so a mismatch is reported with both spellings.
func TestStoreFileNameMustMatch(t *testing.T) {
	fsys := fstest.MapFS{
		"Auth.store.goi": {Data: []byte(`store Session { username string }`)},
	}
	_, diag := LoadStore(fsys, "Auth.store.goi")
	if diag.Empty() || !strings.Contains(diag.FormatFiles("Auth.store.goi", nil, nil), "must match the file name") {
		t.Fatalf("diag = %v", diag)
	}
}

// TestLocalStoreIsNotVisibleFromAnotherFile: a store declared in a page is
// visible to that page's elements, not to an imported fragment. A global
// *.store.goi file is the way to share one.
func TestLocalStoreIsNotVisibleFromAnotherFile(t *testing.T) {
	dir := design(t, map[string]string{
		"Main.goi": `import Page "./Page.goi"
store Local { title string }
Window { Page {} }`,
		"Page.goi": `Column { Text { text: store.Local.title } }`,
	})
	_, err := load(t, dir, "Main.goi")
	if err == nil || !strings.Contains(err.Error(), "local to Main.goi") {
		t.Fatalf("err = %v, want a local-store diagnostic", err)
	}
}

// TestSubstValueWalksCompositeValues: props inside a list, modifier, effect
// and shadow are still props; every wrapper must descend into its entries.
func TestSubstValueWalksCompositeValues(t *testing.T) {
	props := map[string]syntax.Value{
		"label": &syntax.String{Val: "ok"},
		"n":     &syntax.Number{Val: 7},
		"when":  &syntax.Bool{Val: true},
	}
	ref := func(name string) *syntax.Ref { return &syntax.Ref{ID: "props", Prop: name} }
	check := func(v syntax.Value) {
		t.Helper()
		got, changed, diag := substValue(v, props, "Part.goi", "Main.goi", "Main.goi", "", nil)
		if !diag.Empty() || !changed {
			t.Fatalf("%T: changed=%v diag=%v", v, changed, diag)
		}
		syntax.WalkValue(got, func(x syntax.Value) {
			if r, ok := x.(*syntax.Ref); ok && r.ID == "props" {
				t.Errorf("%T kept an unresolved %s", v, r.Text())
			}
		})
	}
	check(&syntax.List{Items: []syntax.Value{ref("label"), ref("n")}})
	check(&syntax.Modifier{Form: syntax.ModifierConditional, Entries: []syntax.ModifierEntry{{Key: "x", Cond: ref("when"), Value: ref("n")}}})
	check(&syntax.Effect{Name: "fly", Entries: []syntax.EffectEntry{{Key: "x", Value: ref("n")}}})
	check(&syntax.Shadow{Layers: []syntax.ShadowLayer{{Color: ref("label")}}})
}

// TestSlotLenInsideModifierDoesNotLeakBetweenInstances: the first instance's
// expansion must not rewrite the shared modifier AST for the second one.
func TestSlotLenInsideModifierDoesNotLeakBetweenInstances(t *testing.T) {
	dir := design(t, map[string]string{
		"Main.goi": `import Card "./Card.goi"
Window {
	Column {
		Card { Text {} }
		Card { Text {} Text {} }
	}
}`,
		"Card.goi": `Column {
	gap: responsive { base: len($children) }
	$children
}`,
	})
	b, diag := Load(os.DirFS(dir), "Main.goi")
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	if _, diag := schema.Validate(b.File); !diag.Empty() {
		t.Fatalf("validate: %v", diag)
	}
	var counts []float64
	syntax.WalkElements(b.File.Root, func(e *syntax.Element) {
		p := e.Prop("gap")
		if p == nil {
			return
		}
		mod, ok := p.Value.(*syntax.Modifier)
		if !ok || len(mod.Entries) == 0 {
			return
		}
		if n, ok := mod.Entries[0].Value.(*syntax.Number); ok {
			counts = append(counts, n.Val)
		}
	})
	if len(counts) != 2 || counts[0] != 1 || counts[1] != 2 {
		t.Fatalf("slot counts = %v, want [1 2]", counts)
	}
}

// TestIDScopeReachesModifierValues: an id reference inside a conditional block
// follows its instance's prefixed id.
func TestIDScopeReachesModifierValues(t *testing.T) {
	dir := design(t, map[string]string{
		"Main.goi": `import Card "./Card.goi"
Window {
	Card { id: first on: true }
}`,
		"Card.goi": `props { on bool }
Column {
	Text { id: label width: 10 }
	Text { width: conditional { props.on: label.width } }
}`,
	})
	b, diag := Load(os.DirFS(dir), "Main.goi")
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	if _, diag := schema.Validate(b.File); !diag.Empty() {
		t.Fatalf("validate: %v", diag)
	}
	var found bool
	syntax.WalkElements(b.File.Root, func(e *syntax.Element) {
		if e.Name != "Text" {
			return
		}
		p := e.Prop("width")
		if p == nil {
			return
		}
		mod, ok := p.Value.(*syntax.Modifier)
		if !ok || len(mod.Entries) == 0 {
			return
		}
		if ref, ok := mod.Entries[0].Value.(*syntax.Ref); ok {
			if ref.ID != "first.label" {
				t.Errorf("scoped ref = %q, want first.label", ref.Text())
			}
			found = true
		}
	})
	if !found {
		t.Fatal("conditional ref was not rewritten or not found")
	}
}
