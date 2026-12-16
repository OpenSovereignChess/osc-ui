import { For, createSignal, onCleanup, onMount } from "solid-js";
import Button from "./Button.tsx";

import "./Header.css";

export type HeaderMode = "global" | "board";

export type HeaderProps = {
  mode?: HeaderMode;
  currentPath?: string;
};

const globalLinks = [
  { href: "/play", label: "Play" },
  { href: "/analysis", label: "Analyze" },
  { href: "/editor", label: "Board Editor" },
];
const legacyLink = {
  href: "https://legacy.playsovereignchess.com/",
  label: "Legacy site",
};
const profileLink = { href: "/profile", label: "Profile" };

function isActivePath(currentPath: string, href: string): boolean {
  return currentPath === href || currentPath.startsWith(`${href}/`);
}

function Brand(props: {
  isCurrentPage: boolean;
  ref?: (element: HTMLAnchorElement) => void;
  onClick?: (event: MouseEvent) => void;
}) {
  return (
    <a
      ref={props.ref}
      class="osc-header__brand"
      href="/"
      aria-current={props.isCurrentPage ? "page" : undefined}
      aria-label="Play Sovereign Chess home"
      onClick={props.onClick}
    >
      <span class="osc-header__brand-mark" aria-hidden="true">
        PSC
      </span>
    </a>
  );
}

export default function Header(props: HeaderProps) {
  const mode = () => props.mode ?? "global";
  const currentPath = () => props.currentPath ?? "/";
  const links = () =>
    mode() === "board"
      ? [...globalLinks, legacyLink, profileLink]
      : [...globalLinks, profileLink];
  const [isNavOpen, setIsNavOpen] = createSignal(false);
  let dialog!: HTMLDialogElement;
  let brand!: HTMLAnchorElement;
  let closeButton!: HTMLButtonElement;

  onMount(() => {
    const narrow = window.matchMedia("(max-width: 1023px)");
    const closeOnWide = () => {
      if (!narrow.matches && dialog.open) {
        dialog.close();
        brand.focus({ preventScroll: true });
      }
    };

    narrow.addEventListener("change", closeOnWide);
    onCleanup(() => narrow.removeEventListener("change", closeOnWide));
  });

  const openNav = (
    event: MouseEvent & { currentTarget: HTMLButtonElement },
  ) => {
    // Pointer activation does not focus buttons in every browser.
    event.currentTarget.focus({ preventScroll: true });
    dialog.showModal();
    setIsNavOpen(true);
    closeButton.focus({ preventScroll: true });
  };

  const closeOnNavigation = (event: MouseEvent) => {
    if (!event.ctrlKey && !event.metaKey && !event.shiftKey && !event.altKey) {
      dialog.close();
    }
  };

  const renderNav = (
    className: string,
    onClick?: (event: MouseEvent) => void,
  ) => (
    <nav aria-label="Primary" class={className}>
      <For each={links()}>
        {(link) => {
          const active = () => isActivePath(currentPath(), link.href);
          return (
            <a
              aria-current={active() ? "page" : undefined}
              classList={{
                "osc-header__link--active": active(),
                "osc-header__profile": link === profileLink,
              }}
              href={link.href}
              onClick={onClick}
            >
              {link.label}
            </a>
          );
        }}
      </For>
    </nav>
  );

  return (
    <header class="osc-header" data-header-mode={mode()}>
      <div class="osc-header__bar">
        <Brand
          isCurrentPage={currentPath() === "/"}
          ref={(element) => (brand = element)}
        />
        {renderNav("osc-header__desktop-nav")}
        <Button
          aria-controls="osc-global-menu"
          aria-expanded={isNavOpen()}
          aria-haspopup="dialog"
          aria-label="Open site navigation"
          class="osc-header__menu-trigger"
          icon
          onClick={openNav}
          variant="ghost"
        >
          <svg aria-hidden="true" width="24" height="24" viewBox="0 0 24 24">
            <path
              d="M4 6h16M4 12h16M4 18h16"
              stroke="currentColor"
              stroke-width="2"
            />
          </svg>
        </Button>
      </div>

      <dialog
        ref={dialog}
        aria-label="Site navigation"
        class="osc-header__takeover"
        id="osc-global-menu"
        onClose={() => setIsNavOpen(false)}
      >
        <div class="osc-header__bar">
          <Brand
            isCurrentPage={currentPath() === "/"}
            onClick={closeOnNavigation}
          />
          <Button
            ref={(element: HTMLButtonElement) => (closeButton = element)}
            aria-label="Close site navigation"
            class="osc-header__menu-close"
            icon
            onClick={() => dialog.close()}
            variant="ghost"
          >
            <svg aria-hidden="true" width="24" height="24" viewBox="0 0 24 24">
              <path
                d="m6 6 12 12M18 6 6 18"
                stroke="currentColor"
                stroke-width="2"
              />
            </svg>
          </Button>
        </div>
        {renderNav("osc-header__mobile-nav", closeOnNavigation)}
      </dialog>
    </header>
  );
}
