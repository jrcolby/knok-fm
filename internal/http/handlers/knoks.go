package handlers

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"knock-fm/internal/domain"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
)

const (
	DefaultPaginationLimit = 25
)

type KnoksHandler struct {
	logger   *slog.Logger
	knokRepo domain.KnokRepository
}

// KnoksResponse represents the paginated response for knoks
type KnoksResponse struct {
	Knoks   []*KnokDto `json:"knoks"`
	HasMore bool       `json:"has_more"`
	Cursor  *string    `json:"cursor,omitempty"`
}

type KnokDto struct {
	Title    string                 `json:"title"`
	PostedAt time.Time              `json:"posted_at"`
	ID       string                 `json:"id"`
	URL      string                 `json:"url"`
	Metadata map[string]interface{} `json:"metadata"`

	IsKnockermix bool `json:"is_knockermix"`
}

func newKnokDto(knok *domain.Knok) *KnokDto {
	// Title is nil while extraction is still processing
	title := "Processing..."
	if knok.Title != nil {
		title = *knok.Title
	}

	return &KnokDto{
		Title:        title,
		PostedAt:     knok.PostedAt,
		ID:           knok.ID.String(),
		URL:          knok.URL,
		Metadata:     knok.Metadata,
		IsKnockermix: knok.IsKnockermix,
	}
}

// knockermixOnly reports whether the request asked for crew mixes only
func knockermixOnly(r *http.Request) bool {
	only, _ := strconv.ParseBool(r.URL.Query().Get("knockermix"))
	return only
}

func NewKnoksHandler(logger *slog.Logger, knokRepo domain.KnokRepository) *KnoksHandler {
	return &KnoksHandler{
		logger:   logger,
		knokRepo: knokRepo,
	}
}

// parseCursor parses a cursor string into a time.Time pointer
func (h *KnoksHandler) parseCursor(cursorStr string) (*time.Time, error) {
	if cursorStr == "" {
		return nil, nil
	}
	parsed, err := time.Parse(time.RFC3339, cursorStr)
	if err != nil {
		return nil, err
	}
	return &parsed, nil
}

// buildKnokResponse creates paginated response from domain knoks
func (h *KnoksHandler) buildKnokResponse(knoks []*domain.Knok, requestedLimit int) *KnoksResponse {
	// Determine if there are more results
	hasMore := len(knoks) > requestedLimit
	if hasMore {
		// Remove the extra knok that was fetched to check for more results
		knoks = knoks[:requestedLimit]
	}

	knokDtos := make([]*KnokDto, 0, len(knoks))
	for _, knok := range knoks {
		knokDtos = append(knokDtos, newKnokDto(knok))
	}

	response := &KnoksResponse{
		Knoks:   knokDtos,
		HasMore: hasMore,
	}

	// Set next cursor if there are more results
	if hasMore && len(knoks) > 0 {
		lastKnok := knoks[len(knoks)-1]
		cursorStr := lastKnok.PostedAt.Format(time.RFC3339)
		response.Cursor = &cursorStr
	}

	return response
}

// writeJSONResponse writes a JSON response to the ResponseWriter
func (h *KnoksHandler) writeJSONResponse(w http.ResponseWriter, data interface{}) {
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(data); err != nil {
		h.logger.Error("Failed to encode response", "error", err)
		http.Error(w, "Internal server error", http.StatusInternalServerError)
	}
}

// writeJSONError writes an error the frontend can show to the user
func (h *KnoksHandler) writeJSONError(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]string{"message": message})
}

func (h *KnoksHandler) GetRandomKnok(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	knok, err := h.knokRepo.GetRandom(ctx, knockermixOnly(r))
	if errors.Is(err, sql.ErrNoRows) {
		http.Error(w, "No knoks found", http.StatusNotFound)
		return
	}
	if err != nil {
		h.logger.Error("Failed to retrieve knok", "error", err)
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}
	response := newKnokDto(knok)
	h.logger.Info("Retrieved random knok", "title", response.Title)
	h.writeJSONResponse(w, response)

}
func (h *KnoksHandler) SearchKnoks(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	// Get and validate search query
	query := r.URL.Query().Get("q")
	if query == "" {
		http.Error(w, "Search query is required", http.StatusBadRequest)
		return
	}

	// Trim whitespace and limit length
	query = strings.TrimSpace(query)
	if len(query) > 500 { // Reasonable search term limit
		http.Error(w, "Search query too long (max 500 characters)", http.StatusBadRequest)
		return
	}
	// Parse pagination parameters
	limit := DefaultPaginationLimit

	// Parse cursor parameter
	cursor, err := h.parseCursor(r.URL.Query().Get("cursor"))
	if err != nil {
		h.logger.Warn("Invalid cursor format", "cursor", r.URL.Query().Get("cursor"), "error", err)
		http.Error(w, "Invalid cursor format", http.StatusBadRequest)
		return
	}

	// Parse limit parameter
	if limitStr := r.URL.Query().Get("limit"); limitStr != "" {
		if parsed, err := strconv.Atoi(limitStr); err == nil && parsed > 0 && parsed <= 100 {
			limit = parsed
		}
	}

	// Request one more item than the limit to determine if there are more results
	knoks, err := h.knokRepo.Search(ctx, query, knockermixOnly(r), cursor, limit+1)
	if err != nil {
		h.logger.Error("Failed to retrieve knoks", "error", err)
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}

	response := h.buildKnokResponse(knoks, limit)
	h.logger.Info("Search completed", "query", query, "count", len(response.Knoks), "has_more", response.HasMore)
	h.writeJSONResponse(w, response)
}

// GetKnoks handles GET /api/v1/knoks - global timeline across all servers
func (h *KnoksHandler) GetKnoks(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	// Parse pagination parameters
	limit := DefaultPaginationLimit

	// Parse cursor parameter
	cursor, err := h.parseCursor(r.URL.Query().Get("cursor"))
	if err != nil {
		h.logger.Warn("Invalid cursor format", "cursor", r.URL.Query().Get("cursor"), "error", err)
		http.Error(w, "Invalid cursor format", http.StatusBadRequest)
		return
	}

	// Parse limit parameter
	if limitStr := r.URL.Query().Get("limit"); limitStr != "" {
		if parsed, err := strconv.Atoi(limitStr); err == nil && parsed > 0 && parsed <= 100 {
			limit = parsed
		}
	}

	// Request one more item than the limit to determine if there are more results
	knoks, err := h.knokRepo.GetRecent(ctx, knockermixOnly(r), cursor, limit+1)
	if err != nil {
		h.logger.Error("Failed to retrieve knoks (global)", "error", err)
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}

	response := h.buildKnokResponse(knoks, limit)
	h.logger.Info("Retrieved knoks (global)", "count", len(response.Knoks), "has_more", response.HasMore)
	h.writeJSONResponse(w, response)
}

func (h *KnoksHandler) GetKnoksByServer(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	// Get server ID from path
	serverID := r.PathValue("serverId")
	if serverID == "" {
		http.Error(w, "Server ID is required", http.StatusBadRequest)
		return
	}

	// Parse pagination parameters
	limit := DefaultPaginationLimit

	// Parse cursor parameter
	cursor, err := h.parseCursor(r.URL.Query().Get("cursor"))
	if err != nil {
		h.logger.Warn("Invalid cursor format", "cursor", r.URL.Query().Get("cursor"), "error", err)
		http.Error(w, "Invalid cursor format", http.StatusBadRequest)
		return
	}

	// Parse limit parameter
	if limitStr := r.URL.Query().Get("limit"); limitStr != "" {
		if parsed, err := strconv.Atoi(limitStr); err == nil && parsed > 0 && parsed <= 100 {
			limit = parsed
		}
	}

	// Request one more item than the limit to determine if there are more results
	knoks, err := h.knokRepo.GetRecentByServer(ctx, serverID, cursor, limit+1)
	if err != nil {
		h.logger.Error("Failed to retrieve knoks", "error", err, "server_id", serverID)
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}

	response := h.buildKnokResponse(knoks, limit)
	h.logger.Info("Retrieved knoks", "count", len(response.Knoks), "server_id", serverID, "has_more", response.HasMore)
	h.writeJSONResponse(w, response)
}

// DeleteKnokResponse represents the response when a knok is deleted
type DeleteKnokResponse struct {
	Message string `json:"message"`
	KnokID  string `json:"knok_id"`
	URL     string `json:"url"`
	Title   string `json:"title"`
}

// DeleteKnok handles DELETE /api/v1/admin/knoks/:id
func (h *KnoksHandler) DeleteKnok(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	// Get knok ID from path
	knokIDStr := r.PathValue("id")
	if knokIDStr == "" {
		http.Error(w, "Knok ID is required", http.StatusBadRequest)
		return
	}

	// Parse UUID
	knokID, err := uuid.Parse(knokIDStr)
	if err != nil {
		h.logger.Warn("Invalid knok ID format", "id", knokIDStr, "error", err)
		http.Error(w, "Invalid knok ID format", http.StatusBadRequest)
		return
	}

	// Check if knok exists and get its details before deletion
	knok, err := h.knokRepo.GetByID(ctx, knokID)
	if err != nil {
		h.logger.Error("Failed to get knok", "error", err, "knok_id", knokID)
		http.Error(w, "Knok not found", http.StatusNotFound)
		return
	}

	// Delete the knok
	if err := h.knokRepo.Delete(ctx, knokID); err != nil {
		h.logger.Error("Failed to delete knok", "error", err, "knok_id", knokID)
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}

	h.logger.Info("Knok deleted successfully", "knok_id", knokID, "url", knok.URL, "title", knok.Title)

	// Return success response with deletion details
	title := ""
	if knok.Title != nil {
		title = *knok.Title
	}

	response := DeleteKnokResponse{
		Message: "Knok deleted successfully",
		KnokID:  knokID.String(),
		URL:     knok.URL,
		Title:   title,
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	if err := json.NewEncoder(w).Encode(response); err != nil {
		h.logger.Error("Failed to encode delete response", "error", err)
	}
}

// UpdateKnokRequest represents the request body for updating a knok
// Omitted fields are left alone. An empty description or image clears the
// field and lets the next metadata refresh fill it in again.
type UpdateKnokRequest struct {
	Title        *string `json:"title,omitempty"`
	Description  *string `json:"description,omitempty"`
	Image        *string `json:"image,omitempty"`
	IsKnockermix *bool   `json:"is_knockermix,omitempty"`
}

const (
	maxTitleLength       = 500 // knoks.title is VARCHAR(500)
	maxDescriptionLength = 5000
	maxImageURLLength    = 2048
	maxAdminBodyBytes    = 64 << 10
)

// normalize trims the request's text fields and validates them
func (req *UpdateKnokRequest) normalize() error {
	for _, field := range []*string{req.Title, req.Description, req.Image} {
		if field != nil {
			*field = strings.TrimSpace(*field)
		}
	}
	if req.Title != nil {
		if *req.Title == "" {
			return errors.New("title cannot be empty")
		}
		if utf8.RuneCountInString(*req.Title) > maxTitleLength {
			return fmt.Errorf("title too long (max %d characters)", maxTitleLength)
		}
	}
	if req.Description != nil && utf8.RuneCountInString(*req.Description) > maxDescriptionLength {
		return fmt.Errorf("description too long (max %d characters)", maxDescriptionLength)
	}
	if req.Image != nil && *req.Image != "" {
		if len(*req.Image) > maxImageURLLength {
			return errors.New("thumbnail URL too long")
		}
		parsed, err := url.Parse(*req.Image)
		if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
			return errors.New("thumbnail must be an http(s) URL")
		}
	}
	return nil
}

// UpdateKnok handles PATCH /api/knoks/:id
func (h *KnoksHandler) UpdateKnok(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	// Get knok ID from path
	knokIDStr := r.PathValue("id")
	if knokIDStr == "" {
		http.Error(w, "Knok ID is required", http.StatusBadRequest)
		return
	}

	// Parse UUID
	knokID, err := uuid.Parse(knokIDStr)
	if err != nil {
		h.logger.Warn("Invalid knok ID format", "id", knokIDStr, "error", err)
		http.Error(w, "Invalid knok ID format", http.StatusBadRequest)
		return
	}

	// Parse request body
	var req UpdateKnokRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxAdminBodyBytes)).Decode(&req); err != nil {
		h.logger.Warn("Invalid request body", "error", err)
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}
	if err := req.normalize(); err != nil {
		h.writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}

	// Check if knok exists
	knok, err := h.knokRepo.GetByID(ctx, knokID)
	if err != nil {
		h.logger.Error("Failed to get knok", "error", err, "knok_id", knokID)
		http.Error(w, "Knok not found", http.StatusNotFound)
		return
	}

	// Hand-edited fields are pinned so a metadata refresh won't overwrite them
	contentChanged := false
	if req.Title != nil {
		knok.Title = req.Title
		knok.SetManualField("title", true)
		contentChanged = true
	}
	if req.Description != nil {
		knok.SetManualField("description", *req.Description != "")
		knok.Metadata["description"] = *req.Description
		contentChanged = true
	}
	if req.Image != nil {
		knok.SetManualField("image", *req.Image != "")
		knok.Metadata["image"] = *req.Image
		contentChanged = true
	}

	if !contentChanged && req.IsKnockermix == nil {
		h.writeJSONError(w, http.StatusBadRequest, "No fields to update")
		return
	}

	if contentChanged {
		if err := h.knokRepo.Update(ctx, knok); err != nil {
			h.logger.Error("Failed to update knok", "error", err, "knok_id", knokID)
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}
	}

	if req.IsKnockermix != nil {
		if err := h.knokRepo.SetKnockermix(ctx, knokID, *req.IsKnockermix); err != nil {
			h.logger.Error("Failed to set knockermix flag", "error", err, "knok_id", knokID)
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}
		knok.IsKnockermix = *req.IsKnockermix
	}

	h.logger.Info("Knok updated successfully", "knok_id", knokID, "title", knok.Title)

	response := newKnokDto(knok)

	h.writeJSONResponse(w, response)
}

// RefreshKnokRequest represents the request body for refreshing a knok's metadata
type RefreshKnokRequest struct {
	URL *string `json:"url,omitempty"`
}

// RefreshKnok handles POST /api/v1/admin/knoks/:id/refresh
func (h *KnoksHandler) RefreshKnok(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	// Get knok ID from path
	knokIDStr := r.PathValue("id")
	if knokIDStr == "" {
		http.Error(w, "Knok ID is required", http.StatusBadRequest)
		return
	}

	// Parse UUID
	knokID, err := uuid.Parse(knokIDStr)
	if err != nil {
		h.logger.Warn("Invalid knok ID format", "id", knokIDStr, "error", err)
		http.Error(w, "Invalid knok ID format", http.StatusBadRequest)
		return
	}

	// Parse request body (optional URL — empty body is valid)
	var req RefreshKnokRequest
	if r.Body != nil {
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxAdminBodyBytes)).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
			h.logger.Warn("Invalid request body", "error", err)
			http.Error(w, "Invalid request body", http.StatusBadRequest)
			return
		}
	}

	// Check if knok exists
	knok, err := h.knokRepo.GetByID(ctx, knokID)
	if err != nil {
		h.logger.Error("Failed to get knok", "error", err, "knok_id", knokID)
		http.Error(w, "Knok not found", http.StatusNotFound)
		return
	}

	// Update URL if new one provided
	if req.URL != nil && *req.URL != "" && *req.URL != knok.URL {
		h.logger.Info("Updating knok URL", "knok_id", knokID, "old_url", knok.URL, "new_url", *req.URL)
		knok.URL = *req.URL
		if err := h.knokRepo.Update(ctx, knok); err != nil {
			h.logger.Error("Failed to update knok", "error", err, "knok_id", knokID)
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}
	}

	if err := h.knokRepo.QueueExtraction(ctx, knokID); err != nil {
		h.logger.Error("Failed to queue metadata extraction", "error", err, "knok_id", knokID)
		http.Error(w, "Failed to queue metadata extraction", http.StatusInternalServerError)
		return
	}

	h.logger.Info("Knok refresh initiated successfully",
		"knok_id", knokID,
		"url", knok.URL,
	)

	response := newKnokDto(knok)

	h.writeJSONResponse(w, response)
}
