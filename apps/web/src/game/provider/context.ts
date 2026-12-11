import { createContext } from "solid-js";
import type { OnlineGameSession } from "../session/createOnlineGameSession.ts";

export const GameContext = createContext<OnlineGameSession>();
