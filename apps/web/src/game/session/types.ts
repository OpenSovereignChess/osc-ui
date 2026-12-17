import type { Accessor } from "solid-js";
import type { BoardActions } from "../input/board.ts";
import type { State } from "../state/state.ts";
import type * as types from "../rules/types.ts";
import type { PromotionRequest } from "../ui/promotion/types.ts";
import type { BoardCaptures, BoardTelemetry } from "./boardTelemetry.ts";
import type {
  GameCommand,
  GameState,
  GameUpdate,
  PositionView,
} from "../online/protocol.ts";

type Orientation = Extract<types.Color, "white" | "black">;

export interface GameSnapshot {
  checkedKey?: types.Key;
  coordinates: boolean;
  lastMoveKeys?: readonly types.Key[];
  orientation: Orientation;
  pieces: types.Pieces;
  selected?: types.Key;
  pending?: boolean;
  status?: PositionView["status"];
}

export interface InteractionSnapshot {
  drawableCurrent?: State["interaction"]["drawable"]["current"];
  drawableEnabled: boolean;
  dropmodeActive: boolean;
  dropmodePiece?: types.Piece;
  viewOnly: boolean;
}

export interface SessionMove {
  kind?: "move";
  orig: types.Key;
  dest: types.Key;
  promotion?: types.Role;
}

export interface SessionCastle {
  kind: "castle";
  orig: types.Key;
  dest: types.Key;
  rook?: types.Key;
}

export interface SessionDefection {
  kind: "defect";
  color: types.Color;
  kingTo?: types.Key;
}

export type SessionAction = (SessionMove | SessionCastle | SessionDefection) & {
  position?: PositionView;
  notation?: string;
  seq?: number;
};

export interface SessionActionOption {
  label: string;
  action: SessionAction;
}

export interface SessionHistoryMove {
  san: string;
}

export interface SessionHistoryTurn {
  number: number;
  first?: SessionHistoryMove;
  second?: SessionHistoryMove;
}

export type OnlineSeat = "player1" | "player2" | "observer";

export interface GameSession {
  board: BoardActions;
  lifecycle?: {
    state: Accessor<GameState | undefined>;
    pending: Accessor<boolean>;
    canSubmit: Accessor<boolean>;
    apply: (update: GameUpdate) => boolean;
    submit: (kind: GameCommand["kind"]) => boolean;
    reject: (version: number) => boolean;
  };
  setConnected?: (connected: boolean) => void;
  rejectPending?: (seq?: number) => boolean;
  getRevision?: () => number;
  refreshOnline?: () => void;
  resetOnline?: () => void;
  applyServerMove: (move: SessionAction) => boolean;
  applyServerMoves: (
    moves: readonly SessionAction[],
    position?: PositionView,
    initialPosition?: PositionView,
    captures?: BoardCaptures,
  ) => boolean | void;
  flipOrientation: () => void;
  getCastleActions: Accessor<readonly SessionActionOption[]>;
  getDefectActions: Accessor<readonly SessionActionOption[]>;
  getHistoryTurns: Accessor<readonly SessionHistoryTurn[]>;
  getHistoryIndex: Accessor<number>;
  getHistoryLength: Accessor<number>;
  canViewHistory: (index: number) => boolean;
  viewHistory: (index: number) => void;
  getBoardTelemetry: Accessor<BoardTelemetry>;
  getInteraction: Accessor<InteractionSnapshot>;
  getSnapshot: Accessor<GameSnapshot>;
  getState: Accessor<State>;
  getPendingPromotion: Accessor<PromotionRequest | undefined>;
  onLocalMove?: (move: SessionAction) => void;
  promote: (role: types.Role) => void;
  setOnlineSeat: (seat?: OnlineSeat) => void;
  setDom: (dom: types.Dom) => void;
  submitAction: (action: SessionAction) => boolean;
  submitMove: (orig: types.Key, dest: types.Key) => boolean;
}
