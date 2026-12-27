import { type AnchorHTMLAttributes, type MouseEvent, useSyncExternalStore } from "react";

function subscribe(changed: () => void) {
  window.addEventListener("popstate", changed);
  return () => window.removeEventListener("popstate", changed);
}

// useAddress redraws the page when the address changes, including Back and Forward.
export function useAddress(): string {
  return useSyncExternalStore(subscribe, () => location.pathname + location.search + location.hash);
}

export function go(to: string, keepScroll = false) {
  history.pushState(null, "", to);
  window.dispatchEvent(new PopStateEvent("popstate")); // browsers send this only for Back and Forward
  if (!keepScroll) window.scrollTo(0, 0);
}

type LinkProps = AnchorHTMLAttributes<HTMLAnchorElement> & { href: string; keepScroll?: boolean };

// Link is a real link, so opening in a new tab and copying still work.
export function Link({ keepScroll, ...rest }: LinkProps) {
  function click(e: MouseEvent) {
    if (e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
    // The browser moves within a page by itself, even if the address is the same.
    if (rest.href.startsWith(`${location.pathname}#`)) return;
    e.preventDefault();
    go(rest.href, keepScroll);
  }
  return <a {...rest} onClick={click} />;
}

export function SecLink({ href, children }: { href: string; children: string }) {
  return <a href={href} target="_blank" rel="noreferrer">{children}</a>;
}
