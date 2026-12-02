import {
  createServer,
  type IncomingMessage,
  type ServerResponse,
} from "node:http";
import { createHash, timingSafeEqual } from "node:crypto";
import { runInCollectAttempt } from "../browser/collect-attempt.js";
import { BrowserManager } from "../browser/manager.js";
import {
  getCollectorServiceToken,
  getHeadersTimeoutMs,
  getHttpPort,
  getMaxRequestBodyBytes,
  getRequestTimeoutMs,
} from "../config/env.js";
import {
  listRegisteredSources,
  listProviderPublicMetas,
} from "../providers/registry.js";
import { runCustomRuleTest } from "../providers/sourceCustom/index.js";
import { analyzeCustomPage } from "../providers/sourceCustom/analyze-page.js";
import type { CustomCollectOptions } from "../providers/sourceCustom/types.js";
import { runCollectTask } from "../tasks/collect-task.js";

// requestTimeout only bounds receiving the HTTP request, not executing its browser work.
const maxCollectAttemptMs = 300_000;

function json(res: ServerResponse, status: number, body: unknown): void {
  const buf = Buffer.from(JSON.stringify(body), "utf8");
  res.writeHead(status, {
    "Content-Type": "application/json; charset=utf-8",
    "Content-Length": buf.length,
  });
  res.end(buf);
}

class RequestBodyTooLargeError extends Error {}

export function serviceTokensEqual(actual: string, expected: string): boolean {
  const actualDigest = createHash("sha256").update(actual, "utf8").digest();
  const expectedDigest = createHash("sha256").update(expected, "utf8").digest();
  return timingSafeEqual(actualDigest, expectedDigest);
}

function bearerToken(req: IncomingMessage): string {
  const authorization = String(req.headers.authorization ?? "").trim();
  const match = authorization.match(/^Bearer\s+(.+)$/i);
  return match?.[1]?.trim() ?? "";
}

function matchBrowserProfileRoute(
  method: string,
  url: string,
): { profileKey: string; action: "open-login" | "check" } | null {
  if (method !== "POST") return null;
  const path = url.split("?")[0] ?? "";
  const m = path.match(/^\/v1\/browser-profiles\/([^/]+)\/(open-login|check)$/);
  if (!m) return null;
  return {
    profileKey: decodeURIComponent(m[1]),
    action: m[2] as "open-login" | "check",
  };
}

async function readJsonBody(req: IncomingMessage): Promise<unknown> {
  const raw = await new Promise<string>((resolve, reject) => {
    const chunks: Buffer[] = [];
    const maxBytes = getMaxRequestBodyBytes();
    const declaredLength = Number(req.headers["content-length"] ?? "0");
    if (Number.isFinite(declaredLength) && declaredLength > maxBytes) {
      req.resume();
      reject(new RequestBodyTooLargeError("request_body_too_large"));
      return;
    }
    let total = 0;
    let settled = false;
    req.on("data", (c) => {
      if (settled) return;
      const chunk = Buffer.from(c);
      total += chunk.length;
      if (total > maxBytes) {
        settled = true;
        req.resume();
        reject(new RequestBodyTooLargeError("request_body_too_large"));
        return;
      }
      chunks.push(chunk);
    });
    req.on("end", () => resolve(Buffer.concat(chunks).toString("utf8")));
    req.on("error", reject);
  });
  if (!raw.trim()) return {};
  try {
    return JSON.parse(raw) as unknown;
  } catch {
    throw new Error("invalid_json");
  }
}

/**
 * HTTP 任务入口：POST /v1/collect
 * body: { "source": "1688", "url": "https://..." }
 */
export function createCollectorServer(browser: BrowserManager) {
  const expectedToken = getCollectorServiceToken();
  if (
    String(process.env.NODE_ENV ?? "")
      .trim()
      .toLowerCase() === "production" &&
    expectedToken.length < 32
  ) {
    throw new Error(
      "COLLECTOR_CONFIG_INVALID: COLLECTOR_SERVICE_TOKEN must contain at least 32 characters in production",
    );
  }
  const server = createServer(async (req, res) => {
    try {
      if (req.method === "GET" && req.url === "/health") {
        json(res, 200, {
          ok: true,
          service: "trademind-collector",
          sources: listRegisteredSources(),
        });
        return;
      }

      if (!expectedToken) {
        json(res, 503, {
          ok: false,
          error: {
            code: "SERVICE_AUTH_NOT_CONFIGURED",
            message: "collector service authentication is not configured",
          },
        });
        return;
      }
      if (!serviceTokensEqual(bearerToken(req), expectedToken)) {
        json(res, 401, {
          ok: false,
          error: { code: "UNAUTHORIZED", message: "unauthorized" },
        });
        return;
      }

      if (req.method === "GET" && req.url === "/v1/providers") {
        json(res, 200, { ok: true, data: listProviderPublicMetas() });
        return;
      }

      if (
        req.method === "GET" &&
        req.url === "/v1/providers/1688/auth-status"
      ) {
        const status = await browser.sessions.check1688AuthStatus();
        json(res, 200, { ok: true, data: status });
        return;
      }

      if (
        req.method === "POST" &&
        req.url === "/v1/providers/1688/open-login-browser"
      ) {
        const result = await browser.sessions.openLoginBrowser("1688");
        json(res, 200, { ok: true, data: result });
        return;
      }

      if (
        req.method === "GET" &&
        (req.url === "/v1/providers/pinduoduo/auth-status" ||
          req.url?.startsWith("/v1/providers/pinduoduo/auth-status?"))
      ) {
        const raw = req.url ?? "";
        const q = raw.includes("?")
          ? new URL(raw, "http://local").searchParams
          : null;
        const checkUrl = q?.get("url")?.trim() || undefined;
        const testUrl = q?.get("testUrl")?.trim() || undefined;
        const status = await browser.sessions.checkPinduoduoAuthStatus(
          checkUrl,
          testUrl,
        );
        json(res, 200, { ok: true, data: status });
        return;
      }

      if (
        req.method === "POST" &&
        req.url === "/v1/providers/pinduoduo/check-login"
      ) {
        let body: unknown = {};
        try {
          body = await readJsonBody(req);
        } catch (error) {
          if (error instanceof RequestBodyTooLargeError) throw error;
          json(res, 400, {
            ok: false,
            error: {
              code: "INVALID_REQUEST",
              message: "body must be valid JSON",
            },
          });
          return;
        }
        const b = body as { url?: string; testUrl?: string };
        const checkUrl = String(b.url ?? "").trim() || undefined;
        const testUrl = String(b.testUrl ?? "").trim() || undefined;
        const status = await browser.sessions.checkPinduoduoAuthStatus(
          checkUrl,
          testUrl,
        );
        json(res, 200, { ok: true, data: status });
        return;
      }

      if (
        req.method === "POST" &&
        req.url === "/v1/providers/pinduoduo/open-login-browser"
      ) {
        let body: unknown = {};
        try {
          body = await readJsonBody(req);
        } catch (error) {
          if (error instanceof RequestBodyTooLargeError) throw error;
          json(res, 400, {
            ok: false,
            error: {
              code: "INVALID_REQUEST",
              message: "body must be valid JSON",
            },
          });
          return;
        }
        const loginUrl = String((body as { url?: string }).url ?? "").trim();
        const result = await browser.sessions.openPinduoduoLoginBrowser(
          loginUrl || undefined,
        );
        json(res, 200, { ok: true, data: result });
        return;
      }

      if (
        req.method === "POST" &&
        req.url === "/v1/providers/taobao_tmall/check-login"
      ) {
        let body: unknown = {};
        try {
          body = await readJsonBody(req);
        } catch (error) {
          if (error instanceof RequestBodyTooLargeError) throw error;
          json(res, 400, {
            ok: false,
            error: {
              code: "INVALID_REQUEST",
              message: "body must be valid JSON",
            },
          });
          return;
        }
        const checkUrl =
          String(
            (body as { url?: string; testUrl?: string }).url ?? "",
          ).trim() ||
          String((body as { testUrl?: string }).testUrl ?? "").trim() ||
          undefined;
        const status =
          await browser.sessions.checkTaobaoTmallAuthStatus(checkUrl);
        json(res, 200, { ok: true, data: status });
        return;
      }

      if (
        req.method === "POST" &&
        req.url === "/v1/providers/taobao_tmall/open-login-browser"
      ) {
        let body: unknown = {};
        try {
          body = await readJsonBody(req);
        } catch (error) {
          if (error instanceof RequestBodyTooLargeError) throw error;
          json(res, 400, {
            ok: false,
            error: {
              code: "INVALID_REQUEST",
              message: "body must be valid JSON",
            },
          });
          return;
        }
        const loginUrl = String((body as { url?: string }).url ?? "").trim();
        const result = await browser.sessions.openTaobaoTmallLoginBrowser(
          loginUrl || undefined,
        );
        json(res, 200, { ok: true, data: result });
        return;
      }

      const profileRoute = matchBrowserProfileRoute(
        req.method ?? "",
        req.url ?? "",
      );
      if (profileRoute) {
        let body: unknown = {};
        try {
          body = await readJsonBody(req);
        } catch (error) {
          if (error instanceof RequestBodyTooLargeError) throw error;
          json(res, 400, {
            ok: false,
            error: {
              code: "INVALID_REQUEST",
              message: "body must be valid JSON",
            },
          });
          return;
        }
        const url = String((body as { url?: string }).url ?? "").trim();
        if (!url) {
          json(res, 400, {
            ok: false,
            error: { code: "INVALID_REQUEST", message: "url is required" },
          });
          return;
        }
        try {
          if (profileRoute.action === "open-login") {
            const data = await browser.customProfiles.openLoginBrowser(
              profileRoute.profileKey,
              url,
            );
            json(res, 200, { ok: true, data });
            return;
          }
          const data = await browser.customProfiles.checkProfileAccess(
            profileRoute.profileKey,
            url,
          );
          json(res, 200, { ok: true, data });
        } catch (e) {
          const message = e instanceof Error ? e.message : String(e);
          const code = message.startsWith("HEADED_BROWSER_REQUIRED")
            ? "HEADED_BROWSER_REQUIRED"
            : message.startsWith("INVALID_PROFILE_KEY")
              ? "INVALID_PROFILE_KEY"
              : "INTERNAL";
          const status =
            code === "HEADED_BROWSER_REQUIRED"
              ? 422
              : code === "INVALID_PROFILE_KEY"
                ? 400
                : 500;
          json(res, status, { ok: false, error: { code, message } });
        }
        return;
      }

      if (req.method === "POST" && req.url === "/v1/custom/analyze-page") {
        let body: unknown;
        try {
          body = await readJsonBody(req);
        } catch (error) {
          if (error instanceof RequestBodyTooLargeError) throw error;
          json(res, 400, {
            ok: false,
            error: {
              code: "INVALID_REQUEST",
              message: "body must be valid JSON",
            },
          });
          return;
        }
        const b = body as {
          url?: string;
          profileKey?: string;
          useBrowserProfile?: boolean;
          maxCandidates?: number;
        };
        const url = b.url?.trim() ?? "";
        if (!url) {
          json(res, 400, {
            ok: false,
            error: { code: "INVALID_REQUEST", message: "url is required" },
          });
          return;
        }
        try {
          const digest = await analyzeCustomPage(browser, url, {
            profileKey: b.profileKey,
            useBrowserProfile: b.useBrowserProfile,
            maxCandidates: b.maxCandidates,
          });
          json(res, 200, { ok: true, data: digest });
        } catch (e) {
          const message = e instanceof Error ? e.message : String(e);
          json(res, 500, { ok: false, error: { code: "INTERNAL", message } });
        }
        return;
      }

      if (req.method === "POST" && req.url === "/v1/collect/custom-rule-test") {
        let body: unknown;
        try {
          body = await readJsonBody(req);
        } catch (error) {
          if (error instanceof RequestBodyTooLargeError) throw error;
          json(res, 400, {
            ok: false,
            error: {
              code: "INVALID_REQUEST",
              message: "body must be valid JSON",
            },
          });
          return;
        }
        const b = body as { url?: string; options?: CustomCollectOptions };
        const url = b.url?.trim() ?? "";
        const opts = b.options;
        if (!url || !opts?.rule) {
          json(res, 400, {
            ok: false,
            error: {
              code: "INVALID_REQUEST",
              message: "url and options.rule are required",
            },
          });
          return;
        }
        try {
          const result = await runCustomRuleTest(browser, url, opts);
          json(res, 200, {
            ok: true,
            data: {
              accessStatus: result.report.accessStatus,
              finalUrl: result.report.finalUrl,
              httpStatus: result.report.httpStatus,
              extractedFields: result.report.extractedFields,
              missingFields: result.report.missingFields,
              warnings: result.report.warnings,
              qualityScore: result.report.qualityScore,
              errorCode: result.report.errorCode,
              suggestion: result.report.suggestion,
              product: result.product ?? null,
            },
          });
        } catch (e) {
          const message = e instanceof Error ? e.message : String(e);
          json(res, 500, { ok: false, error: { code: "INTERNAL", message } });
        }
        return;
      }

      if (req.method === "POST" && req.url === "/v1/collect") {
        let body: unknown;
        try {
          body = await readJsonBody(req);
        } catch (error) {
          if (error instanceof RequestBodyTooLargeError) throw error;
          json(res, 400, {
            ok: false,
            error: {
              code: "INVALID_REQUEST",
              message: "body must be valid JSON",
            },
          });
          return;
        }
        const b = body as {
          source?: string;
          url?: string;
          options?: Record<string, unknown>;
        };
        if (res.destroyed) return;
        const attempt = new AbortController();
        const cancel = () => attempt.abort();
        const timer = setTimeout(cancel, maxCollectAttemptMs);
        timer.unref();
        res.once("close", cancel);
        try {
          const result = await runInCollectAttempt(attempt.signal, () => runCollectTask(
            { source: b.source ?? "", url: b.url ?? "", options: b.options },
            browser,
          ));
          if (res.destroyed) return;
          if (attempt.signal.aborted) {
            json(res, 504, { ok: false, error: { code: "TIMEOUT", message: "collector attempt deadline exceeded" } });
          } else if (result.status === "success") {
            json(res, 200, { ok: true, data: { product: result.product } });
          } else {
            json(res, 422, {
              ok: false,
              error: result.error,
              data: result.access ? { accessReport: result.access } : undefined,
            });
          }
        } finally {
          clearTimeout(timer);
          res.off("close", cancel);
        }
        return;
      }

      json(res, 404, {
        ok: false,
        error: { code: "NOT_FOUND" as const, message: String(req.url ?? "") },
      });
    } catch (e) {
      if (e instanceof RequestBodyTooLargeError) {
        res.setHeader("Connection", "close");
        json(res, 413, {
          ok: false,
          error: {
            code: "REQUEST_TOO_LARGE",
            message: "request body exceeds configured limit",
          },
        });
        return;
      }
      const message = e instanceof Error ? e.message : String(e);
      json(res, 500, { ok: false, error: { code: "INTERNAL", message } });
    }
  });
  server.requestTimeout = getRequestTimeoutMs();
  server.headersTimeout = getHeadersTimeoutMs();
  server.keepAliveTimeout = 5_000;
  server.maxRequestsPerSocket = 100;
  return server;
}

export function listenCollectorHttp(
  browser: BrowserManager,
): ReturnType<typeof createServer> {
  const server = createCollectorServer(browser);
  const port = getHttpPort();
  server.listen(port, () => {
    console.info(
      `[collector] listening on :${port} (POST /v1/collect, GET /v1/providers/1688|pinduoduo/auth-status, POST .../open-login-browser, GET /health)`,
    );
  });
  return server;
}
