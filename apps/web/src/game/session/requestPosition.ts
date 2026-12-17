import { serverHttpOrigin } from "../online/protocol.ts";

class PositionRequestError extends Error {}

export async function requestPosition<T>(
  path: string,
  label: string,
  body: object,
  signal: AbortSignal,
  timeoutMs = 8000,
): Promise<T> {
  const url = new URL(path, serverHttpOrigin());
  const timeout = AbortSignal.timeout(timeoutMs);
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
      throw new PositionRequestError(
        error?.message || `The ${label} server is unavailable. Try again.`,
      );
    }
    return await response.json();
  } catch (error) {
    if (signal.aborted || error instanceof PositionRequestError) throw error;
    if (timeout.aborted)
      throw new Error(`The ${label} server took too long. Try again.`);
    throw new Error(
      `Could not reach the ${label} server. Check your connection and try again.`,
    );
  }
}
