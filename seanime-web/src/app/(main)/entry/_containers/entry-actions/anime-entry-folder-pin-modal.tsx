import { AnimeFolderPinResult, Anime_Entry } from "@/api/generated/types"
import { useDeleteAnimeEntryFolderPin, useGetAnimeEntryFolderPin, useSetAnimeEntryFolderPin } from "@/api/hooks/anime_entries.hooks"
import { DirectorySelector } from "@/components/shared/directory-selector"
import { Button } from "@/components/ui/button"
import { Modal } from "@/components/ui/modal"
import { upath } from "@/lib/helpers/upath"
import { atom } from "jotai"
import { useAtom } from "jotai/react"
import React from "react"
import { BiFolder } from "react-icons/bi"
import { toast } from "sonner"

export const __animeEntryFolderPinModalIsOpenAtom = atom(false)

export function AnimeEntryFolderPinModal({ entry }: { entry: Anime_Entry }) {

    const [open, setOpen] = useAtom(__animeEntryFolderPinModalIsOpenAtom)

    return (
        <Modal
            open={open}
            onOpenChange={() => setOpen(false)}
            contentClass="max-w-2xl space-y-4"
            title="Season folder"
        >
            {open && <Content entry={entry} onClose={() => setOpen(false)} />}
        </Modal>
    )
}

function Content({ entry, onClose }: { entry: Anime_Entry, onClose: () => void }) {

    const { data: pin, isLoading } = useGetAnimeEntryFolderPin(entry.mediaId)
    const { mutate: setPin, isPending: isSaving } = useSetAnimeEntryFolderPin()
    const { mutate: deletePin, isPending: isDeleting } = useDeleteAnimeEntryFolderPin()

    const [path, setPath] = React.useState("")
    // The confirmation applies to the folder it was asked for only
    const [pendingConfirmation, setPendingConfirmation] = React.useState<{ path: string, result: AnimeFolderPinResult } | null>(null)
    const confirmation = pendingConfirmation?.path === path ? pendingConfirmation.result : null

    React.useEffect(() => {
        if (pin?.path) setPath(pin.path)
    }, [pin?.path])

    const isAbsolute = !path || upath.isAbsolute(path) || /^[a-zA-Z]:[\\/]/.test(path)
    const isBusy = isSaving || isDeleting

    function save(confirm: boolean) {
        const requestedPath = path
        setPin({ mediaId: entry.mediaId, path: requestedPath, confirm }, {
            onSuccess: result => {
                if (!result) return
                if (!result.applied) {
                    setPendingConfirmation({ path: requestedPath, result })
                    return
                }
                toast.success(`Folder set, ${result.fileCount} ${result.fileCount === 1 ? "file" : "files"} matched`)
                onClose()
            },
        })
    }

    function remove() {
        deletePin({ mediaId: entry.mediaId }, {
            onSuccess: () => {
                toast.success("Folder removed")
                onClose()
            },
        })
    }

    return (
        <>
            <p className="text-sm text-[--muted]">
                All video files in this folder and its subfolders will always belong to <strong>{entry.media?.title?.userPreferred}</strong>.
                Title matching is skipped for them, and new downloads in the folder are matched automatically.
            </p>

            <DirectorySelector
                value={path}
                onSelect={value => {
                    if (value !== path) setPendingConfirmation(null)
                    setPath(value)
                }}
                shouldExist
                label="Folder"
                disabled={isLoading || isBusy}
                leftIcon={<BiFolder className="text-[--indigo]" />}
                error={!isAbsolute ? "Must be an absolute path" : ""}
            />

            {confirmation?.outsideLibrary && <p className="text-sm text-red-500 dark:text-red-300">
                This folder is not in your library folders. Seanime will scan and watch it, and serve files in it
                to any client that can access this server. Only continue if you trust its content.
            </p>}

            {!!confirmation?.reassignedFileCount && <p className="text-sm text-orange-500 dark:text-orange-200">
                {confirmation.reassignedFileCount} of {confirmation.fileCount} files in this folder are matched
                to {confirmation.otherMediaCount} other {confirmation.otherMediaCount === 1 ? "entry" : "entries"} and will
                be moved to this one. Make sure this is the folder of this season only.
            </p>}

            <div className="flex justify-between gap-2">
                <div>
                    {!!pin && <Button intent="alert-subtle" onClick={remove} disabled={isBusy} loading={isDeleting}>
                        Remove folder
                    </Button>}
                </div>
                <div className="flex gap-2">
                    <Button intent="gray-basic" onClick={onClose} disabled={isBusy}>
                        Cancel
                    </Button>
                    <Button
                        intent={confirmation ? "warning" : "white"}
                        onClick={() => save(!!confirmation)}
                        disabled={!path || !isAbsolute || isBusy}
                        loading={isSaving}
                    >
                        {!confirmation ? "Save" : confirmation.reassignedFileCount ? "Move files here" : "Confirm & save"}
                    </Button>
                </div>
            </div>
        </>
    )
}
