package httpapi

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/opensovereignchess/osc-ui/apps/server/internal/protocol"
	"github.com/opensovereignchess/osc-ui/apps/server/internal/rooms"
	"github.com/opensovereignchess/osc-ui/apps/server/internal/rules"
	"github.com/opensovereignchess/osc-ui/apps/server/internal/ws"
)

type healthResponse struct {
	Status string `json:"status"`
}

const sessionCookieName = "osc_session"

type sessionStore interface {
	CreateAnonymousSession(ctx context.Context, tokenHash string) (string, error)
	UserByTokenHash(ctx context.Context, tokenHash string) (string, bool, error)
}

type Handler struct {
	rooms                   *rooms.Store
	sessions                sessionStore
	allowedWebSocketOrigins map[string]struct{}
}

type createRoomResponse struct {
	RoomCode string `json:"roomCode"`
	RoomURL  string `json:"roomUrl"`
}

func NewHandler(roomStore *rooms.Store, sessions sessionStore, webSocketOrigins ...string) http.Handler {
	allowedOrigins := make(map[string]struct{}, len(webSocketOrigins))
	for _, origin := range webSocketOrigins {
		origin = strings.TrimSpace(origin)
		if origin != "" && origin != "null" {
			allowedOrigins[origin] = struct{}{}
		}
	}
	handler := &Handler{rooms: roomStore, sessions: sessions, allowedWebSocketOrigins: allowedOrigins}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /", handleRoot)
	mux.HandleFunc("GET /healthz", handleHealth)
	mux.Handle("POST /api/analysis", newAnalysisHandler())
	mux.HandleFunc("OPTIONS /api/analysis", handleOptions)
	mux.Handle("POST /api/computer", newComputerHandler())
	mux.HandleFunc("OPTIONS /api/computer", handleOptions)
	mux.HandleFunc("GET /api/me/games", handler.handleMyGames)
	mux.HandleFunc("OPTIONS /api/me/games", handleOptions)
	mux.HandleFunc("POST /api/rooms", handler.handleCreateRoom)
	mux.HandleFunc("OPTIONS /api/rooms", handleOptions)
	mux.HandleFunc("GET /api/rooms/{roomCode}", handler.handleRoomEntry)
	mux.HandleFunc("OPTIONS /api/rooms/{roomCode}", handleOptions)
	mux.HandleFunc("GET /api/rooms/{roomCode}/ws", handler.handleRoomWebsocket)
	return withCORS(mux)
}

func handleRoot(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("Open Sovereign Chess server\n"))
}

func handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, healthResponse{Status: "ok"})
}

func handleOptions(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) handleMyGames(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	response := protocol.MyGamesResponse{Games: []protocol.ActiveGameSummary{}, CompletedGames: []protocol.CompletedGameSummary{}}
	cookie, err := r.Cookie(sessionCookieName)
	if err != nil || cookie.Value == "" {
		writeJSON(w, http.StatusOK, response)
		return
	}
	userID, ok, err := h.sessions.UserByTokenHash(r.Context(), tokenHash(cookie.Value))
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, protocol.Error{Message: "could not load games"})
		return
	}
	if !ok {
		writeJSON(w, http.StatusOK, response)
		return
	}
	games, err := h.rooms.ListMyGames(r.Context(), userID)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, protocol.Error{Message: "could not load games"})
		return
	}
	writeJSON(w, http.StatusOK, games)
}

func (h *Handler) handleRoomEntry(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	// Unlike userID, this lookup must never create a session or claim a seat.
	userID := ""
	if cookie, err := r.Cookie(sessionCookieName); err == nil && cookie.Value != "" {
		id, ok, err := h.sessions.UserByTokenHash(r.Context(), tokenHash(cookie.Value))
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, protocol.Error{Message: "could not load room"})
			return
		}
		if ok {
			userID = id
		}
	}
	state, err := h.rooms.Snapshot(r.PathValue("roomCode"), userID)
	if errors.Is(err, rooms.ErrRoomNotFound) {
		writeJSON(w, http.StatusNotFound, protocol.Error{Message: "room not found"})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, protocol.Error{Message: "could not load room"})
		return
	}
	response := protocol.RoomEntry{RoomCode: state.RoomCode, ClaimedSeats: len(state.Players),
		Completed: state.Position != nil && state.Position.Game != nil && state.Position.Game.Result != nil}
	if userID != "" && (state.You.Seat == protocol.SeatPlayer1 || state.You.Seat == protocol.SeatPlayer2) {
		response.YourSeat = &state.You.Seat
	}
	writeJSON(w, http.StatusOK, response)
}

func (h *Handler) handleCreateRoom(w http.ResponseWriter, r *http.Request) {
	userID, err := h.userID(w, r)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, protocol.Error{Message: "could not create anonymous user"})
		return
	}
	room, err := h.rooms.Create(userID)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, protocol.Error{Message: "could not create room"})
		return
	}
	writeJSON(w, http.StatusCreated, createRoomResponse{
		RoomCode: room.Code,
		RoomURL:  "/play?room=" + room.Code,
	})
}

func (h *Handler) handleRoomWebsocket(w http.ResponseWriter, r *http.Request) {
	// Browser WebSockets use cookies but are not protected by CORS.
	origins := r.Header.Values("Origin")
	if len(origins) != 1 {
		http.Error(w, "WebSocket origin not allowed", http.StatusForbidden)
		return
	}
	if _, allowed := h.allowedWebSocketOrigins[origins[0]]; !allowed {
		http.Error(w, "WebSocket origin not allowed", http.StatusForbidden)
		return
	}

	roomCode := strings.ToUpper(strings.TrimSpace(r.PathValue("roomCode")))
	if roomCode == "" {
		writeJSON(w, http.StatusBadRequest, protocol.Error{Message: "missing room code"})
		return
	}
	if !h.rooms.Exists(roomCode) {
		writeJSON(w, http.StatusNotFound, protocol.Error{Message: "room not found"})
		return
	}
	// Older clients execute accepted actions with incompatible TypeScript rules.
	// Require the rendering-snapshot bridge instead of silently desynchronizing.
	if version := r.URL.Query().Get("rules"); version != "1" && version != "2" {
		writeJSON(w, http.StatusUpgradeRequired, protocol.Error{Message: "refresh the page to update the game client"})
		return
	}
	userID, err := h.userID(w, r)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, protocol.Error{Message: "could not create anonymous user"})
		return
	}

	conn, err := ws.Upgrade(w, r)
	if err != nil {
		return
	}
	defer conn.Close()

	_, client, err := h.rooms.Join(roomCode, userID)
	if err != nil {
		_ = conn.WriteText(mustEncode(protocol.TypeError, protocol.Error{Message: "room not found"}))
		return
	}
	defer h.leave(roomCode, client.ID)

	if err := h.rooms.SendSnapshot(roomCode, client.UserID, client.ID); err != nil {
		_ = conn.WriteText(mustEncode(protocol.TypeError, protocol.Error{Message: "could not load room"}))
		return
	}
	if client.NewlyClaimed && client.Seat != protocol.SeatObserver {
		h.rooms.BroadcastExcept(roomCode, client.ID, mustEncode(protocol.TypePlayerJoined, protocol.PlayerEvent{
			Player: protocol.Player{ID: client.UserID, Seat: client.Seat},
		}))
	}

	go func() {
		for message := range client.Send {
			if err := conn.WriteText(message); err != nil {
				return
			}
		}
	}()

	for {
		message, err := conn.ReadText()
		if err != nil {
			if !errors.Is(err, io.EOF) {
				h.sendError(roomCode, client.ID, "connection read failed")
			}
			return
		}
		h.handleClientMessage(roomCode, client.ID, client.UserID, message)
	}
}

func (h *Handler) handleClientMessage(roomCode string, clientID string, userID string, message []byte) {
	var envelope protocol.Envelope
	if err := json.Unmarshal(message, &envelope); err != nil {
		h.sendError(roomCode, clientID, "invalid message")
		return
	}

	switch envelope.Type {
	case protocol.TypeJoinRoom:
		if err := h.rooms.SendSnapshot(roomCode, userID, clientID); err != nil {
			h.sendError(roomCode, clientID, "could not load room")
		}
	case protocol.TypeMakeMove:
		move, err := protocol.Decode[protocol.ClientMove](envelope.Payload)
		if err != nil {
			h.sendMoveRejected(roomCode, clientID, 0, "malformed_action", "invalid move")
			return
		}
		if _, err := h.rooms.ApplyMove(roomCode, userID, move); err != nil {
			h.sendMoveRejected(roomCode, clientID, move.Seq, moveRejectCode(err), moveRejectReason(err))
		}
	case protocol.TypeGameCommand:
		command, err := protocol.Decode[protocol.GameCommand](envelope.Payload)
		if err != nil {
			h.rooms.Send(roomCode, clientID, mustEncode(protocol.TypeGameRejected, protocol.GameRejected{
				Code: "malformed_action", Reason: "Invalid game command.",
			}))
			return
		}
		if err := h.rooms.ApplyGameCommand(roomCode, userID, command); err != nil {
			reason := moveRejectReason(err)
			if errors.Is(err, rooms.ErrGameCommand) {
				reason = err.Error()
			}
			h.rooms.Send(roomCode, clientID, mustEncode(protocol.TypeGameRejected, protocol.GameRejected{
				Code: moveRejectCode(err), Reason: reason, Version: command.Version,
			}))
		}
	default:
		h.sendError(roomCode, clientID, "unknown message type")
	}
}

func (h *Handler) leave(roomCode string, clientID string) {
	left, shouldBroadcast := h.rooms.Leave(roomCode, clientID)
	if left == nil || !shouldBroadcast {
		return
	}
	h.rooms.Broadcast(roomCode, mustEncode(protocol.TypePlayerLeft, protocol.PlayerEvent{Player: *left}))
}

func (h *Handler) sendError(roomCode string, clientID string, message string) {
	h.rooms.Send(roomCode, clientID, mustEncode(protocol.TypeError, protocol.Error{Message: message}))
}

func (h *Handler) sendMoveRejected(roomCode string, clientID string, seq int, code, reason string) {
	h.rooms.Send(roomCode, clientID, mustEncode(protocol.TypeMoveRejected, protocol.MoveRejected{
		Code:   code,
		Reason: reason,
		Seq:    seq,
	}))
}

func (h *Handler) userID(w http.ResponseWriter, r *http.Request) (string, error) {
	if cookie, err := r.Cookie(sessionCookieName); err == nil && cookie.Value != "" {
		userID, ok, err := h.sessions.UserByTokenHash(r.Context(), tokenHash(cookie.Value))
		if err != nil {
			return "", err
		}
		if ok {
			return userID, nil
		}
	}

	token, err := sessionToken()
	if err != nil {
		return "", err
	}
	userID, err := h.sessions.CreateAnonymousSession(r.Context(), tokenHash(token))
	if err != nil {
		return "", err
	}
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    token,
		Path:     "/",
		MaxAge:   int((180 * 24 * time.Hour).Seconds()),
		HttpOnly: true,
		Secure:   isSecureRequest(r),
		SameSite: http.SameSiteLaxMode,
	})
	return userID, nil
}

func sessionToken() (string, error) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b[:]), nil
}

func tokenHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func isSecureRequest(r *http.Request) bool {
	return r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
}

func moveRejectCode(err error) string {
	var ruleError *rules.RuleError
	if errors.As(err, &ruleError) {
		return ruleError.Code
	}
	switch {
	case errors.Is(err, rooms.ErrNotPlayer):
		return "not_player"
	case errors.Is(err, rooms.ErrWrongTurn):
		return "wrong_turn"
	case errors.Is(err, rooms.ErrBadSequence):
		return "revision_mismatch"
	case errors.Is(err, rooms.ErrGameInactive):
		return "game_inactive"
	case errors.Is(err, rooms.ErrGameCommand):
		return "game_command_invalid"
	default:
		return "internal_error"
	}
}

func moveRejectReason(err error) string {
	var ruleError *rules.RuleError
	if errors.As(err, &ruleError) {
		return "illegal action: " + ruleError.Code
	}
	switch {
	case errors.Is(err, rooms.ErrNotPlayer):
		return "observers cannot move"
	case errors.Is(err, rooms.ErrWrongTurn):
		return "wrong turn"
	case errors.Is(err, rooms.ErrBadSequence):
		return "bad sequence"
	case errors.Is(err, rooms.ErrGameInactive):
		return err.Error()
	default:
		return "move rejected"
	}
}

func mustEncode(messageType string, payload any) []byte {
	message, err := protocol.Encode(messageType, payload)
	if err != nil {
		panic(err)
	}
	return message
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func withCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if origin := r.Header.Get("Origin"); origin != "" {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Access-Control-Allow-Credentials", "true")
			w.Header().Add("Vary", "Origin")
		} else {
			w.Header().Set("Access-Control-Allow-Origin", "*")
		}
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
		next.ServeHTTP(w, r)
	})
}
