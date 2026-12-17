import type { AuthoritativePosition } from "../online/protocol.ts";
import type { Key } from "./types.ts";

export function lastMoveKeys(
  position?: AuthoritativePosition,
  previous?: AuthoritativePosition,
): Key[] | undefined {
  const action = position?.lastAction;
  if (!action) return undefined;
  if ("orig" in action) return [action.orig, action.dest];
  if (!action.kingTo) return undefined;

  // Defection records the king's destination only when the king had to move.
  if (previous && previous.revision + 1 === position.revision) {
    const color = previous.owned[previous.turn];
    const origin = Object.keys(previous.pieces).find((key) => {
      const piece = previous.pieces[key];
      return piece.role === "king" && piece.color === color;
    });
    if (origin) return [origin as Key, action.kingTo];
  }
  return [action.kingTo];
}
