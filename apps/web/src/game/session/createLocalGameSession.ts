import { batch, createMemo, createSignal } from "solid-js";
import type { SetStoreFunction } from "solid-js/store";
import {
  squareFromName,
  Setup,
  SovereignChess,
  type Piece,
  type Position,
  type Role,
  type Side,
} from "@osc/rules";
import { createBoardActions } from "../input/board.ts";
import { createEditorActions } from "../input/editor.ts";
import type { State } from "../state/state.ts";
import type * as types from "../rules/types.ts";
import {
  promotionRolesForMove,
  type PromotionRequest,
} from "../analysis/promotion.ts";
import type {
  GameSnapshot,
  InteractionSnapshot,
  LocalGameSession,
  OnlineSeat,
  SessionAction,
  SessionHistoryMove,
} from "./types.ts";
import {
  applyRulesAction,
  canAct,
  castleActionsForSeat,
  defectActionsForSeat,
  historyTurns,
  initialRulesPosition,
  legalDestsForSeat,
  piecesFromRulesPosition,
} from "./rulesPosition.ts";
import { buildBoardTelemetry } from "./boardTelemetry.ts";

interface HistoryStep {
  position: Position;
  lastMove?: types.Key[];
  capturedPieces: Record<Side, Piece[]> | undefined;
}

export function createLocalGameSession(
  state: State,
  setState: SetStoreFunction<State>,
  options: {
    mode?: "play" | "editor";
    initialRulesPosition?: () => Position;
    now?: () => number;
    onLocalMove?: (move: SessionAction) => void;
  } = {},
): LocalGameSession {
  const board = createBoardActions(setState);
  const editor = createEditorActions(state, setState);
  const createInitialRulesPosition =
    options.initialRulesPosition ?? initialRulesPosition;
  let rulesPosition = createInitialRulesPosition();
  let capturedPieces: Record<Side, Piece[]> | undefined = {
    player1: [],
    player2: [],
  };
  const now = options.now ?? Date.now;
  let currentTurnStartedAt = now();
  const [history, setHistory] = createSignal<SessionHistoryMove[]>([]);
  const [historyIndex, setHistoryIndex] = createSignal(0);
  let steps: (HistoryStep | undefined)[] = [
    {
      position: rulesPosition,
      capturedPieces,
    },
  ];
  let hasHistoryPositions = true;
  const [rulesVersion, setRulesVersion] = createSignal(0);
  const [turnStartedAtVersion, setTurnStartedAtVersion] = createSignal(0);
  let onlineSeat: OnlineSeat | undefined;
  const [pendingPromotion, setPendingPromotion] =
    createSignal<PromotionRequest>();

  function markRulesChanged(): void {
    setRulesVersion((version) => version + 1);
  }

  function resetTurnStartedAt(): void {
    currentTurnStartedAt = now();
    setTurnStartedAtVersion((version) => version + 1);
  }

  const isViewingHistory = () => historyIndex() !== history().length;
  const displayedStep = () => steps[historyIndex()]!;

  function syncRulesState(): void {
    const step = displayedStep();
    const browsing = isViewingHistory();
    setState("interaction", {
      viewOnly: onlineSeat === "observer" || browsing,
    });
    setState("position", {
      pieces: piecesFromRulesPosition(step.position),
      turnColor: step.position.ownedColor,
      check: undefined,
      lastMove: step.lastMove,
      movable: {
        free: options.mode === "editor" && !browsing,
        color: "both",
        dests: browsing
          ? new Map()
          : options.mode === "editor"
            ? undefined
            : legalDestsForSeat(rulesPosition, onlineSeat),
      },
    });
  }

  function applyRulesMove(move: SessionAction): boolean {
    try {
      batch(() => {
        applyAcceptedRulesAction(move);
        resetTurnStartedAt();
        markRulesChanged();
        syncRulesState();
      });
      return true;
    } catch {
      return false;
    }
  }

  function applyAcceptedRulesAction(move: SessionAction): void {
    const followingLive = !isViewingHistory();
    const captures = capturedAfterAction(rulesPosition, move, capturedPieces);
    // Online acceptance is authoritative. Do not ask the temporary TS engine
    // to validate or execute a Go action (notably castles and regime changes).
    const result = move.position
      ? {
          position: SovereignChess.fromSetup(Setup.parseFen(move.position.fen)),
          san: move.notation ?? "",
        }
      : applyRulesAction(rulesPosition, move);
    rulesPosition = result.position;
    capturedPieces = captures;
    steps.push({
      position: rulesPosition,
      lastMove: "orig" in move ? [move.orig, move.dest] : undefined,
      capturedPieces,
    });
    setHistory((current) => [...current, { san: result.san }]);
    if (followingLive) setHistoryIndex(history().length);
  }

  function capturedAfterAction(
    position: Position,
    action: SessionAction,
    captures: Record<Side, Piece[]> | undefined,
  ): Record<Side, Piece[]> | undefined {
    if (!captures || action.kind === "castle" || action.kind === "defect") {
      return captures;
    }
    const captured = position.board.pieceAt(squareFromName(action.dest));
    return captured
      ? { ...captures, [position.turn]: [...captures[position.turn], captured] }
      : captures;
  }

  function canViewHistory(index: number): boolean {
    rulesVersion();
    return (
      Number.isInteger(index) &&
      steps[index] !== undefined &&
      (hasHistoryPositions || index === history().length)
    );
  }

  function submitAction(action: SessionAction): boolean {
    if (isViewingHistory() || !canAct(rulesPosition, onlineSeat)) {
      clearPendingInteraction();
      return false;
    }

    clearPendingInteraction();
    options.onLocalMove?.(action);
    return true;
  }

  function clearPendingInteraction(): void {
    setPendingPromotion(undefined);
    setState("interaction", { selected: undefined });
  }

  function submitMove(orig: types.Key, dest: types.Key): boolean {
    if (isViewingHistory() || !canAct(rulesPosition, onlineSeat)) {
      clearPendingInteraction();
      return false;
    }
    if (
      !rulesPosition
        .legalMovesOf(squareFromName(orig))
        .has(squareFromName(dest))
    ) {
      clearPendingInteraction();
      return false;
    }

    const roles = promotionRolesForMove(rulesPosition, orig, dest);
    if (roles.length > 0) {
      const piece = rulesPosition.board.pieceAt(squareFromName(orig));
      if (piece) {
        setPendingPromotion({ orig, dest, piece, roles });
        setState("interaction", { selected: undefined });
        return false;
      }
    }

    return submitAction({ kind: "move", orig, dest });
  }

  function promote(role: Role): void {
    const pending = pendingPromotion();
    if (!pending || !pending.roles.includes(role)) {
      setPendingPromotion(undefined);
      return;
    }
    submitAction({
      kind: "move",
      orig: pending.orig,
      dest: pending.dest,
      promotion: role,
    });
  }

  const getSnapshot = createMemo<GameSnapshot>(() => ({
    coordinates: state.interaction.coordinates,
    orientation: state.position.orientation,
    pieces: state.position.pieces,
    selected: state.interaction.selected,
  }));

  const getInteraction = createMemo<InteractionSnapshot>(() => ({
    drawableCurrent: state.interaction.drawable.current,
    drawableEnabled: state.interaction.drawable.enabled,
    dropmodeActive: state.interaction.dropmode.active,
    dropmodePiece: state.interaction.dropmode.piece,
    viewOnly: state.interaction.viewOnly,
  }));

  syncRulesState();

  return {
    applyServerMove: applyRulesMove,
    applyServerMoves: (
      moves: readonly SessionAction[],
      position?: { fen: string },
      initialPosition?: { fen: string },
    ) =>
      batch(() => {
        clearPendingInteraction();
        if (position) {
          const live = SovereignChess.fromSetup(Setup.parseFen(position.fen));
          const start =
            initialPosition ??
            (moves.length === 0 && live.ply === 0 ? position : undefined);
          const restored: (HistoryStep | undefined)[] = new Array(
            moves.length + 1,
          );
          let captures: Record<Side, Piece[]> | undefined =
            live.ply === 0 ? { player1: [], player2: [] } : undefined;
          let complete = false;
          // Read server-generated positions, never execute historical actions in TS.
          if (
            start &&
            moves.length === live.ply &&
            moves.every((move) => move.position) &&
            (moves.at(-1)?.position ?? start).fen === position.fen
          ) {
            complete = true;
            let previous = SovereignChess.fromSetup(Setup.parseFen(start.fen));
            captures = { player1: [], player2: [] };
            restored[0] = { position: previous, capturedPieces: captures };
            for (const [i, move] of moves.entries()) {
              captures = capturedAfterAction(previous, move, captures);
              previous = SovereignChess.fromSetup(
                Setup.parseFen(move.position!.fen),
              );
              restored[i + 1] = {
                position: previous,
                lastMove: "orig" in move ? [move.orig, move.dest] : undefined,
                capturedPieces: captures,
              };
            }
          }
          const last = moves.at(-1);
          restored[moves.length] = {
            position: live,
            lastMove:
              last && "orig" in last ? [last.orig, last.dest] : undefined,
            capturedPieces: captures,
          };
          rulesPosition = live;
          capturedPieces = captures;
          steps = restored;
          hasHistoryPositions = complete;
          setHistory(moves.map((move) => ({ san: move.notation ?? "" })));
          setHistoryIndex(moves.length);
        } else {
          rulesPosition = createInitialRulesPosition();
          capturedPieces = { player1: [], player2: [] };
          steps = [{ position: rulesPosition, capturedPieces }];
          hasHistoryPositions = true;
          setHistory([]);
          setHistoryIndex(0);
          for (const move of moves) {
            try {
              applyAcceptedRulesAction(move);
            } catch {
              break;
            }
          }
        }
        resetTurnStartedAt();
        markRulesChanged();
        syncRulesState();
      }),
    board,
    editor,
    flipOrientation: () => {
      setPendingPromotion(undefined);
      setState("interaction", { selected: undefined });
      setState("position", "orientation", (orientation) =>
        orientation === "white" ? "black" : "white",
      );
    },
    getCastleActions: createMemo(
      () => (
        rulesVersion(),
        isViewingHistory()
          ? []
          : castleActionsForSeat(rulesPosition, onlineSeat)
      ),
    ),
    getDefectActions: createMemo(
      () => (
        rulesVersion(),
        isViewingHistory()
          ? []
          : defectActionsForSeat(rulesPosition, onlineSeat)
      ),
    ),
    getHistoryTurns: createMemo(() => historyTurns(history())),
    getHistoryIndex: historyIndex,
    getHistoryLength: () => history().length,
    canViewHistory,
    viewHistory: (index) => {
      if (!canViewHistory(index)) return;
      batch(() => {
        clearPendingInteraction();
        setHistoryIndex(index);
        markRulesChanged();
        syncRulesState();
      });
    },
    getBoardTelemetry: () => {
      rulesVersion();
      const step = displayedStep();
      return buildBoardTelemetry(
        step.position,
        onlineSeat,
        (turnStartedAtVersion(), currentTurnStartedAt),
        step.capturedPieces,
      );
    },
    getInteraction,
    getPendingPromotion: pendingPromotion,
    getSnapshot,
    getState: () => state,
    onLocalMove: options.onLocalMove,
    promote,
    setOnlineSeat: (seat) => {
      onlineSeat = seat;
      setState("position", {
        orientation: seat === "player2" ? "black" : "white",
      });
      syncRulesState();
      markRulesChanged();
    },
    setDom: (dom: types.Dom) => {
      setState("layout", { dom });
    },
    submitAction,
    submitMove,
  };
}
