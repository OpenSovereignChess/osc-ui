import { Show } from "solid-js";
import Button from "../../app/components/Button.tsx";
import type { GameResult, Seat } from "../online/protocol.ts";
import { useGameSession } from "../session/useGameSession.ts";

const reasons: Record<GameResult["reason"], string> = {
  checkmate: "checkmate",
  stalemate: "stalemate",
  dead_position: "dead position",
  agreement: "agreement",
  resignation: "resignation",
  repetition: "threefold repetition",
  move_count: "the 50-move rule",
  legacy: "result not recorded",
};

function resultText(result: GameResult): string {
  if (result.reason === "legacy") return "Game completed · result not recorded";
  const outcome = result.winner
    ? `${result.winner === "player1" ? "Player 1" : "Player 2"} wins`
    : "Draw";
  return `${outcome} by ${reasons[result.reason]}`;
}

export default function GameCompletion(props: { seat?: Seat }) {
  const lifecycle = useGameSession().lifecycle;
  if (!lifecycle) return null;
  const game = lifecycle.state;
  const offer = () => game()?.drawOffer;
  const incoming = () => !!offer() && offer() !== props.seat;
  const disabled = () => !lifecycle.canSubmit();

  return (
    <>
      <div aria-live="polite">
        <Show when={game()?.result}>
          {(result) => <strong>{resultText(result())}</strong>}
        </Show>
        <Show when={!game()?.result && offer()}>
          <p>
            {incoming()
              ? props.seat === "observer"
                ? "Draw offered."
                : "Your opponent offered a draw."
              : "Draw offer sent."}
          </p>
        </Show>
        <Show when={lifecycle.pending()}>Submitting game action…</Show>
      </div>
      <Show when={!game()?.result && incoming() && isPlayer(props.seat)}>
        <div class="play-room-actions" aria-label="Respond to draw offer">
          <Button
            disabled={disabled()}
            onClick={() => lifecycle.submit("accept_draw")}
          >
            Accept draw
          </Button>
          <Button
            disabled={disabled()}
            onClick={() => lifecycle.submit("decline_draw")}
          >
            Decline draw
          </Button>
        </div>
      </Show>
    </>
  );
}

function isPlayer(seat?: Seat): boolean {
  return seat === "player1" || seat === "player2";
}

export function GameCompletionActions(props: {
  seat?: Seat;
  players: number;
  seq: number;
}) {
  const lifecycle = useGameSession().lifecycle;
  if (!lifecycle) return null;
  const game = lifecycle.state;
  const disabled = () => !lifecycle.canSubmit();

  return (
    <Show
      when={
        game() && !game()?.result && props.players === 2 && isPlayer(props.seat)
      }
    >
      <section class="board-play-control-group" aria-label="Draw and resign">
        <h2>Draw and resign</h2>
        <div class="board-play-control-actions">
          <Show when={props.seq >= 2 && !game()?.drawOffer}>
            <Button
              disabled={disabled()}
              onClick={() => lifecycle.submit("offer_draw")}
              size="sm"
            >
              Offer draw
            </Button>
          </Show>
          <Button
            disabled={disabled()}
            onClick={() => {
              if (window.confirm("Resign this game?"))
                lifecycle.submit("resign");
            }}
            size="sm"
          >
            Resign
          </Button>
        </div>
      </section>
    </Show>
  );
}
