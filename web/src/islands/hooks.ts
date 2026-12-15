import { useCallback, useEffect, useRef, useState } from "react";
import { ApiError } from "../lib/api";
import { appDict, type AppDict } from "../i18n/app";
import type { Lang } from "../i18n/routes";

export type Load<T> = { state: "loading" } | { state: "ok"; data: T } | { state: "error"; error: ApiError | Error };

/**
 * Loads data once (and on `reload()`), optionally polling while `pollWhile`
 * says the data is still changing (an analysis in progress, for example).
 */
export function useLoad<T>(fn: () => Promise<T>, deps: unknown[], pollWhile?: (data: T) => boolean, intervalMs = 1500) {
  const [load, setLoad] = useState<Load<T>>({ state: "loading" });
  const [tick, setTick] = useState(0);
  const fnRef = useRef(fn);
  fnRef.current = fn;
  const pollRef = useRef(pollWhile);
  pollRef.current = pollWhile;

  useEffect(() => {
    let stop = false;
    let timer: ReturnType<typeof setTimeout> | undefined;
    const run = async () => {
      try {
        const data = await fnRef.current();
        if (stop) return;
        setLoad({ state: "ok", data });
        if (pollRef.current?.(data)) timer = setTimeout(run, intervalMs);
      } catch (e) {
        if (!stop) setLoad({ state: "error", error: e as Error });
      }
    };
    run();
    return () => {
      stop = true;
      clearTimeout(timer);
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [...deps, tick, intervalMs]);

  const reload = useCallback(() => setTick((t) => t + 1), []);
  return [load, reload] as const;
}

/** Translated message for an API error code. */
export function errorText(t: AppDict, e: unknown): string {
  if (e instanceof ApiError) return t.errors[e.code] ?? t.common.error;
  return t.common.error;
}

export function useT(lang: Lang) {
  return appDict(lang);
}

/** Runs an action, tracking its pending state and translated error. */
export function useAction(t: AppDict) {
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const run = useCallback(
    async <R>(fn: () => Promise<R>): Promise<R | undefined> => {
      setPending(true);
      setError(null);
      try {
        return await fn();
      } catch (e) {
        setError(errorText(t, e));
        return undefined;
      } finally {
        setPending(false);
      }
    },
    [t],
  );
  return { pending, error, setError, run };
}

/** Query string parameter of the current page (islands only run in the browser). */
export function param(name: string): string | null {
  return new URLSearchParams(window.location.search).get(name);
}
