import { type ParentComponent } from "solid-js";
import { createStore } from "solid-js/store";
import { defaults } from "../state/state.ts";
import { createOnlineGameSession } from "../session/createOnlineGameSession.ts";
import type { SessionAction } from "../session/types.ts";
import { GameContext } from "./context.ts";

interface GameProviderProps {
  onLocalMove?: (move: SessionAction) => boolean | void;
  onRefresh?: () => void;
}

export const GameProvider: ParentComponent<GameProviderProps> = (props) => {
  const [state, setState] = createStore(defaults());
  const session = createOnlineGameSession(state, setState, {
    onLocalMove: props.onLocalMove,
    onRefresh: props.onRefresh,
  });

  return (
    <GameContext.Provider value={session}>
      {props.children}
    </GameContext.Provider>
  );
};
