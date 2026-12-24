//go:build !js && !wasip1

package main

import (
	"encoding/base64"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/goi-gui/goi/internal/asset"
	"github.com/goi-gui/goi/internal/schema"
	"github.com/goi-gui/goi/internal/setupcompile"
	"github.com/goi-gui/goi/internal/syntax"
)

type compiledDesign struct {
	name string
	data string
	file *syntax.File
}

func prepareDesignCodegenDetailed(moduleDir, entrypoint, assetsDir string) (int, []string, error) {
	assetsAbs := resolvePath(moduleDir, assetsDir)
	designs, err := compileDesignAssets(assetsAbs)
	if err != nil {
		return 0, nil, err
	}
	cmdDir := resolvePath(moduleDir, entrypoint)
	genFile := filepath.Join(cmdDir, "goi_design_gen.go")
	setupFile := filepath.Join(cmdDir, "goi_setup_gen.go")
	setupDir := filepath.Join(moduleDir, "goi_gen_setup")
	for _, file := range []string{genFile, setupFile} {
		if err := checkGeneratedFile(file, buildGeneratedMark); err != nil {
			return 0, nil, err
		}
	}
	if info, err := os.Stat(setupDir); err == nil && !info.IsDir() {
		return 0, nil, fmt.Errorf("%s is not a directory", setupDir)
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return 0, nil, err
	}

	type setupProgram struct {
		src    string
		source string
	}
	seenSetup := map[string]bool{}
	var setupPrograms []setupProgram
	var unsupported []string
	for _, d := range designs {
		if d.file == nil {
			continue
		}
		programs, skipped, err := setupcompile.CompilePrograms(d.file)
		if err != nil {
			return 0, nil, err
		}
		unsupported = append(unsupported, skipped...)
		for _, prog := range programs {
			if seenSetup[prog.Src] {
				continue
			}
			seenSetup[prog.Src] = true
			setupPrograms = append(setupPrograms, setupProgram{src: prog.Src, source: prog.Source})
		}
	}

	var b strings.Builder
	b.WriteString(buildGeneratedMark + "\n\n//go:build goi_compiled\n\npackage main\n")
	if len(designs) > 0 {
		b.WriteString("\nimport \"github.com/goi-gui/goi/ui\"\n\nfunc init() {\n")
		for _, d := range designs {
			fmt.Fprintf(&b, "\tui.RegisterCompiledDesign(%s, %s)\n", strconv.Quote(d.name), strconv.Quote(d.data))
		}
		b.WriteString("}\n")
	}
	if err := writeGeneratedFile(genFile, b.String(), buildGeneratedMark, 0o644); err != nil {
		return 0, nil, err
	}

	var imports strings.Builder
	imports.WriteString(buildGeneratedMark + "\n\n//go:build goi_compiled && goi_compiled_setup\n\npackage main\n")
	keep := map[string]bool{}
	if len(setupPrograms) > 0 {
		module, err := modulePath(moduleDir)
		if err != nil {
			return 0, nil, err
		}
		imports.WriteString("\nimport (\n")
		for i, prog := range setupPrograms {
			name := fmt.Sprintf("p%d", i)
			keep[name] = true
			dir := filepath.Join(setupDir, name)
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return 0, nil, err
			}
			source := addBuildTag(prog.source, "goi_compiled_setup")
			if err := writeGeneratedFile(filepath.Join(dir, "setup.go"), source, buildGeneratedMark, 0o644); err != nil {
				return 0, nil, err
			}
			fmt.Fprintf(&imports, "\t_ %s\n", strconv.Quote(module+"/goi_gen_setup/"+name))
		}
		imports.WriteString(")\n")
	}
	if err := writeGeneratedFile(setupFile, imports.String(), buildGeneratedMark, 0o644); err != nil {
		return 0, nil, err
	}
	// Drop setup packages a previous build generated that are no longer used.
	// The directory itself stays, so a project that ever needed it reuses it;
	// a package without the generated mark belongs to the project, so keep it.
	if entries, err := os.ReadDir(setupDir); err == nil {
		for _, e := range entries {
			if !e.IsDir() || keep[e.Name()] || !strings.HasPrefix(e.Name(), "p") {
				continue
			}
			dir := filepath.Join(setupDir, e.Name())
			if !hasGeneratedMark(filepath.Join(dir, "setup.go"), buildGeneratedMark) {
				continue
			}
			_ = os.RemoveAll(dir)
		}
	}
	return len(designs), unsupported, nil
}

func compileDesignAssets(assetsAbs string) ([]compiledDesign, error) {
	var names []string
	err := filepath.WalkDir(assetsAbs, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() || !strings.HasSuffix(strings.ToLower(entry.Name()), ".goi") {
			return nil
		}
		rel, err := filepath.Rel(assetsAbs, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if strings.HasSuffix(rel, ".store.goi") {
			return nil
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		f, _ := syntax.ParseNamed(src, rel)
		if f != nil && f.Root != nil && f.Root.Name != "Window" {
			return nil
		}
		names = append(names, rel)
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(names)
	fsys := os.DirFS(assetsAbs)
	out := make([]compiledDesign, 0, len(names))
	for _, name := range names {
		b, diag := asset.Load(fsys, name)
		if !diag.Empty() {
			return nil, errors.New(diag.FormatFiles(name, b.Sources[name], b.Sources))
		}
		if b.File == nil || b.File.Root == nil || b.File.Root.Name != "Window" {
			continue
		}
		if _, diag := schema.ValidateEntry(b.File); !diag.Empty() {
			return nil, errors.New(diag.FormatFiles(name, b.Sources[name], b.Sources))
		}
		if diag := schema.InlineDiagnostics(b.File); !diag.Empty() {
			return nil, errors.New(diag.FormatFiles(name, b.Sources[name], b.Sources))
		}
		raw, err := asset.EncodeCompiledBundle(b)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		out = append(out, compiledDesign{name: name, data: base64.StdEncoding.EncodeToString(raw), file: b.File})
	}
	return out, nil
}

func appendBuildTag(tags []string, tag string) []string {
	for _, t := range tags {
		if t == tag {
			return tags
		}
	}
	return append(tags, tag)
}
