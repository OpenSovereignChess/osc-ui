import { batch, createSignal, onCleanup } from "solid-js";
import { createStore } from "solid-js/store";
import { trackGameStarted } from "../../app/analytics.ts";
import type { BoardCaptures } from "../session/boardTelemetry.ts";
import { createOnlineGameSession } from "../session/createOnlineGameSession.ts";
import type { SessionAction } from "../session/types.ts";
import { defaults } from "../state/state.ts";
import {
  requestComputer,
  type ComputerRequest,
  type ComputerSnapshot,
} from "./api.ts";
import {
  saveKey,
  validSave,
  validSnapshot,
  type ComputerMove,
  type ComputerSave,
} from "./save.ts";

export function createComputerSession(request = requestComputer) {
  const [state, setState] = createStore(defaults());
  const [snapshot, setSnapshot] = createSignal<ComputerSnapshot>();
  const [operation, setOperation] =
    createSignal<ComputerRequest["operation"]>();
  const [error, setError] = createSignal<string>();
  const [failed, setFailed] = createSignal<ComputerRequest>();
  const [storageWarning, setStorageWarning] = createSignal(false);
  let moves: ComputerMove[] = [];
  let active: AbortController | undefined;
  let lastStored: string | null = null;
  onCleanup(() => active?.abort());

  const board = createOnlineGameSession(state, setState, {
    onLocalMove: play,
    previewPendingMove: false,
    playerLabels: { player2: "Computer" },
  });
  const position = () => snapshot()?.position;
  const result = () => position()?.game?.result;

  function replaceGame(
    next?: ComputerSnapshot,
    history: ComputerMove[] = [],
    captures?: BoardCaptures,
  ) {
    batch(() => {
      moves = history;
      board.resetOnline();
      if (next) {
        board.setOnlineSeat("player1");
        board.setConnected(true);
        board.applyServerMoves(
          moves,
          next.position,
          next.position.revision === 0 ? next.position : undefined,
          captures,
        );
      }
      setSnapshot(next);
      setError(undefined);
      setFailed(undefined);
    });
  }

  function save(next: ComputerSnapshot) {
    const { player1, player2 } = board.getBoardTelemetry().players;
    const captures =
      player1.capturedPieces && player2.capturedPieces
        ? { player1: player1.capturedPieces, player2: player2.capturedPieces }
        : undefined;
    const saved: ComputerSave = { version: 1, snapshot: next, moves, captures };
    try {
      const serialized = JSON.stringify(saved);
      window.sessionStorage.setItem(saveKey, serialized);
      lastStored = serialized;
      setStorageWarning(false);
    } catch {
      setStorageWarning(true);
    }
  }

  function resume() {
    let stored: string | null;
    try {
      stored = window.sessionStorage.getItem(saveKey);
    } catch {
      setStorageWarning(true);
      if (!snapshot()) newGame();
      else if (!failed()) replyIfNeeded();
      return;
    }
    // An unchanged save also leaves any unsaved in-memory progress intact.
    if (stored === lastStored && snapshot()) {
      if (!failed()) replyIfNeeded();
      return;
    }
    lastStored = stored;
    if (stored === null) {
      replaceGame();
      newGame();
      return;
    }
    try {
      const saved: unknown = JSON.parse(stored);
      if (!validSave(saved)) throw new Error("Invalid save");
      replaceGame(saved.snapshot, saved.moves, saved.captures);
      setStorageWarning(false);
    } catch {
      replaceGame();
      setError("This computer game could not be restored. Start a new game.");
      return;
    }
    replyIfNeeded();
  }

  function cancelRequest() {
    active?.abort();
    active = undefined;
    batch(() => {
      if (operation() === "start") board.setInteractionEnabled(true);
      board.rejectPending();
      setOperation(undefined);
    });
  }

  function mount() {
    const onPageShow = (event: PageTransitionEvent) => {
      if (event.persisted) resume();
    };
    // A document in the back-forward cache remains mounted. Abort before it
    // can resume a stale request and overwrite the save from another visit.
    window.addEventListener("pagehide", cancelRequest);
    window.addEventListener("pageshow", onPageShow);
    onCleanup(() => {
      window.removeEventListener("pagehide", cancelRequest);
      window.removeEventListener("pageshow", onPageShow);
    });
    resume();
  }

  function newGame() {
    batch(() => {
      cancelRequest();
      void run({ operation: "start" });
    });
  }

  function play(action: SessionAction) {
    const current = snapshot();
    if (!current || active || action.seq === undefined) return false;
    void run({
      operation: "human",
      state: current.state,
      action: { ...action, seq: action.seq },
    });
    return true;
  }

  function replyIfNeeded() {
    const current = snapshot();
    if (current?.position.turn === "player2" && !result()) {
      void run({ operation: "computer", state: current.state });
    }
  }

  async function run(body: ComputerRequest) {
    if (active) return;
    const controller = new AbortController();
    active = controller;
    batch(() => {
      if (body.operation === "start") board.setInteractionEnabled(false);
      setOperation(body.operation);
      setError(undefined);
      setFailed(undefined);
    });
    let accepted = false;
    try {
      const next = await request(body, controller.signal);
      if (controller.signal.aborted) return;
      const revision = body.operation === "start" ? 0 : moves.length + 1;
      if (!validSnapshot(next, revision)) {
        throw new Error(
          "The server returned an unexpected position. Try again.",
        );
      }
      if (body.operation === "start") {
        replaceGame(next);
        trackGameStarted("computer");
      } else {
        const move = {
          ...next.position.lastAction!,
          notation: next.position.notation!,
        };
        if (!board.applyServerMove({ ...move, position: next.position })) {
          throw new Error("Could not update the board. Try again.");
        }
        moves.push(move);
        setSnapshot(next);
      }
      save(next);
      accepted = true;
    } catch (error) {
      if (!controller.signal.aborted) {
        if (body.operation === "human") board.rejectPending(body.action.seq);
        setError(
          error instanceof Error
            ? error.message
            : "Computer play could not continue.",
        );
        setFailed(body);
      }
    } finally {
      if (active === controller) {
        active = undefined;
        batch(() => {
          if (body.operation === "start") board.setInteractionEnabled(true);
          setOperation(undefined);
        });
      }
    }
    if (accepted) replyIfNeeded();
  }

  function retry() {
    const body = failed();
    if (!body) return;
    if (body.operation === "human") {
      board.viewHistory(board.getHistoryLength());
      board.submitAction(body.action);
    } else {
      void run(body);
    }
  }

  return {
    board,
    position,
    result,
    operation,
    error,
    failed,
    storageWarning,
    mount,
    newGame,
    retry,
    continueGame: replyIfNeeded,
  };
}
