// Command seed-demo applies scripts/seed_demo.sql through pgx without requiring
// the psql client. Used by scripts/seed_demo.sh as a fallback.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/dhinesh2411/hackbot/internal/database"
)

func main() {
	file := flag.String("file", "scripts/seed_demo.sql", "seed SQL file")
	flag.Parse()
	dsn := os.Getenv("HACKBOT_DATABASE_URL")
	if dsn == "" {
		fmt.Fprintln(os.Stderr, "HACKBOT_DATABASE_URL is required")
		os.Exit(1)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool, err := database.Open(ctx, dsn)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer pool.Close()
	if err := requireSchema(ctx, pool); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	raw, err := os.ReadFile(*file)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	conn, err := pool.Acquire(ctx)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer conn.Release()
	// Simple protocol is required for the DO block / multi-statement file.
	results, err := conn.Conn().PgConn().Exec(ctx, string(raw)).ReadAll()
	if err != nil {
		fmt.Fprintln(os.Stderr, "seed:", err)
		os.Exit(1)
	}
	for _, r := range results {
		if r.Err != nil {
			fmt.Fprintln(os.Stderr, "seed:", r.Err)
			os.Exit(1)
		}
	}
	fmt.Println("DEMO data applied.")
}

func requireSchema(ctx context.Context, pool *pgxpool.Pool) error {
	var tasks, taskErr, sessionProfile bool
	if err := pool.QueryRow(ctx, `SELECT to_regclass('public.tasks') IS NOT NULL`).Scan(&tasks); err != nil {
		return err
	}
	if !tasks {
		return fmt.Errorf("Hackbot schema not found; start the server/migrations first")
	}
	if err := pool.QueryRow(ctx, `SELECT EXISTS (
		SELECT 1 FROM information_schema.columns
		WHERE table_name='tasks' AND column_name='error')`).Scan(&taskErr); err != nil {
		return err
	}
	if err := pool.QueryRow(ctx, `SELECT EXISTS (
		SELECT 1 FROM information_schema.columns
		WHERE table_name='sessions' AND column_name='llm_profile_id')`).Scan(&sessionProfile); err != nil {
		return err
	}
	if !taskErr || !sessionProfile {
		return fmt.Errorf("phase-4 migration 0008 is not applied; start the server/migrations first")
	}
	return nil
}
