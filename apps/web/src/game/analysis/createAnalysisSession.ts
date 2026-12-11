import { batch, createSignal, onCleanup } from "solid-js";
import type { AuthoritativePosition, LegalOption } from "../online/protocol.ts";
import { loadAnalysis, playAnalysis, type AnalysisSnapshot } from "./api.ts";

export function createAnalysisSession() {
  const [positions, setPositions] = createSignal<AuthoritativePosition[]>([]);
  const [currentIndex, setCurrentIndex] = createSignal(0);
  const [busy, setBusy] = createSignal(false);
  const [error, setError] = createSignal<string>();
  const [pending, setPending] = createSignal<LegalOption>();
  let live: AnalysisSnapshot | undefined;
  let request: AbortController | undefined;
  onCleanup(() => request?.abort());

  const position = (): AuthoritativePosition | undefined =>
    positions()[currentIndex()];
  const isLatest = () => currentIndex() >= positions().length - 1;
  const options = () =>
    isLatest() && !busy() ? (live?.position.legalActions ?? []) : [];

  async function run(
    fetchSnapshot: (signal: AbortSignal) => Promise<AnalysisSnapshot>,
    accept: (next: AuthoritativePosition) => void,
  ): Promise<AuthoritativePosition | undefined> {
    if (request) return;
    const controller = new AbortController();
    request = controller;
    setBusy(true);
    setError(undefined);
    try {
      const snapshot = await fetchSnapshot(controller.signal);
      if (controller.signal.aborted) return;
      const view = { ...snapshot.position, legalActions: undefined };
      live = snapshot;
      batch(() => accept(view));
      return view;
    } catch (error) {
      if (!controller.signal.aborted) {
        setError(
          error instanceof Error ? error.message : "Analysis request failed.",
        );
      }
    } finally {
      request = undefined;
      batch(() => {
        setPending(undefined);
        setBusy(false);
      });
    }
  }

  return {
    positions,
    position,
    currentIndex,
    setCurrentIndex,
    isLatest,
    busy,
    error,
    pending,
    options,
    load: (fen?: string) =>
      run(
        (signal) => loadAnalysis(fen, signal),
        (view) => {
          setPositions([view]);
          setCurrentIndex(0);
        },
      ),
    play: (option: LegalOption) => {
      if (!live || !options().includes(option)) return;
      const { state } = live;
      setPending(option);
      return run(
        (signal) => playAnalysis(state, option.action, signal),
        (view) => {
          const following = isLatest();
          setPositions((history) => [...history, view]);
          if (following) setCurrentIndex(positions().length - 1);
        },
      );
    },
  };
}
