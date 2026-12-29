package postgres

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"knock-fm/internal/domain"
	"log/slog"
	"math/rand"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
)

const knokColumns = `id, server_id, url, canonical_url, platform, title,
		   discord_message_id, discord_channel_id,
		   message_content, metadata, extraction_status, posted_at,
		   created_at, updated_at, is_knockermix, attempts`

const knokSelectFields = `
	SELECT ` + knokColumns + `
	FROM knoks`

// visible matches knoks fit to show: extracted at least once. Checking the title
// too keeps a knok on the site while a refresh of it is queued or retrying.
const visible = `(extraction_status = 'complete' OR title IS NOT NULL)`

// KnokRepository implements the domain.KnokRepository interface using PostgreSQL
type KnokRepository struct {
	db     *sql.DB
	logger *slog.Logger
}

// NewKnokRepository creates a new PostgreSQL knok repository
func NewKnokRepository(db *sql.DB, logger *slog.Logger) *KnokRepository {
	return &KnokRepository{
		db:     db,
		logger: logger,
	}
}

// sanitizeSearchQuery escapes special tsquery characters and prepares for prefix search
func (r *KnokRepository) sanitizeSearchQuery(query string) string {
	// Remove leading/trailing whitespace
	query = strings.TrimSpace(query)
	if query == "" {
		return ""
	}

	// Escape special tsquery characters: & | ! ( ) : *
	// Replace with spaces to avoid breaking the query
	specialChars := regexp.MustCompile(`[&|!():*]`)
	query = specialChars.ReplaceAllString(query, " ")

	// Replace multiple spaces with single space
	multiSpace := regexp.MustCompile(`\s+`)
	query = multiSpace.ReplaceAllString(query, " ")

	// Split into words and join with :* for prefix matching
	words := strings.Fields(query)
	if len(words) == 0 {
		return ""
	}

	// Add :* suffix to each word for prefix matching, then join with & (AND)
	var prefixWords []string
	for _, word := range words {
		if word != "" {
			prefixWords = append(prefixWords, word+":*")
		}
	}

	return strings.Join(prefixWords, " & ")
}

// scanKnokRow scans a database row into a Knok struct and handles nullable fields
func (r *KnokRepository) scanKnokRow(scanner interface{ Scan(...interface{}) error }) (*domain.Knok, error) {
	knok := &domain.Knok{}
	var title, messageContent sql.NullString
	var updatedAt sql.NullTime
	var metadataBytes []byte

	err := scanner.Scan(
		&knok.ID,
		&knok.ServerID,
		&knok.URL,
		&knok.CanonicalURL,
		&knok.Platform,
		&title,
		&knok.DiscordMessageID,
		&knok.DiscordChannelID,
		&messageContent,
		&metadataBytes,
		&knok.ExtractionStatus,
		&knok.PostedAt,
		&knok.CreatedAt,
		&updatedAt,
		&knok.IsKnockermix,
		&knok.Attempts,
	)
	if err != nil {
		return nil, err
	}

	r.processNullableFields(knok, title, messageContent, updatedAt)
	if err := r.processMetadata(knok, metadataBytes); err != nil {
		return nil, err
	}

	return knok, nil
}

// processNullableFields handles nullable string and time fields
func (r *KnokRepository) processNullableFields(knok *domain.Knok, title, messageContent sql.NullString, updatedAt sql.NullTime) {
	if title.Valid {
		knok.Title = &title.String
	}
	if messageContent.Valid {
		knok.MessageContent = &messageContent.String
	}
	if updatedAt.Valid {
		knok.UpdatedAt = &updatedAt.Time
	}
}

// processMetadata unmarshals JSONB metadata into the knok struct
func (r *KnokRepository) processMetadata(knok *domain.Knok, metadataBytes []byte) error {
	if len(metadataBytes) > 0 {
		var metadata map[string]interface{}
		if err := json.Unmarshal(metadataBytes, &metadata); err != nil {
			r.logger.Warn("Failed to unmarshal knok metadata", "error", err, "knok_id", knok.ID)
			knok.Metadata = make(map[string]interface{})
		} else {
			knok.Metadata = metadata
		}
	} else {
		knok.Metadata = make(map[string]interface{})
	}
	return nil
}

// Uses Postgres random query ability to get a random knok row
func (r *KnokRepository) GetRandom(ctx context.Context, knockermixOnly bool) (*domain.Knok, error) {
	// First get total completed knoks count
	var count int
	countQuery := "SELECT COUNT(*) FROM knoks WHERE " + visible + " AND (NOT $1::boolean OR is_knockermix)"
	err := r.db.QueryRowContext(ctx, countQuery, knockermixOnly).Scan(&count)
	if err != nil {
		r.logger.Error("Failed to count knoks", "error", err)
		return nil, fmt.Errorf("failed to count knoks: %w", err)
	}

	if count == 0 {
		return nil, sql.ErrNoRows
	}

	// Generate random offset
	offset := rand.Intn(count)

	query := knokSelectFields + `
		WHERE ` + visible + ` AND (NOT $1::boolean OR is_knockermix)
		OFFSET $2 LIMIT 1`
	row := r.db.QueryRowContext(ctx, query, knockermixOnly, offset)

	knok, err := r.scanKnokRow(row)
	if err != nil {
		if err == sql.ErrNoRows {
			r.logger.Debug("No knoks to randomly choose")
			return nil, sql.ErrNoRows
		}
		r.logger.Error("Failed to query random knok", "error", err)
		return nil, fmt.Errorf("failed to query knok: %w", err)
	}

	r.logger.Debug("Knok found", "knok_id", knok.ID, "url", knok.URL)
	return knok, nil
}

// GetByID retrieves a knok by its UUID
func (r *KnokRepository) GetByID(ctx context.Context, id uuid.UUID) (*domain.Knok, error) {
	query := knokSelectFields + `
		WHERE id = $1`

	row := r.db.QueryRowContext(ctx, query, id)

	knok, err := r.scanKnokRow(row)
	if err != nil {
		if err == sql.ErrNoRows {
			r.logger.Debug("Knok not found", "knok_id", id)
			return nil, sql.ErrNoRows
		}
		r.logger.Error("Failed to query knok", "error", err, "knok_id", id)
		return nil, fmt.Errorf("failed to query knok: %w", err)
	}

	r.logger.Debug("Knok found", "knok_id", id, "url", knok.URL)
	return knok, nil
}

// GetByDiscordMessage retrieves a knok by Discord message ID
func (r *KnokRepository) GetByDiscordMessage(ctx context.Context, messageID string) (*domain.Knok, error) {
	query := knokSelectFields + `
		WHERE discord_message_id = $1`

	row := r.db.QueryRowContext(ctx, query, messageID)

	knok, err := r.scanKnokRow(row)
	if err != nil {
		if err == sql.ErrNoRows {
			r.logger.Debug("Knok not found by message ID", "message_id", messageID)
			return nil, sql.ErrNoRows
		}
		r.logger.Error("Failed to query knok by message ID", "error", err, "message_id", messageID)
		return nil, fmt.Errorf("failed to query knok by message ID: %w", err)
	}

	r.logger.Debug("Knok found by message ID", "message_id", messageID, "knok_id", knok.ID)
	return knok, nil
}

// Search performs full-text search on knoks within a server with cursor pagination
func (r *KnokRepository) Search(ctx context.Context, searchQuery string, knockermixOnly bool, cursor *time.Time, limit int) ([]*domain.Knok, error) {
	r.logger.Info("Search called", "query", searchQuery, "cursor", cursor, "limit", limit)

	// Sanitize and prepare the search query for prefix matching
	sanitizedQuery := r.sanitizeSearchQuery(searchQuery)
	if sanitizedQuery == "" {
		r.logger.Debug("Empty search query after sanitization", "original", searchQuery)
		return []*domain.Knok{}, nil
	}

	r.logger.Debug("Search query sanitized", "original", searchQuery, "sanitized", sanitizedQuery)

	var query string
	var args []interface{}

	if cursor == nil {
		query = knokSelectFields + `
			WHERE search_vector @@ to_tsquery('english', $1) AND (NOT $2::boolean OR is_knockermix)
			ORDER BY posted_at DESC
			LIMIT $3`
		args = []interface{}{sanitizedQuery, knockermixOnly, limit}
	} else {
		query = knokSelectFields + `
			WHERE search_vector @@ to_tsquery('english', $1) AND (NOT $2::boolean OR is_knockermix) AND posted_at < $3
			ORDER BY posted_at DESC
			LIMIT $4`
		args = []interface{}{sanitizedQuery, knockermixOnly, *cursor, limit}
	}

	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		r.logger.Error("Failed to search knoks", "error", err, "query", searchQuery)
		return nil, fmt.Errorf("failed to search knoks: %w", err)
	}
	defer rows.Close()

	var knoks []*domain.Knok
	for rows.Next() {
		knok, err := r.scanKnokRow(rows)
		if err != nil {
			r.logger.Error("Failed to scan search result", "error", err)
			return nil, fmt.Errorf("failed to scan search result: %w", err)
		}
		knoks = append(knoks, knok)
	}

	if err := rows.Err(); err != nil {
		r.logger.Error("Error occurred during search iteration", "error", err)
		return nil, fmt.Errorf("error occurred during search iteration: %w", err)
	}

	r.logger.Debug("Search completed successfully", "query", searchQuery, "results_count", len(knoks))
	return knoks, nil
}

// Create inserts a new knok
func (r *KnokRepository) Create(ctx context.Context, knok *domain.Knok) error {
	query := `
		INSERT INTO knoks (
			id, server_id, url, canonical_url, platform, title,
			discord_message_id, discord_channel_id,
			message_content, metadata, extraction_status, posted_at,
			created_at, updated_at, is_knockermix
		) VALUES (
			$1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15
		)`

	// Handle nullable fields
	var title, messageContent interface{}

	if knok.Title != nil {
		title = *knok.Title
	}

	if knok.MessageContent != nil {
		messageContent = *knok.MessageContent
	}

	// Convert metadata to JSON
	metadata := knok.Metadata
	if metadata == nil {
		metadata = make(map[string]interface{})
	}

	// Convert metadata map to JSON for JSONB column
	metadataJSON, err := json.Marshal(metadata)
	if err != nil {
		r.logger.Error("Failed to marshal knok metadata",
			"error", err,
			"knok_id", knok.ID,
			"metadata", metadata,
		)
		return fmt.Errorf("failed to marshal knok metadata: %w", err)
	}

	// Set updated_at to same as created_at for new records
	updatedAt := knok.CreatedAt
	if knok.UpdatedAt != nil {
		updatedAt = *knok.UpdatedAt
	}

	_, err = r.db.ExecContext(ctx, query,
		knok.ID,
		knok.ServerID,
		knok.URL,
		knok.CanonicalURL,
		knok.Platform,
		title,
		knok.DiscordMessageID,
		knok.DiscordChannelID,
		messageContent,
		metadataJSON,
		knok.ExtractionStatus,
		knok.PostedAt,
		knok.CreatedAt,
		updatedAt,
		knok.IsKnockermix,
	)

	if err != nil {
		r.logger.Error("Failed to create knok",
			"error", err,
			"knok_id", knok.ID,
			"url", knok.URL,
		)
		return fmt.Errorf("failed to create knok: %w", err)
	}

	r.logger.Info("Knok created successfully",
		"knok_id", knok.ID,
		"url", knok.URL,
		"platform", knok.Platform,
		"server_id", knok.ServerID,
	)

	return nil
}

// Update modifies an existing knok
func (r *KnokRepository) Update(ctx context.Context, knok *domain.Knok) error {
	query := `
		UPDATE knoks SET
			server_id = $2,
			url = $3,
			canonical_url = $4,
			platform = $5,
			title = $6,
			discord_message_id = $7,
			discord_channel_id = $8,
			message_content = $9,
			metadata = $10,
			extraction_status = $11,
			posted_at = $12,
			updated_at = $13
		WHERE id = $1`

	// Handle nullable fields
	var title, messageContent interface{}

	if knok.Title != nil {
		title = *knok.Title
	}

	if knok.MessageContent != nil {
		messageContent = *knok.MessageContent
	}

	// Convert metadata to JSON
	metadata := knok.Metadata
	if metadata == nil {
		metadata = make(map[string]interface{})
	}

	// Convert metadata map to JSON for JSONB column
	metadataJSON, err := json.Marshal(metadata)
	if err != nil {
		r.logger.Error("Failed to marshal knok metadata",
			"error", err,
			"knok_id", knok.ID,
			"metadata", metadata,
		)
		return fmt.Errorf("failed to marshal knok metadata: %w", err)
	}

	// Set updated_at to current time
	now := time.Now()
	knok.UpdatedAt = &now

	_, err = r.db.ExecContext(ctx, query,
		knok.ID,
		knok.ServerID,
		knok.URL,
		knok.CanonicalURL,
		knok.Platform,
		title,
		knok.DiscordMessageID,
		knok.DiscordChannelID,
		messageContent,
		metadataJSON,
		knok.ExtractionStatus,
		knok.PostedAt,
		knok.UpdatedAt,
	)

	if err != nil {
		r.logger.Error("Failed to update knok",
			"error", err,
			"knok_id", knok.ID,
		)
		return fmt.Errorf("failed to update knok: %w", err)
	}

	r.logger.Info("Knok updated successfully",
		"knok_id", knok.ID,
		"url", knok.URL,
		"status", knok.ExtractionStatus,
	)

	return nil
}

// SetKnockermix flags or unflags a knok as a crew mix
func (r *KnokRepository) SetKnockermix(ctx context.Context, id uuid.UUID, isKnockermix bool) error {
	_, err := r.db.ExecContext(ctx,
		`UPDATE knoks SET is_knockermix = $2, updated_at = NOW() WHERE id = $1`,
		id, isKnockermix)
	if err != nil {
		return fmt.Errorf("failed to set knockermix flag: %w", err)
	}
	return nil
}

// MarkKnockermixByMessage flags every knok from a Discord message as a crew mix
func (r *KnokRepository) MarkKnockermixByMessage(ctx context.Context, messageID string) (int64, error) {
	result, err := r.db.ExecContext(ctx,
		`UPDATE knoks SET is_knockermix = TRUE, updated_at = NOW()
		WHERE discord_message_id = $1 AND NOT is_knockermix`,
		messageID)
	if err != nil {
		return 0, fmt.Errorf("failed to mark knockermix by message: %w", err)
	}
	return result.RowsAffected()
}

// Delete removes a knok by ID
func (r *KnokRepository) Delete(ctx context.Context, id uuid.UUID) error {
	query := `DELETE FROM knoks WHERE id = $1`

	result, err := r.db.ExecContext(ctx, query, id)
	if err != nil {
		r.logger.Error("Failed to delete knok from database", "error", err, "knok_id", id)
		return fmt.Errorf("failed to delete knok: %w", err)
	}

	rowsAffected, err := result.RowsAffected()
	if err != nil {
		r.logger.Error("Failed to get rows affected", "error", err, "knok_id", id)
		return fmt.Errorf("failed to verify deletion: %w", err)
	}

	if rowsAffected == 0 {
		r.logger.Warn("No knok found to delete", "knok_id", id)
		return fmt.Errorf("knok not found")
	}

	r.logger.Info("Knok deleted from database", "knok_id", id, "rows_affected", rowsAffected)
	return nil
}

// GetByURL finds knoks by URL within a server (for duplicate detection)
func (r *KnokRepository) GetByURL(ctx context.Context, serverID, url string) (*domain.Knok, error) {
	query := knokSelectFields + `
		WHERE server_id = $1 AND url = $2
		ORDER BY created_at DESC
		LIMIT 1`

	row := r.db.QueryRowContext(ctx, query, serverID, url)

	knok, err := r.scanKnokRow(row)
	if err != nil {
		if err == sql.ErrNoRows {
			r.logger.Debug("No duplicate knok found", "server_id", serverID, "url", url)
			return nil, sql.ErrNoRows
		}
		r.logger.Error("Failed to query knok by URL", "error", err, "server_id", serverID, "url", url)
		return nil, fmt.Errorf("failed to query knok by URL: %w", err)
	}

	r.logger.Debug("Found existing knok", "knok_id", knok.ID, "server_id", serverID, "url", url)
	return knok, nil
}

// GetByCanonicalURL finds knoks by canonical URL within a server (for duplicate detection)
func (r *KnokRepository) GetByCanonicalURL(ctx context.Context, serverID, canonicalURL string) (*domain.Knok, error) {
	query := knokSelectFields + `
		WHERE server_id = $1 AND canonical_url = $2
		ORDER BY created_at DESC
		LIMIT 1`

	row := r.db.QueryRowContext(ctx, query, serverID, canonicalURL)

	knok, err := r.scanKnokRow(row)
	if err != nil {
		if err == sql.ErrNoRows {
			r.logger.Debug("No duplicate knok found by canonical URL", "server_id", serverID, "canonical_url", canonicalURL)
			return nil, sql.ErrNoRows
		}
		r.logger.Error("Failed to query knok by canonical URL", "error", err, "server_id", serverID, "canonical_url", canonicalURL)
		return nil, fmt.Errorf("failed to query knok by canonical URL: %w", err)
	}

	r.logger.Debug("Found existing knok by canonical URL", "knok_id", knok.ID, "server_id", serverID, "canonical_url", canonicalURL)
	return knok, nil
}

// GetRecentByServer gets the most recent knoks for a server with cursor pagination
func (r *KnokRepository) GetRecentByServer(ctx context.Context, serverID string, cursor *time.Time, limit int) ([]*domain.Knok, error) {
	r.logger.Info("GetRecentByServer called", "server_id", serverID, "cursor", cursor, "limit", limit)

	var query string
	var args []interface{}

	if cursor == nil {
		query = knokSelectFields + `
			WHERE server_id = $1 AND ` + visible + `
			ORDER BY posted_at DESC
			LIMIT $2`
		args = []interface{}{serverID, limit}
	} else {
		query = knokSelectFields + `
			WHERE server_id = $1 AND posted_at < $2 AND ` + visible + `
			ORDER BY posted_at DESC
			LIMIT $3`
		args = []interface{}{serverID, *cursor, limit}
	}

	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		r.logger.Error("Failed to query recent knoks", "error", err, "server_id", serverID, "limit", limit)
		return nil, fmt.Errorf("failed to query recent knoks: %w", err)
	}
	defer rows.Close()

	var knoks []*domain.Knok
	for rows.Next() {
		knok, err := r.scanKnokRow(rows)
		if err != nil {
			r.logger.Error("Failed to scan knok", "error", err)
			return nil, fmt.Errorf("failed to scan knok: %w", err)
		}
		knoks = append(knoks, knok)
	}

	if err := rows.Err(); err != nil {
		r.logger.Error("Error occurred during rows iteration", "error", err)
		return nil, fmt.Errorf("error occurred during rows iteration: %w", err)
	}

	r.logger.Debug("Recent knoks retrieved successfully", "server_id", serverID, "limit", limit, "knoks_count", len(knoks))
	return knoks, nil
}

// GetRecent gets recent knoks across all servers (global timeline)
func (r *KnokRepository) GetRecent(ctx context.Context, knockermixOnly bool, cursor *time.Time, limit int) ([]*domain.Knok, error) {
	r.logger.Info("GetRecent called (global)", "cursor", cursor, "limit", limit)

	var query string
	var args []interface{}

	if cursor == nil {
		query = knokSelectFields + `
			WHERE ` + visible + ` AND (NOT $1::boolean OR is_knockermix)
			ORDER BY posted_at DESC
			LIMIT $2`
		args = []interface{}{knockermixOnly, limit}
	} else {
		query = knokSelectFields + `
			WHERE posted_at < $2 AND ` + visible + ` AND (NOT $1::boolean OR is_knockermix)
			ORDER BY posted_at DESC
			LIMIT $3`
		args = []interface{}{knockermixOnly, *cursor, limit}
	}

	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		r.logger.Error("Failed to query recent knoks (global)", "error", err, "limit", limit)
		return nil, fmt.Errorf("failed to query recent knoks: %w", err)
	}
	defer rows.Close()

	var knoks []*domain.Knok
	for rows.Next() {
		knok, err := r.scanKnokRow(rows)
		if err != nil {
			r.logger.Error("Failed to scan knok", "error", err)
			return nil, fmt.Errorf("failed to scan knok: %w", err)
		}
		knoks = append(knoks, knok)
	}

	if err := rows.Err(); err != nil {
		r.logger.Error("Error occurred during rows iteration", "error", err)
		return nil, fmt.Errorf("error occurred during rows iteration: %w", err)
	}

	r.logger.Debug("Recent knoks retrieved successfully (global)", "limit", limit, "knoks_count", len(knoks))
	return knoks, nil
}

// GetByPlatform gets knoks filtered by platform within a server
func (r *KnokRepository) GetByPlatform(ctx context.Context, serverID, platform string, offset, limit int) ([]*domain.Knok, int, error) {
	r.logger.Info("GetByPlatform called (not implemented yet)",
		"server_id", serverID,
		"platform", platform,
		"offset", offset,
		"limit", limit,
	)
	// TODO: Implement actual PostgreSQL query
	return nil, 0, nil
}

// ClaimNextExtraction takes the next knok due for metadata extraction.
// SKIP LOCKED lets several workers claim at once without getting the same row.
func (r *KnokRepository) ClaimNextExtraction(ctx context.Context, lockFor time.Duration) (*domain.Knok, error) {
	query := `
		UPDATE knoks SET
			extraction_status = 'processing',
			attempts = attempts + 1,
			locked_until = NOW() + $1 * INTERVAL '1 second'
		WHERE id = (
			SELECT id FROM knoks
			WHERE (extraction_status = 'pending' AND next_attempt_at <= NOW())
			   OR (extraction_status = 'processing' AND COALESCE(locked_until, '-infinity') < NOW())
			ORDER BY next_attempt_at
			LIMIT 1
			FOR UPDATE SKIP LOCKED
		)
		RETURNING ` + knokColumns

	knok, err := r.scanKnokRow(r.db.QueryRowContext(ctx, query, lockFor.Seconds()))
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("failed to claim extraction: %w", err)
	}
	return knok, nil
}

// RetryExtraction puts a claimed knok back in the queue after a delay. It does
// nothing if the knok was requeued in the meantime.
func (r *KnokRepository) RetryExtraction(ctx context.Context, id uuid.UUID, reason string, delay time.Duration) error {
	_, err := r.db.ExecContext(ctx, `
		UPDATE knoks SET
			extraction_status = 'pending',
			next_attempt_at = NOW() + $2 * INTERVAL '1 second',
			locked_until = NULL,
			last_error = $3
		WHERE id = $1 AND extraction_status = 'processing'`,
		id, delay.Seconds(), reason)
	if err != nil {
		return fmt.Errorf("failed to schedule extraction retry: %w", err)
	}
	return nil
}

// QueueExtraction queues a knok for a fresh metadata extraction
func (r *KnokRepository) QueueExtraction(ctx context.Context, id uuid.UUID) error {
	_, err := r.db.ExecContext(ctx, `
		UPDATE knoks SET
			extraction_status = 'pending',
			attempts = 0,
			next_attempt_at = NOW(),
			locked_until = NULL,
			last_error = NULL,
			updated_at = NOW()
		WHERE id = $1`, id)
	if err != nil {
		return fmt.Errorf("failed to queue extraction: %w", err)
	}
	return nil
}
