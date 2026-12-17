import { createRoot, type ComponentProps } from "solid-js";
import { createStore } from "solid-js/store";
import { BoardView } from "@osc/board-solid";
import { expect, test, vi } from "vitest";
import { createEditorActions } from "../../input/editor.ts";
import { createBoardActions } from "../../input/board.ts";
import { createOnlineGameSession } from "../../session/createOnlineGameSession.ts";
import { serverFixtures } from "../../session/serverFixtures.testData.ts";
import { defaults } from "../../state/state.ts";
import Board from "./Board.tsx";

vi.mock("solid-js", () =>
  vi.importActual<typeof import("solid-js")>("solid-js/dist/solid.js"),
);
vi.mock("solid-js/store", () =>
  vi.importActual<typeof import("solid-js/store")>(
    "solid-js/store/dist/store.js",
  ),
);
let view: ComponentProps<typeof BoardView>;
vi.mock("@osc/board-solid", () => ({
  BoardView: (props: ComponentProps<typeof BoardView>) => {
    view = props;
    return null;
  },
}));

for (const intent of ["click", "drag"] as const) {
  test(`online ${intent} sends an intent and commits only on acceptance`, () => {
    createRoot((dispose) => {
      try {
        const { before, move } = serverFixtures[0];
        const [state, setState] = createStore(defaults());
        const send = vi.fn();
        const session = createOnlineGameSession(state, setState, {
          onLocalMove: send,
        });
        session.setConnected(true);
        session.setOnlineSeat("player1");
        session.applyServerMoves([], before, before);
        Board({
          state,
          board: session.board,
          onMovePiece: session.submitMove,
          get snapshot() {
            return session.getSnapshot();
          },
        });

        view.onSelectSquare!("e2");
        expect(view.canMove!("e2", "e4")).toBe(true);
        if (intent === "click") view.onSelectSquare!("e4");
        else view.onMovePiece!("e2", "e4");
        expect(send).toHaveBeenCalledExactlyOnceWith(
          before.legalActions!.find(
            ({ action }) =>
              "orig" in action && action.orig === "e2" && action.dest === "e4",
          )!.action,
        );
        expect(state.position.pieces.has("e2")).toBe(true);
        expect(new Map(view.pieces).has("e2")).toBe(false);
        expect(view.lastMoveKeys).toBeUndefined();
        expect(session.rejectPending(1)).toBe(true);
        expect(new Map(view.pieces).has("e2")).toBe(true);
        expect(session.applyServerMove(move)).toBe(true);
        expect(state.position.pieces.has("e2")).toBe(false);
        expect(session.getHistoryTurns()[0].first?.san).toBe(move.notation);
        expect(view.lastMoveKeys).toEqual(["e2", "e4"]);
        session.viewHistory(0);
        expect(view.lastMoveKeys).toBeUndefined();
        session.viewHistory(1);
        expect(view.lastMoveKeys).toEqual(["e2", "e4"]);
      } finally {
        dispose();
      }
    });
  });

  test(`editor ${intent} can relocate, stamp and erase without a game session`, () => {
    createRoot((dispose) => {
      try {
        const [state, setState] = createStore(defaults());
        const editor = createEditorActions(state, setState);
        Board({
          state,
          board: createBoardActions(setState),
          onMovePiece: editor.movePiece,
          onDropPiece: editor.applyDrop,
          get snapshot() {
            return {
              pieces: state.position.pieces,
              orientation: state.position.orientation,
              coordinates: state.interaction.coordinates,
              selected: state.interaction.selected,
            };
          },
        });

        const piece = { color: "navy", role: "knight" } as const;
        editor.setDropPiece(piece);
        view.onSelectSquare!("e4");
        expect(state.position.pieces.get("e4")).toEqual(piece);
        expect(view.canDragPiece!("e4", piece)).toBe(false);
        editor.stopDropMode();
        view.onSelectSquare!("e4");
        expect(view.canMove!("e4", "p16")).toBe(true);
        if (intent === "click") view.onSelectSquare!("p16");
        else view.onMovePiece!("e4", "p16");
        expect([...state.position.pieces]).toEqual([["p16", piece]]);
        editor.toggleEraseMode();
        view.onSelectSquare!("p16");
        expect(state.position.pieces.size).toBe(0);
      } finally {
        dispose();
      }
    });
  });
}
