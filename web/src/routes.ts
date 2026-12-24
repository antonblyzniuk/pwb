import { type Page, pages } from "./parts";
import { match } from "./router";

const open = { "/": pages.landing, "/docs": pages.docs };
const guest = { "/login": pages.login, "/register": pages.register };
const signedIn = {
  "/dashboard": pages.dashboard,
  "/dashboard/profile": pages.profile,
  "/dashboard/pwbunits/new": pages.create,
  "/dashboard/pwbunits/import": pages.import,
  "/dashboard/pwbunits/:unit_name/edit": pages.edit,
  "/dashboard/pwbunits/:unit_name/edit-json": pages.editJson,
  "/dashboard/analytics": pages.analytics,
  "/dashboard/plans": pages.plans,
  "/dashboard/api-keys": pages.apiKeys,
};

interface Route {
  page?: Page;
  /** The parts of the address that have a name */
  named: Record<string, string>;
  redirect?: string;
}

/** What an address shows. */
export function route(pathname: string, isAuthenticated: boolean): Route {
  const find = (routes: Record<string, Page>): Route | undefined => {
    for (const pattern in routes) {
      const named = match(pattern === "/" ? "" : pattern, pathname);
      if (named) return { page: routes[pattern], named };
    }
  };
  const found = find(open);
  if (found) return found;
  const forGuests = find(guest);
  if (forGuests) return isAuthenticated ? { named: {}, redirect: "/dashboard" } : forGuests;
  const forUsers = find(signedIn);
  if (forUsers) return isAuthenticated ? forUsers : { named: {}, redirect: "/login" };
  return { named: {}, redirect: "/" };
}
