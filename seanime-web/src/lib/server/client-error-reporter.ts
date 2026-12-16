import { getServerBaseUrl } from "@/api/client/server-url"
import { API_ENDPOINTS } from "@/api/generated/endpoints"
import { SERVER_AUTH_TOKEN_STORAGE_KEY } from "@/app/(main)/_atoms/server-status.atoms"
import { getClientId, getClientIdProof } from "@/lib/server/client-id"
import { __clientPlatform__ } from "@/types/constants"

// The same error is reported once per window, a broken player can fire the same error many times per second.
const DEDUPE_WINDOW_MS = 10_000
const MAX_RECENTLY_REPORTED = 200
// The server keeps 4096 bytes of the detail
const MAX_DETAIL_LENGTH = 4096
const recentlyReported = new Map<string, number>()

function getStoredServerAuthToken(): string | undefined {
    try {
        const raw = window.localStorage.getItem(SERVER_AUTH_TOKEN_STORAGE_KEY)
        if (!raw) return undefined
        const parsed = JSON.parse(raw)
        return typeof parsed === "string" ? parsed : undefined
    }
    catch {
        return undefined
    }
}

/**
 * Converts any thrown value to readable text. Objects (e.g. hls.js error data) are serialized.
 */
export function describeClientError(error: unknown): { message: string, detail: string } {
    if (error instanceof Error) {
        return { message: error.message || error.name, detail: error.stack ?? "" }
    }
    if (typeof error === "string") {
        return { message: error, detail: "" }
    }
    try {
        return { message: String(error), detail: JSON.stringify(error, (key, value) => (value instanceof Element ? undefined : value)) }
    }
    catch {
        return { message: String(error), detail: "" }
    }
}

/**
 * Hides secrets passed in query strings, e.g. stream URLs with "token=...".
 */
export function redactClientErrorText(text: string): string {
    return text.replace(/([?&](?:token|password|apikey|api_key|key|auth|secret|proof)=)[^&\s"']*/gi, "$1[redacted]")
}

function shouldReport(key: string, now: number): boolean {
    const last = recentlyReported.get(key)
    if (last && now - last < DEDUPE_WINDOW_MS) return false

    for (const [k, time] of recentlyReported) {
        if (now - time >= DEDUPE_WINDOW_MS) recentlyReported.delete(k)
    }
    if (recentlyReported.size >= MAX_RECENTLY_REPORTED) {
        // Maps iterate in insertion order, the first key is the oldest
        const oldest = recentlyReported.keys().next().value
        if (oldest !== undefined) recentlyReported.delete(oldest)
    }
    recentlyReported.set(key, now)
    return true
}

/**
 * Writes the error to the server log, prefixed with "client".
 * Never throws: reporting must not cause new errors.
 * It does not go through buildSeaQuery, so that a failed report never triggers the auth redirect.
 */
export function reportClientError(source: string, message: string, detail?: string) {
    if (typeof window === "undefined") return
    if (window.location.pathname.startsWith("/public/auth")) return

    if (!shouldReport(`${source}|${message}`, Date.now())) return

    try {
        const headers: Record<string, string> = { "Content-Type": "application/json" }
        const token = getStoredServerAuthToken()
        if (token) headers["X-Seanime-Token"] = token
        const clientId = getClientId()
        const clientIdProof = getClientIdProof()
        if (clientId) headers["X-Seanime-Client-Id"] = clientId
        if (clientIdProof) headers["X-Seanime-Client-Id-Proof"] = clientIdProof
        if (__clientPlatform__) headers["X-Seanime-Client-Platform"] = __clientPlatform__

        fetch(getServerBaseUrl() + API_ENDPOINTS.CLIENT_ERROR.ReportClientError.endpoint, {
            method: "POST",
            credentials: "include",
            headers,
            body: JSON.stringify({
                source,
                message: redactClientErrorText(message),
                detail: redactClientErrorText(detail ?? "").slice(0, MAX_DETAIL_LENGTH),
                url: window.location.pathname,
            }),
        }).catch(() => {
        })
    }
    catch {
    }
}

let globalHandlersInstalled = false

/**
 * Reports uncaught errors and unhandled promise rejections.
 */
export function installGlobalClientErrorReporting() {
    if (typeof window === "undefined" || globalHandlersInstalled) return
    globalHandlersInstalled = true

    window.addEventListener("error", event => {
        // Resource load errors (img, script) have no message, they are not useful in the log
        if (!event.message) return
        const location = event.filename ? `${event.filename}:${event.lineno}:${event.colno}` : ""
        const stack = event.error instanceof Error ? event.error.stack ?? "" : ""
        reportClientError("window", event.message, [location, stack].filter(Boolean).join("\n"))
    })

    window.addEventListener("unhandledrejection", event => {
        const { message, detail } = describeClientError(event.reason)
        reportClientError("unhandled-promise", message, detail)
    })
}
