package httpapi

import (
	"bufio"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/opensovereignchess/osc-ui/apps/server/internal/protocol"
	"github.com/opensovereignchess/osc-ui/apps/server/internal/rooms"
	"github.com/opensovereignchess/osc-ui/apps/server/internal/testutil"
)

// A small real RFC6455 test client: use masked text frames and consume the same
// HTTP/WebSocket transport as deployed browsers, without a third-party library.
type snapshotSocket struct {
	net.Conn
	reader *bufio.Reader
}

const snapshotFrontendOrigin = "https://play.example"

func connectSnapshotSocket(t *testing.T, origin, room, token string) *snapshotSocket {
	t.Helper()
	conn, err := net.DialTimeout("tcp", strings.TrimPrefix(origin, "http://"), 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
	_, err = fmt.Fprintf(conn, "GET /api/rooms/%s/ws?rules=2 HTTP/1.1\r\nHost: %s\r\nOrigin: %s\r\nConnection: Upgrade\r\nUpgrade: websocket\r\nSec-WebSocket-Version: 13\r\nSec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\nCookie: %s=%s\r\n\r\n", room, strings.TrimPrefix(origin, "http://"), snapshotFrontendOrigin, sessionCookieName, token)
	if err != nil {
		t.Fatal(err)
	}
	reader := bufio.NewReader(conn)
	response, err := http.ReadResponse(reader, nil)
	if err != nil || response.StatusCode != http.StatusSwitchingProtocols {
		t.Fatalf("upgrade: %v %v", response, err)
	}
	return &snapshotSocket{Conn: conn, reader: reader}
}

func (s *snapshotSocket) send(t *testing.T, kind string, payload any) {
	t.Helper()
	data := mustEncode(kind, payload)
	frame := []byte{0x81}
	if len(data) < 126 {
		frame = append(frame, 0x80|byte(len(data)))
	} else {
		frame = append(frame, 0x80|126, byte(len(data)>>8), byte(len(data)))
	}
	mask := [4]byte{1, 2, 3, 4}
	frame = append(frame, mask[:]...)
	for i, b := range data {
		frame = append(frame, b^mask[i%4])
	}
	if _, err := s.Write(frame); err != nil {
		t.Fatal(err)
	}
}

func (s *snapshotSocket) receive(t *testing.T, kind string, target any) int {
	t.Helper()
	for {
		header := make([]byte, 2)
		if _, err := io.ReadFull(s.reader, header); err != nil {
			t.Fatal(err)
		}
		length := uint64(header[1] & 127)
		if length == 126 {
			ext := make([]byte, 2)
			if _, err := io.ReadFull(s.reader, ext); err != nil {
				t.Fatal(err)
			}
			length = uint64(binary.BigEndian.Uint16(ext))
		} else if length == 127 {
			ext := make([]byte, 8)
			if _, err := io.ReadFull(s.reader, ext); err != nil {
				t.Fatal(err)
			}
			length = binary.BigEndian.Uint64(ext)
		}
		if header[0] != 0x81 || header[1]&0x80 != 0 || length > 1<<22 {
			t.Fatal("unexpected server frame")
		}
		body := make([]byte, length)
		if _, err := io.ReadFull(s.reader, body); err != nil {
			t.Fatal(err)
		}
		var envelope protocol.Envelope
		if err := json.Unmarshal(body, &envelope); err != nil {
			t.Fatal(err)
		}
		if envelope.Type == protocol.TypePlayerJoined || envelope.Type == protocol.TypePlayerLeft {
			continue
		}
		if envelope.Type != kind {
			t.Fatalf("wanted %s, got %s", kind, body)
		}
		if err := json.Unmarshal(envelope.Payload, target); err != nil {
			t.Fatal(err)
		}
		return len(body)
	}
}

func TestRoomWebSocketRejectsUntrustedOrigins(t *testing.T) {
	db := testutil.OpenSQLite(t)
	store := rooms.NewStore(db)
	const token = "websocket-origin-player"
	user := testutil.CreateUser(t, db, tokenHash(token))
	room, err := store.Create(user)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(NewHandler(store, db, snapshotFrontendOrigin))
	defer server.Close()

	socket := connectSnapshotSocket(t, server.URL, room.Code, token)
	defer socket.Close()
	var state protocol.RoomState
	socket.receive(t, protocol.TypeRoomState, &state)
	if state.You.Seat != protocol.SeatPlayer1 {
		t.Fatalf("allowed origin did not connect as player 1: %v", state.You.Seat)
	}

	for _, tc := range []struct {
		name    string
		origins []string
	}{
		{"unlisted same-site origin", []string{"https://untrusted.play.example"}},
		{"missing origin", nil},
		{"opaque origin", []string{"null"}},
		{"multiple origins", []string{snapshotFrontendOrigin, "https://untrusted.play.example"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req, err := http.NewRequest(http.MethodGet, server.URL+"/api/rooms/"+room.Code+"/ws?rules=2", nil)
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Connection", "Upgrade")
			req.Header.Set("Upgrade", "websocket")
			req.Header.Set("Sec-WebSocket-Version", "13")
			req.Header.Set("Sec-WebSocket-Key", "dGhlIHNhbXBsZSBub25jZQ==")
			for _, origin := range tc.origins {
				req.Header.Add("Origin", origin)
			}
			req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: token})

			response, err := server.Client().Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer response.Body.Close()
			if response.StatusCode != http.StatusForbidden {
				t.Fatalf("upgrade status = %d, want 403", response.StatusCode)
			}
		})
	}
}

func TestSnapshotRealWebsocketPlayersObserverAndRefresh(t *testing.T) {
	db := testutil.OpenSQLite(t)
	store := rooms.NewStore(db)
	tokens := []string{"snapshot-one", "snapshot-two", "snapshot-observer"}
	users := []string{}
	for _, token := range tokens {
		users = append(users, testutil.CreateUser(t, db, tokenHash(token)))
	}
	room, err := store.Create(users[0])
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(NewHandler(store, db, snapshotFrontendOrigin))
	defer server.Close()
	sockets := []*snapshotSocket{}
	var state protocol.RoomState
	for i, token := range tokens {
		socket := connectSnapshotSocket(t, server.URL, room.Code, token)
		sockets = append(sockets, socket)
		state = protocol.RoomState{}
		size := socket.receive(t, protocol.TypeRoomState, &state)
		expected := []protocol.Seat{protocol.SeatPlayer1, protocol.SeatPlayer2, protocol.SeatObserver}[i]
		if state.You.Seat != expected || state.Position == nil || len(state.Position.LegalActions) == 0 || len(state.Position.Pieces) == 0 || state.Position.Revision != 0 {
			t.Fatal("missing authoritative initial snapshot")
		}
		if state.Position.TurnElapsedMS == nil || *state.Position.TurnElapsedMS < 0 {
			t.Fatal("missing initial turn clock")
		}
		if i == 0 {
			t.Logf("initial room_state: %d bytes", size)
		}
	}
	defer func() {
		for _, socket := range sockets {
			_ = socket.Close()
		}
	}()
	var rejected protocol.MoveRejected
	sockets[2].send(t, protocol.TypeMakeMove, state.Position.LegalActions[0].Action)
	sockets[2].receive(t, protocol.TypeMoveRejected, &rejected)
	if rejected.Code != "not_player" {
		t.Fatal(rejected)
	}
	var total time.Duration
	maxBytes := 0
	const count = 20
	for i := 0; i < count; i++ {
		action := state.Position.LegalActions[i%len(state.Position.LegalActions)].Action
		start := time.Now()
		sockets[i%2].send(t, protocol.TypeMakeMove, action)
		var applied protocol.Move
		for _, socket := range sockets {
			applied = protocol.Move{}
			size := socket.receive(t, protocol.TypeMoveApplied, &applied)
			if size > maxBytes {
				maxBytes = size
			}
			if applied.Position == nil || applied.Seq != i+1 || applied.Position.Revision != uint64(i+1) || applied.Position.LastAction == nil || applied.Position.Notation == "" || len(applied.Position.LegalActions) == 0 {
				t.Fatal("incomplete committed snapshot")
			}
			if applied.Position.TurnElapsedMS == nil || *applied.Position.TurnElapsedMS < 0 {
				t.Fatal("missing committed turn clock")
			}
		}
		total += time.Since(start)
		state.Position = applied.Position
	}
	state = protocol.RoomState{}
	sockets[0].send(t, protocol.TypeJoinRoom, protocol.JoinRoom{RoomCode: room.Code})
	sockets[0].receive(t, protocol.TypeRoomState, &state)
	if state.Seq != count || state.Position == nil || state.Position.Revision != count || len(state.Moves) != count || state.InitialPosition == nil {
		t.Fatal("refresh lost state/history")
	}
	if state.Position.TurnElapsedMS == nil || *state.Position.TurnElapsedMS < 0 {
		t.Fatal("refresh lost the current turn clock")
	}
	for _, move := range state.Moves {
		if move.Position == nil || move.Position.Revision != uint64(move.Seq) || len(move.Position.Pieces) == 0 || len(move.Position.LegalActions) != 0 {
			t.Fatal("history snapshot missing or contains live-only options")
		}
	}
	// Reconnect with the same durable identity restores the seat and full snapshot.
	_ = sockets[0].Close()
	restored := connectSnapshotSocket(t, server.URL, room.Code, tokens[0])
	defer restored.Close()
	restored.receive(t, protocol.TypeRoomState, &state)
	if state.You.Seat != protocol.SeatPlayer1 || state.Seq != count {
		t.Fatal("reconnect lost durable state")
	}
	stale := state.Position.LegalActions[0].Action
	stale.Seq--
	restored.send(t, protocol.TypeMakeMove, stale)
	restored.receive(t, protocol.TypeMoveRejected, &rejected)
	if rejected.Code != "revision_mismatch" {
		t.Fatal(rejected)
	}
	t.Logf("%d local moves, send-to-all-three-sockets average %s; max move_applied %d bytes", count, total/count, maxBytes)
}
