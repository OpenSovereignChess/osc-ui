import {
  For,
  Show,
  createEffect,
  createMemo,
  createSignal,
  onCleanup,
  onMount,
} from "solid-js";
import { getKeyAtDomPos } from "@osc/board-core";
import { BoardCoords } from "@osc/board-solid";
import { createStore } from "solid-js/store";
import {
  colors,
  roles,
  type Color,
  type Key,
  type Piece,
  type Role,
} from "../rules/types.ts";
import {
  fenFromUrl,
  positionUrl,
  replaceFenUrl,
  startingPieces,
  writeSetup,
} from "../rules/fen.ts";
import { loadEditorSetup } from "../analysis/api.ts";
import { createBoardActions } from "../input/board.ts";
import { createEditorActions } from "../input/editor.ts";
import { defaults } from "../state/state.ts";
import { trackControl } from "../../app/analytics.ts";
import Button from "../../app/components/Button.tsx";
import ColorSwatch from "../../app/components/ColorSwatch.tsx";
import Board from "../ui/board/Board.tsx";
import { createBoardBounds } from "../ui/board/createBoardBounds.ts";
import { sovereignColorById } from "../../app/design/color-system.ts";

import "../../../../../packages/board-solid/src/styles/piece.generated.css";
import "../ui/container/container.css";
import "./editor.css";

type PaletteDrag = {
  piece: Piece;
  pos: [number, number];
};

const roleLabels: Record<Role, string> = {
  bishop: "Bishop",
  king: "King",
  knight: "Knight",
  pawn: "Pawn",
  queen: "Queen",
  rook: "Rook",
};

const colorLabels = Object.fromEntries(
  Object.entries(sovereignColorById).map(([id, spec]) => [id, spec.label]),
) as Record<Color, string>;

function samePiece(a?: Piece, b?: Piece): boolean {
  return !!a && !!b && a.color === b.color && a.role === b.role;
}

export default function EditorShell() {
  const [state, setState] = createStore(defaults(startingPieces()));
  const board = createBoardActions(setState);
  const editor = createEditorActions(state, setState);
  const [frame, setFrame] = createSignal<HTMLElement>();
  const [container, setContainer] = createSignal<HTMLElement>();
  const bounds = createBoardBounds(frame, container);
  const snapshot = createMemo(() => ({
    coordinates: state.interaction.coordinates,
    orientation: state.position.orientation,
    pieces: state.position.pieces,
    selected: state.interaction.selected,
  }));
  const dropmode = () => state.interaction.dropmode;
  let fenOutputEl: HTMLTextAreaElement | undefined;
  const [paletteColor, setPaletteColor] = createSignal<Color>("white");
  const [paletteDrag, setPaletteDrag] = createSignal<PaletteDrag>();
  const [fenInput, setFenInput] = createSignal(
    writeSetup(state.position.pieces),
  );
  const [fenError, setFenError] = createSignal<string>();
  const [fenStatus, setFenStatus] = createSignal<string>();
  const [loading, setLoading] = createSignal(false);
  const [loaded, setLoaded] = createSignal<{
    fen: string;
    pieces: typeof state.position.pieces;
  }>();
  let request: AbortController | undefined;
  let cleanupPaletteDrag: (() => void) | undefined;

  onCleanup(() => {
    cleanupPaletteDrag?.();
    request?.abort();
  });

  createEffect(() => {
    const activePiece = dropmode().piece;
    if (activePiece) {
      setPaletteColor(activePiece.color);
    }
  });

  const activePiece = createMemo(() =>
    dropmode().active ? dropmode().piece : undefined,
  );
  const currentFen = createMemo(() => {
    const setup = loaded();
    return setup?.pieces === snapshot().pieces
      ? setup.fen
      : writeSetup(snapshot().pieces, setup?.fen);
  });
  const analysisPositionHref = createMemo(() =>
    positionUrl("/analysis", currentFen()),
  );

  const eraseModeActive = createMemo(
    () => dropmode().active && !dropmode().piece,
  );

  const activeToolLabel = createMemo(() => {
    if (eraseModeActive()) {
      return "Erase squares";
    }

    const piece = activePiece();
    if (piece) {
      return `${colorLabels[piece.color]} ${roleLabels[piece.role]}`;
    }

    return "Move existing pieces";
  });

  onMount(() => {
    const fen = fenFromUrl();
    if (fen !== undefined) {
      setFenInput(fen);
      void loadFen(fen);
    }
    const flip = () => {
      board.cancelDrag();
      setState("position", "orientation", (current) =>
        current === "white" ? "black" : "white",
      );
    };
    window.addEventListener("osc:flip-board", flip);
    onCleanup(() => window.removeEventListener("osc:flip-board", flip));
  });

  const loadFen = async (fen: string) => {
    if (request) return;
    const controller = new AbortController();
    request = controller;
    const before = snapshot().pieces;
    setLoading(true);
    setFenError(undefined);
    setFenStatus(undefined);
    try {
      const setup = await loadEditorSetup(fen, controller.signal);
      if (controller.signal.aborted) return;
      if (snapshot().pieces !== before) {
        setFenError(
          "The board changed while loading. Load the FEN again to replace your edits.",
        );
        return;
      }
      const pieces = new Map(Object.entries(setup.pieces) as [Key, Piece][]);
      editor.replacePieces(pieces);
      setLoaded({ fen: setup.fen, pieces });
      setFenInput(setup.fen);
      setFenStatus("Position loaded.");
      replaceFenUrl(setup.fen);
    } catch (error) {
      if (!controller.signal.aborted) {
        setFenError(
          error instanceof Error ? error.message : "Could not load FEN.",
        );
      }
    } finally {
      if (request === controller) {
        request = undefined;
        setLoading(false);
      }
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

  const clearBoard = (): void => {
    request?.abort();
    request = undefined;
    setLoading(false);
    setLoaded(undefined);
    editor.clearBoard();
    const emptyFen = currentFen();
    setFenInput(emptyFen);
    setFenError(undefined);
    setFenStatus("Board cleared.");
    replaceFenUrl(emptyFen);
  };

  const applyDropAtClientPosition = (clientX: number, clientY: number) => {
    const rect = container()?.getBoundingClientRect();
    if (!rect) {
      return false;
    }

    const key = getKeyAtDomPos(
      [clientX, clientY],
      snapshot().orientation,
      rect,
    ) as Key | undefined;

    if (!key) {
      return false;
    }

    editor.applyDrop(key);
    return true;
  };

  const startPieceInteraction = (piece: Piece, event: PointerEvent) => {
    if (event.button !== 0) {
      return;
    }

    const startX = event.clientX;
    const startY = event.clientY;
    let dragged = false;

    const onMove = (moveEvent: PointerEvent) => {
      const distanceSquared =
        (moveEvent.clientX - startX) ** 2 + (moveEvent.clientY - startY) ** 2;
      if (!dragged && distanceSquared < 64) {
        return;
      }

      if (!dragged) {
        dragged = true;
        editor.setDropPiece(piece);
      }

      setPaletteDrag({
        piece,
        pos: [moveEvent.clientX, moveEvent.clientY],
      });
    };

    const onEnd = (endEvent: PointerEvent) => {
      cleanup();
      if (endEvent.type === "pointerup") {
        trackControl("board_editor", "select_piece");
      }
      if (dragged) {
        applyDropAtClientPosition(endEvent.clientX, endEvent.clientY);
        setPaletteDrag(undefined);
        return;
      }

      editor.toggleDropPiece(piece);
    };

    const cleanup = () => {
      document.removeEventListener("pointermove", onMove);
      document.removeEventListener("pointerup", onEnd);
      document.removeEventListener("pointercancel", onEnd);
      cleanupPaletteDrag = undefined;
    };

    cleanupPaletteDrag?.();
    cleanupPaletteDrag = cleanup;

    document.addEventListener("pointermove", onMove);
    document.addEventListener("pointerup", onEnd);
    document.addEventListener("pointercancel", onEnd);
  };

  return (
    <section class="editor-shell" data-analytics-surface="board_editor">
      <aside class="editor-panel">
        <p class="editor-eyebrow">Position setup</p>
        <h1>Board editor</h1>
        <p class="editor-copy">
          Use the piece dock to stamp pieces onto any square. Tap a piece, then
          tap squares to place multiples, or drag directly from the dock onto
          the board.
        </p>
        <div class="editor-toolbar">
          <Button
            class="editor-tool"
            variant={eraseModeActive() ? "primary" : "secondary"}
            size="sm"
            onClick={editor.toggleEraseMode}
            data-analytics-control="erase"
          >
            Erase
          </Button>
          <Button
            class="editor-tool"
            size="sm"
            onClick={editor.stopDropMode}
            data-analytics-control="stop_placing"
          >
            Stop placing
          </Button>
          <Button
            class="editor-tool"
            size="sm"
            onClick={clearBoard}
            data-analytics-control="clear_board"
          >
            Clear board
          </Button>
        </div>
        <div
          class="editor-color-strip"
          aria-label="Choose piece color"
          role="tablist"
        >
          <For each={colors}>
            {(color) => (
              <ColorSwatch
                color={color}
                label={`${colorLabels[color]} (${sovereignColorById[color].code})`}
                class="editor-color-swatch"
                classList={{ active: paletteColor() === color }}
                selected={paletteColor() === color}
                onClick={() => {
                  trackControl("board_editor", "select_piece_color");
                  setPaletteColor(color);
                }}
              />
            )}
          </For>
        </div>
        <div class="editor-piece-grid">
          <For each={roles}>
            {(role) => {
              const piece = createMemo<Piece>(() => ({
                color: paletteColor(),
                role,
              }));

              return (
                <button
                  aria-pressed={samePiece(activePiece(), piece())}
                  class={`editor-piece-card${
                    samePiece(activePiece(), piece()) ? " active" : ""
                  }`}
                  type="button"
                  onPointerDown={(event) =>
                    startPieceInteraction(piece(), event)
                  }
                >
                  <span
                    class={`editor-piece-preview piece ${role} ${paletteColor()}`}
                  />
                  <span class="editor-piece-label">{roleLabels[role]}</span>
                </button>
              );
            }}
          </For>
        </div>
        <p class="editor-hint">Active tool: {activeToolLabel()}</p>
        <div class="editor-fen-panel" aria-label="Position FEN">
          <label for="editor-current-fen">Current FEN</label>
          <textarea
            id="editor-current-fen"
            readOnly
            ref={fenOutputEl}
            rows="3"
            value={currentFen()}
          />
          <div class="editor-fen-actions">
            <Button
              size="sm"
              onClick={copyFen}
              data-analytics-control="copy_fen"
            >
              Copy FEN
            </Button>
            <Button
              href={analysisPositionHref()}
              size="sm"
              data-analytics-control="analyze_position"
            >
              Analyze position
            </Button>
          </div>
          <label for="editor-load-fen">Load FEN</label>
          <textarea
            id="editor-load-fen"
            disabled={loading()}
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
            disabled={loading() || !fenInput().trim()}
            onClick={() => void loadFen(fenInput())}
            data-analytics-control="load_fen"
          >
            Load FEN
          </Button>
          <Show when={loading()}>
            <p class="editor-fen-message" role="status">
              Loading FEN from the server…
            </p>
          </Show>
          <Show when={fenError()}>
            {(message) => (
              <p class="editor-fen-message error" role="alert">
                {message()}
              </p>
            )}
          </Show>
          <Show when={fenStatus()}>
            {(message) => <p class="editor-fen-message">{message()}</p>}
          </Show>
        </div>
      </aside>
      <div class="editor-stage">
        <div class="editor-board-frame" ref={setFrame}>
          <div class="sc-container" ref={setContainer}>
            <Board
              bounds={bounds()}
              state={state}
              board={board}
              snapshot={snapshot()}
              onMovePiece={editor.movePiece}
              onDropPiece={editor.applyDrop}
            />
            <BoardCoords
              orientation={snapshot().orientation}
              show={snapshot().coordinates}
            />
          </div>
        </div>
      </div>
      <Show when={paletteDrag()}>
        {(drag) => (
          <div
            aria-hidden="true"
            class={`editor-piece-ghost piece ${drag().piece.role} ${drag().piece.color}`}
            style={{
              transform: `translate(${drag().pos[0] - 28}px, ${drag().pos[1] - 28}px)`,
            }}
          />
        )}
      </Show>
    </section>
  );
}
