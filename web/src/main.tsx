import { hydrate, render } from "preact";

import { profileQuery } from "./api/users";
import { App } from "./App";
import { prefetch } from "./lib/query";
import { loadTheRest } from "./parts";
import { route } from "./routes";
import { useAuthStore } from "./store/authStore";
import "./fonts-inter.css";
import "./fonts-mono.css";
import "./styles.css";

const root = document.getElementById("root")!;
const { isAuthenticated } = useAuthStore.getState();
let { page, named, redirect } = route(location.pathname, isAuthenticated);
if (redirect) {
  window.history.replaceState(null, "", redirect);
  ({ page, named } = route(redirect, isAuthenticated));
}

// The page needs its code, its data and who is signed in. None of them waits for another.
if (isAuthenticated) prefetch(profileQuery);
page!.data?.(named);

function start() {
  // The first pages come finished from the server, for guests.
  if (root.dataset.page === location.pathname && !isAuthenticated) hydrate(<App />, root);
  else {
    root.textContent = "";
    render(<App />, root);
  }
  document.documentElement.classList.remove("waiting");
}
page!.load().then(start, start);

const later = () => loadTheRest(useAuthStore.getState().isAuthenticated);
if (document.readyState === "complete") later();
else window.addEventListener("load", later, { once: true });
