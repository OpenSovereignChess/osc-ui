import { expect, test } from "vitest";
import {
  handleServerMessage,
  isBoardVisible,
  isCreateDisabled,
  isInvitationVisible,
  isJoinDisabled,
  statusLabel,
  statusSummary,
  type RoomInfo,
} from "./PlayMain.tsx";
import type { RoomMove, Seat } from "../online/protocol.ts";

function harness() {
  let info: RoomInfo = {
    code: "",
    seq: 0,
    turn: "player1",
    players: 0,
  };
  let error: string | undefined;
  let seat: Seat | undefined;
  const applied: RoomMove[] = [];
  const replayed: RoomMove[][] = [];

  return {
    get applied() {
      return applied;
    },
    get error() {
      return error;
    },
    get info() {
      return info;
    },
    get replayed() {
      return replayed;
    },
    get seat() {
      return seat;
    },
    handlers: {
      applyMove: (move: RoomMove) => {
        applied.push(move);
        return true;
      },
      applyMoves: (moves: readonly RoomMove[]) => {
        replayed.push([...moves]);
      },
      setError: (message: string | undefined) => {
        error = message;
        return message;
      },
      setInfo: (next: RoomInfo | ((current: RoomInfo) => RoomInfo)) => {
        info = typeof next === "function" ? next(info) : next;
        return info;
      },
      setSeat: (next: Seat) => {
        seat = next;
      },
    },
  };
}

test("room_state sets seat, room info, and replays server moves", () => {
  const h = harness();
  const move: RoomMove = { seq: 1, seat: "player1", orig: "a2", dest: "a3" };

  handleServerMessage(
    {
      type: "room_state",
      payload: {
        roomCode: "ABCD1234",
        you: { id: "c1", seat: "player2" },
        players: [
          { id: "c0", seat: "player1" },
          { id: "c1", seat: "player2" },
        ],
        turn: "player2",
        seq: 1,
        moves: [move],
      },
    },
    h.handlers,
  );

  expect(h.seat).toBe("player2");
  expect(h.info).toEqual({
    code: "ABCD1234",
    role: "player2",
    seq: 1,
    turn: "player2",
    players: 2,
  });
  expect(h.replayed).toEqual([[move]]);
});

test("room_state tolerates a null move list", () => {
  const h = harness();

  handleServerMessage(
    {
      type: "room_state",
      payload: {
        roomCode: "ABCD1234",
        you: { id: "c1", seat: "player2" },
        players: [
          { id: "c0", seat: "player1" },
          { id: "c1", seat: "player2" },
        ],
        turn: "player1",
        seq: 0,
        moves: null,
      },
    },
    h.handlers,
  );

  expect(h.seat).toBe("player2");
  expect(h.replayed).toEqual([[]]);
});

test("converted legacy games retain their player seat and supplied history", () => {
  const h = harness();
  const move: RoomMove = {
    seq: 1,
    seat: "player1",
    orig: "e2",
    dest: "e4",
    notation: "e4",
    position: { fen: "converted-live" },
  };
  handleServerMessage(
    {
      type: "room_state",
      payload: {
        roomCode: "LEGACY",
        you: { id: "c1", seat: "player1" },
        players: [{ id: "c1", seat: "player1" }],
        turn: "player2",
        seq: 1,
        moves: [move],
        position: move.position,
        initialPosition: { fen: "initial" },
      },
    },
    h.handlers,
  );
  expect(h.error).toBeUndefined();
  expect(h.seat).toBe("player1");
  expect(h.replayed).toEqual([[move]]);
  expect(h.info.role).toBe("player1");
});

test("unavailable history reports a notice without making the live game read-only", () => {
  const h = harness();
  const state = {
    roomCode: "RULES",
    you: { id: "one", seat: "player1" as const },
    players: [{ id: "one", seat: "player1" as const }],
    seq: 1,
    turn: "player2" as const,
    moves: [],
    position: { fen: "live" },
    historyUnavailableReason:
      "History navigation is unavailable for this game.",
  };
  handleServerMessage({ type: "room_state", payload: state }, h.handlers);
  expect(h.seat).toBe("player1");
  expect(h.info.seq).toBe(1);
  expect(h.error).toBe(state.historyUnavailableReason);
  handleServerMessage(
    {
      type: "room_state",
      payload: { ...state, historyUnavailableReason: undefined },
    },
    h.handlers,
  );
  expect(h.error).toBeUndefined();
});

test("move_applied updates sequence and next turn", () => {
  const h = harness();

  handleServerMessage(
    {
      type: "move_applied",
      payload: { seq: 1, seat: "player1", orig: "a2", dest: "a3" },
    },
    h.handlers,
  );

  expect(h.applied).toEqual([
    { seq: 1, seat: "player1", orig: "a2", dest: "a3" },
  ]);
  expect(h.info.seq).toBe(1);
  expect(h.info.turn).toBe("player2");
});

test("move_rejected exposes server reason", () => {
  const h = harness();

  handleServerMessage(
    {
      type: "move_rejected",
      payload: { seq: 2, reason: "wrong turn" },
    },
    h.handlers,
  );

  expect(h.error).toBe("Move rejected: wrong turn");
});

test("stale messages and rejected application cannot regress room metadata", () => {
  const h = harness();
  const handlers = { ...h.handlers, getRevision: () => 4 };
  handleServerMessage(
    {
      type: "move_applied",
      payload: { seq: 3, seat: "player1", orig: "e2", dest: "e4" },
    },
    handlers,
  );
  handleServerMessage(
    {
      type: "room_state",
      payload: {
        roomCode: "OLD",
        seq: 2,
        turn: "player1",
        you: { id: "one", seat: "observer" },
        players: [],
        moves: [],
      },
    },
    handlers,
  );
  expect(h.applied).toEqual([]);
  expect(h.replayed).toEqual([]);
  expect(h.info.seq).toBe(0);
  handleServerMessage(
    {
      type: "move_applied",
      payload: { seq: 6, seat: "player1", orig: "e2", dest: "e4" },
    },
    {
      ...handlers,
      applyMove: () => false,
    },
  );
  expect(h.info.seq).toBe(0);
});

test("unrelated late rejections do not display errors for another pending action", () => {
  const h = harness();
  handleServerMessage(
    { type: "move_rejected", payload: { seq: 1, reason: "late rejection" } },
    {
      ...h.handlers,
      rejectMove: () => false,
    },
  );
  expect(h.error).toBeUndefined();
});

test("connected room copy makes the created player1 seat obvious", () => {
  const info: RoomInfo = {
    code: "ABCD1234",
    role: "player1",
    seq: 0,
    turn: "player1",
    players: 1,
  };

  expect(statusLabel("connected", info)).toBe("Joined as Player 1");
  expect(statusSummary("connected", info)).toBe(
    "Room ABCD1234 is ready. Share the invite link with player 2.",
  );
});

test("connecting room copy shows optimistic player1 details immediately", () => {
  const info: RoomInfo = {
    code: "ABCD1234",
    role: "player1",
    seq: 0,
    turn: "player1",
    players: 1,
  };

  expect(statusLabel("connecting", info)).toBe("Joining as Player 1");
  expect(statusSummary("connecting", info)).toBe(
    "Opening the live connection to room ABCD1234.",
  );
});

test("room action disabled state follows membership", () => {
  const noRoom: RoomInfo = {
    code: "",
    seq: 0,
    turn: "player1",
    players: 0,
  };
  const createdRoom: RoomInfo = {
    code: "ABCD1234",
    seq: 0,
    turn: "player1",
    players: 1,
  };
  const joinedRoom: RoomInfo = {
    ...createdRoom,
    role: "player1",
  };

  expect(isCreateDisabled("idle", noRoom)).toBe(false);
  expect(isCreateDisabled("creating", noRoom)).toBe(true);
  expect(isCreateDisabled("connected", createdRoom)).toBe(true);
  expect(isJoinDisabled(createdRoom)).toBe(false);
  expect(isJoinDisabled(joinedRoom)).toBe(true);
});

test("room links show an invitation until the user joins", () => {
  const invitation: RoomInfo = {
    code: "ABCD1234",
    seq: 0,
    turn: "player1",
    players: 0,
  };
  const joined: RoomInfo = {
    ...invitation,
    role: "player2",
    players: 2,
  };

  expect(isInvitationVisible(invitation)).toBe(true);
  expect(isBoardVisible(invitation)).toBe(false);
  expect(statusLabel("idle", invitation)).toBe("Game invitation");
  expect(statusSummary("idle", invitation)).toBe(
    "Join to enter the game. If both player seats are taken, you will watch as an observer.",
  );
  expect(isInvitationVisible(invitation, "not-found")).toBe(false);
  expect(isInvitationVisible(invitation, "checking")).toBe(false);
  expect(isInvitationVisible(invitation, "connecting")).toBe(false);
  expect(isInvitationVisible(invitation, "connected")).toBe(false);
  expect(isInvitationVisible(invitation, "error")).toBe(true);
  expect(statusLabel("checking", invitation)).toBe("Checking room");
  expect(statusSummary("checking", invitation)).toBe(
    "Checking your seat and whether the game is full.",
  );
  expect(statusSummary("connecting", invitation)).toBe(
    "Opening the live connection to room ABCD1234.",
  );
  expect(isInvitationVisible(joined)).toBe(false);
  expect(isBoardVisible(joined)).toBe(true);
});
