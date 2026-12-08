import { type ParentComponent } from "solid-js";
import { createStore } from "solid-js/store";
import { defaults } from "../state/state.ts";
import { createLocalGameSession } from "../session/createLocalGameSession.ts";
import { createOnlineGameSession } from "../session/createOnlineGameSession.ts";
import type { SessionAction } from "../session/types.ts";
import { GameContext } from "./context.ts";

interface GameProviderProps {
  mode?: "play" | "editor" | "online";
  onLocalMove?: (move: SessionAction) => boolean | void;
  onRefresh?: () => void;
}

export const GameProvider: ParentComponent<GameProviderProps> = (props) => {
  const [state, setState] = createStore(
    defaults(props.mode === "online" ? new Map() : undefined),
  );

  const session =
    props.mode === "online"
      ? createOnlineGameSession(state, setState, {
          onLocalMove: props.onLocalMove,
          onRefresh: props.onRefresh,
        })
      : createLocalGameSession(state, setState, {
          mode: props.mode,
          onLocalMove: props.onLocalMove,
        });

  return (
    <GameContext.Provider value={session}>
      {props.children}
    </GameContext.Provider>
  );
};
