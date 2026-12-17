import { createRoot } from "solid-js";
import { createStore } from "solid-js/store";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { defaults } from "../state/state.ts";
import type { AuthoritativePosition, RoomMove } from "../online/protocol.ts";
import { clockTextForPlayer } from "./boardTelemetry.ts";
import { createOnlineGameSession } from "./createOnlineGameSession.ts";
import { serverFixtures } from "./serverFixtures.testData.ts";

vi.mock("solid-js", () => vi.importActual("solid-js/dist/solid.js"));
vi.mock("solid-js/store", () =>
  vi.importActual("solid-js/store/dist/store.js"),
);

const disposers: (() => void)[] = [];
beforeEach(() =>
  vi.useFakeTimers({
    toFake: ["Date", "performance", "setTimeout", "clearTimeout"],
  }),
);
afterEach(() => {
  disposers.splice(0).forEach((dispose) => dispose());
  vi.useRealTimers();
});

function harness(position = serverFixtures[0].before) {
  return createRoot((dispose) => {
    disposers.push(dispose);
    const [state, setState] = createStore(defaults(new Map()));
    const send = vi.fn();
    const sendGameCommand = vi.fn();
    const refresh = vi.fn();
    const session = createOnlineGameSession(state, setState, {
      onLocalMove: send,
      onGameCommand: sendGameCommand,
      onRefresh: refresh,
    });
    session.applyServerMoves([], position, position);
    session.setOnlineSeat("player1");
    session.setConnected(true);
    return { session, state, send, sendGameCommand, refresh };
  });
}

test("turn clocks use server elapsed time despite browser clock skew and changes", () => {
  vi.setSystemTime(new Date("2026-01-01T11:00:00Z"));
  const fixture = serverFixtures[0];
  const initial = {
    ...fixture.before,
    turnElapsedMs: 300_000,
  };
  const { session } = harness(initial);
  const clock = (side: "player1" | "player2") =>
    clockTextForPlayer(session.getBoardTelemetry(), side, performance.now());
  expect(clock("player1")).toBe("5:00");

  const move = {
    ...fixture.move,
    position: {
      ...fixture.move.position,
      turnElapsedMs: 0,
    },
  };
  expect(session.applyServerMove(move)).toBe(true);
  expect(clock("player1")).toBe("0:00");
  expect(clock("player2")).toBe("0:00");

  vi.setSystemTime(new Date("2026-01-01T13:00:00Z"));
  vi.advanceTimersByTime(60_000);
  expect(clock("player2")).toBe("1:00");
  session.setConnected(false);
  const refreshed = { ...move.position, turnElapsedMs: 65_000 };
  expect(session.applyServerMoves([move], refreshed, initial)).toBe(true);
  expect(clock("player2")).toBe("1:05");
  expect(
    clockTextForPlayer(
      harness(refreshed).session.getBoardTelemetry(),
      "player2",
      performance.now(),
    ),
  ).toBe("1:05");

  session.resetOnline();
  expect(clock("player1")).toBe("—");
});

test("same-position game updates preserve history and completion locks the board", () => {
  const fixture = serverFixtures[0];
  const { session, state } = harness({
    ...fixture.before,
    game: { version: 0 },
  });
  session.applyServerMove({
    ...fixture.move,
    position: { ...fixture.move.position, game: { version: 1 } },
  });
  session.viewHistory(0);
  expect(session.lifecycle?.canSubmit()).toBe(false);
  expect(
    session.lifecycle?.apply({
      seq: 1,
      game: {
        version: 2,
        result: { reason: "resignation", winner: "player2" },
      },
    }),
  ).toBe(true);
  expect(session.getHistoryIndex()).toBe(0);
  expect(session.getHistoryLength()).toBe(1);
  expect(session.getHistoryTurns()).toHaveLength(1);
  expect(session.lifecycle?.apply({ seq: 1, game: { version: 1 } })).toBe(
    false,
  );
  expect(
    session.applyServerMoves([], {
      ...fixture.move.position,
      game: { version: 1 },
    }),
  ).toBe(false);
  session.viewHistory(1);
  session.setOnlineSeat("player2");
  expect(state.interaction.viewOnly).toBe(true);
  expect(session.lifecycle?.submit("resign")).toBe(false);
});

test("game commands share pending and reconnect protection with moves", () => {
  const position = { ...serverFixtures[0].before, game: { version: 4 } };
  const { session, refresh, sendGameCommand } = harness(position);
  const lifecycle = session.lifecycle!;
  expect(lifecycle.submit("offer_draw")).toBe(true);
  expect(sendGameCommand).toHaveBeenCalledWith({
    kind: "offer_draw",
    version: 5,
  });
  expect(session.submitMove("e2", "e4")).toBe(false);
  session.applyServerMoves([], position, position);
  expect(lifecycle.pending()).toBe(true);
  expect(lifecycle.reject(4)).toBe(false);
  vi.advanceTimersByTime(8000);
  expect(refresh).toHaveBeenCalledOnce();
  expect(lifecycle.canSubmit()).toBe(false);
  session.applyServerMoves(
    [],
    { ...position, game: { version: 5, drawOffer: "player1" } },
    position,
  );
  expect(lifecycle.pending()).toBe(false);
  expect(lifecycle.state()?.drawOffer).toBe("player1");
});

const piecesOf = (position: AuthoritativePosition) =>
  new Map(Object.entries(position.pieces));

for (const fixture of serverFixtures) {
  test(`${fixture.name}: server options and pending preview work without TS rules`, () => {
    const { session, state, send } = harness(fixture.before);
    expect(session.submitAction(fixture.move)).toBe(true);
    expect(session.getSnapshot().pending).toBe(true);
    expect(session.getSnapshot().pieces).toEqual(
      piecesOf(fixture.move.position),
    );
    // Presentation never commits confirmed pieces, turn, history or telemetry.
    expect(state.position.pieces).toEqual(piecesOf(fixture.before));
    expect(session.getBoardTelemetry().turn).toBe("player1");
    expect(session.getHistoryLength()).toBe(0);
    expect(session.submitAction(fixture.move)).toBe(false);
    expect(send).toHaveBeenCalledTimes(1);
    expect(session.applyServerMove(fixture.move)).toBe(true);
    expect(session.getSnapshot().pending).toBe(false);
    expect(session.getSnapshot().pieces).toEqual(
      piecesOf(fixture.move.position),
    );
    expect(state.position.pieces).toEqual(piecesOf(fixture.move.position));
    expect(session.getHistoryTurns()[0].first?.san).toBe(fixture.move.notation);
    expect(session.getBoardTelemetry().players).toMatchObject({
      player1: {
        label: "You",
        currentRegime: fixture.move.position.owned.player1,
        controlledRegimes: fixture.move.position.controlled.player1,
      },
      player2: {
        label: "Player 2",
        currentRegime: fixture.move.position.owned.player2,
        controlledRegimes: fixture.move.position.controlled.player2,
      },
    });
  });
}

test("normal destinations and promotions are taken only from the snapshot", () => {
  const fixture = serverFixtures.find((f) => f.name === "king-promotion")!;
  const { session, state, send } = harness(fixture.before);
  expect(state.position.movable.dests?.get("h6")).toContain("h7");
  expect(session.submitMove("h6", "h7")).toBe(false);
  expect(session.getPendingPromotion()?.roles).toContain("king");
  expect(session.getSnapshot().pieces.has("h6")).toBe(false);
  expect(session.getSnapshot().pieces.get("h7")?.role).toBe("pawn");
  expect(state.position.pieces.has("h6")).toBe(true);
  expect(state.interaction.viewOnly).toBe(true);
  expect(session.getDefectActions()).toEqual([]);
  expect(send).not.toHaveBeenCalled();
  session.promote("pawn");
  expect(send).not.toHaveBeenCalled();
  session.promote("king");
  expect(send).toHaveBeenCalledOnce();
  expect(session.getSnapshot().pieces).toEqual(piecesOf(fixture.move.position));
});

test("special actions highlight the king's move when it changes squares", () => {
  const expected = {
    "controlled-rook-castle": ["i1", "j1"],
    "compound-defection": ["e5", "e6"],
    defection: undefined,
  } as const;

  for (const [name, keys] of Object.entries(expected)) {
    const { before, move } = serverFixtures.find((f) => f.name === name)!;
    const { session } = harness(before);
    expect(session.applyServerMoves([move], move.position, before)).toBe(true);
    expect(session.getSnapshot().lastMoveKeys).toEqual(keys);
  }
});

test("click/drop submission holds at destination; matching rejection restores the confirmed board", () => {
  const fixture = serverFixtures[0];
  const { session, state } = harness();
  expect(session.submitMove("e2", "e4")).toBe(true);
  expect(session.getSnapshot().pieces.has("e2")).toBe(false);
  expect(state.position.pieces.has("e2")).toBe(true);
  expect(session.rejectPending(2)).toBe(false);
  expect(session.getSnapshot().pending).toBe(true);
  expect(session.rejectPending(1)).toBe(true);
  expect(session.getSnapshot().pieces).toEqual(piecesOf(fixture.before));
  expect(state.interaction.viewOnly).toBe(false);
  expect(session.submitMove("e2", "e4")).toBe(true);
});

test("observers, wrong-turn players, disconnected and terminal positions cannot submit", () => {
  const { session, state } = harness();
  for (const seat of ["observer", "player2"] as const) {
    session.setOnlineSeat(seat);
    expect(session.submitMove("e2", "e4")).toBe(false);
    expect(state.position.movable.dests?.size).toBe(0);
    expect(session.getCastleActions()).toEqual([]);
  }
  session.setOnlineSeat("player1");
  session.setConnected(false);
  expect(session.submitMove("e2", "e4")).toBe(false);
  session.setConnected(true); // Opening a socket alone cannot resynchronize.
  expect(session.submitMove("e2", "e4")).toBe(false);
  session.applyServerMoves([], {
    ...serverFixtures[0].before,
    status: "checkmate",
  });
  expect(session.submitMove("e2", "e4")).toBe(false);
});

test("disconnect clears pending; reconnect refreshes before allowing submissions", () => {
  const { session } = harness();
  session.submitMove("e2", "e4");
  session.setConnected(false);
  expect(session.getSnapshot().pending).toBe(false);
  session.setConnected(true);
  expect(session.submitMove("e2", "e4")).toBe(false);
  session.applyServerMoves(
    [],
    serverFixtures[0].before,
    serverFixtures[0].before,
  );
  expect(session.submitMove("e2", "e4")).toBe(true);
});

test("timeout requests a fresh snapshot, blocks submissions and does not claim rejection", () => {
  const { session, refresh } = harness();
  session.submitMove("e2", "e4");
  vi.advanceTimersByTime(8000);
  expect(refresh).toHaveBeenCalledOnce();
  expect(session.getSnapshot().pending).toBe(false);
  expect(session.submitMove("e2", "e4")).toBe(false);
  const move = serverFixtures[0].move;
  session.applyServerMoves([move], move.position, serverFixtures[0].before);
  expect(session.getRevision()).toBe(1);
  expect(session.getSnapshot().pieces).toEqual(piecesOf(move.position));
});

test("stale/duplicate updates cannot regress revision, clear pending or append history", () => {
  const { session, refresh } = harness();
  const fixture = serverFixtures[0];
  session.submitMove("e2", "e4");
  session.applyServerMoves([], fixture.before, fixture.before);
  expect(session.getSnapshot().pending).toBe(true);
  session.applyServerMove(fixture.move);
  expect(session.applyServerMove(fixture.move)).toBe(false);
  expect(session.applyServerMoves([], fixture.before)).toBe(false);
  expect(session.getRevision()).toBe(1);
  expect(session.getHistoryTurns()).toHaveLength(1);
  expect(refresh).not.toHaveBeenCalled();
});

test("a revision gap refreshes instead of executing or committing an out-of-order move", () => {
  const { session, refresh } = harness();
  const move = serverFixtures[0].move;
  expect(
    session.applyServerMove({
      ...move,
      seq: 3,
      position: { ...move.position, revision: 3 },
    }),
  ).toBe(false);
  expect(refresh).toHaveBeenCalledOnce();
  expect(session.getRevision()).toBe(0);
  expect(session.submitMove("e2", "e4")).toBe(false);
});

test.each(["live update", "room snapshot"])(
  "a new move returns history to the live position via %s",
  (delivery) => {
    const fixture = serverFixtures[0];
    const { session } = harness();
    session.applyServerMove(fixture.move);
    session.viewHistory(0);
    expect(session.getSnapshot().pieces).toEqual(piecesOf(fixture.before));
    expect(session.submitMove("e2", "e4")).toBe(false);
    const reply = {
      seq: 2,
      seat: "player2",
      orig: "e15",
      dest: "e13",
      notation: "reply",
      position: { ...fixture.move.position, revision: 2, turn: "player1" },
    } satisfies RoomMove;
    if (delivery === "live update") {
      expect(session.applyServerMove(reply)).toBe(true);
    } else {
      session.setConnected(false);
      expect(
        session.applyServerMoves(
          [fixture.move, reply],
          reply.position,
          fixture.before,
        ),
      ).toBe(true);
      session.setConnected(true);
    }
    expect(session.getHistoryIndex()).toBe(2);
    expect(session.getHistoryLength()).toBe(2);
    expect(session.getSnapshot().pieces).toEqual(piecesOf(reply.position));
    expect(session.getState().interaction.viewOnly).toBe(false);
  },
);

test("reconnecting without a new move preserves the history cursor", () => {
  const fixture = serverFixtures[0];
  const { session } = harness();
  session.applyServerMove(fixture.move);
  session.viewHistory(0);
  session.setConnected(false);
  session.applyServerMoves(
    [fixture.move],
    fixture.move.position,
    fixture.before,
  );
  session.setConnected(true);
  expect(session.getHistoryIndex()).toBe(0);
  expect(session.getSnapshot().pieces).toEqual(piecesOf(fixture.before));
});

test("old rendering-only snapshots fail closed; room switching resets revisions", () => {
  const { session } = harness();
  session.applyServerMove(serverFixtures[0].move);
  expect(session.applyServerMoves([], { fen: "old-server" })).toBe(false);
  expect(session.getState().interaction.viewOnly).toBe(true);
  session.resetOnline();
  expect(session.getRevision()).toBe(-1);
  session.applyServerMoves([], serverFixtures[0].before);
  session.setOnlineSeat("player1");
  session.setConnected(true);
  expect(session.submitMove("e2", "e4")).toBe(true);
});

test("send failure cannot leave a pending preview or enabled input", () => {
  const { session, send } = harness();
  send.mockImplementation(() => {
    throw new Error("closed socket");
  });
  expect(session.submitMove("e2", "e4")).toBe(false);
  expect(session.getSnapshot().pending).toBe(false);
  expect(session.getState().interaction.viewOnly).toBe(true);
});
