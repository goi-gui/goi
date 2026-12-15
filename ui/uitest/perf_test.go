package uitest

import (
	"testing"
)

const perfDesign = `Window {
	background: theme.surface
	Column {
		padding: 16
		spacing: 12
		Text { id: title text: "Performance Workspace" role: titleMedium }
		Row { spacing: 8
			Button { id: save label: "Save" variant: filled width: 120 height: 40 }
			Button { id: cancel label: "Cancel" variant: outlined width: 120 height: 40 }
			TextField { id: name label: "Name" text: "Kaan" width: 220 }
		}
		ListItem { label: "Alpha" leadingIcon: "star" trailingIcon: "chevron_right" }
		ListItem { label: "Beta" leadingIcon: "folder" }
		ListItem { label: "Gamma" supporting: "supporting text" }
		Switch { label: "Enabled" checked: true }
		Slider { value: 40 width: 280 }
		LinearProgress { value: 0.6 width: 280 }
	}
}`

func BenchmarkFeature_UITestSnapshot(b *testing.B) {
	src := []byte(perfDesign)
	b.ReportAllocs()
	b.ResetTimer()
	var sink int
	for i := 0; i < b.N; i++ {
		s, err := Build(src, 480, 560)
		if err != nil {
			b.Fatal(err)
		}
		_ = s.DisplayList()
		out := s.String()
		sink += len(out)
	}
	_ = sink
}
