import { useWebsocketMessageListener } from "@/app/(main)/_hooks/handle-websockets"
import { WSEvents } from "@/lib/server/ws-events"
import React from "react"
import { toast } from "sonner"

type MediacoreProgressUpdatedPayload = {
    mediaId: number
    progress: number
    error?: string
}

/**
 * @description
 * - Shows the result of the automatic progress update of the built-in players.
 *   The external player flow has its own toast, see PLAYBACK_MANAGER_PROGRESS_UPDATED.
 */
export function useMediacoreProgressListener() {
    const onMessage = React.useCallback((data: MediacoreProgressUpdatedPayload) => {
        if (!data) return
        if (data.error) {
            toast.error(`Could not save progress for episode ${data.progress}: ${data.error}`, { duration: 10000 })
            return
        }
        toast.success(`Episode ${data.progress} marked as watched`)
    }, [])

    useWebsocketMessageListener<MediacoreProgressUpdatedPayload>({
        type: WSEvents.MEDIACORE_PROGRESS_UPDATED,
        onMessage,
    })
}
