import type { ClientAction, GameResult } from "../online/protocol.ts";
import { colors, roles, type Color, type Role } from "../rules/types.ts";
import type { BoardCaptures } from "../session/boardTelemetry.ts";
import type { ComputerSnapshot } from "./api.ts";

export const saveKey = "osc-computer-game";

export type ComputerMove = ClientAction & { notation: string };

export interface ComputerSave {
  version: 1;
  snapshot: ComputerSnapshot;
  moves: ComputerMove[];
  captures?: BoardCaptures;
}

function record(value: unknown): value is Record<string, unknown> {
  return !!value && typeof value === "object" && !Array.isArray(value);
}

function square(value: unknown) {
  return typeof value === "string" && /^[a-p](?:[1-9]|1[0-6])$/.test(value);
}

function color(value: unknown) {
  return colors.includes(value as Color);
}

function piece(value: unknown) {
  return (
    record(value) && color(value.color) && roles.includes(value.role as Role)
  );
}

function action(value: unknown, seq: number) {
  if (!record(value) || value.seq !== seq) return false;
  if (value.kind === "defect") {
    return (
      color(value.color) && (value.kingTo === undefined || square(value.kingTo))
    );
  }
  if (!square(value.orig) || !square(value.dest)) return false;
  if (value.kind === "castle") return square(value.rook);
  return (
    value.kind === "move" &&
    (value.promotion === undefined ||
      roles.slice(1).includes(value.promotion as Role))
  );
}

function result(value: unknown): value is GameResult {
  if (!record(value)) return false;
  return value.reason === "checkmate"
    ? value.winner === "player1" || value.winner === "player2"
    : ["stalemate", "dead_position", "repetition", "move_count"].includes(
        value.reason as string,
      ) && value.winner === undefined;
}

export function validSnapshot(
  value: unknown,
  revision?: number,
): value is ComputerSnapshot {
  if (!record(value) || !record(value.state) || !record(value.position))
    return false;
  const { position, state } = value;
  const ply = position.revision;
  if (
    typeof ply !== "number" ||
    !Number.isSafeInteger(ply) ||
    ply < 0 ||
    (revision !== undefined && ply !== revision) ||
    !record(state.position) ||
    state.position.ply !== ply ||
    !record(state.draws) ||
    position.turn !== (ply % 2 ? "player2" : "player1")
  )
    return false;

  const { game, owned, controlled, pieces, legalActions } = position;
  if (
    !record(game) ||
    game.version !== ply ||
    (game.result !== undefined && !result(game.result)) ||
    typeof position.fen !== "string" ||
    !["ongoing", "check", "checkmate", "stalemate"].includes(
      position.status as string,
    ) ||
    (position.check !== undefined && !square(position.check)) ||
    !record(owned) ||
    !color(owned.player1) ||
    !color(owned.player2) ||
    !record(controlled) ||
    ![controlled.player1, controlled.player2].every(
      (list) => Array.isArray(list) && list.every(color),
    ) ||
    !record(pieces) ||
    !Object.entries(pieces).every(
      ([key, value]) => square(key) && piece(value),
    ) ||
    (ply > 0 &&
      (!action(position.lastAction, ply) ||
        typeof position.notation !== "string"))
  )
    return false;

  if (position.turn === "player2" || game.result)
    return legalActions === undefined;
  return (
    Array.isArray(legalActions) &&
    legalActions.length > 0 &&
    legalActions.every(
      (option: unknown) =>
        record(option) &&
        action(option.action, ply + 1) &&
        (option.label === undefined || typeof option.label === "string"),
    )
  );
}

export function validSave(value: unknown): value is ComputerSave {
  if (!record(value) || value.version !== 1 || !Array.isArray(value.moves))
    return false;
  return (
    validSnapshot(value.snapshot, value.moves.length) &&
    (value.captures === undefined ||
      (record(value.captures) &&
        [value.captures.player1, value.captures.player2].every(
          (pieces) => Array.isArray(pieces) && pieces.every(piece),
        ))) &&
    value.moves.every(
      (move, index) =>
        record(move) &&
        action(move, index + 1) &&
        typeof move.notation === "string",
    )
  );
}
