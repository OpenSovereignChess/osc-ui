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

export default function GameCompletion(props: {
  seat?: Seat;
  players: number;
  seq: number;
}) {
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
      <Show
        when={
          game() &&
          !game()?.result &&
          props.players === 2 &&
          props.seat !== "observer"
        }
      >
        <div class="play-room-actions" aria-label="Game result actions">
          <Show when={props.seq >= 2 && !offer()}>
            <Button
              disabled={disabled()}
              onClick={() => lifecycle.submit("offer_draw")}
            >
              Offer draw
            </Button>
          </Show>
          <Show when={incoming()}>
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
          </Show>
          <Button
            disabled={disabled()}
            onClick={() => {
              if (window.confirm("Resign this game?"))
                lifecycle.submit("resign");
            }}
          >
            Resign
          </Button>
        </div>
      </Show>
    </>
  );
}
