import { AsyncLocalStorage } from "node:async_hooks";
import type { Page } from "playwright";

const attemptSignal = new AsyncLocalStorage<AbortSignal>();

/** Applies only to ordinary collect requests; auth checks and rule previews are separate. */
export function runInCollectAttempt<T>(signal: AbortSignal, run: () => Promise<T>): Promise<T> {
  return attemptSignal.run(signal, run);
}

export function checkCollectAttempt(): void {
  attemptSignal.getStore()?.throwIfAborted();
}

/** Close the attempt-owned page, not its shared browser or persistent profile. */
export async function runCollectPage<T>(page: Page, run: (page: Page) => Promise<T>): Promise<T> {
  const signal = attemptSignal.getStore();
  if (!signal) return run(page);
  signal.throwIfAborted();
  const closePage = () => { void page.close().catch(() => undefined); };
  signal.addEventListener("abort", closePage, { once: true });
  try {
    const result = await run(page);
    signal.throwIfAborted();
    return result;
  } finally {
    signal.removeEventListener("abort", closePage);
  }
}
