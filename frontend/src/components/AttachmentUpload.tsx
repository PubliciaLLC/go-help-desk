import { useRef } from 'react'
import { Button } from '@/components/ui/button'
import { uploadKey } from '@/lib/uploadKey'

// The server's own default, used until its list is known.
const DEFAULT_TYPES = ['.pdf', '.docx', '.xlsx', '.txt', '.log', '.jpg', '.jpeg', '.png', '.bmp']
const MAX_SIZE_BYTES = 25 * 1024 * 1024
const MB = 1024 * 1024

export interface UploadState {
  status: 'pending' | 'uploading' | 'done' | 'error'
  error?: string
}

interface AttachmentUploadProps {
  files: File[]
  onChange: (files: File[]) => void
  uploadStates?: Record<string, UploadState>
  disabled?: boolean
  maxFiles?: number
  /**
   * Per-file limit in bytes. The caller passes the instance's attachment_max_bytes from /me (#673),
   * or a lower one for a guest (#445). Undefined means the 25 MB default (MAX_SIZE_BYTES).
   */
  maxBytes?: number
  /**
   * The extensions the instance accepts (attachment_allowed_types, from /me or /site). Undefined
   * means the shipped default; empty means it takes no files. The server checks again.
   */
  allowedTypes?: string[]
  /** Replaces the "up to N files" wording, for a caller whose limit has two parts. */
  maxFilesNote?: string
}

function formatBytes(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`
  return `${(bytes / (1024 * 1024)).toFixed(1)} MB`
}

function statusIcon(state?: UploadState) {
  if (!state) return null
  if (state.status === 'uploading') return <span className="text-xs text-info-fg shrink-0">Uploading…</span>
  if (state.status === 'done') return <span className="text-xs text-success-fg shrink-0">Done</span>
  if (state.status === 'error') return (
    <span role="alert" className="text-xs text-danger-fg shrink-0" title={state.error}>
      {state.error ?? 'Failed'}
    </span>
  )
  return <span className="text-xs text-fg-faint shrink-0">Queued</span>
}

export function AttachmentUpload({ files, onChange, uploadStates, disabled, maxFiles = 5, maxBytes = MAX_SIZE_BYTES, allowedTypes = DEFAULT_TYPES, maxFilesNote }: AttachmentUploadProps) {
  const inputRef = useRef<HTMLInputElement>(null)
  const isUploading = !!uploadStates
  const atLimit = files.length >= maxFiles

  function handleChange(fl: FileList | null) {
    if (!fl) return
    const remaining = maxFiles - files.length
    const toAdd: File[] = []
    for (const f of Array.from(fl)) {
      if (toAdd.length >= remaining) break
      if (f.size > maxBytes) {
        alert(`"${f.name}" exceeds the ${Math.floor(maxBytes / MB)} MB limit and was not added.`)
        continue
      }
      toAdd.push(f)
    }
    // reset input so the same file can be re-selected after removal
    if (inputRef.current) inputRef.current.value = ''
    onChange([...files, ...toAdd])
  }

  function remove(index: number) {
    onChange(files.filter((_, i) => i !== index))
  }

  if (allowedTypes.length === 0) {
    return <p className="text-sm text-fg-faint">This help desk does not accept file attachments.</p>
  }

  // The server always sends .jpg and .jpeg as a pair; one name is enough here.
  const typeNames = allowedTypes.filter((t) => t !== '.jpg').map((t) => t.slice(1).toUpperCase()).join(', ')

  return (
    <div className="space-y-2">
      <div className="flex items-center gap-3">
        <input
          ref={inputRef}
          type="file"
          accept={allowedTypes.join(',')}
          multiple
          className="hidden"
          onChange={(e) => handleChange(e.target.files)}
          disabled={disabled || isUploading || atLimit}
        />
        <Button
          type="button"
          variant="outline"
          size="sm"
          onClick={() => inputRef.current?.click()}
          disabled={disabled || isUploading || atLimit}
        >
          Add files
        </Button>
        <span className="min-w-0 text-xs text-fg-faint">
          {atLimit
            ? `${maxFiles} file limit reached`
            : `${typeNames} \u00b7 max ${Math.floor(maxBytes / MB)}\u00a0MB \u00b7 ${maxFilesNote ?? `up to ${maxFiles} files`}`}
        </span>
      </div>

      {files.length > 0 && (
        <ul className="divide-y divide-border rounded-md border border-border text-sm">
          {files.map((f, i) => {
            const state = uploadStates?.[uploadKey(f, i)]
            return (
              <li key={i} className="flex items-center gap-2 px-3 py-2">
                <span className="flex-1 truncate text-fg" title={f.name}>{f.name}</span>
                <span className="shrink-0 text-xs text-fg-faint">{formatBytes(f.size)}</span>
                {isUploading ? (
                  statusIcon(state)
                ) : (
                  <button
                    type="button"
                    className="shrink-0 text-xs text-fg-faint hover:text-danger-fg"
                    onClick={() => remove(i)}
                    aria-label={`Remove ${f.name}`}
                  >
                    ✕
                  </button>
                )}
              </li>
            )
          })}
        </ul>
      )}
    </div>
  )
}
