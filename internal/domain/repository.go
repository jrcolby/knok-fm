package domain

import (
	"context"
	"time"

	"github.com/google/uuid"
)

// KnokRepository defines the interface for knok data operations
type KnokRepository interface {
	// GetByID retrieves a knok by its UUID
	GetByID(ctx context.Context, id uuid.UUID) (*Knok, error)

	// GetByDiscordMessage retrieves a knok by Discord message ID
	GetByDiscordMessage(ctx context.Context, messageID string) (*Knok, error)

	// Search performs full-text search on knoks with cursor pagination
	Search(ctx context.Context, query string, knockermixOnly bool, cursor *time.Time, limit int) ([]*Knok, error)

	// Get random knok
	GetRandom(ctx context.Context, knockermixOnly bool) (*Knok, error)

	// Create inserts a new knok
	Create(ctx context.Context, knok *Knok) error

	// Update modifies an existing knok
	Update(ctx context.Context, knok *Knok) error

	// SetKnockermix flags or unflags a knok as a crew mix. Update deliberately
	// leaves this column alone so concurrent metadata writes can't clobber it.
	SetKnockermix(ctx context.Context, id uuid.UUID, isKnockermix bool) error

	// MarkKnockermixByMessage flags every knok from a Discord message as a crew
	// mix and returns how many changed
	MarkKnockermixByMessage(ctx context.Context, messageID string) (int64, error)

	// Delete removes a knok by ID
	Delete(ctx context.Context, id uuid.UUID) error

	// GetByURL finds knoks by URL within a server (for duplicate detection)
	GetByURL(ctx context.Context, serverID, url string) (*Knok, error)

	// GetByCanonicalURL finds knoks by canonical URL within a server (for duplicate detection)
	GetByCanonicalURL(ctx context.Context, serverID, canonicalURL string) (*Knok, error)

	// GetRecent gets the most recent knoks across all servers with cursor pagination (global timeline)
	GetRecent(ctx context.Context, knockermixOnly bool, cursor *time.Time, limit int) ([]*Knok, error)

	// GetRecentByServer gets the most recent knoks for a server with cursor pagination
	GetRecentByServer(ctx context.Context, serverID string, cursor *time.Time, limit int) ([]*Knok, error)

	// GetByPlatform gets knoks filtered by platform within a server
	GetByPlatform(ctx context.Context, serverID, platform string, offset, limit int) ([]*Knok, int, error)

	// The knoks table doubles as the metadata extraction queue: a pending row is
	// a queued job, so creating a pending knok is all it takes to queue one.

	// ClaimNextExtraction takes the next knok due for extraction, or returns nil
	// if there is none. A claim not finished within lockFor (say, because the
	// worker died) lapses and the knok can be claimed again.
	ClaimNextExtraction(ctx context.Context, lockFor time.Duration) (*Knok, error)

	// RetryExtraction puts a claimed knok back in the queue after a delay
	RetryExtraction(ctx context.Context, id uuid.UUID, reason string, delay time.Duration) error

	// QueueExtraction queues a knok for a fresh extraction, resetting its attempts
	QueueExtraction(ctx context.Context, id uuid.UUID) error
}

// ServerRepository defines the interface for platform data operations
type PlatformRepository interface {
	CreatePlatform(ctx context.Context, platform *Platform) error
	GetAllPlatforms(ctx context.Context, cursor *time.Time, limit int) ([]*Platform, error)
	UpdatePlatform(ctx context.Context, platform *Platform) error
	DeletePlatform(ctx context.Context, id string) error
}

// ServerRepository defines the interface for Discord server data operations
type ServerRepository interface {
	// GetByID retrieves a server by its Discord ID
	GetByID(ctx context.Context, id string) (*Server, error)

	// Create inserts a new server configuration
	Create(ctx context.Context, server *Server) error

	// Update modifies an existing server configuration
	Update(ctx context.Context, server *Server) error

	// Delete removes a server configuration
	Delete(ctx context.Context, id string) error

	// List retrieves all configured servers with pagination
	List(ctx context.Context, offset, limit int) ([]*Server, int, error)

	// GetByChannelID finds a server that has the specified channel configured
	GetByChannelID(ctx context.Context, channelID string) (*Server, error)

	// UpdateSettings updates just the settings field for a server
	UpdateSettings(ctx context.Context, id string, settings map[string]interface{}) error
}
