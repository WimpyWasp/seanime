import { buildSeaQuery } from "@/api/client/requests"
import { API_ENDPOINTS } from "@/api/generated/endpoints"
import { SERVER_AUTH_TOKEN_STORAGE_KEY } from "@/app/(main)/_atoms/server-status.atoms"

// The same error is reported once per window, a broken player can fire the same error many times per second.
const DEDUPE_WINDOW_MS = 10_000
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
 * Writes the error to the server log, prefixed with "client".
 * Never throws: reporting must not cause new errors.
 */
export function reportClientError(source: string, message: string, detail?: string) {
    if (typeof window === "undefined") return

    const key = `${source}|${message}`
    const now = Date.now()
    const last = recentlyReported.get(key)
    if (last && now - last < DEDUPE_WINDOW_MS) return
    recentlyReported.set(key, now)

    buildSeaQuery<boolean>({
        endpoint: API_ENDPOINTS.CLIENT_ERROR.ReportClientError.endpoint,
        method: "POST",
        data: {
            source,
            message,
            detail: detail ?? "",
            url: window.location.pathname + window.location.search,
        },
        password: getStoredServerAuthToken(),
    }).catch(() => {
    })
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
