import { createRoot } from "solid-js";
import { createStore } from "solid-js/store";
import { expect, test, vi } from "vitest";
import { Position, Setup, SovereignChess } from "@osc/rules";
import { defaults } from "../state/state.ts";
import { createLocalGameSession } from "./createLocalGameSession.ts";
import { applyRulesAction, piecesFromRulesPosition } from "./rulesPosition.ts";
import type { SessionAction } from "./types.ts";
import type { RoomMove } from "../online/protocol.ts";
import { handleServerMessage, type RoomInfo } from "../play/PlayMain.tsx";

vi.mock("solid-js", () =>
  vi.importActual<typeof import("solid-js")>("solid-js/dist/solid.js"),
);
vi.mock("solid-js/store", () =>
  vi.importActual<typeof import("solid-js/store")>(
    "solid-js/store/dist/store.js",
  ),
);

test("loaded history is navigable while live revisions and captures continue independently", () => {
  const before = SovereignChess.fromSetup(
    Setup.parseFen(
      "8bk7/16/16/16/9br6/16/9bq6/16/16/9wq6/16/16/16/16/16/8wk7 1 w b - 0",
    ),
  );
  const positions: Position[] = [before];
  const moves: RoomMove[] = [];
  for (const action of [
    { kind: "move", orig: "j7", dest: "j10" },
    { kind: "move", orig: "i16", dest: "h16" },
    { kind: "move", orig: "j10", dest: "j12" },
    { kind: "move", orig: "h16", dest: "i16" },
  ] as const) {
    const previous = positions.at(-1)!;
    const result = applyRulesAction(previous, action);
    positions.push(result.position);
    moves.push({
      ...action,
      seq: moves.length + 1,
      seat: previous.turn,
      position: { fen: result.position.fen },
      notation: result.san,
    });
  }
  // All navigation/updates below must install server positions, not play TS actions.
  const execute = vi
    .spyOn(Position.prototype, "play")
    .mockImplementation(() => {
      throw new Error("history must not execute TypeScript rules");
    });
  vi.stubGlobal("window", {});
  try {
    createRoot((dispose) => {
      const [state, setState] = createStore(defaults());
      let info: RoomInfo = { code: "", seq: 0, turn: "player1", players: 0 };
      const sent: (SessionAction & { seq: number })[] = [];
      const session = createLocalGameSession(state, setState, {
        onLocalMove: (action) => sent.push({ ...action, seq: info.seq + 1 }),
      });
      const handlers = {
        applyMove: session.applyServerMove,
        applyMoves: session.applyServerMoves,
        setSeat: session.setOnlineSeat,
        setError: () => undefined,
        setInfo: (next: RoomInfo | ((current: RoomInfo) => RoomInfo)) => {
          info = typeof next === "function" ? next(info) : next;
        },
      };
      try {
        handleServerMessage(
          {
            type: "room_state",
            payload: {
              roomCode: "RULES",
              you: { id: "two", seat: "player2" },
              players: [
                { id: "one", seat: "player1" },
                { id: "two", seat: "player2" },
              ],
              seq: 2,
              turn: "player1",
              moves: moves.slice(0, 2),
              initialPosition: { fen: before.fen },
              position: moves[1].position,
            },
          },
          handlers,
        );
        expect(session.getHistoryIndex()).toBe(2);
        expect(session.getHistoryLength()).toBe(2);
        expect(session.getSnapshot().pieces).toEqual(
          piecesFromRulesPosition(positions[2]),
        );
        expect(
          session.getBoardTelemetry().players.player1.capturedPieces,
        ).toEqual([{ color: "black", role: "queen" }]);

        session.viewHistory(1);
        expect(session.getSnapshot().pieces).toEqual(
          piecesFromRulesPosition(positions[1]),
        );
        expect(state.position.lastMove).toEqual(["j7", "j10"]);
        session.viewHistory(0);
        expect(session.getSnapshot().pieces).toEqual(
          piecesFromRulesPosition(before),
        );
        expect(state.position.lastMove).toBeUndefined();
        expect(
          session.getBoardTelemetry().players.player1.capturedPieces,
        ).toEqual([]);
        expect(state.interaction.viewOnly).toBe(true);
        expect(state.position.movable.dests?.size).toBe(0);
        for (const index of [-1, 0.5, 99, NaN]) session.viewHistory(index);
        expect(session.getHistoryIndex()).toBe(0);

        handleServerMessage(
          { type: "move_applied", payload: moves[2] },
          handlers,
        );
        expect(info.seq).toBe(3);
        expect(info.turn).toBe("player2");
        expect(session.getHistoryLength()).toBe(3);
        expect(session.getHistoryIndex()).toBe(0);
        expect(session.getSnapshot().pieces).toEqual(
          piecesFromRulesPosition(before),
        );
        expect(
          session.getBoardTelemetry().players.player1.capturedPieces,
        ).toEqual([]);
        expect(session.submitMove("h16", "i16")).toBe(false);
        expect(session.submitAction({ kind: "defect", color: "navy" })).toBe(
          false,
        );
        expect(session.getCastleActions()).toEqual([]);
        expect(session.getDefectActions()).toEqual([]);
        expect(sent).toEqual([]);

        session.viewHistory(session.getHistoryLength());
        expect(session.getSnapshot().pieces).toEqual(
          piecesFromRulesPosition(positions[3]),
        );
        expect(
          session.getBoardTelemetry().players.player1.capturedPieces,
        ).toEqual([
          { color: "black", role: "queen" },
          { color: "black", role: "rook" },
        ]);
        expect(state.interaction.viewOnly).toBe(false);
        expect(session.submitMove("h16", "i16")).toBe(true);
        expect(sent).toEqual([
          { kind: "move", orig: "h16", dest: "i16", seq: 4 },
        ]);
        handleServerMessage(
          { type: "move_applied", payload: moves[3] },
          handlers,
        );
        expect(session.getHistoryIndex()).toBe(4);
        expect(session.getSnapshot().pieces).toEqual(
          piecesFromRulesPosition(positions[4]),
        );
        expect(info.seq).toBe(4);

        session.viewHistory(1);
        session.applyServerMoves(moves, moves[3].position, { fen: before.fen });
        expect(session.getHistoryIndex()).toBe(4);
        expect(session.getHistoryLength()).toBe(4);
        expect(session.canViewHistory(0)).toBe(true);
        expect(
          session.getBoardTelemetry().players.player1.capturedPieces,
        ).toHaveLength(2);
        expect(execute).not.toHaveBeenCalled();

        session.setOnlineSeat("observer");
        session.viewHistory(0);
        session.viewHistory(4);
        expect(state.interaction.viewOnly).toBe(true);
        expect(session.submitAction({ orig: "i16", dest: "h16" })).toBe(false);
      } finally {
        dispose();
      }
    });
  } finally {
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
  }
});
