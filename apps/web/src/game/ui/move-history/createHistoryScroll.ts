import { createEffect, createSignal, type Accessor } from "solid-js";

import "./move-history.css";

export function createHistoryScroll(
  currentIndex: Accessor<number>,
  turns: Accessor<readonly unknown[]>,
) {
  const [viewport, setViewport] = createSignal<HTMLOListElement>();

  const revealActiveMove = () => {
    const list = viewport();
    const index = currentIndex();
    if (!list?.clientHeight) return;

    if (index === 0) {
      list.scrollTop = 0;
      return;
    }

    const active = list.querySelector('[aria-current="step"]');
    if (!active) {
      list.scrollTop = list.scrollHeight;
      return;
    }

    const top = list.getBoundingClientRect().top;
    const bottom = top + list.clientHeight;
    const bounds = active.getBoundingClientRect();
    if (bounds.top < top) {
      list.scrollTop -= top - bounds.top;
    } else if (bounds.bottom > bottom) {
      list.scrollTop += bounds.bottom - bottom;
    }
  };

  createEffect(() => {
    // A history refresh can replace the rows without changing the active index.
    turns();
    revealActiveMove();
  });

  return { setViewport, revealActiveMove };
}
