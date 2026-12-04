import { createRoot } from "solid-js";
import { createStore } from "solid-js/store";
import { expect, test, vi } from "vitest";
import { Position, Setup, SovereignChess } from "@osc/rules";
import fixtures from "../../../../server/internal/gameops/testdata/client-bridge.json";
import { defaults } from "../state/state.ts";
import { createLocalGameSession } from "./createLocalGameSession.ts";
import { applyRulesAction, piecesFromRulesPosition } from "./rulesPosition.ts";
import type { RoomMove } from "../online/protocol.ts";

vi.mock("solid-js", () =>
  vi.importActual<typeof import("solid-js")>("solid-js/dist/solid.js"),
);
vi.mock("solid-js/store", () =>
  vi.importActual<typeof import("solid-js/store")>(
    "solid-js/store/dist/store.js",
  ),
);

for (const fixture of fixtures) {
  test(`Go accepted ${fixture.name} renders incrementally and after reconnect without TS execution`, () => {
    vi.stubGlobal("window", {});
    createRoot((dispose) => {
      const [state, setState] = createStore(defaults());
      const before = SovereignChess.fromSetup(
        Setup.parseFen(fixture.before.fen),
      );
      const session = createLocalGameSession(state, setState, {
        initialRulesPosition: () => before,
      });
      const move = fixture.move as RoomMove;
      const expected = SovereignChess.fromSetup(
        Setup.parseFen(fixture.move.position.fen),
      );
      const execute = vi
        .spyOn(Position.prototype, "play")
        .mockImplementation(() => {
          throw new Error("online moves must not execute TypeScript rules");
        });
      const castle = vi
        .spyOn(Position.prototype, "playCastle")
        .mockImplementation(() => {
          throw new Error("online castles must not execute TypeScript rules");
        });
      const defect = vi
        .spyOn(Position.prototype, "defect")
        .mockImplementation(() => {
          throw new Error(
            "online defections must not execute TypeScript rules",
          );
        });
      try {
        expect(session.applyServerMove(move)).toBe(true);
        expect(session.getSnapshot().pieces).toEqual(
          piecesFromRulesPosition(expected),
        );
        expect(session.getHistoryTurns()[0]?.first?.san).toBe(
          fixture.move.notation,
        );
        expect(session.getBoardTelemetry().turn).toBe(expected.turn);
        for (const side of ["player1", "player2"] as const) {
          expect(session.getBoardTelemetry().players[side].currentRegime).toBe(
            expected.ownedColorOf(side),
          );
        }
        session.applyServerMoves([move], fixture.move.position, fixture.before);
        expect(session.getHistoryIndex()).toBe(1);
        session.viewHistory(0);
        expect(session.getSnapshot().pieces).toEqual(
          piecesFromRulesPosition(before),
        );
        expect(session.getState().interaction.viewOnly).toBe(true);
        session.viewHistory(1);
        expect(session.getSnapshot().pieces).toEqual(
          piecesFromRulesPosition(expected),
        );
        expect(session.getHistoryTurns()[0]?.first?.san).toBe(
          fixture.move.notation,
        );
        expect(execute).not.toHaveBeenCalled();
        expect(castle).not.toHaveBeenCalled();
        expect(defect).not.toHaveBeenCalled();
        // Deliberately unplayable history: reconnect only reads notation and
        // installs the current server position, never replays the whole game.
        session.applyServerMoves(
          [
            {
              ...move,
              position: undefined,
              orig: "a1",
              dest: "p16",
            } as RoomMove,
          ],
          fixture.move.position,
        );
        expect(session.getSnapshot().pieces).toEqual(
          piecesFromRulesPosition(expected),
        );
        expect(session.getHistoryTurns()[0]?.first?.san).toBe(
          fixture.move.notation,
        );
        expect(session.canViewHistory(0)).toBe(false);
        session.viewHistory(0);
        expect(session.getHistoryIndex()).toBe(1);
      } finally {
        vi.restoreAllMocks();
        vi.unstubAllGlobals();
        dispose();
      }
    });
  });
}

test("compatibility fixture includes a legal Go action rejected by the old TS engine", () => {
  const fixture = fixtures.find(
    (item) => item.name === "go-only-pin-correction",
  )!;
  const before = SovereignChess.fromSetup(Setup.parseFen(fixture.before.fen));
  expect(() => applyRulesAction(before, fixture.move as RoomMove)).toThrow();
});
