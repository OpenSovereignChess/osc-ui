import { useContext } from "solid-js";
import { GameContext } from "../provider/context.ts";
export function useGameSession() {
  const session = useContext(GameContext);
  if (!session) {
    throw new Error("Can't find GameContext");
  }
  return session;
}
