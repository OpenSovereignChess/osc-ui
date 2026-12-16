import { For, Show, createMemo } from "solid-js";
import Button from "../components/Button.tsx";
import { createMyGames } from "../profile/createMyGames.ts";
import {
  completedGameStatus,
  gameStatus,
  type GamesState,
} from "../profile/games.ts";
import {
  playRoomPath,
  type ActiveGameSummary,
  type CompletedGameSummary,
} from "../../game/online/protocol.ts";
import "./home-games.css";

export function HomeGamesView(props: { state: GamesState }) {
  const active = () => props.state.games?.slice(0, 3) ?? [];
  const completed = () => props.state.completedGames?.slice(0, 2) ?? [];

  return (
    <Show when={active().length || completed().length}>
      <section class="home-games" aria-labelledby="home-games-heading">
        <div class="site-inner">
          <h2 id="home-games-heading">Your games</h2>
          <div class="home-games__groups">
            <Show when={active().length > 0}>
              <GamesList heading="Active games" games={active()} />
            </Show>
            <Show when={completed().length > 0}>
              <GamesList heading="Completed games" games={completed()} />
            </Show>
          </div>
          <Button href="/profile" size="sm">
            View all games on Profile
          </Button>
        </div>
      </section>
    </Show>
  );
}

function GamesList(props: {
  heading: string;
  games: (ActiveGameSummary | CompletedGameSummary)[];
}) {
  const statusesByRoom = createMemo(
    () =>
      new Map(
        props.games.map((game) => [
          game.roomCode,
          "result" in game ? completedGameStatus(game) : gameStatus(game),
        ]),
      ),
  );

  return (
    <div>
      <h3>{props.heading}</h3>
      <ul class="home-games__list">
        <For each={Array.from(statusesByRoom().keys())}>
          {(roomCode) => (
            <li class="home-games__row">
              <a href={playRoomPath(roomCode)}>Game {roomCode}</a>
              <span>{statusesByRoom().get(roomCode)}</span>
            </li>
          )}
        </For>
      </ul>
    </div>
  );
}

export default function HomeGames() {
  const { state } = createMyGames();
  return <HomeGamesView state={state()} />;
}
