package bot

import (
	"context"
	"fmt"
	"knock-fm/internal/config"
	"knock-fm/internal/domain"
	"knock-fm/internal/pkg/urldetector"
	"knock-fm/internal/pkg/urlresolver"
	"log/slog"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/bwmarrin/discordgo"
)

// PlatformLoader defines the interface for loading platform configurations
type PlatformLoader interface {
	GetAllByPriority() ([]*domain.Platform, error)
	IsLoaded() bool
}

// BotService handles Discord bot operations
type BotService struct {
	config      *config.Config
	logger      *slog.Logger
	session     *discordgo.Session
	knokRepo    domain.KnokRepository // Optional - for storing knoks
	serverRepo  domain.ServerRepository
	urlDetector *urldetector.Detector

	// State
	ctx    context.Context
	cancel context.CancelFunc
}

// New creates a new bot service
func New(
	config *config.Config,
	logger *slog.Logger,
	knokRepo domain.KnokRepository, // Optional - can be nil
	serverRepo domain.ServerRepository,
	platformLoader PlatformLoader,
) (*BotService, error) {
	ctx, cancel := context.WithCancel(context.Background())

	botService := &BotService{
		config:      config,
		logger:      logger,
		knokRepo:    knokRepo,
		serverRepo:  serverRepo,
		urlDetector: urldetector.New(platformLoader, urlresolver.New(logger), logger),
		ctx:         ctx,
		cancel:      cancel,
	}

	logger.Debug("BOT_SERVICE_CREATED: New bot service instance created",
		"bot_service_ptr", fmt.Sprintf("%p", botService),
	)

	// Create Discord session
	session, err := discordgo.New("Bot " + config.DiscordToken)
	if err != nil {
		cancel()
		return nil, err
	}

	botService.session = session

	// Register handlers
	botService.registerHandlers()

	return botService, nil
}

func (s *BotService) Start() error {
	s.logger.Info("Starting Discord bot...")

	// Open connection to Discord
	if err := s.session.Open(); err != nil {
		return fmt.Errorf("failed to open Discord connection: %w", err)
	}

	s.logger.Info("Discord bot connected successfully")

	// Start the gateway watchdog, which exits the process if the websocket
	// dies for good so that Docker restarts it.
	go s.gatewayWatchdog()

	// Wait for interrupt signal
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)

	s.logger.Info("Bot is running. Press Ctrl+C to stop.")
	<-stop

	s.logger.Info("Shutting down Discord bot...")
	return s.Stop()
}

func (s *BotService) Stop() error {
	if s.session != nil {
		s.logger.Info("Closing Discord connection...")
		if err := s.session.Close(); err != nil {
			s.logger.Error("Error closing Discord connection", "error", err)
			return err
		}
	}

	s.logger.Info("Discord bot stopped")
	return nil
}

const (
	// heartbeatFile is written only while the Discord gateway is confirmed
	// live. The Docker healthcheck reads it to detect a zombied bot.
	heartbeatFile = "/tmp/bot-heartbeat"

	// heartbeatInterval is how often the gateway is checked.
	heartbeatInterval = 30 * time.Second

	// ackGracePeriod is how long the gateway may go without a heartbeat ACK
	// before it is treated as dead. Discord's gateway heartbeat interval is
	// ~41s, so this allows roughly two missed ACKs.
	ackGracePeriod = 120 * time.Second

	// gatewayDeadline is how long the gateway may stay down before the process
	// exits. Long enough for discordgo to reconnect by itself, and for restarts
	// during a Discord outage to stay well under its 1000 logins a day.
	gatewayDeadline = 5 * time.Minute
)

// gatewayWatchdog writes a heartbeat file while the Discord gateway is actually
// connected, and exits the process once it has been down for gatewayDeadline.
// Exiting is what triggers the restart: Compose reports a container as unhealthy
// but only restarts one that has stopped.
//
// This exists because discordgo's internal reconnect loop can wedge: reconnect()
// is called synchronously from listen()/heartbeat(), and if a Close()/reconnect()
// race leaves s.wsConn non-nil, every retry short-circuits on ErrWSAlreadyOpen
// and returns. The loop exits silently, the process stays healthy, and the bot
// stops receiving messages with no further log output. That failure mode ran
// undetected from 2026-09-15 to 2026-09-22.
//
// Liveness is judged on heartbeat ACKs rather than the mere existence of a
// connection, so a socket that is open but not being serviced still trips it.
func (s *BotService) gatewayWatchdog() {
	ticker := time.NewTicker(heartbeatInterval)
	defer ticker.Stop()

	lastHealthy := time.Now()
	for {
		select {
		case <-s.ctx.Done():
			s.logger.Info("Gateway watchdog stopped")
			return
		case <-ticker.C:
			if s.gatewayHealthy() {
				lastHealthy = time.Now()
				s.writeHeartbeat()
			} else if down := time.Since(lastHealthy); down > gatewayDeadline {
				s.logger.Error("Gateway watchdog: gateway is dead, exiting to be restarted", "down_for", down.Round(time.Second))
				os.Exit(1)
			}
		}
	}
}

// gatewayHealthy reports whether the Discord gateway connection is live.
func (s *BotService) gatewayHealthy() bool {
	if s.session == nil {
		return false
	}

	// DataReady is cleared by discordgo when the connection drops.
	s.session.RLock()
	dataReady := s.session.DataReady
	lastAck := s.session.LastHeartbeatAck
	s.session.RUnlock()

	if !dataReady {
		s.logger.Warn("Gateway watchdog: session not ready, withholding heartbeat")
		return false
	}

	// A connection can linger while ACKs have stopped arriving; treat a
	// stale ACK as dead so the healthcheck restarts us.
	if age := time.Since(lastAck); age > ackGracePeriod {
		s.logger.Warn("Gateway watchdog: no heartbeat ACK, withholding heartbeat",
			"ack_age", age.Round(time.Second),
			"grace_period", ackGracePeriod,
		)
		return false
	}

	return true
}

// writeHeartbeat writes the current unix timestamp to the heartbeat file.
func (s *BotService) writeHeartbeat() {
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	if err := os.WriteFile(heartbeatFile, []byte(ts), 0644); err != nil {
		s.logger.Warn("Failed to write heartbeat", "error", err)
	}
}

func (s *BotService) registerHandlers() {
	s.logger.Debug("REGISTER_HANDLERS: Registering Discord handlers",
		"bot_service_ptr", fmt.Sprintf("%p", s),
		"session_ptr", fmt.Sprintf("%p", s.session),
	)

	s.session.AddHandler(s.onReady)
	s.session.AddHandler(s.onMessageCreate)
	s.session.AddHandler(s.onMessageUpdate)
	s.session.AddHandler(s.onInteractionCreate)

	s.logger.Debug("REGISTER_HANDLERS: All handlers registered successfully")
}

// onReady is called when the bot successfully connects to Discord
func (s *BotService) onReady(session *discordgo.Session, ready *discordgo.Ready) {
	s.logger.Info("Bot is ready",
		"username", ready.User.Username,
		"discriminator", ready.User.Discriminator,
		"guilds", len(ready.Guilds),
	)

	s.logger.Debug("ON_READY: Ready event fired",
		"bot_service_ptr", fmt.Sprintf("%p", s),
		"session_ptr", fmt.Sprintf("%p", session),
		"user_id", ready.User.ID,
	)

	// Register commands now that bot is connected
	if err := s.registerCommands(); err != nil {
		s.logger.Error("Failed to register slash commands", "error", err)
	} else {
		s.logger.Info("Slash commands registered successfully from service.go")
	}

	// Set bot status
	err := session.UpdateGameStatus(0, "🎵 Listening for music")
	if err != nil {
		s.logger.Error("Failed to set bot status", "error", err)
	}
}
