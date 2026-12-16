import { Anime_Episode, Anime_LibraryCollectionEntry, Continuity_WatchHistory } from "@/api/generated/types"
import { describe, expect, it } from "vitest"
import { sortContinueWatchingEntries } from "./filtering"

function episode(mediaId: number, title: string) {
    return { displayTitle: title, baseAnime: { id: mediaId } } as Anime_Episode
}

function libraryEntry(mediaId: number, updatedAtSeconds: number) {
    return { media: { id: mediaId }, listData: { updatedAt: updatedAtSeconds } } as Anime_LibraryCollectionEntry
}

describe("sortContinueWatchingEntries LAST_WATCHED_DESC", () => {
    const watchedHereYesterday = episode(1, "A")
    const updatedOnAniListToday = episode(2, "B")
    const untouched = episode(3, "C")

    const library = [libraryEntry(1, 0), libraryEntry(2, Date.parse("2026-11-12T12:00:00Z") / 1000)]
    const history = { 1: { timeUpdated: "2026-11-11T12:00:00Z" } } as unknown as Continuity_WatchHistory

    it("uses the latest of the local watch history and the AniList update time", () => {
        const sorted = sortContinueWatchingEntries([untouched, watchedHereYesterday, updatedOnAniListToday], "LAST_WATCHED_DESC", library, history)
        expect(sorted.map(e => e.baseAnime?.id)).toEqual([2, 1, 3])
    })

    it("uses the later time when both the watch history and AniList have one", () => {
        const a = episode(4, "D")
        const b = episode(5, "E")
        const c = episode(6, "F")
        const library = [
            libraryEntry(4, Date.parse("2026-11-01T12:00:00Z") / 1000),
            libraryEntry(5, Date.parse("2026-11-12T12:00:00Z") / 1000),
            libraryEntry(6, Date.parse("2026-11-11T12:00:00Z") / 1000),
        ]
        const history = {
            4: { timeUpdated: "2026-11-13T12:00:00Z" },
            5: { timeUpdated: "2026-11-02T12:00:00Z" },
            6: { timeUpdated: "2026-11-10T12:00:00Z" },
        } as unknown as Continuity_WatchHistory

        // History only would give [4, 6, 5], AniList only [5, 6, 4]
        const sorted = sortContinueWatchingEntries([c, b, a], "LAST_WATCHED_DESC", library, history)
        expect(sorted.map(e => e.baseAnime?.id)).toEqual([4, 5, 6])
    })
})
