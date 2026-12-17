import type {
  AuthoritativePosition,
  ClientAction,
} from "../online/protocol.ts";
import { requestPosition } from "../session/requestPosition.ts";

export interface ComputerSnapshot {
  state: unknown;
  position: AuthoritativePosition;
}

export type ComputerRequest =
  | { operation: "start" }
  | { operation: "human"; state: unknown; action: ClientAction }
  | { operation: "computer"; state: unknown };

export function requestComputer(request: ComputerRequest, signal: AbortSignal) {
  return requestPosition<ComputerSnapshot>(
    "/api/computer",
    "computer play",
    request,
    signal,
    6500,
  );
}
