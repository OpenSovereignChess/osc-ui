import { type ParentComponent } from "solid-js";
import { createStore } from "solid-js/store";
import { defaults } from "../state/state.ts";
import { createOnlineGameSession } from "../session/createOnlineGameSession.ts";
import type { SessionAction } from "../session/types.ts";
import { GameContext } from "./context.ts";
import type { GameCommand } from "../online/protocol.ts";

interface GameProviderProps {
  onLocalMove?: (move: SessionAction) => boolean | void;
  onGameCommand?: (command: GameCommand) => boolean | void;
  onRefresh?: () => void;
}

export const GameProvider: ParentComponent<GameProviderProps> = (props) => {
  const [state, setState] = createStore(defaults());
  const session = createOnlineGameSession(state, setState, {
    onLocalMove: props.onLocalMove,
    onGameCommand: props.onGameCommand,
    onRefresh: props.onRefresh,
  });

  return (
    <GameContext.Provider value={session}>
      {props.children}
    </GameContext.Provider>
  );
};
