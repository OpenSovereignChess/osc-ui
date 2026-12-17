import {
  For,
  Show,
  createEffect,
  createMemo,
  createSignal,
  on,
  onCleanup,
  onMount,
  type JSX,
} from "solid-js";
import Button from "../../../app/components/Button.tsx";
import { createBoardBounds } from "../board/createBoardBounds.ts";
import PromotionPicker from "../promotion/PromotionPicker.tsx";
import { useGameSession } from "../../session/useGameSession.ts";
import * as types from "../../rules/types.ts";
import * as util from "../../rules/util.ts";
import Board from "../board/Board.tsx";
import Coords from "../coords/Coords.tsx";
import BoardPlayControls from "../play-controls/BoardPlayControls.tsx";
import GamePanel from "../game-panel/GamePanel.tsx";
import { createHistoryScroll } from "../move-history/createHistoryScroll.ts";
import GameTelemetryStrip from "../telemetry/GameTelemetryStrip.tsx";
import { clockTextForPlayer } from "../../session/boardTelemetry.ts";

import "./container.css";

type ContainerProps = {
  showBoardTelemetry?: boolean;
  showTurnClock?: boolean;
  showControls?: boolean;
  gameActions?: JSX.Element;
};

export default function Container(props: ContainerProps) {
  const [wrapEl, setWrapEl] = createSignal<HTMLElement>();
  const [containerEl, setContainerEl] = createSignal<HTMLElement>();
  const [boardEl, setBoardEl] = createSignal<HTMLElement>();
  const bounds = createBoardBounds(wrapEl, containerEl);
  const [domRegistered, setDomRegistered] = createSignal<boolean>(false);
  // The tick invalidates the display; read the clock when rendering so a newly
  // received server sample is never compared with the previous tick's time.
  const [clockTick, setClockTick] = createSignal(0);
  const session = useGameSession();
  const historyScroll = createHistoryScroll(
    session.getHistoryIndex,
    session.getHistoryTurns,
  );
  const showControls = () => props.showControls ?? true;
  const showBoardTelemetry = () => props.showBoardTelemetry ?? false;
  const showTurnClock = () =>
    showBoardTelemetry() && props.showTurnClock !== false;
  const boardTelemetry = createMemo(() => session.getBoardTelemetry());
  const telemetryStripStyle = createMemo(() => {
    const boardBounds = bounds();
    return boardBounds ? { width: `${boardBounds.width}px` } : undefined;
  });
  createEffect(() => {
    if (domRegistered() || !wrapEl() || !containerEl() || !boardEl()) {
      return;
    }

    const dom: types.Dom = {
      elements: {
        board: boardEl()!,
        container: containerEl()!,
        wrap: wrapEl()!,
      },
      // TODO: Invalidate cached DOM bounds when the board resizes.
      bounds: util.memo(() => bounds()!),
    };

    session.setDom(dom);
    setDomRegistered(true);
  });

  onMount(() => {
    const onFlipBoard = (): void => session.flipOrientation();
    window.addEventListener("osc:flip-board", onFlipBoard);
    const clockInterval = showTurnClock()
      ? window.setInterval(() => setClockTick((tick) => tick + 1), 1000)
      : undefined;
    onCleanup(() => {
      if (clockInterval !== undefined) {
        window.clearInterval(clockInterval);
      }
      window.removeEventListener("osc:flip-board", onFlipBoard);
    });
  });

  const viewingHistory = () =>
    session.getHistoryIndex() !== session.getHistoryLength();
  const completed = () => !!session.lifecycle?.state()?.result;
  const historyAnnouncement = createMemo(
    on(
      [session.getHistoryIndex, session.getHistoryLength],
      ([index, length], previous) => {
        if (!previous) return "";
        if (index !== length) {
          return index === 0
            ? "Starting position, before move 1."
            : `Viewing move ${index} of ${length}.`;
        }
        if (previous[0] === previous[1]) return "";
        return completed()
          ? "Viewing the final position."
          : "Returned to the live position.";
      },
    ),
  );
  const clockFor = (side: "player1" | "player2") => {
    if (viewingHistory() || completed()) return "—";
    clockTick();
    return clockTextForPlayer(boardTelemetry(), side, performance.now());
  };

  const BoardSurface = () => (
    <div class="wrap" ref={setWrapEl}>
      <div
        class="sc-container"
        aria-busy={session.getSnapshot().pending || undefined}
        ref={setContainerEl}
      >
        <Board
          ref={setBoardEl}
          bounds={bounds()}
          state={session.getState()}
          board={session.board}
          snapshot={session.getSnapshot()}
          onMovePiece={session.submitMove}
        />
        <PromotionPicker
          bounds={bounds()}
          orientation={session.getSnapshot().orientation}
          request={session.getPendingPromotion()}
          onPromote={session.promote}
        />
        <Coords />
      </div>
    </div>
  );

  return (
    <>
      <Show when={showControls()}>
        <div class="game-history-announcement" role="status">
          {historyAnnouncement()}
        </div>
      </Show>
      <div
        class={`game-board-shell${showControls() ? "" : " game-board-shell--board-only"}`}
      >
        {showBoardTelemetry() ? (
          <div class="game-board-stack">
            <div class="game-board-telemetry-row" style={telemetryStripStyle()}>
              <GameTelemetryStrip
                active={
                  !completed() &&
                  boardTelemetry().top.side === boardTelemetry().turn
                }
                ariaLabel="Opponent board telemetry"
                clock={
                  showTurnClock()
                    ? clockFor(boardTelemetry().top.side)
                    : undefined
                }
                player={boardTelemetry().top}
              />
            </div>
            <BoardSurface />
            <div class="game-board-telemetry-row" style={telemetryStripStyle()}>
              <GameTelemetryStrip
                active={
                  !completed() &&
                  boardTelemetry().bottom.side === boardTelemetry().turn
                }
                ariaLabel="Current player board telemetry"
                clock={
                  showTurnClock()
                    ? clockFor(boardTelemetry().bottom.side)
                    : undefined
                }
                player={boardTelemetry().bottom}
              />
            </div>
          </div>
        ) : (
          <BoardSurface />
        )}
        <Show when={showControls()}>
          <GamePanel
            label="Game moves and actions"
            initialTabId="moves"
            tabs={[
              {
                id: "moves",
                label: "Moves",
                onActivate: historyScroll.revealActiveMove,
                content: () => (
                  <section
                    class="move-history play-history"
                    aria-label="Move history"
                  >
                    <div
                      class="play-history-controls"
                      aria-label="History navigation"
                    >
                      <Button
                        size="sm"
                        aria-label="Go to first position"
                        disabled={
                          session.getHistoryIndex() === 0 ||
                          !session.canViewHistory(0)
                        }
                        onClick={() => session.viewHistory(0)}
                      >
                        «
                      </Button>
                      <Button
                        size="sm"
                        aria-label="Go to previous move"
                        disabled={
                          !session.canViewHistory(session.getHistoryIndex() - 1)
                        }
                        onClick={() =>
                          session.viewHistory(session.getHistoryIndex() - 1)
                        }
                      >
                        ‹
                      </Button>
                      <Button
                        size="sm"
                        aria-label="Go to next move"
                        disabled={
                          !session.canViewHistory(session.getHistoryIndex() + 1)
                        }
                        onClick={() =>
                          session.viewHistory(session.getHistoryIndex() + 1)
                        }
                      >
                        ›
                      </Button>
                      <Button
                        size="sm"
                        aria-label="Return to live position"
                        disabled={!viewingHistory()}
                        onClick={() =>
                          session.viewHistory(session.getHistoryLength())
                        }
                      >
                        »
                      </Button>
                    </div>
                    <p class="play-history-status" aria-live="polite">
                      {session.getSnapshot().pending
                        ? "Move pending…"
                        : !viewingHistory() &&
                            !completed() &&
                            session.getSnapshot().status === "check"
                          ? "In check"
                          : ""}
                    </p>
                    <Show
                      when={
                        session.getHistoryLength() > 0 &&
                        !session.canViewHistory(0)
                      }
                    >
                      <p class="play-history-empty">
                        Earlier positions unavailable.
                      </p>
                    </Show>
                    <ol
                      class="play-history-list"
                      ref={historyScroll.setViewport}
                    >
                      <For each={session.getHistoryTurns()}>
                        {(turn) => (
                          <li>
                            <span class="play-history-turn">
                              {turn.number}.
                            </span>
                            <For each={[turn.first, turn.second]}>
                              {(move, player) => {
                                const index = () =>
                                  turn.number * 2 - 1 + player();
                                return (
                                  <Show when={move}>
                                    {(entry) => (
                                      <button
                                        type="button"
                                        aria-label={`View move ${turn.number}, player ${player() + 1}`}
                                        aria-current={
                                          session.getHistoryIndex() === index()
                                            ? "step"
                                            : undefined
                                        }
                                        classList={{
                                          future:
                                            session.getHistoryIndex() < index(),
                                        }}
                                        disabled={
                                          !session.canViewHistory(index())
                                        }
                                        onClick={() =>
                                          session.viewHistory(index())
                                        }
                                      >
                                        {entry().san}
                                      </button>
                                    )}
                                  </Show>
                                );
                              }}
                            </For>
                          </li>
                        )}
                      </For>
                    </ol>
                    <Show when={session.getHistoryTurns().length === 0}>
                      <p class="play-history-empty">No moves yet.</p>
                    </Show>
                  </section>
                ),
              },
              {
                id: "actions",
                label: "Actions",
                content: () => (
                  <BoardPlayControls
                    castleActions={session.getCastleActions().map((option) => ({
                      label: option.label,
                      onClick: () => session.submitAction(option.action),
                    }))}
                    defectActions={session.getDefectActions().map((option) => ({
                      label: option.label,
                      onClick: () => session.submitAction(option.action),
                    }))}
                  >
                    {props.gameActions}
                  </BoardPlayControls>
                ),
              },
            ]}
          />
        </Show>
      </div>
    </>
  );
}
