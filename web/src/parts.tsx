/** The pages, each in a file of its own that is loaded when somebody goes there (or before, when
 * there is nothing better to do), with the data that it asks for first. */
import type { FunctionComponent } from "preact";

import { unitQuery, unitsQuery } from "./api/pwbunits";
import { usersApi } from "./api/users";
import { prefetch } from "./lib/query";

type Component = FunctionComponent<any>;
type Named = Record<string, string>;

export interface Page {
  component?: Component;
  load(): Promise<void>;
  /** Ask for the data. */
  data?(named: Named): void;
}

function page(load: () => Promise<Component>, data?: Page["data"]): Page {
  let loading: Promise<void> | undefined;
  const page: Page = {
    data,
    load: () =>
      (loading ??= load().then(
        (component) => void (page.component = component),
        () => {
          loading = undefined; // no connection, or another version of the website is out
          throw new Error("page not loaded");
        },
      )),
  };
  return page;
}

const units = () => prefetch(unitsQuery);
const unit = ({ unit_name }: Named) => prefetch(unitQuery(unit_name));

export const pages = {
  landing: page(async () => (await import("./pages/LandingPage")).LandingPage),
  docs: page(async () => (await import("./pages/DocsPage")).DocsPage),
  login: page(async () => (await import("./pages/LoginPage")).LoginPage),
  register: page(async () => (await import("./pages/RegisterPage")).RegisterPage),
  dashboard: page(async () => (await import("./pages/DashboardPage")).DashboardPage, units),
  profile: page(async () => (await import("./pages/ProfilePage")).ProfilePage),
  create: page(async () => (await import("./pages/PWBUnitCreatePage")).PWBUnitCreatePage),
  import: page(async () => (await import("./pages/PWBUnitImportPage")).PWBUnitImportPage),
  edit: page(async () => (await import("./pages/PWBUnitEditPage")).PWBUnitEditPage, unit),
  editJson: page(async () => (await import("./pages/PWBUnitJsonEditPage")).PWBUnitJsonEditPage, unit),
  analytics: page(async () => (await import("./pages/AnalyticsPage")).AnalyticsPage, units),
  plans: page(async () => (await import("./pages/PlansPage")).PlansPage),
  apiKeys: page(async () => (await import("./pages/ApiKeysPage")).ApiKeysPage, () => prefetch(apiKeyQuery)),
};

export const apiKeyQuery = {
  queryKey: ["api-key"],
  queryFn: usersApi.getApiKey,
  // 404: there is no key, which is an answer.
  retry: (failures: number, error: unknown) =>
    (error as { status?: number }).status !== 404 && failures < 2,
};

const forGuests = ["landing", "docs", "login", "register", "dashboard"];

/** Every page this person may go to next, when the browser has nothing better to do. */
export function loadTheRest(isAuthenticated: boolean) {
  const load = () => {
    for (const [name, page] of Object.entries(pages)) {
      if (isAuthenticated || forGuests.includes(name)) void page.load().catch(() => {});
    }
  };
  if ("requestIdleCallback" in window) requestIdleCallback(load, { timeout: 4000 });
  else setTimeout(load, 1500);
}
