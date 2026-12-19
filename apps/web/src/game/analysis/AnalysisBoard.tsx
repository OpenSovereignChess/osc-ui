import { BoardView } from "@osc/board-solid";
import {
  For,
  Show,
  createEffect,
  createMemo,
  createSignal,
  onCleanup,
  onMount,
} from "solid-js";
import { trackControl } from "../../app/analytics.ts";
import Button from "../../app/components/Button.tsx";
import { createBoardBounds } from "../ui/board/createBoardBounds.ts";
import PromotionPicker from "../ui/promotion/PromotionPicker.tsx";
import type * as types from "../rules/types.ts";
import BoardPlayControls, {
  type PlayControlAction,
} from "../ui/play-controls/BoardPlayControls.tsx";
import GamePanel from "../ui/game-panel/GamePanel.tsx";
import { createHistoryScroll } from "../ui/move-history/createHistoryScroll.ts";
import type { PromotionRequest } from "../ui/promotion/types.ts";
import { createAnalysisSession } from "./createAnalysisSession.ts";
import { fenFromUrl, positionUrl, replaceFenUrl } from "../rules/fen.ts";
import { lastMoveKeys } from "../rules/lastMove.ts";

import "../ui/container/container.css";
import "./analysis-board.css";

interface HistoryMove {
  readonly san: string;
}

interface HistoryTurn {
  readonly number: number;
  readonly first?: HistoryMove;
  readonly second?: HistoryMove;
}

export default function AnalysisBoard() {
  let promotionPickerEl: HTMLDivElement | undefined;
  let fenOutputEl: HTMLTextAreaElement | undefined;
  const [stageEl, setStageEl] = createSignal<HTMLElement>();
  const [containerEl, setContainerEl] = createSignal<HTMLElement>();
  const bounds = createBoardBounds(stageEl, containerEl);
  const session = createAnalysisSession();
  const { position, positions, currentIndex, setCurrentIndex, isLatest } =
    session;
  const moves = createMemo(() =>
    positions()
      .slice(1)
      .map((step) => ({ san: step.notation ?? "" })),
  );
  const [selectedKey, setSelectedKey] = createSignal<types.Key>();
  const [fenInput, setFenInput] = createSignal("");
  const [fenError, setFenError] = createSignal<string>();
  const [fenStatus, setFenStatus] = createSignal<string>();
  const [pendingPromotion, setPendingPromotion] =
    createSignal<PromotionRequest>();
  const [orientation, setOrientation] = createSignal<"white" | "black">(
    "white",
  );

  const pieces = createMemo<types.Pieces>(() => {
    const board = new Map(
      Object.entries(position()?.pieces ?? {}) as [types.Key, types.Piece][],
    );
    for (const [square, piece] of Object.entries(
      isLatest() ? (session.pending()?.preview ?? {}) : {},
    )) {
      if (piece) board.set(square as types.Key, piece);
      else board.delete(square as types.Key);
    }
    return board;
  });
  const currentFen = () => position()?.fen ?? "";
  const editPositionHref = createMemo(() =>
    positionUrl("/editor", currentFen()),
  );
  const historyTurns = createMemo<HistoryTurn[]>(() => {
    const entries = moves();
    const turns: HistoryTurn[] = [];
    for (let index = 0; index < entries.length; index += 2) {
      turns.push({
        number: index / 2 + 1,
        first: entries[index],
        second: entries[index + 1],
      });
    }
    return turns;
  });
  const historyScroll = createHistoryScroll(currentIndex, historyTurns);
  const specialActions = (kind: "castle" | "defect"): PlayControlAction[] =>
    session
      .options()
      .filter(({ action }) => action.kind === kind)
      .map((option) => ({
        label: option.label ?? kind,
        onClick: () => {
          trackControl("analysis", kind);
          cancelPromotion();
          void session.play(option);
        },
      }));

  const ordinaryOptions = (orig?: types.Key) =>
    session
      .options()
      .filter(
        ({ action }) =>
          "orig" in action && action.kind !== "castle" && action.orig === orig,
      );
  const legalDestinations = createMemo(() => [
    ...new Set(
      ordinaryOptions(selectedKey()).flatMap(({ action }) =>
        "dest" in action ? [action.dest] : [],
      ),
    ),
  ]);
  const canSelect = (key: types.Key) => ordinaryOptions(key).length > 0;

  const canMove = (orig: types.Key, dest: types.Key): boolean =>
    legalDestinations().includes(dest) && selectedKey() === orig;

  const choicesFor = (orig: types.Key, dest: types.Key) =>
    ordinaryOptions(orig).filter(
      ({ action }) => "dest" in action && action.dest === dest,
    );

  const movePiece = (orig: types.Key, dest: types.Key): void => {
    if (!canMove(orig, dest)) {
      setSelectedKey(undefined);
      setPendingPromotion(undefined);
      return;
    }

    const choices = choicesFor(orig, dest);
    const roles = choices.flatMap(({ action }) =>
      "promotion" in action && action.promotion ? [action.promotion] : [],
    );
    if (roles.length > 0) {
      const piece = pieces().get(orig);
      if (piece) {
        setPendingPromotion({ orig, dest, piece, roles });
        setSelectedKey(undefined);
        return;
      }
    }

    cancelPromotion();
    if (choices[0]) void session.play(choices[0]);
  };

  const promote = (role: types.Role): void => {
    const pending = pendingPromotion();
    if (!pending || !pending.roles.includes(role)) {
      setPendingPromotion(undefined);
      return;
    }

    const choice = choicesFor(pending.orig, pending.dest).find(
      ({ action }) => "promotion" in action && action.promotion === role,
    );
    cancelPromotion();
    if (choice) {
      trackControl("analysis", "promote");
      void session.play(choice);
    }
  };

  const cancelPromotion = (): void => {
    setPendingPromotion(undefined);
    setSelectedKey(undefined);
  };

  const selectSquare = (key: types.Key): void => {
    const selected = selectedKey();
    if (pendingPromotion()) {
      setPendingPromotion(undefined);
    }
    if (selected && selected !== key && canMove(selected, key)) {
      movePiece(selected, key);
      return;
    }

    setSelectedKey(canSelect(key) ? key : undefined);
  };

  createEffect(() => {
    currentIndex();
    setSelectedKey(undefined);
    setPendingPromotion(undefined);
  });

  onMount(() => {
    const fen = fenFromUrl();
    setFenInput(fen ?? "");
    void loadPosition(fen, false);
    const onFlipBoard = (): void => {
      setOrientation((current) => (current === "white" ? "black" : "white"));
      setSelectedKey(undefined);
      setPendingPromotion(undefined);
    };
    window.addEventListener("osc:flip-board", onFlipBoard);
    onCleanup(() => window.removeEventListener("osc:flip-board", onFlipBoard));
  });

  createEffect(() => {
    if (!pendingPromotion()) {
      return;
    }

    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === "Escape") {
        cancelPromotion();
      }
    };

    const onPointerDown = (event: PointerEvent) => {
      if (
        promotionPickerEl &&
        event.target instanceof Node &&
        promotionPickerEl.contains(event.target)
      ) {
        return;
      }
      cancelPromotion();
    };

    document.addEventListener("keydown", onKeyDown);
    document.addEventListener("pointerdown", onPointerDown);
    onCleanup(() => {
      document.removeEventListener("keydown", onKeyDown);
      document.removeEventListener("pointerdown", onPointerDown);
    });
  });

  const goToFirst = () => setCurrentIndex(0);
  const goToPrevious = () => setCurrentIndex((index) => Math.max(0, index - 1));
  const goToNext = () =>
    setCurrentIndex((index) =>
      Math.min(Math.max(0, positions().length - 1), index + 1),
    );
  const goToLast = () => setCurrentIndex(Math.max(0, positions().length - 1));

  const loadPosition = async (fen: string | undefined, updateUrl: boolean) => {
    cancelPromotion();
    setFenError(undefined);
    setFenStatus(undefined);
    const next = await session.load(fen);
    if (!next) return;
    setFenInput(next.fen);
    if (updateUrl) {
      setFenStatus("Position loaded.");
      replaceFenUrl(fen === undefined ? undefined : next.fen);
    }
  };

  const copyFen = async (): Promise<void> => {
    const fen = currentFen();
    try {
      if (navigator.clipboard) {
        await navigator.clipboard.writeText(fen);
        setFenStatus("FEN copied.");
      } else {
        fenOutputEl?.select();
        setFenStatus("FEN selected for manual copy.");
      }
      setFenError(undefined);
    } catch {
      fenOutputEl?.select();
      setFenStatus(undefined);
      setFenError("Copy failed. The FEN is selected for manual copy.");
    }
  };

  return (
    <div class="analysis-board-shell wrap">
      <div class="analysis-board-wrap">
        <div class="analysis-board-stage" ref={setStageEl}>
          <div
            class="sc-container"
            aria-busy={!!session.pending() || undefined}
            ref={setContainerEl}
          >
            <BoardView
              bounds={bounds()}
              canDragPiece={(key) => canSelect(key as types.Key)}
              canMove={(orig, dest) =>
                canMove(orig as types.Key, dest as types.Key)
              }
              checkedKey={
                isLatest() && session.pending() ? undefined : position()?.check
              }
              lastMoveKeys={lastMoveKeys(
                position(),
                positions()[currentIndex() - 1],
              )}
              moveHintKeys={legalDestinations()}
              onCancelDrag={() => setSelectedKey(undefined)}
              onMovePiece={(orig, dest) =>
                movePiece(orig as types.Key, dest as types.Key)
              }
              onSelectSquare={(key) => selectSquare(key as types.Key)}
              orientation={orientation()}
              pieces={pieces()}
              selectedKey={selectedKey()}
            >
              <PromotionPicker
                bounds={bounds()}
                orientation={orientation()}
                request={pendingPromotion()}
                onPromote={promote}
                ref={(element) => (promotionPickerEl = element)}
              />
            </BoardView>
          </div>
        </div>

        <GamePanel
          label="Analysis moves, actions, and position"
          initialTabId="moves"
          onTabSelect={(id) => trackControl("analysis", `tab_${id}`)}
          tabs={[
            {
              id: "moves",
              label: "Moves",
              onActivate: historyScroll.revealActiveMove,
              content: () => (
                <section class="move-history">
                  <Show
                    when={
                      position()?.status !== "ongoing" && position()?.status
                    }
                  >
                    {(status) => <p role="status">{status()}</p>}
                  </Show>
                  <div class="analysis-history-header">
                    <h2>Move history</h2>
                    <span>
                      {moves().length} {moves().length === 1 ? "move" : "moves"}
                    </span>
                  </div>

                  <div class="analysis-history-controls">
                    <Button
                      aria-label="Go to first move"
                      data-analytics-control="history_first"
                      disabled={currentIndex() === 0}
                      onClick={goToFirst}
                      size="sm"
                    >
                      &lt;&lt;
                    </Button>
                    <Button
                      aria-label="Go to previous move"
                      data-analytics-control="history_previous"
                      disabled={currentIndex() === 0}
                      onClick={goToPrevious}
                      size="sm"
                    >
                      &lt;
                    </Button>
                    <Button
                      aria-label="Go to next move"
                      data-analytics-control="history_next"
                      disabled={isLatest()}
                      onClick={goToNext}
                      size="sm"
                    >
                      &gt;
                    </Button>
                    <Button
                      aria-label="Go to last move"
                      data-analytics-control="history_last"
                      disabled={isLatest()}
                      onClick={goToLast}
                      size="sm"
                    >
                      &gt;&gt;
                    </Button>
                  </div>

                  <ol
                    class="analysis-history-list"
                    ref={historyScroll.setViewport}
                  >
                    <For each={historyTurns()}>
                      {(turn) => (
                        <li>
                          <span class="analysis-history-turn">
                            {turn.number}.
                          </span>
                          {turn.first && (
                            <button
                              data-analytics-control="history_select_move"
                              classList={{
                                future: currentIndex() < turn.number * 2 - 1,
                              }}
                              onClick={() =>
                                setCurrentIndex(turn.number * 2 - 1)
                              }
                              aria-current={
                                currentIndex() === turn.number * 2 - 1
                                  ? "step"
                                  : undefined
                              }
                              type="button"
                            >
                              {turn.first.san}
                            </button>
                          )}
                          {turn.second && (
                            <button
                              data-analytics-control="history_select_move"
                              classList={{
                                future: currentIndex() < turn.number * 2,
                              }}
                              onClick={() => setCurrentIndex(turn.number * 2)}
                              aria-current={
                                currentIndex() === turn.number * 2
                                  ? "step"
                                  : undefined
                              }
                              type="button"
                            >
                              {turn.second.san}
                            </button>
                          )}
                        </li>
                      )}
                    </For>
                  </ol>

                  {moves().length === 0 && (
                    <p class="analysis-history-empty">No moves yet.</p>
                  )}
                </section>
              ),
            },
            {
              id: "actions",
              label: "Actions",
              content: () => (
                <BoardPlayControls
                  castleActions={specialActions("castle")}
                  defectActions={specialActions("defect")}
                />
              ),
            },
            {
              id: "position",
              label: "Position",
              content: () => (
                <div class="analysis-fen-panel" aria-label="Position FEN">
                  <label for="analysis-current-fen">Current FEN</label>
                  <textarea
                    id="analysis-current-fen"
                    readOnly
                    ref={fenOutputEl}
                    rows="3"
                    value={currentFen()}
                  />
                  <div class="analysis-fen-actions">
                    <Button
                      size="sm"
                      disabled={!position()}
                      onClick={copyFen}
                      data-analytics-control="copy_fen"
                    >
                      Copy FEN
                    </Button>
                    <Button
                      href={position() ? editPositionHref() : "/editor"}
                      size="sm"
                      data-analytics-control="edit_position"
                    >
                      Edit position
                    </Button>
                  </div>
                  <label for="analysis-load-fen">Load FEN</label>
                  <textarea
                    id="analysis-load-fen"
                    disabled={session.busy()}
                    onInput={(event) => {
                      setFenInput(event.currentTarget.value);
                      setFenError(undefined);
                      setFenStatus(undefined);
                    }}
                    rows="3"
                    value={fenInput()}
                  />
                  <Button
                    size="sm"
                    disabled={session.busy() || !fenInput().trim()}
                    onClick={() => void loadPosition(fenInput(), true)}
                    data-analytics-control="load_fen"
                  >
                    Load FEN
                  </Button>
                  <Show when={fenError()}>
                    {(message) => (
                      <p class="analysis-fen-message error">{message()}</p>
                    )}
                  </Show>
                  <Show when={fenStatus()}>
                    {(message) => (
                      <p class="analysis-fen-message">{message()}</p>
                    )}
                  </Show>
                </div>
              ),
            },
          ]}
        />
      </div>
      <p aria-live="polite" class="analysis-fen-message">
        {session.busy()
          ? position()
            ? "Waiting for the analysis server…"
            : "Loading position…"
          : !position() && !session.error()
            ? "Analysis requires a server connection."
            : ""}
      </p>
      <Show when={session.error()}>
        {(message) => (
          <p role="alert" class="analysis-fen-message error">
            {message()}
          </p>
        )}
      </Show>
      <Show when={!position() && session.error()}>
        <Button
          size="sm"
          onClick={() => void loadPosition(fenInput() || undefined, true)}
          data-analytics-control="retry"
        >
          Retry
        </Button>
        <Show when={fenInput()}>
          <Button
            size="sm"
            onClick={() => void loadPosition(undefined, true)}
            data-analytics-control="load_starting_position"
          >
            Load starting position
          </Button>
        </Show>
      </Show>
    </div>
  );
}
