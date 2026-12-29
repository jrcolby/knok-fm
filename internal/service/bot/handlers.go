package bot

import (
	"context"
	"fmt"
	"knock-fm/internal/domain"
	"knock-fm/internal/pkg/urldetector"
	"time"

	"github.com/bwmarrin/discordgo"
	"github.com/google/uuid"
)


// onMessageCreate handles new Discord messages
func (s *BotService) onMessageCreate(session *discordgo.Session, message *discordgo.MessageCreate) {
	// DEBUG: Add unique handler invocation ID to trace duplicates
	handlerID := fmt.Sprintf("%p-%d", s, message.Timestamp.UnixNano())

	// ALWAYS log this at INFO level to catch both invocations
	s.logger.Info("🚨 HANDLER_INVOCATION: onMessageCreate called",
		"handler_id", handlerID,
		"message_id", message.ID,
		"channel_id", message.ChannelID,
		"guild_id", message.GuildID,
		"author_id", message.Author.ID,
		"is_bot", message.Author.Bot,
		"bot_service_ptr", fmt.Sprintf("%p", s),
		"session_ptr", fmt.Sprintf("%p", session),
		"timestamp", message.Timestamp.UnixNano(),
	)

	// Ignore bot messages
	if message.Author.Bot {
		s.logger.Info("HANDLER_EXIT: Ignoring bot message", "handler_id", handlerID, "author_id", message.Author.ID)
		return
	}

	// Check global guild (server) restrictions from environment
	if len(s.config.DiscordAllowedGuilds) > 0 {
		allowed := false
		for _, guildID := range s.config.DiscordAllowedGuilds {
			if guildID == message.GuildID {
				allowed = true
				break
			}
		}
		if !allowed {
			s.logger.Info("HANDLER_EXIT: Guild not in allowed list",
				"handler_id", handlerID,
				"guild_id", message.GuildID,
				"allowed_guilds", s.config.DiscordAllowedGuilds,
			)
			return
		}
		s.logger.Info("Guild check passed", "handler_id", handlerID, "guild_id", message.GuildID)
	}

	// Check global channel restrictions from environment
	if len(s.config.DiscordAllowedChannels) > 0 {
		allowed := false
		for _, channelID := range s.config.DiscordAllowedChannels {
			if channelID == message.ChannelID {
				allowed = true
				break
			}
		}
		if !allowed {
			s.logger.Info("HANDLER_EXIT: Channel not in global allowed list",
				"handler_id", handlerID,
				"channel_id", message.ChannelID,
				"allowed_channels", s.config.DiscordAllowedChannels,
			)
			return
		}
		s.logger.Info("Channel check passed", "handler_id", handlerID, "channel_id", message.ChannelID)
	}

	// Check if server has channel restrictions (per-server database settings)
	if s.serverRepo != nil {
		server, err := s.serverRepo.GetByID(context.Background(), message.GuildID)
		if err == nil && server != nil && server.Settings != nil {
			if allowedChannels, ok := server.Settings["allowed_channels"].([]interface{}); ok && len(allowedChannels) > 0 {
				// Check if message channel is in allowed list
				isAllowed := false
				for _, ch := range allowedChannels {
					if channelID, ok := ch.(string); ok && channelID == message.ChannelID {
						isAllowed = true
						break
					}
				}
				if !isAllowed {
					s.logger.Info("HANDLER_EXIT: Message from non-allowed channel (database settings)",
						"handler_id", handlerID,
						"channel_id", message.ChannelID,
						"allowed_channels", allowedChannels,
					)
					return
				}
				s.logger.Info("Database channel check passed",
					"handler_id", handlerID,
					"channel_id", message.ChannelID,
				)
			}
		}
	}

	// Check if message contains any supported URLs
	s.logger.Info("🔍 RAW MESSAGE CONTENT from Discord",
		"handler_id", handlerID,
		"message_content", message.Content,
		"content_length", len(message.Content))

	urls := s.extractURLs(message.Content)
	if len(urls) == 0 {
		s.logger.Debug("HANDLER_EXIT: No URLs found",
			"handler_id", handlerID)
		return
	}

	s.logger.Debug("EXTRACTED_URLS: Found URLs",
		"handler_id", handlerID,
		"url_count", len(urls),
		"urls", urls,
	)

	s.logger.Info("Detected music URLs in message from within onMessageCreate",
		"message_id", message.ID,
		"channel_id", message.ChannelID,
		"guild_id", message.GuildID,
		"urls", urls,
	)

	// Process each detected URL
	knoksCreated := 0
	for i, urlInfo := range urls {
		s.logger.Debug("PROCESSING_URL: Starting URL processing",
			"handler_id", handlerID,
			"url_index", i,
			"url", urlInfo.URL,
			"platform", urlInfo.Platform,
		)

		if err := s.processDetectedURL(message, urlInfo); err != nil {
			s.logger.Error("Failed to process URL",
				"error", err,
				"url", urlInfo.URL,
				"message_id", message.ID,
			)
		} else {
			knoksCreated++
		}
	}

	if knoksCreated > 0 {
		s.logger.Info("Successfully processed music URLs",
			"message_id", message.ID,
			"guild_id", message.GuildID,
			"knoks_created", knoksCreated,
		)

		s.logger.Info("HANDLER_EXIT: Processing completed successfully",
			"handler_id", handlerID,
			"knoks_created", knoksCreated,
		)

		// Add emoji reaction to give user feedback
		s.logger.Info("Attempting to add reaction emoji",
			"handler_id", handlerID,
			"channel_id", message.ChannelID,
			"message_id", message.ID,
		)
		if err := session.MessageReactionAdd(message.ChannelID, message.ID, "🎵"); err != nil {
			s.logger.Error("Failed to add emoji reaction - check bot permissions",
				"error", err,
				"message_id", message.ID,
				"channel_id", message.ChannelID,
				"guild_id", message.GuildID,
			)
		} else {
			s.logger.Info("Successfully added reaction emoji",
				"handler_id", handlerID,
				"message_id", message.ID,
			)
		}
	}
}

// onMessageUpdate tags knoks when #knockermix is added by editing the original
// message. Removing the hashtag does not untag; that is done from the janitor view.
func (s *BotService) onMessageUpdate(_ *discordgo.Session, message *discordgo.MessageUpdate) {
	if s.knokRepo == nil || !domain.HasKnockermixTag(message.Content) {
		return
	}

	// Only messages that already produced knoks match, so the guild and channel
	// restrictions applied in onMessageCreate carry over.
	tagged, err := s.knokRepo.MarkKnockermixByMessage(context.Background(), message.ID)
	if err != nil {
		s.logger.Error("Failed to tag knoks from edited message", "error", err, "message_id", message.ID)
		return
	}
	if tagged > 0 {
		s.logger.Info("Tagged knoks as knockermix from edited message", "message_id", message.ID, "count", tagged)
	}
}

// processDetectedURL creates a knok, which queues it for metadata extraction
func (s *BotService) processDetectedURL(message *discordgo.MessageCreate, urlInfo urldetector.URLInfo) error {
	ctx := context.Background()

	// DEBUG: Track processDetectedURL invocations
	processID := fmt.Sprintf("PROCESS_%d_%s", time.Now().UnixNano(), urlInfo.URL[len(urlInfo.URL)-8:])
	s.logger.Info("🔍 PROCESS_ENTRY: processDetectedURL called",
		"process_id", processID,
		"message_id", message.ID,
		"url", urlInfo.URL,
		"platform", urlInfo.Platform,
		"goroutine_id", fmt.Sprintf("%p", &ctx), // Unique per goroutine
	)

	// Check if platform is unknown and handle according to server settings
	if urlInfo.Platform == domain.PlatformUnknown {
		// Get unknown platform mode (server override or global default)
		mode := s.config.DefaultUnknownPlatformMode // Global default

		// Check for server-specific override
		if s.serverRepo != nil {
			server, err := s.serverRepo.GetByID(ctx, message.GuildID)
			if err == nil && server != nil && server.Settings != nil {
				// Check for server-specific unknown_platform_mode setting
				if serverMode, ok := server.Settings["unknown_platform_mode"].(string); ok {
					mode = serverMode
					s.logger.Debug("Using server-specific unknown platform mode",
						"server_id", message.GuildID,
						"mode", mode,
					)
				}
			}
		}

		// If strict mode, reject unknown platforms
		if mode == "strict" {
			s.logger.Info("Rejecting unknown platform URL (strict mode)",
				"url", urlInfo.URL,
				"server_id", message.GuildID,
				"message_id", message.ID,
				"mode", mode,
			)
			return nil // Don't create knok, don't queue job
		}

		// Permissive mode: Continue processing with platform="unknown"
		s.logger.Info("Accepting unknown platform URL (permissive mode)",
			"url", urlInfo.URL,
			"platform", urlInfo.Platform,
			"server_id", message.GuildID,
			"mode", mode,
		)
	}

	// Check for existing knok by URL first (to avoid duplicates)
	var knokID uuid.UUID
	var existingKnok *domain.Knok

	// Look for a knok with the same canonical URL in this server. (Matching on
	// message ID instead would conflate multiple links in one message.)
	if s.knokRepo != nil {
		found, err := s.knokRepo.GetByCanonicalURL(ctx, message.GuildID, urlInfo.CanonicalURL)
		if err == nil && found != nil {
			existingKnok = found
			knokID = found.ID
			s.logger.Debug("Found existing knok by canonical URL",
				"knok_id", knokID,
				"canonical_url", urlInfo.CanonicalURL,
				"extraction_status", found.ExtractionStatus,
			)
		}
	}

	isKnockermix := domain.HasKnockermixTag(message.Content)

	// Reposting a known link with the hashtag tags the original
	if existingKnok != nil && isKnockermix && !existingKnok.IsKnockermix {
		if err := s.knokRepo.SetKnockermix(ctx, knokID, true); err != nil {
			s.logger.Error("Failed to tag existing knok as knockermix", "error", err, "knok_id", knokID)
		}
	}

	if existingKnok != nil {
		// Already extracted or still in the queue, so there is nothing to add
		return nil
	}
	knokID = uuid.New()

	// Ensure server exists in database before creating knok
	if s.serverRepo != nil {
		server, err := s.serverRepo.GetByID(ctx, message.GuildID)
		if err != nil {
			s.logger.Warn("Server not found in database, creating basic record",
				"guild_id", message.GuildID,
				"error", err,
			)
			// Create basic server record
			server = &domain.Server{
				ID:        message.GuildID,
				Name:      message.GuildID, // Will be updated later
				CreatedAt: time.Now(),
			}
			if err := s.serverRepo.Create(ctx, server); err != nil {
				s.logger.Error("Failed to create server record", "error", err)
			}
		}
	}

	if s.knokRepo == nil {
		return nil
	}

	// Creating the knok as pending also queues it for metadata extraction
	now := time.Now()
	knok := &domain.Knok{
		ID:               knokID,
		ServerID:         message.GuildID,
		URL:              urlInfo.URL,
		CanonicalURL:     urlInfo.CanonicalURL,
		Platform:         urlInfo.Platform,
		DiscordMessageID: message.ID,
		DiscordChannelID: message.ChannelID,
		MessageContent:   &message.Content,
		IsKnockermix:     isKnockermix,
		ExtractionStatus: domain.ExtractionStatusPending,
		PostedAt:         now,
		CreatedAt:        now,
	}
	if err := s.knokRepo.Create(ctx, knok); err != nil {
		return fmt.Errorf("failed to create knok: %w", err)
	}

	s.logger.Info("🔍 PROCESS_EXIT: knok created and queued for metadata extraction",
		"process_id", processID,
		"knok_id", knokID,
		"url", urlInfo.URL,
		"platform", urlInfo.Platform,
	)

	return nil
}

// extractURLs finds all supported music URLs in a message using centralized detector
func (s *BotService) extractURLs(content string) []urldetector.URLInfo {
	return s.urlDetector.DetectURLs(content)
}

