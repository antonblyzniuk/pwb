/** Data from the API: kept for a while, asked for once by everything that shows it, and asked for
 * again when it may be old. */
import { useLayoutEffect, useRef, useState } from "preact/hooks";

import { equal } from "./equal";

type Key = readonly unknown[];
type Retry = (failures: number, error: unknown) => boolean;

interface Options<T> {
  queryKey: Key;
  queryFn: () => Promise<T>;
  /** false: not now. */
  enabled?: boolean;
  /** For how long the data counts as fresh, in milliseconds. */
  staleTime?: number;
  retry?: Retry;
}

interface Entry {
  key: Key;
  data?: unknown;
  error?: unknown;
  /** When the data came; 0: it is old in any case. */
  since: number;
  running?: Promise<void>;
  /** The components that show it. */
  watchers: Set<Watcher>;
  /** When the last of them went away. */
  left: number;
}

interface Watcher {
  options: Options<any>;
  update(): void;
}

const FRESH = 30_000;
const KEEP = 5 * 60_000;
const entries = new Map<string, Entry>();

function entryOf(key: Key): Entry {
  const name = JSON.stringify(key);
  let entry = entries.get(name);
  if (!entry || (!entry.watchers.size && !entry.running && Date.now() - entry.left > KEEP)) {
    entry = { key, since: 0, watchers: new Set(), left: Date.now() };
    entries.set(name, entry);
  }
  return entry;
}

const tell = (entry: Entry) => entry.watchers.forEach((w) => w.update());
const isOld = (entry: Entry, { staleTime = FRESH }: Options<any>) =>
  !entry.since || Date.now() - entry.since >= staleTime;
const sleep = (ms: number) => new Promise<void>((done) => setTimeout(done, ms));

/** Without a connection nothing fails: it waits for one. */
export const connected = () =>
  new Promise<void>((done) => {
    if (navigator.onLine) done();
    else window.addEventListener("online", () => done(), { once: true });
  });

function load(entry: Entry, { queryFn, retry = (failures) => failures < 1 }: Options<any>, again = false) {
  if (entry.running && !again) return entry.running;
  if (entry.data === undefined && entry.error) {
    entry.error = undefined;
    tell(entry);
  }
  const run = async () => {
    for (let failures = 0; ; failures++) {
      try {
        await connected();
        const data = await queryFn();
        if (entry.running !== running) return; // something newer is on its way
        if (!equal(entry.data, data)) entry.data = data; // the same: nothing has to render again
        entry.error = undefined;
        entry.since = Date.now();
        break;
      } catch (error) {
        if (entry.running !== running) return;
        if (retry(failures, error)) {
          await sleep(1000 * 2 ** failures);
          continue;
        }
        entry.error = error;
        break;
      }
    }
    entry.running = undefined;
    tell(entry);
  };
  const running: Promise<void> = Promise.resolve().then(run);
  return (entry.running = running);
}

/** Ask for data that a page is going to need. */
export function prefetch(options: Options<any>) {
  const entry = entryOf(options.queryKey);
  if (isOld(entry, options)) void load(entry, options);
}

const refresh = () => {
  for (const entry of entries.values()) {
    const watcher = [...entry.watchers].find((w) => w.options.enabled !== false);
    if (watcher && isOld(entry, watcher.options)) void load(entry, watcher.options);
  }
};
if (typeof window !== "undefined") {
  document.addEventListener("visibilitychange", () => {
    if (document.visibilityState === "visible") refresh();
  });
  window.addEventListener("online", refresh);
}

const under = (key: Key) =>
  [...entries.values()].filter((entry) => equal(entry.key.slice(0, key.length), key));

export const queries = {
  /** These changed on the server: ask again, at once where they are shown. */
  async invalidate(key: Key) {
    await Promise.all(
      under(key).map((entry) => {
        entry.since = 0;
        const [watcher] = entry.watchers;
        return watcher && load(entry, watcher.options, true);
      }),
    );
  },
  set(key: Key, data: unknown) {
    const entry = entryOf(key);
    entry.running = undefined;
    if (!equal(entry.data, data)) entry.data = data;
    entry.error = undefined;
    entry.since = Date.now();
    tell(entry);
  },
  /** Another person signs in: nothing of the last one stays. */
  clear: () => entries.clear(),
};

export function useQuery<T>(options: Options<T>) {
  const { enabled = true, queryKey } = options;
  const entry = entryOf(queryKey);
  const [, render] = useState({});
  const watcher = useRef<Watcher>({ options, update: () => render({}) }).current;
  watcher.options = options;
  useLayoutEffect(() => {
    entry.watchers.add(watcher);
    if (enabled && isOld(entry, options)) void load(entry, options);
    render({});
    return () => {
      entry.watchers.delete(watcher);
      entry.left = Date.now();
    };
  }, [entry, enabled]);
  return {
    data: entry.data as T | undefined,
    isLoading: enabled && entry.data === undefined && !entry.error,
    isError: !!entry.error,
  };
}

interface Mutation<In, Out> {
  mutationFn: (input: In) => Promise<Out>;
  onSuccess?: (result: Out) => void;
  onError?: (error: unknown) => void;
}

/** A change on the server that somebody started. */
export function useMutation<Out, In = void>(options: Mutation<In, Out>) {
  const [running, setRunning] = useState<object>();
  const latest = useRef(options);
  latest.current = options;
  return {
    isPending: !!running,
    /** Resolves to the result; to nothing when it failed. */
    mutate: async (input: In): Promise<Out | undefined> => {
      const run = {};
      setRunning(run);
      let result: Out | undefined;
      try {
        await connected();
        result = await latest.current.mutationFn(input);
        latest.current.onSuccess?.(result);
      } catch (error) {
        latest.current.onError?.(error);
      }
      setRunning((now) => (now === run ? undefined : now));
      return result;
    },
  };
}
