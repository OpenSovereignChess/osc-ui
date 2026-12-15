import type * as types from "../rules/types.ts";
import type { Color, Role } from "../rules/types.ts";

export type Seat = "player1" | "player2" | "observer";

export interface ActiveGameSummary {
  roomCode: string;
  yourSeat: "player1" | "player2" | null;
  turn: "player1" | "player2";
  claimedSeats: number;
  seq: number;
  createdAt: string;
  updatedAt: string;
}

export interface RoomEntry {
  roomCode: string;
  yourSeat: "player1" | "player2" | null;
  claimedSeats: number;
  completed?: boolean;
}

export interface MyGamesResponse {
  games: ActiveGameSummary[];
  completedGames: CompletedGameSummary[];
}

export interface CompletedGameSummary {
  roomCode: string;
  yourSeat: Exclude<Seat, "observer">;
  updatedAt: string;
  result: GameResult;
}

export interface Player {
  id: string;
  seat: Seat;
}

export interface Move {
  seq: number;
  seat: Seat;
  kind?: "move";
  orig: types.Key;
  dest: types.Key;
  promotion?: Role;
}

export interface CastleMove {
  seq: number;
  seat: Seat;
  kind: "castle";
  orig: types.Key;
  dest: types.Key;
  rook?: types.Key;
}

export interface DefectionMove {
  seq: number;
  seat: Seat;
  kind: "defect";
  color: Color;
  kingTo?: types.Key;
}

// FEN is a shareable setup; authoritative clients render explicit fields.
export interface PositionView {
  fen: string;
  revision?: number;
  pieces?: Record<string, types.Piece>;
  turn?: "player1" | "player2";
  owned?: Record<"player1" | "player2", Color>;
  controlled?: Record<"player1" | "player2", Color[]>;
  check?: types.Key;
  status?: "ongoing" | "check" | "checkmate" | "stalemate";
  turnElapsedMs?: number;
  lastAction?: ClientAction;
  notation?: string;
  legalActions?: LegalOption[];
  game?: GameState;
}

export interface AuthoritativePosition extends PositionView {
  revision: number;
  pieces: Record<string, types.Piece>;
  turn: "player1" | "player2";
  owned: Record<"player1" | "player2", Color>;
  controlled: Record<"player1" | "player2", Color[]>;
  status: "ongoing" | "check" | "checkmate" | "stalemate";
}

export interface LegalOption {
  action: ClientAction;
  label?: string;
  preview: Record<string, types.Piece | null>;
}

export interface GameResult {
  reason:
    | "checkmate"
    | "stalemate"
    | "dead_position"
    | "agreement"
    | "resignation"
    | "legacy"
    | "repetition"
    | "move_count";
  winner?: Exclude<Seat, "observer">;
  completedAt?: string;
}

export interface GameState {
  version: number;
  drawOffer?: Exclude<Seat, "observer">;
  result?: GameResult;
}

export interface GameUpdate {
  seq: number;
  game: GameState;
}

export interface GameCommand {
  version: number;
  kind: "resign" | "offer_draw" | "accept_draw" | "decline_draw";
}

export interface GameRejected {
  version: number;
  code: string;
  reason: string;
}

export type RoomMove = (Move | CastleMove | DefectionMove) & {
  position?: PositionView;
  notation?: string;
};

export interface RoomState {
  position?: PositionView;
  initialPosition?: PositionView;
  historyUnavailableReason?: string;
  roomCode: string;
  you: Player;
  players: Player[];
  turn: Seat;
  seq: number;
  moves: RoomMove[] | null;
}

export interface MoveRejected {
  code?: string;
  reason: string;
  seq: number;
}

export interface ServerError {
  message: string;
}

export type ServerMessage =
  | { type: "room_state"; payload: RoomState }
  | { type: "player_joined"; payload: { player: Player } }
  | { type: "player_left"; payload: { player: Player } }
  | { type: "move_applied"; payload: RoomMove }
  | { type: "move_rejected"; payload: MoveRejected }
  | { type: "game_updated"; payload: GameUpdate }
  | { type: "game_rejected"; payload: GameRejected }
  | { type: "error"; payload: ServerError };

export interface ClientMove {
  seq: number;
  kind?: "move";
  orig: types.Key;
  dest: types.Key;
  promotion?: Role;
}

export interface ClientCastle {
  seq: number;
  kind: "castle";
  orig: types.Key;
  dest: types.Key;
  rook?: types.Key;
}

export interface ClientDefection {
  seq: number;
  kind: "defect";
  color: Color;
  kingTo?: types.Key;
}

export type ClientAction = ClientMove | ClientCastle | ClientDefection;

export function makeMoveMessage(move: ClientAction): string {
  return JSON.stringify({ type: "make_move", payload: move });
}

export function normalizeRoomCode(value: string | undefined | null): string {
  return (value ?? "").trim().toUpperCase();
}

export function roomCodeFromLocation(location: Location): string {
  return normalizeRoomCode(new URL(location.href).searchParams.get("room"));
}

export function playRoomPath(roomCode: string): string {
  return `/play?${new URLSearchParams({ room: normalizeRoomCode(roomCode) })}`;
}

export function playRoomUrl(
  roomCode: string,
  origin = window.location.origin,
): string {
  return new URL(playRoomPath(roomCode), origin).toString();
}

export function serverHttpOrigin(): string {
  const configured = import.meta.env.PUBLIC_OSC_SERVER_URL;
  if (configured) {
    return configured;
  }
  if (
    window.location.hostname === "127.0.0.1" ||
    window.location.hostname === "localhost"
  ) {
    return `${window.location.protocol}//${window.location.hostname}:8080`;
  }
  return window.location.origin;
}

export function createRoomEndpoint(origin = serverHttpOrigin()): string {
  return new URL("/api/rooms", origin).toString();
}

export function myGamesEndpoint(origin = serverHttpOrigin()): string {
  return new URL("/api/me/games", origin).toString();
}

export function roomEntryEndpoint(
  roomCode: string,
  origin = serverHttpOrigin(),
): string {
  return new URL(
    `/api/rooms/${normalizeRoomCode(roomCode)}`,
    origin,
  ).toString();
}

export function roomWebsocketUrl(
  roomCode: string,
  origin = serverHttpOrigin(),
): string {
  const url = new URL(
    `/api/rooms/${normalizeRoomCode(roomCode)}/ws?rules=2`,
    origin,
  );
  url.protocol = url.protocol === "https:" ? "wss:" : "ws:";
  return url.toString();
}
