package postgres

import (
	"context"
	"database/sql"
	"fmt"
	"knock-fm/internal/domain"
	"log/slog"
)

// Migration represents a database migration
type Migration struct {
	Version int
	Name    string
	SQL     string
}

// migrations contains all database migrations in order
var migrations = []Migration{
	{
		Version: 1,
		Name:    "initial_schema",
		SQL: `
			-- Create servers table
			CREATE TABLE IF NOT EXISTS servers (
				id VARCHAR(20) PRIMARY KEY,
				name VARCHAR(255) NOT NULL,
				configured_channel_id VARCHAR(20),
				settings JSONB DEFAULT '{}',
				created_at TIMESTAMP WITH TIME ZONE DEFAULT NOW(),
				updated_at TIMESTAMP WITH TIME ZONE DEFAULT NOW()
			);

			CREATE INDEX IF NOT EXISTS idx_servers_channel
			ON servers(configured_channel_id);

			-- Create knoks table (slimmed down, no duration/thumbnail_url columns)
			CREATE TABLE IF NOT EXISTS knoks (
				id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
				server_id VARCHAR(20) NOT NULL REFERENCES servers(id) ON DELETE CASCADE,
				url TEXT NOT NULL,
				platform VARCHAR(50) NOT NULL,
				title VARCHAR(500),
				
				-- Discord-specific fields
				discord_message_id VARCHAR(20) NOT NULL,
				discord_channel_id VARCHAR(20) NOT NULL,
				message_content TEXT,
				
				-- Metadata and processing
				metadata JSONB DEFAULT '{}',
				extraction_status VARCHAR(20) DEFAULT 'pending',
				
				-- Timestamps
				posted_at TIMESTAMP WITH TIME ZONE NOT NULL,
				created_at TIMESTAMP WITH TIME ZONE DEFAULT NOW(),
				updated_at TIMESTAMP WITH TIME ZONE DEFAULT NOW(),
				
				-- Search vector for full-text search
				search_vector tsvector,

				-- Constraints
				UNIQUE(discord_message_id, url),
				CHECK (platform IN ('youtube', 'soundcloud', 'mixcloud', 'bandcamp', 'spotify', 'apple_music', 'nts', 'dublab', 'noods')),
				CHECK (extraction_status IN ('pending', 'processing', 'complete', 'failed'))
			);

			-- Create indexes
			CREATE INDEX IF NOT EXISTS idx_knoks_server_posted
			ON knoks(server_id, posted_at DESC);

			CREATE INDEX IF NOT EXISTS idx_knoks_platform
			ON knoks(platform);

			CREATE INDEX IF NOT EXISTS idx_knoks_status
			ON knoks(extraction_status);

			CREATE INDEX IF NOT EXISTS idx_knoks_message
			ON knoks(discord_message_id);
			
			CREATE INDEX IF NOT EXISTS idx_knoks_search
			ON knoks USING GIN(search_vector);

			-- Create search vector update function
			CREATE OR REPLACE FUNCTION update_knoks_search_vector()
			RETURNS trigger AS $$
			BEGIN
				NEW.search_vector := to_tsvector('english',
					coalesce(NEW.title,''));
				RETURN NEW;
			END;
			$$ LANGUAGE plpgsql;

			-- Create trigger for automatic search vector updates
			CREATE TRIGGER knoks_search_vector_update
				BEFORE INSERT OR UPDATE ON knoks
				FOR EACH ROW EXECUTE FUNCTION update_knoks_search_vector();
		`,
	},
	{
		Version: 2,
		Name:    "update_platform_constraint",
		SQL: `
			-- Drop the old platform constraint
			ALTER TABLE knoks DROP CONSTRAINT IF EXISTS knoks_platform_check;

			-- Add new platform constraint with all supported platforms
			ALTER TABLE knoks ADD CONSTRAINT knoks_platform_check ` + domain.GetPlatformConstraintSQL() + `;
		`,
	},
	{
		Version: 3,
		Name:    "create_platforms_table",
		SQL: `
			-- Create platforms table for centralized platform configuration
			CREATE TABLE IF NOT EXISTS platforms (
				id VARCHAR(50) PRIMARY KEY,
				name VARCHAR(255) NOT NULL,
				url_patterns TEXT[] NOT NULL DEFAULT '{}',
				priority INTEGER DEFAULT 0,
				enabled BOOLEAN DEFAULT true,
				extraction_patterns JSONB,
				created_at TIMESTAMP WITH TIME ZONE DEFAULT NOW(),
				updated_at TIMESTAMP WITH TIME ZONE DEFAULT NOW()
			);

			-- Create index for enabled platforms
			CREATE INDEX IF NOT EXISTS idx_platforms_enabled
			ON platforms(enabled, priority DESC);
		`,
	},
	{
		Version: 4,
		Name:    "seed_default_platforms",
		SQL: `
			-- Seed default music platforms (idempotent with ON CONFLICT)
			INSERT INTO platforms (id, name, url_patterns, priority, enabled) VALUES
				('youtube', 'YouTube', ARRAY['youtube.com', 'youtu.be', 'm.youtube.com', 'music.youtube.com'], 0, true),
				('soundcloud', 'SoundCloud', ARRAY['soundcloud.com', 'on.soundcloud.com', 'm.soundcloud.com'], 0, true),
				('spotify', 'Spotify', ARRAY['spotify.com', 'open.spotify.com', 'play.spotify.com', 'link.tospotify.com'], 0, true),
				('apple_music', 'Apple Music', ARRAY['music.apple.com', 'itunes.apple.com'], 0, true),
				('bandcamp', 'Bandcamp', ARRAY['bandcamp.com'], 0, true),
				('mixcloud', 'Mixcloud', ARRAY['mixcloud.com'], 0, true),
				('tidal', 'Tidal', ARRAY['tidal.com', 'listen.tidal.com'], 0, true),
				('deezer', 'Deezer', ARRAY['deezer.com', 'deezer.page.link'], 0, true),
				('nts', 'NTS Radio', ARRAY['nts.live'], 0, true),
				('dublab', 'Dublab', ARRAY['dublab.com'], 0, true),
				('noods', 'Noods Radio', ARRAY['noodsradio.com'], 0, true),
				('rinse_fm', 'Rinse FM', ARRAY['rinse.fm', 'www.rinse.fm'], 0, true)
			ON CONFLICT (id) DO NOTHING;
		`,
	},
	{
		Version: 5,
		Name:    "remove_platform_constraint",
		SQL: `
			-- Remove hardcoded platform CHECK constraint to allow dynamic platforms
			-- including 'unknown' and any new platforms added via database
			ALTER TABLE knoks DROP CONSTRAINT IF EXISTS knoks_platform_check;
		`,
	},
	{
		Version: 6,
		Name:    "add_canonical_url",
		SQL: `
			-- Add canonical_url column for dedup on resolved/canonicalized URLs
			ALTER TABLE knoks ADD COLUMN IF NOT EXISTS canonical_url TEXT;
			UPDATE knoks SET canonical_url = url WHERE canonical_url IS NULL;
			ALTER TABLE knoks ALTER COLUMN canonical_url SET NOT NULL;
			CREATE INDEX IF NOT EXISTS idx_knoks_server_canonical_url ON knoks(server_id, canonical_url);
			CREATE INDEX IF NOT EXISTS idx_knoks_server_url ON knoks(server_id, url);
		`,
	},
	{
		Version: 7,
		Name:    "fix_spotify_url_patterns",
		SQL: `
			-- Add missing Spotify short link domains
			UPDATE platforms SET url_patterns = array_cat(url_patterns, ARRAY['spotify.link','spoti.fi'])
				WHERE id = 'spotify' AND NOT ('spotify.link' = ANY(url_patterns));
			-- Remove incorrect domain
			UPDATE platforms SET url_patterns = array_remove(url_patterns, 'link.tospotify.com')
				WHERE id = 'spotify';
		`,
	},
	{
		Version: 8,
		Name:    "add_is_knockermix",
		SQL: `
			-- Mixes made by someone in the crew, tagged #knockermix in Discord
			ALTER TABLE knoks ADD COLUMN IF NOT EXISTS is_knockermix BOOLEAN NOT NULL DEFAULT FALSE;
			CREATE INDEX IF NOT EXISTS idx_knoks_knockermix_posted
				ON knoks(posted_at DESC) WHERE is_knockermix;
			-- Pick up anything already tagged (keep in step with domain.HasKnockermixTag)
			UPDATE knoks SET is_knockermix = TRUE
				WHERE message_content ~* '(^|[^[:alnum:]_/])#knockermix(es)?\y';
		`,
	},
	{
		Version: 9,
		Name:    "knoks_as_extraction_queue",
		SQL: `
			-- The knoks table is now the metadata extraction queue (was Redis)
			ALTER TABLE knoks ADD COLUMN IF NOT EXISTS attempts INTEGER NOT NULL DEFAULT 0;
			ALTER TABLE knoks ADD COLUMN IF NOT EXISTS next_attempt_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW();
			ALTER TABLE knoks ADD COLUMN IF NOT EXISTS locked_until TIMESTAMP WITH TIME ZONE;
			ALTER TABLE knoks ADD COLUMN IF NOT EXISTS last_error TEXT;
			CREATE INDEX IF NOT EXISTS idx_knoks_extraction_queue
				ON knoks(next_attempt_at) WHERE extraction_status IN ('pending', 'processing');
			-- Rows the old queue stranded: pending and processing ones are picked up
			-- as they are, failed ones get another go
			UPDATE knoks SET extraction_status = 'pending' WHERE extraction_status = 'failed';
		`,
	},
}

// RunMigrations executes all pending database migrations
func RunMigrations(db *sql.DB, logger *slog.Logger) error {
	logger.Info("Running database migrations...")

	// Create migrations table
	_, err := db.Exec(`
		CREATE TABLE IF NOT EXISTS migrations (
			version INTEGER PRIMARY KEY,
			name VARCHAR(255) NOT NULL,
			applied_at TIMESTAMP WITH TIME ZONE DEFAULT NOW()
		)
	`)
	if err != nil {
		return fmt.Errorf("failed to create migrations table: %w", err)
	}

	// Get current version
	var currentVersion int
	err = db.QueryRow("SELECT COALESCE(MAX(version), 0) FROM migrations").Scan(&currentVersion)
	if err != nil {
		return fmt.Errorf("failed to get current version: %w", err)
	}

	logger.Info("Current migration version", "version", currentVersion)

	// Apply pending migrations
	applied := 0
	for _, migration := range migrations {
		if migration.Version <= currentVersion {
			continue
		}

		logger.Info("Applying migration",
			"version", migration.Version,
			"name", migration.Name,
		)

		tx, err := db.Begin()
		if err != nil {
			return fmt.Errorf("failed to begin transaction for migration %d: %w", migration.Version, err)
		}

		if _, err := tx.Exec(migration.SQL); err != nil {
			tx.Rollback()
			return fmt.Errorf("failed to apply migration %d (%s): %w", migration.Version, migration.Name, err)
		}

		if _, err := tx.Exec("INSERT INTO migrations (version, name) VALUES ($1, $2)",
			migration.Version, migration.Name); err != nil {
			tx.Rollback()
			return fmt.Errorf("failed to record migration %d: %w", migration.Version, err)
		}

		if err := tx.Commit(); err != nil {
			return fmt.Errorf("failed to commit migration %d: %w", migration.Version, err)
		}

		applied++
		logger.Info("Migration applied successfully", "version", migration.Version)
	}

	if applied == 0 {
		logger.Info("No migrations to apply - database is up to date")
	} else {
		logger.Info("Database migrations completed", "applied", applied)
	}

	return nil
}

// GetMigrationStatus returns the current migration status
func GetMigrationStatus(db *sql.DB) (int, error) {
	var version int
	err := db.QueryRow("SELECT COALESCE(MAX(version), 0) FROM migrations").Scan(&version)
	if err != nil {
		return 0, fmt.Errorf("failed to get migration status: %w", err)
	}
	return version, nil
}

// ResetDatabase drops all tables (for testing)
func ResetDatabase(ctx context.Context, db *sql.DB, logger *slog.Logger) error {
	logger.Warn("Resetting database - all data will be lost")

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer tx.Rollback()

	// Drop tables in reverse dependency order
	dropSQL := []string{
		"DROP TABLE IF EXISTS knoks CASCADE",
		"DROP TABLE IF EXISTS servers CASCADE",
		"DROP TABLE IF EXISTS migrations CASCADE",
		"DROP FUNCTION IF EXISTS update_knoks_search_vector() CASCADE",
	}

	for _, sql := range dropSQL {
		if _, err := tx.ExecContext(ctx, sql); err != nil {
			return fmt.Errorf("failed to execute drop statement: %w", err)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("failed to commit reset transaction: %w", err)
	}

	logger.Info("Database reset completed")
	return nil
}
