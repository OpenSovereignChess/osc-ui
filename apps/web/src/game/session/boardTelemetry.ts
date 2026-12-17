import type { Color, Piece, Side } from "../rules/types.ts";
import type { OnlineSeat } from "./types.ts";

export type BoardCaptures = Readonly<Record<Side, readonly Piece[]>>;

export interface BoardPlayerTelemetry {
  readonly side: Side;
  readonly label: string;
  readonly currentRegime: Color;
  readonly controlledRegimes: readonly Color[];
  // Undefined means the complete capture history is unavailable.
  readonly capturedPieces: readonly Piece[] | undefined;
}

export interface BoardTelemetry {
  readonly viewerSeat?: OnlineSeat;
  readonly turn: Side;
  readonly turnStartedAtMonotonicMs?: number;
  readonly players: Readonly<Record<Side, BoardPlayerTelemetry>>;
  readonly top: BoardPlayerTelemetry;
  readonly bottom: BoardPlayerTelemetry;
}

export function boardTelemetryOrder(viewerSeat?: OnlineSeat): {
  top: Side;
  bottom: Side;
} {
  if (viewerSeat === "player2") {
    return { top: "player1", bottom: "player2" };
  }
  return { top: "player2", bottom: "player1" };
}

export function formatClock(elapsedMs: number): string {
  const safeMs = Math.max(0, elapsedMs);
  const totalSeconds = Math.floor(safeMs / 1000);
  const minutes = Math.floor(totalSeconds / 60);
  const seconds = totalSeconds % 60;
  return `${minutes}:${seconds.toString().padStart(2, "0")}`;
}

export function clockTextForPlayer(
  telemetry: Pick<BoardTelemetry, "turn" | "turnStartedAtMonotonicMs">,
  side: Side,
  monotonicNowMs: number,
): string {
  if (telemetry.turn !== side) {
    return "0:00";
  }
  if (telemetry.turnStartedAtMonotonicMs === undefined) {
    return "—";
  }
  return formatClock(monotonicNowMs - telemetry.turnStartedAtMonotonicMs);
}
