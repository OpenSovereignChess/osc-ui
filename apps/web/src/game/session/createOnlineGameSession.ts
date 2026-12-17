import { batch, createMemo, createSignal, onCleanup } from "solid-js";
import type { SetStoreFunction } from "solid-js/store";
import { createBoardActions } from "../input/board.ts";
import type { State } from "../state/state.ts";
import { lastMoveKeys } from "../rules/lastMove.ts";
import type * as types from "../rules/types.ts";
import type { PromotionRequest } from "../ui/promotion/types.ts";
import type {
  AuthoritativePosition,
  GameCommand,
  GameUpdate,
  LegalOption,
  PositionView,
} from "../online/protocol.ts";
import {
  boardTelemetryOrder,
  type BoardCaptures,
  type BoardTelemetry,
} from "./boardTelemetry.ts";
import type { GameSession, OnlineSeat, SessionAction } from "./types.ts";

function isSnapshot(value?: PositionView): value is AuthoritativePosition {
  return (
    !!value &&
    Number.isSafeInteger(value.revision) &&
    value.revision! >= 0 &&
    !!value.pieces &&
    !!value.turn &&
    !!value.owned &&
    !!value.controlled &&
    !!value.status
  );
}

function piecesOf(position?: AuthoritativePosition): types.Pieces {
  return new Map(
    Object.entries(position?.pieces ?? {}) as [types.Key, types.Piece][],
  );
}

// Compare only protocol action fields; presentation data and object key order
// must never determine action identity.
function sameAction(a: SessionAction, b: SessionAction): boolean {
  if ((a.kind ?? "move") !== (b.kind ?? "move")) return false;
  if (a.kind === "defect" && b.kind === "defect") {
    return a.color === b.color && a.kingTo === b.kingTo;
  }
  if (!("orig" in a) || !("orig" in b)) return false;
  if (a.orig !== b.orig || a.dest !== b.dest) return false;
  if (a.kind === "castle" && b.kind === "castle") return a.rook === b.rook;
  return (
    ("promotion" in a ? a.promotion : undefined) ===
    ("promotion" in b ? b.promotion : undefined)
  );
}

type Step = {
  position: AuthoritativePosition;
  captures?: BoardCaptures;
};

export interface OnlineGameSession extends GameSession {
  setConnected: (connected: boolean) => void;
  setInteractionEnabled: (enabled: boolean) => void;
  rejectPending: (seq?: number) => boolean;
  refreshOnline: () => void;
  resetOnline: () => void;
  getRevision: () => number;
}

// No rules engine, setup/FEN parsing, action replay or legality inference lives
// here. All rule-derived display data and pending patches come from the server.
export function createOnlineGameSession(
  state: State,
  setState: SetStoreFunction<State>,
  options: {
    onLocalMove?: (action: SessionAction) => boolean | void;
    onGameCommand?: (command: GameCommand) => boolean | void;
    onRefresh?: () => void;
    pendingTimeoutMs?: number;
    previewPendingMove?: boolean;
    playerLabels?: Partial<Record<types.Side, string>>;
  } = {},
): OnlineGameSession {
  const board = createBoardActions(setState);
  const [live, setLive] = createSignal<AuthoritativePosition>();
  const [steps, setSteps] = createSignal<Map<number, Step>>(new Map());
  const [moves, setMoves] = createSignal<SessionAction[]>([]);
  const [index, setIndex] = createSignal(0);
  const [seat, setSeat] = createSignal<OnlineSeat>();
  const [connected, setConnectedSignal] = createSignal(false);
  const [synchronized, setSynchronized] = createSignal(false);
  const [interactionEnabled, setInteractionEnabled] = createSignal(true);
  const [pending, setPending] = createSignal<LegalOption>();
  const [pendingCommand, setPendingCommand] = createSignal<number>();
  const [promotion, setPromotion] = createSignal<PromotionRequest>();
  const [turnStartedAtMonotonicMs, setTurnStartedAtMonotonicMs] =
    createSignal<number>();
  let timer: ReturnType<typeof setTimeout> | undefined;
  onCleanup(() => clearTimeout(timer));

  const revision = () => live()?.revision ?? -1;
  const browsing = () => !!live() && index() !== revision();
  const displayed = () => steps().get(index());
  const canUseControls = () =>
    interactionEnabled() &&
    connected() &&
    synchronized() &&
    !pending() &&
    !pendingCommand() &&
    !promotion() &&
    !browsing() &&
    (seat() === "player1" || seat() === "player2") &&
    !live()?.game?.result;
  const canAct = () =>
    canUseControls() &&
    seat() === live()?.turn &&
    (live()?.status === "ongoing" || live()?.status === "check");
  const legalOptions = () => (canAct() ? (live()?.legalActions ?? []) : []);

  function clearInteraction() {
    setPromotion(undefined);
    setState("interaction", "selected", undefined);
  }

  function clearPending() {
    clearTimeout(timer);
    timer = undefined;
    setPending(undefined);
    setPendingCommand(undefined);
    clearInteraction();
  }

  function sync() {
    const position = displayed()?.position ?? live();
    const dests: types.Dests = new Map();
    for (const { action } of legalOptions()) {
      if (action.kind && action.kind !== "move") continue;
      if (!("orig" in action)) continue;
      const destinations = dests.get(action.orig) ?? [];
      if (!destinations.includes(action.dest)) destinations.push(action.dest);
      dests.set(action.orig, destinations);
    }
    setState("interaction", "viewOnly", !canAct());
    setState("position", {
      pieces: piecesOf(position),
      turnColor: position ? position.owned[position.turn] : "white",
      check: position?.check,
      lastMove: lastMoveKeys(position, steps().get(index() - 1)?.position),
      movable: { free: false, color: "both", dests },
    });
  }

  function refreshOnline() {
    batch(() => {
      clearPending();
      setSynchronized(false);
      sync();
    });
    options.onRefresh?.();
  }

  function submitAction(action: SessionAction): boolean {
    const option = legalOptions().find((candidate) =>
      sameAction(candidate.action, action),
    );
    if (!option) return false;
    batch(() => {
      clearInteraction();
      setPending(option);
      sync();
    });
    // Start the timeout before sending: even synchronous test transports may
    // acknowledge immediately. A timeout is uncertain, not a rejected move.
    timer = setTimeout(refreshOnline, options.pendingTimeoutMs ?? 8000);
    try {
      if (options.onLocalMove?.(option.action) === false) {
        setConnected(false);
        return false;
      }
    } catch {
      setConnected(false);
      return false;
    }
    return true;
  }

  function submitMove(orig: types.Key, dest: types.Key): boolean {
    const choices = legalOptions().filter(
      ({ action }) =>
        (!action.kind || action.kind === "move") &&
        "orig" in action &&
        action.orig === orig &&
        action.dest === dest,
    );
    if (!choices.length) return false;
    const roles = choices.flatMap(({ action }) =>
      "promotion" in action && action.promotion ? [action.promotion] : [],
    );
    const piece = live()?.pieces[orig];
    if (roles.length && piece) {
      batch(() => {
        setPromotion({ orig, dest, piece, roles });
        setState("interaction", "selected", undefined);
        sync();
      });
      return false;
    }
    return submitAction(choices[0].action);
  }

  function submitGameCommand(kind: GameCommand["kind"]): boolean {
    const game = live()?.game;
    if (!game || !canUseControls() || !options.onGameCommand) return false;
    const version = game.version + 1;
    batch(() => {
      clearInteraction();
      setPendingCommand(version);
      sync();
    });
    timer = setTimeout(refreshOnline, options.pendingTimeoutMs ?? 8000);
    try {
      if (options.onGameCommand({ kind, version }) !== false) return true;
    } catch {
      // A failed send uses the same recovery as a failed move send.
    }
    setConnected(false);
    return false;
  }

  function applyGameUpdate({ seq, game }: GameUpdate): boolean {
    const position = live();
    if (!position || seq > position.revision) {
      refreshOnline();
      return false;
    }
    if (
      seq < position.revision ||
      game.version <= (position.game?.version ?? -1)
    )
      return false;
    batch(() => {
      if (game.result || pendingCommand()) clearPending();
      const next = {
        ...position,
        game,
        legalActions: game.result ? undefined : position.legalActions,
      };
      setSteps((current) =>
        new Map(current).set(seq, { ...current.get(seq), position: next }),
      );
      setLive(next);
      sync();
    });
    return true;
  }

  function capturesAfter(
    previous: Step | undefined,
    action: SessionAction,
    position: AuthoritativePosition,
  ): Step {
    let captures = previous?.captures;
    if (captures) {
      const dest = "dest" in action ? action.dest : action.kingTo;
      const captured =
        action.kind !== "castle" && dest
          ? previous?.position.pieces[dest]
          : undefined;
      if (captured && previous) {
        const side = previous.position.turn;
        captures = { ...captures, [side]: [...captures[side], captured] };
      }
    }
    return { position, captures };
  }

  function syncTurnClock({ turnElapsedMs }: AuthoritativePosition) {
    setTurnStartedAtMonotonicMs(
      typeof turnElapsedMs === "number" &&
        Number.isFinite(turnElapsedMs) &&
        turnElapsedMs >= 0
        ? performance.now() - turnElapsedMs
        : undefined,
    );
  }

  function applyServerMove(action: SessionAction): boolean {
    const position = action.position;
    if (!isSnapshot(position) || action.seq !== position.revision) {
      refreshOnline();
      return false;
    }
    if (position.revision <= revision()) return false;
    if (position.revision !== revision() + 1 || !synchronized()) {
      refreshOnline();
      return false;
    }
    batch(() => {
      const next = capturesAfter(steps().get(revision()), action, position);
      clearPending();
      setSteps((current) => new Map(current).set(position.revision, next));
      setMoves((current) => [...current, action]);
      setLive(position);
      syncTurnClock(position);
      setIndex(position.revision);
      sync();
    });
    return true;
  }

  function applyServerMoves(
    actions: readonly SessionAction[],
    position?: PositionView,
    initial?: PositionView,
    savedCaptures?: BoardCaptures,
  ) {
    if (!isSnapshot(position)) {
      setConnected(false); // Fail closed against an old/incompatible server.
      return false;
    }
    const currentRevision = revision();
    if (position.revision < currentRevision) return false;
    if (
      position.revision === currentRevision &&
      (position.game?.version ?? -1) < (live()?.game?.version ?? -1)
    )
      return false;
    batch(() => {
      const oldIndex = index();
      const restored = new Map<number, Step>();
      let previous: Step | undefined;
      if (isSnapshot(initial)) {
        previous = {
          position: initial,
          captures:
            initial.revision === 0 ? { player1: [], player2: [] } : undefined,
        };
        restored.set(initial.revision, previous);
      }
      for (const action of actions) {
        if (!isSnapshot(action.position)) {
          previous = undefined;
          continue;
        }
        if (
          action.position.revision !==
          (previous?.position.revision ?? -2) + 1
        )
          previous = undefined;
        previous = capturesAfter(previous, action, action.position);
        restored.set(action.position.revision, previous);
      }
      const captures =
        savedCaptures ??
        restored.get(position.revision)?.captures ??
        (position.revision === 0 ? { player1: [], player2: [] } : undefined);
      restored.set(position.revision, { position, captures });
      // A duplicate snapshot may have been queued before our submission. It
      // cannot acknowledge/reject an action at the following revision.
      if (
        position.game?.result ||
        ((!pending() || position.revision >= pending()!.action.seq) &&
          (!pendingCommand() ||
            (position.game?.version ?? -1) >= pendingCommand()!))
      )
        clearPending();
      setSteps(restored);
      setMoves([...actions]);
      setLive(position);
      syncTurnClock(position);
      setIndex(
        position.revision === currentRevision && restored.has(oldIndex)
          ? oldIndex
          : position.revision,
      );
      setSynchronized(true);
      sync();
    });
    return true;
  }

  function setConnected(value: boolean) {
    batch(() => {
      setConnectedSignal(value);
      if (!value) {
        clearPending();
        setSynchronized(false);
      }
      sync();
    });
  }

  const getSnapshot = createMemo(() => {
    const position = displayed()?.position ?? live();
    const pieces = piecesOf(position);
    // Keep the dragged pawn at the drop square while the local picker is open,
    // too. No promoted role or resulting regime is guessed before selection.
    const choosing = !browsing() ? promotion() : undefined;
    if (choosing) {
      pieces.delete(choosing.orig);
      pieces.set(choosing.dest, choosing.piece);
    }
    const preview =
      !browsing() && options.previewPendingMove !== false
        ? pending()?.preview
        : undefined;
    for (const [key, piece] of Object.entries(preview ?? {})) {
      if (piece) pieces.set(key as types.Key, piece);
      else pieces.delete(key as types.Key);
    }
    return {
      checkedKey: choosing || preview ? undefined : position?.check,
      coordinates: state.interaction.coordinates,
      lastMoveKeys: state.position.lastMove,
      orientation: state.position.orientation,
      selected: state.interaction.selected,
      pieces,
      pending: !!pending(),
      status: position?.status,
    };
  });

  function getBoardTelemetry(): BoardTelemetry {
    const step = displayed();
    const position = step?.position ?? live();
    const player = (side: "player1" | "player2") => ({
      side,
      label:
        options.playerLabels?.[side] ??
        (side === seat()
          ? "You"
          : side === "player1"
            ? "Player 1"
            : "Player 2"),
      currentRegime:
        position?.owned[side] ??
        (side === "player1" ? ("white" as const) : ("black" as const)),
      controlledRegimes: position?.controlled[side] ?? [],
      capturedPieces: step?.captures?.[side],
    });
    const players = { player1: player("player1"), player2: player("player2") };
    const order = boardTelemetryOrder(seat());
    return {
      viewerSeat: seat(),
      turn: position?.turn ?? "player1",
      turnStartedAtMonotonicMs: browsing()
        ? undefined
        : turnStartedAtMonotonicMs(),
      players,
      top: players[order.top],
      bottom: players[order.bottom],
    };
  }

  sync();
  return {
    board,
    lifecycle: {
      state: () => live()?.game,
      pending: () => pendingCommand() !== undefined,
      canSubmit: () => !!live()?.game && canUseControls(),
      apply: applyGameUpdate,
      submit: submitGameCommand,
      reject: (version) => {
        if (
          !pendingCommand() ||
          (version !== 0 && pendingCommand() !== version)
        )
          return false;
        batch(() => {
          clearPending();
          sync();
        });
        return true;
      },
    },
    applyServerMove,
    applyServerMoves,
    submitAction,
    submitMove,
    onLocalMove: options.onLocalMove,
    getRevision: revision,
    refreshOnline,
    resetOnline: () =>
      batch(() => {
        clearPending();
        setLive(undefined);
        setTurnStartedAtMonotonicMs(undefined);
        setSteps(new Map());
        setMoves([]);
        setIndex(0);
        setSeat(undefined);
        setConnectedSignal(false);
        setSynchronized(false);
        sync();
      }),
    setConnected,
    setInteractionEnabled: (enabled) =>
      batch(() => {
        setInteractionEnabled(enabled);
        if (!enabled) clearPending();
        sync();
      }),
    rejectPending: (seq) => {
      if (!pending() || (seq !== undefined && seq !== pending()!.action.seq))
        return false;
      batch(() => {
        clearPending();
        sync();
      });
      return true;
    },
    flipOrientation: () =>
      batch(() => {
        clearInteraction();
        setState("position", "orientation", (current) =>
          current === "white" ? "black" : "white",
        );
        sync();
      }),
    getCastleActions: createMemo(() =>
      legalOptions()
        .filter(({ action }) => action.kind === "castle")
        .map(({ action, label }) => ({ action, label: label ?? "Castle" })),
    ),
    getDefectActions: createMemo(() =>
      legalOptions()
        .filter(({ action }) => action.kind === "defect")
        .map(({ action, label }) => ({ action, label: label ?? "Defect" })),
    ),
    getHistoryTurns: createMemo(() => {
      const turns = [];
      for (let i = 0; i < moves().length; i += 2) {
        turns.push({
          number: i / 2 + 1,
          first: { san: moves()[i].notation ?? "" },
          second: moves()[i + 1]
            ? { san: moves()[i + 1].notation ?? "" }
            : undefined,
        });
      }
      return turns;
    }),
    getHistoryIndex: index,
    getHistoryLength: () => Math.max(0, revision()),
    canViewHistory: (value) => Number.isInteger(value) && steps().has(value),
    viewHistory: (value) => {
      if (!steps().has(value)) return;
      batch(() => {
        clearInteraction();
        setIndex(value);
        sync();
      });
    },
    getBoardTelemetry,
    getInteraction: createMemo(() => ({
      drawableCurrent: state.interaction.drawable.current,
      drawableEnabled: state.interaction.drawable.enabled,
      dropmodeActive: false,
      viewOnly: state.interaction.viewOnly,
    })),
    getSnapshot,
    getState: () => state,
    getPendingPromotion: promotion,
    promote: (role) => {
      const request = promotion();
      if (!request || !request.roles.includes(role)) return;
      batch(() => {
        setPromotion(undefined);
        submitAction({
          kind: "move",
          orig: request.orig,
          dest: request.dest,
          promotion: role,
        });
        sync();
      });
    },
    setOnlineSeat: (value) =>
      batch(() => {
        clearInteraction();
        setSeat(value);
        setState(
          "position",
          "orientation",
          value === "player2" ? "black" : "white",
        );
        sync();
      }),
    setDom: (dom) => setState("layout", "dom", dom),
  };
}
