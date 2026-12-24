// Command board-shadow never starts a Worker, scheduler, runner or web server.
package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"time"

	"app/internal/shadow"
)

func run(ctx context.Context) (shadow.Report, error) {
	path := flag.String("file", "", "local sealed .sqlite database")
	name := flag.String("workspace", "", "stable shadow- label required for import")
	verify := flag.Bool("verify", false, "verify a sealed database without connecting to PostgreSQL")
	copyTo := flag.String("copy-to", "", "verify and restore to a new .sqlite file without connecting to PostgreSQL")
	flag.Parse()
	if *path == "" || flag.NArg() != 0 || (*verify && *copyTo != "") {
		return shadow.Report{}, errors.New("choose one operation and a local file")
	}
	if *verify {
		return shadow.Verify(ctx, *path)
	}
	if *copyTo != "" {
		return shadow.Copy(ctx, *path, *copyTo)
	}
	dsn := os.Getenv("BOARD_SHADOW_DSN")
	if !strings.HasPrefix(dsn, "postgres://") && !strings.HasPrefix(dsn, "postgresql://") {
		return shadow.Report{}, errors.New("set the dedicated read-only BOARD_SHADOW_DSN")
	}
	pg, err := sql.Open("pgx", dsn)
	if err != nil {
		return shadow.Report{}, errors.New("cannot open PostgreSQL source")
	}
	defer pg.Close()
	return shadow.Reconcile(ctx, pg, *path, *name)
}
func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	ctx, stop := context.WithTimeout(ctx, 20*time.Minute)
	defer stop()
	report, err := run(ctx)
	if err != nil {
		fmt.Fprintln(os.Stderr, "Shadow rehearsal stopped.", err)
		os.Exit(1)
	}
	if err = json.NewEncoder(os.Stdout).Encode(report); err != nil {
		os.Exit(1)
	}
}
