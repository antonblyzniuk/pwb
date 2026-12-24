import type { FunctionComponent } from "preact";
import { useLayoutEffect, useRef, useState } from "preact/hooks";

import { profileQuery } from "./api/users";
import { ErrorBoundary } from "./components/ErrorBoundary";
import { Toasts } from "./components/Toasts";
import { useQuery } from "./lib/query";
import { route } from "./routes";
import { PathContext, Redirect, usePathname } from "./router";
import { useAuthStore } from "./store/authStore";
import { useThemeStore } from "./store/themeStore";

/** After a page load the tokens are there, but not yet who they belong to. */
function WhoIsIt() {
  const { isAuthenticated, user } = useAuthStore();
  useQuery({
    ...profileQuery,
    enabled: isAuthenticated && !user,
    staleTime: Infinity,
    retry: () => false,
  });
  return null;
}

function CurrentPage() {
  const pathname = usePathname();
  const { isAuthenticated } = useAuthStore();
  const [, render] = useState({});
  const { redirect, page, named } = route(pathname, isAuthenticated);
  // Until the code of the next page is there, the last one stays.
  const last = useRef<{ Page: FunctionComponent<any>; pathname: string; named: object } | null>(null);

  useLayoutEffect(() => {
    if (!page || page.component) return;
    page.data?.(named);
    page.load().then(() => render({}), newVersion);
  }, [page]);

  if (redirect) return <Redirect to={redirect} />;
  if (page!.component) last.current = { Page: page!.component, pathname, named };
  if (!last.current) return null;
  const { Page, ...shown } = last.current;
  return (
    // Another address is another page: it begins anew, with its entrance.
    <PathContext value={shown.pathname} key={shown.pathname}>
      <Page {...shown.named} />
    </PathContext>
  );
}

/** The files of this version are gone: get the new one. Not again and again when that is not it. */
function newVersion() {
  const last = Number(sessionStorage.getItem("pwb_reloaded"));
  if (!navigator.onLine || Date.now() - last < 60_000) return;
  sessionStorage.setItem("pwb_reloaded", String(Date.now()));
  window.location.reload();
}

export function App() {
  useLayoutEffect(() => useThemeStore.getState().init(), []);
  return (
    <ErrorBoundary>
      <WhoIsIt />
      <CurrentPage />
      <Toasts />
    </ErrorBoundary>
  );
}
