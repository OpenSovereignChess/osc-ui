// Command legacy-dry-run checks legacy game conversion without modifying SQLite.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/opensovereignchess/osc-ui/apps/server/internal/storage"
)

func main() {
	path := flag.String("db", os.Getenv("OSC_DB_PATH"), "existing SQLite database path (required; opened read-only)")
	flag.Parse()
	os.Exit(run(context.Background(), *path, os.Stdout, os.Stderr))
}

func run(ctx context.Context, path string, out, stderr io.Writer) int {
	report, err := storage.DryRunLegacyConversion(ctx, path)
	if err != nil {
		fmt.Fprintf(stderr, "dry run failed: %v\n", err)
		return 1
	}
	fmt.Fprintf(out, "Schema version: %d\n", report.SchemaVersion)
	if report.SchemaVersion == 2 {
		fmt.Fprintln(out, "Already schema 2; startup will not run legacy conversion. No changes made.")
		return 0
	}
	if report.SchemaVersion == 3 {
		fmt.Fprintln(out, "Already schema 3; startup will not run legacy conversion. No changes made.")
		return 0
	}
	for _, game := range report.Games {
		if game.Error != "" {
			fmt.Fprintf(out, "FAIL %s (will be deleted at startup): %s\n", game.RoomCode, game.Error)
		} else {
			fmt.Fprintf(out, "OK   %s: %d moves\n", game.RoomCode, game.Moves)
		}
	}
	if err := report.Err(); err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	fmt.Fprintf(out, "Ready: %d games can migrate to schema 2. No changes made.\n", len(report.Games))
	return 0
}
