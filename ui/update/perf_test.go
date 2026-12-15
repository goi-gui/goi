package update

import (
	"crypto/ed25519"
	"crypto/rand"
	"testing"
)

func BenchmarkFeature_UpdateSecurity(b *testing.B) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		b.Fatal(err)
	}
	m := Manifest{
		Version: "2.1.0",
		Assets: map[string]Asset{
			"linux-amd64":  {URL: "https://example.com/app", SHA256: "abc", Size: 12345},
			"darwin-arm64": {URL: "https://example.com/app-mac", SHA256: "def", Size: 12345},
		},
		Channels: map[string]Channel{
			"beta": {Version: "2.2.0-beta.1", Assets: map[string]Asset{"linux-amd64": {URL: "https://example.com/beta", SHA256: "ghi", Size: 12345}}},
		},
	}
	if err := SignManifest(&m, priv); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if err := VerifyManifest(m, pub); err != nil {
			b.Fatal(err)
		}
		if _, err := CompareVersions("v2.2.0-beta.1", "2.1.0"); err != nil {
			b.Fatal(err)
		}
		if _, err := CompareVersions("2.1.0", "2.1.0"); err != nil {
			b.Fatal(err)
		}
		if _, _, _, _, err := resolveManifestChannel(m, "beta"); err != nil {
			b.Fatal(err)
		}
		if _, _, _, _, err := resolveManifestChannel(m, "stable"); err != nil {
			b.Fatal(err)
		}
	}
}
