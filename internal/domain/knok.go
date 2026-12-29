package domain

import (
	"time"

	"github.com/google/uuid"
)

// Knok represents a music track, mix, or DJ set shared in a Discord server
type Knok struct {
	ID       uuid.UUID `json:"id" db:"id"`
	ServerID string    `json:"server_id" db:"server_id"`
	URL          string `json:"url" db:"url"`
	CanonicalURL string `json:"canonical_url" db:"canonical_url"`
	Platform     string `json:"platform" db:"platform"`
	Title    *string   `json:"title" db:"title"`

	// IsKnockermix marks mixes made by someone in the crew
	IsKnockermix bool `json:"is_knockermix" db:"is_knockermix"`

	// Discord-specific fields
	DiscordMessageID string  `json:"discord_message_id" db:"discord_message_id"`
	DiscordChannelID string  `json:"discord_channel_id" db:"discord_channel_id"`
	MessageContent   *string `json:"message_content" db:"message_content"`

	// Metadata and processing
	Metadata         map[string]interface{} `json:"metadata" db:"metadata"`
	ExtractionStatus string                 `json:"extraction_status" db:"extraction_status"`
	Attempts         int                    `json:"attempts" db:"attempts"` // Extraction attempts, including the current one

	// Timestamps
	PostedAt  time.Time  `json:"posted_at" db:"posted_at"`
	CreatedAt time.Time  `json:"created_at" db:"created_at"`
	UpdatedAt *time.Time `json:"updated_at" db:"updated_at"`
}

// Platform constants moved to platforms.go

// Extraction status constants
const (
	ExtractionStatusPending    = "pending"
	ExtractionStatusProcessing = "processing"
	ExtractionStatusComplete   = "complete"
)

// metadataManualFields is the metadata key listing fields a janitor set by hand.
const metadataManualFields = "manual_fields"

// ManualFields returns the names of fields that were edited by hand and must
// survive metadata re-extraction.
func (k *Knok) ManualFields() []string {
	var fields []string
	switch raw := k.Metadata[metadataManualFields].(type) {
	case []string:
		fields = append(fields, raw...)
	case []interface{}: // shape after a JSONB round trip
		for _, f := range raw {
			if name, ok := f.(string); ok {
				fields = append(fields, name)
			}
		}
	}
	return fields
}

// SetManualField pins or unpins a field against metadata re-extraction.
func (k *Knok) SetManualField(name string, pinned bool) {
	fields := []string{}
	for _, f := range k.ManualFields() {
		if f != name {
			fields = append(fields, f)
		}
	}
	if pinned {
		fields = append(fields, name)
	}
	if k.Metadata == nil {
		k.Metadata = make(map[string]interface{})
	}
	k.Metadata[metadataManualFields] = fields
}

// ApplyExtractedMetadata replaces the knok's metadata with freshly extracted
// values, keeping anything a janitor set by hand.
func (k *Knok) ApplyExtractedMetadata(extracted map[string]interface{}) {
	manual := k.ManualFields()
	for _, name := range manual {
		if name == "title" && k.Title != nil {
			extracted["title"] = *k.Title
		} else if value, ok := k.Metadata[name]; ok {
			extracted[name] = value
		}
	}
	if len(manual) > 0 {
		extracted[metadataManualFields] = manual
	}
	if title, ok := extracted["title"].(string); ok {
		k.Title = &title
	}
	k.Metadata = extracted
}

// IsValidPlatform checks if the platform is supported
func (k *Knok) IsValidPlatform() bool {
	return IsValidPlatform(k.Platform)
}
