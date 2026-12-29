package postgres

import (
	"context"
	"database/sql"
	"io"
	"knock-fm/internal/domain"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	_ "github.com/lib/pq"
)

// Runs against a throwaway database, e.g.
//
//	podman run --rm -e POSTGRES_PASSWORD=x -p 55432:5432 postgres:15-alpine
//	TEST_DATABASE_URL='postgresql://postgres:x@localhost:55432/postgres?sslmode=disable' go test ./internal/repository/postgres
func TestExtractionQueue(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	db, err := sql.Open("postgres", url)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	if err := RunMigrations(db, logger); err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	repo := NewKnokRepository(db, logger)
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.Exec(query, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO servers (id, name) VALUES ('queue-test', 'x') ON CONFLICT DO NOTHING`)
	defer exec(`DELETE FROM servers WHERE id = 'queue-test'`)

	knok := &domain.Knok{
		ID: uuid.New(), ServerID: "queue-test", URL: "https://q.test/1", CanonicalURL: "https://q.test/1",
		Platform: "unknown", DiscordMessageID: "1", DiscordChannelID: "1",
		ExtractionStatus: domain.ExtractionStatusPending, PostedAt: time.Now(), CreatedAt: time.Now(),
	}
	if err := repo.Create(ctx, knok); err != nil {
		t.Fatal(err)
	}

	// claim asserts whether our knok is handed out, and on which attempt (0 = not)
	claim := func(step string, wantAttempt int) {
		t.Helper()
		got, err := repo.ClaimNextExtraction(ctx, time.Minute)
		if err != nil {
			t.Fatalf("%s: %v", step, err)
		}
		attempt := 0
		if got != nil {
			attempt = got.Attempts
		}
		if attempt != wantAttempt {
			t.Fatalf("%s: got attempt %d, want %d", step, attempt, wantAttempt)
		}
	}

	claim("new knok", 1)
	claim("already claimed", 0)
	exec(`UPDATE knoks SET locked_until = NOW() - INTERVAL '1 second' WHERE id = $1`, knok.ID)
	claim("worker died, claim lapsed", 2)

	if err := repo.RetryExtraction(ctx, knok.ID, "boom", time.Hour); err != nil {
		t.Fatal(err)
	}
	claim("backing off", 0)
	exec(`UPDATE knoks SET next_attempt_at = NOW() WHERE id = $1`, knok.ID)
	claim("backoff over", 3)

	// A refresh during extraction wins over the outcome of the running job
	if err := repo.QueueExtraction(ctx, knok.ID); err != nil {
		t.Fatal(err)
	}
	if err := repo.RetryExtraction(ctx, knok.ID, "stale", time.Hour); err != nil {
		t.Fatal(err)
	}
	claim("refreshed", 1)
}
