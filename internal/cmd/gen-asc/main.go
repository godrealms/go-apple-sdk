// Command gen-asc generates Go code for the App Store Connect API from
// Apple's vendored OpenAPI specification.
//
// This binary is internal tooling, not part of the public SDK surface:
// users of github.com/godrealms/go-apple-sdk/v2 never need to run it. It
// is invoked by maintainers via `go run ./internal/cmd/gen-asc` or the
// eventual `make gen` target.
//
// Phase 6.1 scope: parse the vendored spec into an intermediate
// representation (IR) and dump that IR as JSON, or print a human-
// readable resource table. No Go code is generated yet — that arrives
// in Phase 6.2 and later.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"text/tabwriter"
	"time"

	"github.com/godrealms/go-apple-sdk/v2/internal/cmd/gen-asc/ir"
	"github.com/godrealms/go-apple-sdk/v2/internal/cmd/gen-asc/parser"
	"github.com/godrealms/go-apple-sdk/v2/internal/cmd/gen-asc/render"
	"github.com/godrealms/go-apple-sdk/v2/internal/cmd/gen-asc/skip"
	"github.com/godrealms/go-apple-sdk/v2/internal/cmd/gen-asc/spec"
)

func main() {
	log.SetFlags(0)
	log.SetPrefix("gen-asc: ")

	var (
		mode      = flag.String("mode", "list", "one of: list, dump-ir, gen")
		skipPath  = flag.String("skip", defaultSkipPath(), "path to skip.txt")
		applySkip = flag.Bool("apply-skip", true, "filter out hand-written resources")
		pretty    = flag.Bool("pretty", true, "pretty-print JSON output")
		outDir    = flag.String("out", defaultOutDir(), "output directory for -mode=gen")
		only      = flag.String("only", "", "optional single resource name for incremental -mode=gen")
		dryRun    = flag.Bool("dry-run", false, "render in memory without writing files")
	)
	flag.Parse()

	doc, err := loadIR(*skipPath, *applySkip)
	if err != nil {
		log.Fatalf("load IR: %v", err)
	}

	switch *mode {
	case "list":
		printTable(doc, *applySkip)
	case "dump-ir":
		printJSON(doc, *pretty)
	case "gen":
		files, err := render.RenderAll(doc, render.Config{
			OutDir: *outDir,
			Only:   *only,
			DryRun: *dryRun,
		})
		if err != nil {
			log.Fatalf("gen: %v", err)
		}
		if *dryRun {
			log.Printf("dry-run: rendered %d files (%d schemas, %d resources)", len(files), len(doc.Schemas), len(doc.Resources))
		} else {
			log.Printf("wrote %d files to %s (%d schemas, %d resources)", len(files), *outDir, len(doc.Schemas), len(doc.Resources))
		}
	default:
		log.Fatalf("unknown -mode %q (want: list, dump-ir, gen)", *mode)
	}
}

func loadIR(skipPath string, applySkip bool) (*ir.Document, error) {
	var opts []parser.Option
	if applySkip {
		set, err := skip.Load(skipPath)
		if err != nil {
			return nil, fmt.Errorf("load skip: %w", err)
		}
		opts = append(opts, parser.WithSkipSet(set))
	}
	doc, err := parser.Parse(spec.File, opts...)
	if err != nil {
		return nil, err
	}
	doc.Metadata = ir.Metadata{
		SpecVersion: spec.SpecVersion,
		SpecSHA256:  spec.SpecSHA256,
		SpecSource:  spec.SpecSource,
		GeneratedAt: time.Now().UTC().Format(time.RFC3339),
	}
	return doc, nil
}

func printJSON(doc *ir.Document, pretty bool) {
	enc := json.NewEncoder(os.Stdout)
	if pretty {
		enc.SetIndent("", "  ")
	}
	if err := enc.Encode(doc); err != nil {
		log.Fatalf("encode: %v", err)
	}
}

func printTable(doc *ir.Document, skipApplied bool) {
	tw := tabwriter.NewWriter(os.Stdout, 0, 2, 2, ' ', 0)
	defer tw.Flush()
	fmt.Fprintf(tw, "RESOURCE\tGO NAME\tOPERATIONS\n")
	// Deterministic output.
	sort.SliceStable(doc.Resources, func(i, j int) bool {
		return doc.Resources[i].APIName < doc.Resources[j].APIName
	})
	for _, r := range doc.Resources {
		fmt.Fprintf(tw, "%s\t%s\t%d\n", r.APIName, r.Name, len(r.Operations))
	}
	skipNote := "no skip"
	if skipApplied {
		skipNote = "skip applied"
	}
	fmt.Fprintf(tw, "\nTotal: %d resources (%s).\n", len(doc.Resources), skipNote)
}

// defaultSkipPath resolves skip.txt from the repo root when present, or
// relative to this source file so `go run` works from any working directory.
func defaultSkipPath() string {
	rel := filepath.Join("internal", "cmd", "gen-asc", "skip", "skip.txt")
	if _, err := os.Stat(rel); err == nil {
		return rel
	}
	if _, file, _, ok := runtime.Caller(0); ok {
		candidate := filepath.Join(filepath.Dir(file), "skip", "skip.txt")
		if _, err := os.Stat(candidate); err == nil {
			return candidate
		}
	}
	return rel
}

func defaultOutDir() string {
	const rel = "app-store-connect"
	if info, err := os.Stat(rel); err == nil && info.IsDir() {
		return rel
	}
	if _, file, _, ok := runtime.Caller(0); ok {
		// internal/cmd/gen-asc/main.go -> repo root -> app-store-connect
		candidate := filepath.Join(filepath.Dir(file), "..", "..", "..", rel)
		if info, err := os.Stat(candidate); err == nil && info.IsDir() {
			return candidate
		}
	}
	return rel
}
