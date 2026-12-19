import {
  createEffect,
  createSignal,
  onCleanup,
  onMount,
  on,
  Show,
  type Setter,
} from "solid-js";
import { GameProvider } from "../provider/GameProvider.tsx";
import { useGameSession } from "../session/useGameSession.ts";
import type { SessionAction } from "../session/types.ts";
import { trackGameStarted } from "../../app/analytics.ts";
import Button from "../../app/components/Button.tsx";
import Container from "../ui/container/Container.tsx";
import {
  createRoomEndpoint,
  makeMoveMessage,
  normalizeRoomCode,
  playRoomUrl,
  roomCodeFromLocation,
  roomWebsocketUrl,
  type RoomMove,
  type RoomState,
  type PositionView,
  type MoveRejected,
  type Seat,
  type ServerMessage,
  type GameCommand,
  type GameRejected,
  type GameUpdate,
} from "../online/protocol.ts";

import { createRoomEntryLookup, fetchRoomEntry } from "./roomEntry.ts";
import { watchRoomSocket } from "./roomConnection.ts";
import GameNotFound from "./GameNotFound.tsx";
import GameCompletion, { GameCompletionActions } from "./GameCompletion.tsx";

import "./play-main.css";

type ConnectionState =
  | "idle"
  | "creating"
  | "checking"
  | "connecting"
  | "connected"
  | "not-found"
  | "error";

interface ConnectionRequest {
  code: string;
  attempt: number;
}

interface ConnectOptions {
  optimisticPlayers?: number;
  optimisticSeat?: Seat;
}

export interface RoomInfo {
  code: string;
  role?: Seat;
  seq: number;
  turn: Seat;
  players: number;
}

type ValueSetter<T> = (value: T | ((current: T) => T)) => unknown;

export default function PlayMain() {
  const initialRoomCode =
    typeof window === "undefined" ? "" : roomCodeFromLocation(window.location);
  const [connectionRequest, setConnectionRequest] =
    createSignal<ConnectionRequest>({
      code: "",
      attempt: 0,
    });
  const [entryCode, setEntryCode] = createSignal(initialRoomCode);
  const [socket, setSocket] = createSignal<WebSocket>();
  const [status, setStatus] = createSignal<ConnectionState>(
    initialRoomCode ? "checking" : "idle",
  );
  const [error, setError] = createSignal<string>();
  const [roomInfo, setRoomInfo] = createSignal<RoomInfo>({
    code: initialRoomCode,
    seq: 0,
    turn: "player1",
    players: 0,
  });
  const createDisabled = () => isCreateDisabled(status(), roomInfo());
  const joinDisabled = () => isJoinDisabled(roomInfo());
  const boardVisible = () => isBoardVisible(roomInfo());
  const invitationVisible = () => isInvitationVisible(roomInfo(), status());

  const updateUrl = (code: string) => {
    const url = playRoomUrl(code);
    window.history.replaceState({}, "", url);
  };

  const connect = (code: string, options: ConnectOptions = {}) => {
    entryLookup.cancel();
    const normalized = normalizeRoomCode(code);
    if (!normalized) {
      setError("Enter a room code.");
      setStatus("error");
      return;
    }
    setError(undefined);
    setStatus("connecting");
    setEntryCode(normalized);
    setConnectionRequest((current) => ({
      code: normalized,
      attempt: current.attempt + 1,
    }));
    setRoomInfo({
      code: normalized,
      role: options.optimisticSeat,
      seq: 0,
      turn: "player1",
      players: options.optimisticPlayers ?? 0,
    });
    updateUrl(normalized);
  };

  const entryLookup = createRoomEntryLookup({
    load: fetchRoomEntry,
    checking: () => {
      setError(undefined);
      setStatus("checking");
    },
    invitation: () => setStatus("idle"),
    connect,
    notFound: () => {
      setError(undefined);
      setStatus("not-found");
      document.title = "Game not found | Play Sovereign Chess";
    },
    error: (message) => {
      setError(message);
      setStatus("error");
    },
  });
  const checkRoom = (code: string) => {
    const normalized = normalizeRoomCode(code);
    if (!normalized) {
      setError("Enter a room code.");
      setStatus("error");
      return;
    }
    setEntryCode(normalized);
    setRoomInfo({ code: normalized, seq: 0, turn: "player1", players: 0 });
    updateUrl(normalized);
    void entryLookup.check(normalized);
  };
  onMount(() => {
    if (initialRoomCode) checkRoom(initialRoomCode);
  });
  onCleanup(() => entryLookup.dispose());

  const createRoom = async () => {
    setStatus("creating");
    setError(undefined);
    try {
      const response = await fetch(createRoomEndpoint(), {
        credentials: "include",
        method: "POST",
      });
      if (!response.ok) {
        throw new Error("Could not create room.");
      }
      const body = (await response.json()) as { roomCode: string };
      const code = normalizeRoomCode(body.roomCode);
      if (!code) throw new Error("Could not create room.");
      connect(code, {
        optimisticPlayers: 1,
        optimisticSeat: "player1",
      });
      trackGameStarted("online");
    } catch (err) {
      setStatus("error");
      setError(err instanceof Error ? err.message : "Could not create room.");
    }
  };

  const sendLocalMove = (move: SessionAction) => {
    const ws = socket();
    const info = roomInfo();
    if (!ws || ws.readyState !== WebSocket.OPEN || !info.role) {
      return false;
    }
    if (info.role === "observer" || info.turn !== info.role) {
      return false;
    }
    ws.send(
      makeMoveMessage({
        ...move,
        seq: move.seq ?? info.seq + 1,
      }),
    );
    return true;
  };

  let refreshTimer: ReturnType<typeof setTimeout> | undefined;
  const receivedSnapshot = () => clearTimeout(refreshTimer);
  onCleanup(receivedSnapshot);
  const refreshPosition = () => {
    const ws = socket();
    if (ws?.readyState === WebSocket.OPEN) {
      clearTimeout(refreshTimer);
      ws.send(JSON.stringify({ type: "join_room" }));
      refreshTimer = setTimeout(() => ws.close(), 10000);
    }
  };

  return (
    <GameProvider
      onLocalMove={sendLocalMove}
      onRefresh={refreshPosition}
      onGameCommand={(command: GameCommand) => {
        const ws = socket();
        if (ws?.readyState !== WebSocket.OPEN) return false;
        ws.send(JSON.stringify({ type: "game_command", payload: command }));
        return true;
      }}
    >
      <PlayRoomConnection
        request={connectionRequest()}
        receivedSnapshot={receivedSnapshot}
        setError={setError}
        setRoomInfo={setRoomInfo}
        setSocket={setSocket}
        setStatus={setStatus}
      />
      <section
        class="tool-shell play-shell"
        classList={{ "play-shell-lobby": !boardVisible() }}
      >
        <aside class="tool-panel play-room-panel">
          <Show
            when={status() !== "not-found"}
            fallback={<GameNotFound roomCode={roomInfo().code} />}
          >
            <Show when={!roomInfo().code}>
              <p class="eyebrow">Online play</p>
              <h1>Play online</h1>
              <div class="play-room-actions">
                <Button
                  variant="primary"
                  disabled={createDisabled()}
                  onClick={createRoom}
                >
                  Create game
                </Button>
                <form
                  onSubmit={(event) => {
                    event.preventDefault();
                    checkRoom(entryCode());
                  }}
                >
                  <label for="room-code">Room code</label>
                  <div class="play-room-code-row">
                    <input
                      id="room-code"
                      autocomplete="off"
                      inputmode="text"
                      onInput={(event) =>
                        setEntryCode(event.currentTarget.value)
                      }
                      value={entryCode()}
                    />
                    <Button disabled={joinDisabled()} type="submit">
                      Join
                    </Button>
                  </div>
                </form>
                <Button href="/play/computer">Play against computer</Button>
              </div>
            </Show>

            <Show when={invitationVisible()}>
              <div class="play-room-invitation">
                <p class="eyebrow">Game invitation</p>
                <h1>Join room {roomInfo().code}</h1>
                <Button
                  variant="primary"
                  disabled={status() === "connecting"}
                  onClick={() => connect(roomInfo().code)}
                >
                  Join game
                </Button>
              </div>
            </Show>

            <RoomStatus status={status()} info={roomInfo()} />

            <Show when={roomInfo().role}>
              <RoomDetails info={roomInfo()} />
              <GameCompletion seat={roomInfo().role} />
            </Show>

            <Show when={error()}>
              {(message) => <p class="play-room-error">{message()}</p>}
            </Show>
          </Show>
        </aside>
        <Show when={boardVisible()}>
          <div class="tool-stage play-stage">
            <Container
              showBoardTelemetry
              gameActions={
                <GameCompletionActions
                  seat={roomInfo().role}
                  players={roomInfo().players}
                  seq={roomInfo().seq}
                />
              }
            />
          </div>
        </Show>
      </section>
    </GameProvider>
  );
}

function PlayRoomConnection(props: {
  request: ConnectionRequest;
  receivedSnapshot: () => void;
  setError: Setter<string | undefined>;
  setRoomInfo: Setter<RoomInfo>;
  setSocket: Setter<WebSocket | undefined>;
  setStatus: Setter<ConnectionState>;
}) {
  const session = useGameSession();
  const [retry, setRetry] = createSignal(0);
  let previousCode = "";
  let failures = 0;

  createEffect(
    on(
      () => [props.request, retry()] as const,
      ([request]) => {
        const code = normalizeRoomCode(request.code);
        if (code !== previousCode) {
          session.resetOnline?.();
          previousCode = code;
          failures = 0;
        }
        session.setConnected?.(false);
        if (!code) {
          session.setOnlineSeat(undefined);
          props.setSocket(undefined);
          return;
        }

        props.setStatus("connecting");
        props.setError(undefined);
        const ws = new WebSocket(roomWebsocketUrl(code));
        props.setSocket(ws);

        let reconnectTimer: ReturnType<typeof setTimeout> | undefined;
        const snapshotTimer = setTimeout(() => ws.close(), 10000);
        const stopWatching = watchRoomSocket(ws, {
          open: () => props.setStatus("connected"),
          message: (message) => {
            handleServerMessage(message, {
              applyMove: (move) => session.applyServerMove(move),
              applyMoves: (moves, position, initialPosition) =>
                session.applyServerMoves(moves, position, initialPosition),
              setError: props.setError,
              setInfo: props.setRoomInfo,
              setSeat: (seat) => session.setOnlineSeat(seat),
              getRevision: session.getRevision,
              applyGameUpdate: session.lifecycle?.apply,
              rejectGameCommand: (rejection) => {
                const matched = session.lifecycle?.reject(rejection.version);
                if (
                  matched &&
                  ["revision_mismatch", "game_inactive"].includes(
                    rejection.code,
                  )
                )
                  session.refreshOnline?.();
                return !!matched;
              },
              rejectMove: (rejection) => {
                const matched = session.rejectPending?.(rejection.seq) ?? false;
                if (
                  matched &&
                  ["revision_mismatch", "game_inactive"].includes(
                    rejection.code ?? "",
                  )
                )
                  session.refreshOnline?.();
                return matched;
              },
            });
            if (message.type === "room_state") {
              props.receivedSnapshot();
              clearTimeout(snapshotTimer);
              failures = 0;
              session.setConnected?.(true);
              props.setStatus("connected");
            }
            if (message.type === "error") {
              session.setConnected?.(false);
              props.setStatus("error");
              ws.close();
            }
          },
          close: () => {
            clearTimeout(snapshotTimer);
            session.setConnected?.(false);
            props.setSocket(undefined);
            props.setStatus("connecting");
            reconnectTimer = setTimeout(
              () => setRetry((n) => n + 1),
              Math.min(1000 * 2 ** failures++, 10000),
            );
          },
          error: (message) => {
            session.setConnected?.(false);
            props.setError(message);
            props.setStatus("error");
            ws.close();
          },
        });
        onCleanup(() => {
          clearTimeout(snapshotTimer);
          clearTimeout(reconnectTimer);
          stopWatching();
        });
      },
    ),
  );

  return null;
}

function RoomDetails(props: { info: RoomInfo }) {
  const shareUrl = () => playRoomUrl(props.info.code);
  const session = useGameSession();

  return (
    <div class="play-room-details">
      <dl class="play-room-facts">
        <div>
          <dt>Room</dt>
          <dd>{props.info.code}</dd>
        </div>
        <div>
          <dt>Your seat</dt>
          <dd>{seatLabel(props.info.role)}</dd>
        </div>
        <div>
          <dt>Players</dt>
          <dd>{props.info.players}/2</dd>
        </div>
        <Show when={!session.lifecycle?.state()?.result}>
          <div>
            <dt>Turn</dt>
            <dd>{seatLabel(props.info.turn)}</dd>
          </div>
        </Show>
      </dl>
      <div class="play-room-share">
        <label for="share-url">Invite link</label>
        <input id="share-url" readOnly value={shareUrl()} />
        <Button onClick={() => navigator.clipboard?.writeText(shareUrl())}>
          Copy link
        </Button>
      </div>
    </div>
  );
}

function RoomStatus(props: { status: ConnectionState; info: RoomInfo }) {
  const session = useGameSession();
  const completed = () =>
    !!props.info.role && !!session.lifecycle?.state()?.result;
  return (
    <div class="play-room-status" aria-live="polite">
      <strong>{statusLabel(props.status, props.info)}</strong>
      <span>
        {completed()
          ? "Game complete."
          : statusSummary(props.status, props.info)}
      </span>
    </div>
  );
}

export function handleServerMessage(
  message: ServerMessage,
  handlers: {
    applyMove: (move: RoomMove) => boolean;
    applyMoves: (
      moves: readonly RoomMove[],
      position?: PositionView,
      initialPosition?: PositionView,
    ) => boolean | void;
    setError: (message: string | undefined) => unknown;
    setInfo: ValueSetter<RoomInfo>;
    setSeat: (seat: Seat) => void;
    getRevision?: () => number;
    rejectMove?: (rejection: MoveRejected) => boolean;
    applyGameUpdate?: (update: GameUpdate) => boolean;
    rejectGameCommand?: (rejection: GameRejected) => boolean;
  },
): void {
  switch (message.type) {
    case "room_state":
      applyRoomState(message.payload, handlers);
      return;
    case "move_applied":
      if (handlers.getRevision && message.payload.seq <= handlers.getRevision())
        return;
      if (!handlers.applyMove(message.payload)) return;
      handlers.setError(undefined);
      handlers.setInfo((current) => ({
        ...current,
        seq: message.payload.seq,
        turn:
          message.payload.position?.turn ??
          (message.payload.seat === "player1" ? "player2" : "player1"),
      }));
      return;
    case "player_joined":
      handlers.setInfo((current) => ({
        ...current,
        // A reconnect snapshot may already include the newly claimed seat.
        players: Math.min(2, current.players + 1),
      }));
      return;
    case "player_left":
      handlers.setInfo((current) => ({
        ...current,
        players: Math.max(0, current.players - 1),
      }));
      return;
    case "move_rejected":
      if (handlers.rejectMove && !handlers.rejectMove(message.payload)) return;
      handlers.setError(`Move rejected: ${message.payload.reason}`);
      return;
    case "game_updated":
      if (handlers.applyGameUpdate?.(message.payload))
        handlers.setError(undefined);
      return;
    case "game_rejected":
      if (handlers.rejectGameCommand?.(message.payload))
        handlers.setError(message.payload.reason);
      return;
    case "error":
      handlers.setError(message.payload.message);
      return;
  }
}

function applyRoomState(
  state: RoomState,
  handlers: {
    setError: (message: string | undefined) => unknown;
    applyMoves: (
      moves: readonly RoomMove[],
      position?: PositionView,
      initialPosition?: PositionView,
    ) => boolean | void;
    setInfo: ValueSetter<RoomInfo>;
    setSeat: (seat: Seat) => void;
    getRevision?: () => number;
  },
): void {
  if (handlers.getRevision && state.seq < handlers.getRevision()) return;
  if (
    handlers.applyMoves(
      state.moves ?? [],
      state.position,
      state.initialPosition,
    ) === false
  )
    return;
  handlers.setSeat(state.you.seat);
  handlers.setError(state.historyUnavailableReason);
  handlers.setInfo({
    code: state.roomCode,
    role: state.you.seat,
    seq: state.seq,
    turn: state.turn,
    players: state.players.length,
  });
}

export function statusLabel(status: ConnectionState, info: RoomInfo): string {
  if (info.code && !info.role && status === "idle") {
    return "Game invitation";
  }

  switch (status) {
    case "creating":
      return "Creating room";
    case "checking":
      return "Checking room";
    case "connecting":
      return info.role ? `Joining as ${seatLabel(info.role)}` : "Joining room";
    case "connected":
      return info.role ? `Joined as ${seatLabel(info.role)}` : "Connected";
    case "error":
      return "Needs attention";
    default:
      return "Local board";
  }
}

export function statusSummary(status: ConnectionState, info: RoomInfo): string {
  if (!info.code) {
    return status === "creating"
      ? "Asking the server for a new invite room."
      : "Create or join a room to play online.";
  }
  if (status === "checking") {
    return "Checking your seat and whether the game is full.";
  }
  if (status === "connecting" || (status === "connected" && !info.role)) {
    return `Opening the live connection to room ${info.code}.`;
  }
  if (!info.role) {
    return "Join to enter the game. If both player seats are taken, you will watch as an observer.";
  }
  if (info.role === "observer") {
    return `Room ${info.code} is full. You are watching the game.`;
  }
  if (info.players < 2) {
    return `Room ${info.code} is ready. Share the invite link with player 2.`;
  }
  return `${seatLabel(info.turn)} to move. Move ${info.seq}.`;
}

export function isCreateDisabled(
  status: ConnectionState,
  info: RoomInfo,
): boolean {
  return status === "creating" || info.code !== "";
}

export function isJoinDisabled(info: RoomInfo): boolean {
  return info.role !== undefined;
}

export function isBoardVisible(info: RoomInfo): boolean {
  return info.role !== undefined;
}

export function isInvitationVisible(
  info: RoomInfo,
  status: ConnectionState = "idle",
): boolean {
  return (
    info.code !== "" &&
    info.role === undefined &&
    status !== "not-found" &&
    status !== "checking" &&
    status !== "connecting" &&
    status !== "connected"
  );
}

function seatLabel(seat?: Seat): string {
  switch (seat) {
    case "player1":
      return "Player 1";
    case "player2":
      return "Player 2";
    case "observer":
      return "Observer";
    default:
      return "Assigning";
  }
}
