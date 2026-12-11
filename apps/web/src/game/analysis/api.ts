import {
  serverHttpOrigin,
  type AuthoritativePosition,
  type ClientAction,
} from "../online/protocol.ts";
import type { Piece } from "../rules/types.ts";

export interface AnalysisSnapshot {
  state: unknown; // Complete Go state. Only the server interprets this value.
  position: AuthoritativePosition;
}

interface EditorSetup {
  fen: string;
  pieces: Record<string, Piece>;
}

class AnalysisRequestError extends Error {}

async function request<T>(body: object, signal: AbortSignal): Promise<T> {
  const url = new URL("/api/analysis", serverHttpOrigin());
  const timeout = AbortSignal.timeout(8000);
  try {
    const response = await fetch(url, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      credentials: "omit",
      body: JSON.stringify(body),
      signal: AbortSignal.any([signal, timeout]),
    });
    if (!response.ok) {
      const error = await response.json().catch(() => undefined);
      throw new AnalysisRequestError(
        error?.message || "The analysis server is unavailable. Try again.",
      );
    }
    return await response.json();
  } catch (error) {
    if (signal.aborted || error instanceof AnalysisRequestError) throw error;
    if (timeout.aborted)
      throw new Error("The analysis server took too long. Try again.");
    throw new Error(
      "Could not reach the analysis server. Check your connection and try again.",
    );
  }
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
