import { createSignal, onCleanup, onMount } from "solid-js";
import {
  createGamesLoader,
  fetchMyGames,
  initialGamesState,
  watchProfileVisibility,
} from "./games.ts";

export function createMyGames() {
  const [state, setState] = createSignal(initialGamesState());
  const loader = createGamesLoader(fetchMyGames, setState);
  const refresh = () => void loader.refresh();

  onMount(() => {
    const stopWatching = watchProfileVisibility(refresh, document, window);
    refresh();
    onCleanup(() => {
      stopWatching();
      loader.dispose();
    });
  });

  return { state, refresh };
}
