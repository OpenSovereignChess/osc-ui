import { Show, onMount } from "solid-js";
import Button from "../../app/components/Button.tsx";
import { resultReasons } from "../online/resultReasons.ts";
import { GameContext } from "../provider/context.ts";
import Container from "../ui/container/Container.tsx";
import { createComputerSession } from "./createComputerSession.ts";
import "../play/play-main.css";

export default function ComputerBoard() {
  const game = createComputerSession();
  onMount(game.mount);

  const status = () => {
    switch (game.operation()) {
      case "start":
        return "Starting game…";
      case "human":
        return "Submitting your move…";
      case "computer":
        return "Computer is thinking…";
    }
    const result = game.result();
    if (result) {
      const outcome = result.winner
        ? result.winner === "player1"
          ? "You win"
          : "Computer wins"
        : "Draw";
      return `${outcome} by ${resultReasons[result.reason]}.`;
    }
    return game.position()?.turn === "player1" ? "Your turn" : "";
  };

  return (
    <GameContext.Provider value={game.board}>
      <section
        class="tool-shell play-shell"
        classList={{ "play-shell-lobby": !game.position() }}
      >
        <aside class="tool-panel play-room-panel">
          <p class="eyebrow">Computer play</p>
          <h1>Play against computer</h1>
          <div class="play-room-status" role="status">
            <strong>{status()}</strong>
          </div>
          <Show when={game.error()}>
            {(message) => (
              <p class="play-room-error" role="alert">
                {message()}
              </p>
            )}
          </Show>
          <Show when={game.storageWarning()}>
            <p role="status">
              This tab couldn’t save your game. Refreshing may lose progress.
            </p>
          </Show>
          <div class="play-room-actions">
            <Show when={game.failed()}>
              <Button onClick={game.retry}>Retry</Button>
            </Show>
            <Show
              when={
                game.failed()?.operation === "start" &&
                game.position()?.turn === "player2" &&
                !game.result()
              }
            >
              <Button onClick={game.continueGame}>Continue game</Button>
            </Show>
            <Button
              disabled={game.operation() === "start"}
              onClick={() => {
                if (
                  game.position() &&
                  !game.result() &&
                  !window.confirm("Are you sure you want to restart this game?")
                )
                  return;
                game.newGame();
              }}
            >
              New game
            </Button>
            <Button href="/play">Play a live opponent</Button>
          </div>
        </aside>
        <Show when={game.position()}>
          <div class="tool-stage play-stage">
            <Container showBoardTelemetry showTurnClock={false} />
          </div>
        </Show>
      </section>
    </GameContext.Provider>
  );
}
