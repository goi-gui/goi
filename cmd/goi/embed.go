//go:build !js && !wasip1

package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

func assetsSource(excludeDesigns bool, assetsAbs string) (string, error) {
	var b strings.Builder
	b.WriteString(buildGeneratedMark + "\n\n//go:build goi_embed\n\npackage goiassets\n\nimport \"embed\"\n\n")
	if !excludeDesigns {
		b.WriteString("//go:embed all:*\n")
	} else {
		var patterns []string
		err := filepath.WalkDir(assetsAbs, func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.IsDir() {
				return nil
			}
			rel, err := filepath.Rel(assetsAbs, path)
			if err != nil {
				return err
			}
			rel = filepath.ToSlash(rel)
			if rel == "goi_embed_gen.go" || strings.HasSuffix(strings.ToLower(rel), ".goi") {
				return nil
			}
			patterns = append(patterns, embedPattern(rel))
			return nil
		})
		if err != nil {
			return "", err
		}
		for _, pat := range patterns {
			b.WriteString("//go:embed ")
			b.WriteString(pat)
			b.WriteByte('\n')
		}
	}
	b.WriteString("var FS embed.FS\n")
	return b.String(), nil
}

func embedPattern(rel string) string {
	hidden := false
	for _, part := range strings.Split(rel, "/") {
		if strings.HasPrefix(part, ".") || strings.HasPrefix(part, "_") {
			hidden = true
			break
		}
	}
	if strings.ContainsAny(rel, " \t\"") {
		if hidden {
			return "all:" + strconv.Quote(rel)
		}
		return strconv.Quote(rel)
	}
	if hidden {
		return "all:" + rel
	}
	return rel
}

// prepareEmbed writes one small Go file inside the assets directory and one in
// the entrypoint package. The first declares the go:embed for the whole assets
// tree; the second registers it with ui in an init function. A release build
// that compiled designs skips .goi files and keeps only runtime assets. The
// files stay on disk, marked with the goi_embed build tag, so repeated builds
// only rewrite them when their content changes.
func prepareEmbed(moduleDir, entrypoint, assetsDir string, excludeDesigns bool) error {
	assetsAbs := resolvePath(moduleDir, assetsDir)
	if sameDir(assetsAbs, moduleDir) {
		return errors.New("goi build needs the assets directory below the project root")
	}
	rel, err := filepath.Rel(moduleDir, assetsAbs)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return fmt.Errorf("assets directory %s is outside the project", assetsDir)
	}
	module, err := modulePath(moduleDir)
	if err != nil {
		return err
	}
	if _, err := os.Stat(assetsAbs); err != nil {
		return fmt.Errorf("assets directory %s: %w", assetsDir, err)
	}

	assetsFile := filepath.Join(assetsAbs, "goi_embed_gen.go")
	cmdFile := filepath.Join(resolvePath(moduleDir, entrypoint), "goi_embed_gen.go")
	for _, file := range []string{assetsFile, cmdFile} {
		if err := checkGeneratedFile(file, buildGeneratedMark); err != nil {
			return err
		}
	}
	assetsGen, err := assetsSource(excludeDesigns, assetsAbs)
	if err != nil {
		return err
	}

	cmdSource := fmt.Sprintf(`%s

//go:build goi_embed

package main

import (
	"github.com/goi-gui/goi/ui"
	goiassets %q
)

func init() { ui.RegisterAssets(goiassets.FS) }
`, buildGeneratedMark, module+"/"+filepath.ToSlash(rel))

	if err := writeFileIfChanged(assetsFile, assetsGen, 0o644); err != nil {
		return err
	}
	return writeFileIfChanged(cmdFile, cmdSource, 0o644)
}

func resolvePath(base, path string) string {
	if filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(base, path)
}

func sameDir(a, b string) bool {
	aa, err := filepath.Abs(a)
	if err != nil {
		return false
	}
	bb, err := filepath.Abs(b)
	if err != nil {
		return false
	}
	return filepath.Clean(aa) == filepath.Clean(bb)
}

// modulePath is the module line of go.mod, without quotes.
func modulePath(dir string) (string, error) {
	b, err := os.ReadFile(filepath.Join(dir, "go.mod"))
	if err != nil {
		return "", err
	}
	for _, line := range strings.Split(string(b), "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 && fields[0] == "module" {
			return strings.Trim(fields[1], `"`), nil
		}
	}
	return "", errors.New("go.mod has no module line")
}
