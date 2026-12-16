import { renderToString } from "solid-js/web";
import { expect, test } from "vitest";

import Header from "./Header.tsx";

test("the PSC logo is the only home link in each layout", () => {
  const html = renderToString(() => <Header mode="global" currentPath="/" />);

  expect(html).toMatch(/osc-header__brand-mark[^>]*>\s*PSC\s*</);
  expect(html).not.toContain("PLAY SOVEREIGN CHESS");
  expect(html.match(/href="\/"/g)).toHaveLength(2);
  expect(
    html.match(
      /href="\/" aria-current="page" aria-label="Play Sovereign Chess home"/g,
    ),
  ).toHaveLength(2);
  expect(html).toContain('href="/play"');
  expect(html).toContain('href="/analysis"');
  expect(html).toContain('href="/editor"');
  expect(html).toContain('href="/profile"');
  expect(html).toContain("Profile");
});

test("board mode uses the same brand and navigation and keeps the legacy link", () => {
  const html = renderToString(() => (
    <Header mode="board" currentPath="/play" />
  ));

  expect(html).toContain('data-header-mode="board"');
  expect(html).toContain('aria-label="Play Sovereign Chess home"');
  expect(html).toContain('class="osc-header__desktop-nav"');
  expect(html).toContain('aria-label="Open site navigation"');
  expect(html).toContain('href="https://legacy.playsovereignchess.com/"');
  expect(html).toContain('href="/profile"');
  expect(html).toMatch(/<a[^>]*aria-current="page"[^>]*href="\/play"/);
});
