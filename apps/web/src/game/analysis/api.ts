import type {
  AuthoritativePosition,
  ClientAction,
} from "../online/protocol.ts";
import type { Piece } from "../rules/types.ts";
import { requestPosition } from "../session/requestPosition.ts";

export interface AnalysisSnapshot {
  state: unknown; // Complete Go state. Only the server interprets this value.
  position: AuthoritativePosition;
}

interface EditorSetup {
  fen: string;
  pieces: Record<string, Piece>;
}

function request<T>(body: object, signal: AbortSignal): Promise<T> {
  return requestPosition<T>("/api/analysis", "analysis", body, signal);
}

export function loadAnalysis(fen: string | undefined, signal: AbortSignal) {
  return request<AnalysisSnapshot>({ fen }, signal);
}

export function playAnalysis(
  state: unknown,
  action: ClientAction,
  signal: AbortSignal,
) {
  return request<AnalysisSnapshot>({ state, action }, signal);
}

export function loadEditorSetup(fen: string, signal: AbortSignal) {
  return request<EditorSetup>({ editor: true, fen }, signal);
}
