import type { GameResult } from "./protocol.ts";

export const resultReasons: Record<GameResult["reason"], string> = {
  checkmate: "checkmate",
  stalemate: "stalemate",
  dead_position: "dead position",
  agreement: "agreement",
  resignation: "resignation",
  repetition: "threefold repetition",
  move_count: "the 50-move rule",
  legacy: "result not recorded",
};
