import type * as types from "../rules/types.ts";
import type { PieceColor, Role } from "@osc/rules";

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
}

export interface MyGamesResponse {
  games: ActiveGameSummary[];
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
}

export interface DefectionMove {
  seq: number;
  seat: Seat;
  kind: "defect";
  color: PieceColor;
}

// Transitional setup snapshot: display accepted Go state without TS replay.
export interface PositionView {
  fen: string;
}

export type RoomMove = (Move | CastleMove | DefectionMove) & {
  position?: PositionView;
  notation?: string;
};

export interface RoomState {
  position?: PositionView;
  initialPosition?: PositionView;
  historyUnavailableReason?: string;
  readOnlyReason?: string;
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
}

export interface ClientDefection {
  seq: number;
  kind: "defect";
  color: PieceColor;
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
    `/api/rooms/${normalizeRoomCode(roomCode)}/ws?rules=1`,
    origin,
  );
  url.protocol = url.protocol === "https:" ? "wss:" : "ws:";
  return url.toString();
}
