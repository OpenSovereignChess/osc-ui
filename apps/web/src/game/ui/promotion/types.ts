import type { Key, Piece, Role } from "../../rules/types.ts";

export interface PromotionRequest {
  orig: Key;
  dest: Key;
  piece: Piece;
  roles: readonly Role[];
}
