import { createRoot } from "solid-js";
import { afterEach, expect, test, vi } from "vitest";
import type { AuthoritativePosition } from "../online/protocol.ts";
import { serverFixtures } from "../session/serverFixtures.testData.ts";
import type { ComputerSnapshot, requestComputer } from "./api.ts";
import { createComputerSession } from "./createComputerSession.ts";
import { saveKey } from "./save.ts";

vi.mock("solid-js", () => vi.importActual("solid-js/dist/solid.js"));
vi.mock("solid-js/store", () =>
  vi.importActual("solid-js/store/dist/store.js"),
);

afterEach(() => vi.unstubAllGlobals());

const { before, move } = serverFixtures[0];
const humanOption = before.legalActions!.find(
  ({ action }) =>
    "orig" in action && action.orig === "e2" && action.dest === "e4",
)!;

function snapshot(position: AuthoritativePosition): ComputerSnapshot {
  return {
    position: {
      ...position,
      game: { version: position.revision, result: position.game?.result },
    },
    state: { position: { ply: position.revision }, draws: {} },
  };
}

const initial = snapshot(before);
const human = snapshot({
  ...move.position,
  legalActions: undefined,
  lastAction: humanOption.action,
  notation: move.notation,
});
const reply = snapshot({
  ...before,
  revision: 2,
  lastAction: { seq: 2, kind: "move", orig: "e15", dest: "e13" },
  notation: "bPe15-e13",
  legalActions: before.legalActions!.map((option) => ({
    ...option,
    action: { ...option.action, seq: 3 },
  })),
});

function browser() {
  const entries = new Map<string, string>();
  const page = Object.assign(new EventTarget(), {
    sessionStorage: {
      getItem: (key: string) => entries.get(key) ?? null,
      setItem: (key: string, value: string) => entries.set(key, value),
    },
  });
  vi.stubGlobal("window", page);
  return entries;
}

function open(request: typeof requestComputer) {
  return createRoot((dispose) => {
    const session = createComputerSession(request);
    session.mount();
    return { session, dispose };
  });
}

test("saves the human move before requesting the reply and resumes it exactly once on refresh", async () => {
  const storage = browser();
  let staleReply!: (snapshot: ComputerSnapshot) => void;
  const request = vi
    .fn<typeof requestComputer>()
    .mockResolvedValueOnce(initial)
    .mockResolvedValueOnce(human)
    .mockImplementationOnce(
      () =>
        new Promise((resolve) => {
          staleReply = resolve;
        }),
    )
    .mockResolvedValueOnce(reply);
  const first = open(request);
  try {
    await vi.waitFor(() => expect(first.session.position()?.revision).toBe(0));
    expect(first.session.board.submitMove("e2", "e4")).toBe(true);
    expect(first.session.board.getSnapshot().pieces.get("e2")).toBeDefined();
    await vi.waitFor(() => expect(first.session.operation()).toBe("computer"));
    expect(JSON.parse(storage.get(saveKey)!).snapshot.position.revision).toBe(
      1,
    );
    expect(first.session.board.submitMove("e2", "e4")).toBe(false);
  } finally {
    first.dispose();
  }
  expect(request.mock.calls[2][1].aborted).toBe(true);
  const restored = open(request);
  try {
    expect(restored.session.position()?.revision).toBe(1);
    expect(request.mock.calls[3][0]).toEqual({
      operation: "computer",
      state: human.state,
    });
    staleReply(reply);
    await vi.waitFor(() =>
      expect(restored.session.position()?.revision).toBe(2),
    );
    expect(JSON.parse(storage.get(saveKey)!).moves).toHaveLength(2);
  } finally {
    restored.dispose();
  }
  const humanTurn = open(request);
  try {
    expect(humanTurn.session.position()?.revision).toBe(2);
    expect(humanTurn.session.board.getHistoryTurns()[0].second?.san).toBe(
      reply.position.notation,
    );
    expect(request).toHaveBeenCalledTimes(4);
  } finally {
    humanTurn.dispose();
  }
});

test("restores the latest tab save when returning via the back-forward cache", async () => {
  const storage = browser();
  let staleReply!: (value: ComputerSnapshot) => void;
  const request = vi
    .fn<typeof requestComputer>()
    .mockResolvedValueOnce(initial)
    .mockResolvedValueOnce(human)
    .mockImplementationOnce(
      () => new Promise((resolve) => (staleReply = resolve)),
    );
  const first = open(request);
  try {
    await vi.waitFor(() => expect(first.session.position()?.revision).toBe(0));
    first.session.board.submitMove("e2", "e4");
    await vi.waitFor(() => expect(first.session.operation()).toBe("computer"));
    window.dispatchEvent(
      Object.assign(new Event("pagehide"), { persisted: true }),
    );
    expect(request.mock.calls[2][1].aborted).toBe(true);

    const later = open(
      vi
        .fn<typeof requestComputer>()
        .mockImplementationOnce(() => new Promise(() => {}))
        .mockResolvedValueOnce(initial),
    );
    try {
      expect(later.session.position()?.revision).toBe(1);
      later.session.newGame();
      await vi.waitFor(() =>
        expect(later.session.position()?.revision).toBe(0),
      );
    } finally {
      later.dispose();
    }

    window.dispatchEvent(
      Object.assign(new Event("pageshow"), { persisted: true }),
    );
    staleReply(reply);
    await Promise.resolve();
    expect(first.session.position()?.revision).toBe(0);
    expect(first.session.board.getHistoryLength()).toBe(0);
    expect(first.session.board.getInteraction().viewOnly).toBe(false);
    expect(JSON.parse(storage.get(saveKey)!).moves).toHaveLength(0);
    expect(request).toHaveBeenCalledTimes(3);
  } finally {
    first.dispose();
  }
});

test("tracks a successful computer game start once, even after retry and reload", async () => {
  browser();
  const gtag = vi.fn();
  Object.assign(window, {
    gtag,
    location: new URL("https://playsovereignchess.com/play/computer#private"),
  });
  vi.stubGlobal("document", {
    referrer: "https://playsovereignchess.com/play?room=INVITE",
  });
  const request = vi
    .fn<typeof requestComputer>()
    .mockRejectedValueOnce(new Error("Try again."))
    .mockResolvedValueOnce(initial);
  const first = open(request);
  try {
    await vi.waitFor(() =>
      expect(first.session.failed()?.operation).toBe("start"),
    );
    expect(gtag).not.toHaveBeenCalled();
    first.session.retry();
    await vi.waitFor(() => expect(first.session.position()?.revision).toBe(0));
    expect(gtag).toHaveBeenCalledExactlyOnceWith("event", "game_started", {
      game_mode: "computer",
      page_location: "https://playsovereignchess.com/play/computer",
      page_referrer: "https://playsovereignchess.com/play",
    });
  } finally {
    first.dispose();
  }

  const restored = open(request);
  try {
    expect(restored.session.position()?.revision).toBe(0);
    expect(gtag).toHaveBeenCalledTimes(1);
    expect(request).toHaveBeenCalledTimes(2);
  } finally {
    restored.dispose();
  }
});

test("retries from the last accepted position and keeps a terminal human move on reload", async () => {
  browser();
  const terminal = snapshot({
    ...human.position,
    game: { version: 1, result: { reason: "repetition" } },
  });
  const request = vi
    .fn<typeof requestComputer>()
    .mockResolvedValueOnce(initial)
    .mockRejectedValueOnce(new Error("Try again."))
    .mockResolvedValueOnce(terminal);
  const first = open(request);
  try {
    await vi.waitFor(() => expect(first.session.position()?.revision).toBe(0));
    first.session.board.submitMove("e2", "e4");
    await vi.waitFor(() => expect(first.session.error()).toBe("Try again."));
    expect(first.session.position()?.revision).toBe(0);
    expect(first.session.board.getSnapshot().pending).toBe(false);
    first.session.retry();
    await vi.waitFor(() =>
      expect(first.session.result()?.reason).toBe("repetition"),
    );
    expect(request.mock.calls[1][0]).toEqual(request.mock.calls[2][0]);
  } finally {
    first.dispose();
  }
  const restored = open(request);
  try {
    expect(restored.session.result()?.reason).toBe("repetition");
    expect(request).toHaveBeenCalledTimes(3);
  } finally {
    restored.dispose();
  }
});

test("retries a failed computer reply and discards it if the game is replaced", async () => {
  const storage = browser();
  let finishReply!: (snapshot: ComputerSnapshot) => void;
  const request = vi
    .fn<typeof requestComputer>()
    .mockResolvedValueOnce(initial)
    .mockResolvedValueOnce(human)
    .mockRejectedValueOnce(new Error("The computer is busy."))
    .mockImplementationOnce(
      () =>
        new Promise((resolve) => {
          finishReply = resolve;
        }),
    )
    .mockResolvedValueOnce(initial);
  const { session, dispose } = open(request);
  try {
    await vi.waitFor(() => expect(session.position()?.revision).toBe(0));
    session.board.submitMove("e2", "e4");
    await vi.waitFor(() =>
      expect(session.error()).toBe("The computer is busy."),
    );
    expect(session.position()?.revision).toBe(1);
    session.retry();
    expect(request.mock.calls[2][0]).toEqual(request.mock.calls[3][0]);
    session.newGame();
    expect(request.mock.calls[3][1].aborted).toBe(true);
    finishReply(reply);
    await vi.waitFor(() => expect(session.position()?.revision).toBe(0));
    expect(JSON.parse(storage.get(saveKey)!).moves).toHaveLength(0);
  } finally {
    dispose();
  }
});

test("keeps the confirmed human turn playable if starting a replacement fails", async () => {
  const storage = browser();
  let rejectStart!: (error: Error) => void;
  const request = vi
    .fn<typeof requestComputer>()
    .mockResolvedValueOnce(initial)
    .mockResolvedValueOnce(human)
    .mockResolvedValueOnce(reply)
    .mockImplementationOnce(
      () => new Promise((_resolve, reject) => (rejectStart = reject)),
    )
    .mockResolvedValueOnce(initial);
  const { session, dispose } = open(request);
  try {
    await vi.waitFor(() => expect(session.position()?.revision).toBe(0));
    session.board.submitMove("e2", "e4");
    await vi.waitFor(() => expect(session.position()?.revision).toBe(2));
    const saved = storage.get(saveKey);

    session.newGame();
    expect(session.position()?.revision).toBe(2);
    expect(session.board.submitMove("e2", "e4")).toBe(false);
    rejectStart(new Error("The computer is busy."));
    await vi.waitFor(() =>
      expect(session.error()).toBe("The computer is busy."),
    );
    expect(session.position()?.revision).toBe(2);
    expect(session.board.getHistoryLength()).toBe(2);
    expect(session.board.getInteraction().viewOnly).toBe(false);
    expect(storage.get(saveKey)).toBe(saved);

    session.retry();
    await vi.waitFor(() => expect(session.position()?.revision).toBe(0));
    expect(session.board.getHistoryLength()).toBe(0);
    expect(JSON.parse(storage.get(saveKey)!).moves).toHaveLength(0);
  } finally {
    dispose();
  }
});

test("can continue the computer turn after a failed restart", async () => {
  browser();
  const request = vi
    .fn<typeof requestComputer>()
    .mockResolvedValueOnce(initial)
    .mockResolvedValueOnce(human)
    .mockImplementationOnce(() => new Promise(() => {}))
    .mockRejectedValueOnce(new Error("The computer is busy."))
    .mockResolvedValueOnce(reply);
  const { session, dispose } = open(request);
  try {
    await vi.waitFor(() => expect(session.position()?.revision).toBe(0));
    session.board.submitMove("e2", "e4");
    await vi.waitFor(() => expect(session.operation()).toBe("computer"));
    session.newGame();
    await vi.waitFor(() => expect(session.failed()?.operation).toBe("start"));
    expect(session.position()?.revision).toBe(1);
    session.continueGame();
    expect(request.mock.calls[4][0]).toEqual(request.mock.calls[2][0]);
    await vi.waitFor(() => expect(session.position()?.revision).toBe(2));
  } finally {
    dispose();
  }
});

test("offers a new game when the tab save is incompatible", async () => {
  const storage = browser();
  storage.set(saveKey, JSON.stringify({ version: 0, snapshot: human }));
  const request = vi.fn<typeof requestComputer>().mockResolvedValue(initial);
  const { session, dispose } = open(request);
  try {
    expect(session.error()).toContain("could not be restored");
    expect(request).not.toHaveBeenCalled();
    session.newGame();
    await vi.waitFor(() => expect(session.position()?.revision).toBe(0));
  } finally {
    dispose();
  }
});

test("restores confirmed captures and controlled armies after a refresh", async () => {
  const storage = browser();
  const compound = serverFixtures.find(
    ({ name }) => name === "compound-defection",
  )!;
  const captured = { color: "black", role: "pawn" } as const;
  const start = snapshot({
    ...compound.before,
    pieces: { ...compound.before.pieces, e6: captured },
  });
  const end = snapshot({
    ...compound.move.position,
    legalActions: undefined,
    notation: compound.move.notation,
    game: { version: 1, result: { reason: "repetition" } },
  });
  const action = end.position.lastAction!;
  const request = vi
    .fn<typeof requestComputer>()
    .mockResolvedValueOnce(start)
    .mockResolvedValueOnce(end);
  const first = open(request);
  try {
    await vi.waitFor(() => expect(first.session.position()?.revision).toBe(0));
    expect(first.session.board.submitAction(action)).toBe(true);
    await vi.waitFor(() => expect(first.session.position()?.revision).toBe(1));
    expect(
      first.session.board.getBoardTelemetry().bottom.capturedPieces,
    ).toEqual([captured]);
    first.session.board.viewHistory(0);
    expect(
      first.session.board.getBoardTelemetry().bottom.capturedPieces,
    ).toEqual([]);
  } finally {
    first.dispose();
  }

  const restored = open(request);
  try {
    const { top, bottom } = restored.session.board.getBoardTelemetry();
    expect(top.label).toBe("Computer");
    expect(top.capturedPieces).toEqual([]);
    expect(bottom.currentRegime).toBe("navy");
    expect(bottom.controlledRegimes).toEqual(end.position.controlled.player1);
    expect(bottom.capturedPieces).toEqual([captured]);
  } finally {
    restored.dispose();
  }

  const oldSave = JSON.parse(storage.get(saveKey)!);
  delete oldSave.captures;
  storage.set(saveKey, JSON.stringify(oldSave));
  const legacy = open(request);
  try {
    expect(legacy.session.position()?.revision).toBe(1);
    expect(
      legacy.session.board.getBoardTelemetry().bottom.capturedPieces,
    ).toBeUndefined();
    expect(request).toHaveBeenCalledTimes(2);
  } finally {
    legacy.dispose();
  }
});
