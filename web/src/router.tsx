/** The website's router: the address bar as state, and links that change it without loading a page.
 * The routes themselves are in App.tsx. */
import type { AnchorHTMLAttributes, ComponentChildren, TargetedMouseEvent } from "preact";
import { createContext } from "preact";
import { useContext, useLayoutEffect, useState } from "preact/hooks";

import { clsx } from "./lib/clsx";

let show: () => void = () => {};

/** The path in the address bar. */
export function usePathname() {
  const [pathname, setPathname] = useState(location.pathname);
  useLayoutEffect(() => {
    show = () => setPathname(location.pathname);
    window.addEventListener("popstate", show);
    return () => window.removeEventListener("popstate", show);
  }, []);
  return pathname;
}

/** The path of the page that is shown. It follows the address bar as soon as the page is there. */
export const PathContext = createContext("/");

interface Options {
  /** Back skips the page we are on. */
  replace?: boolean;
  /** Something to give to the next page; it can read it with `handedOver()`. */
  state?: unknown;
}

export function navigate(to: string, { replace = false, state = null }: Options = {}) {
  const change = replace ? "replaceState" : "pushState";
  window.history[change]({ usr: state }, "", to);
  show();
}

export const handedOver = <T,>() => (window.history.state?.usr ?? null) as T | null;

/** Rendered = go there. */
export function Redirect({ to }: { to: string }) {
  useLayoutEffect(() => navigate(to, { replace: true }), [to]);
  return null;
}

type LinkProps = Omit<AnchorHTMLAttributes<HTMLAnchorElement>, "href" | "onClick" | "role"> & {
  to: string;
  onClick?: () => void;
};

export function Link({ to, onClick, ...rest }: LinkProps) {
  function go(e: TargetedMouseEvent<HTMLAnchorElement>) {
    onClick?.();
    // With a key held down or another button the browser opens a tab, a window, ...
    if (e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
    e.preventDefault();
    navigate(to, { replace: e.currentTarget.href === window.location.href });
  }
  return <a {...rest} href={to} onClick={go} />;
}

type NavLinkProps = Omit<LinkProps, "className" | "children"> & {
  /** Only this address, not the ones below it. */
  end?: boolean;
  className: (active: boolean) => string;
  children: (active: boolean) => ComponentChildren;
};

/** A link that knows whether its page is the one shown. */
export function NavLink({ to, end, className, children, ...rest }: NavLinkProps) {
  const path = useContext(PathContext).toLowerCase();
  const active = path === to || path === `${to}/` || (!end && path.startsWith(`${to}/`));
  return (
    <Link {...rest} to={to} aria-current={active ? "page" : undefined} className={clsx(className(active))}>
      {children(active)}
    </Link>
  );
}

/** `match("/a/:id", path)` → the named parts, or null when the path is another one. */
export function match(pattern: string, pathname: string): Record<string, string> | null {
  const source = pattern.replace(/:(\w+)/g, "(?<$1>[^/]+)");
  const found = new RegExp(`^${source}/?$`, "i").exec(pathname);
  if (!found) return null;
  const named: Record<string, string> = { ...found.groups };
  try {
    for (const name in named) named[name] = decodeURIComponent(named[name]);
  } catch {
    // Not a valid address: as it is.
  }
  return named;
}
