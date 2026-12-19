import { useRef, useState } from "react";
import {
  Download,
  ExternalLink,
  FileText,
  Link2,
  Loader2,
  Paperclip,
  Plus,
  Upload,
  X,
} from "lucide-react";
import { toast } from "sonner";

import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { api, apiErrorMessage, type HomeworkAttachment } from "@/lib/api";
import { cn } from "@/lib/utils";
import { saveFile } from "@/modules/audit/lib";
import {
  ALLOWED_EXTENSIONS,
  MAX_ATTACHMENTS,
  MAX_UPLOAD_BYTES,
  MAX_URL,
  fileProblem,
  formatBytes,
  isWebUrl,
  type DraftAttachment,
} from "../lib";

/**
 * Downloads one file as the signed-in account (the API checks it may), never
 * by a URL anyone could open: a spinner while it comes, a toast if refused.
 */
export function FileDownloadButton({
  fileId,
  name,
  size,
  className,
}: {
  fileId: number;
  name: string;
  size?: number;
  className?: string;
}) {
  const [busy, setBusy] = useState(false);
  const download = async () => {
    if (busy) return;
    setBusy(true);
    try {
      const file = await api.downloadHomeworkFile(fileId, name || "download");
      saveFile(file.blob, file.filename);
    } catch (err) {
      toast.error("The file could not be downloaded", {
        description: apiErrorMessage(err),
      });
    } finally {
      setBusy(false);
    }
  };
  return (
    <button
      type="button"
      onClick={() => void download()}
      disabled={busy}
      aria-label={`Download ${name}`}
      aria-busy={busy || undefined}
      className={cn(
        "flex w-full min-w-0 items-center gap-3 rounded-xl border bg-card px-3 py-2 text-left text-sm transition-colors hover:border-primary/40 hover:bg-primary/5 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring disabled:opacity-70",
        className,
      )}
    >
      <FileText className="h-4 w-4 shrink-0 text-muted-foreground" />
      <span className="min-w-0 flex-1">
        <span className="block truncate font-medium">{name}</span>
        {size !== undefined && size > 0 && (
          <span className="block text-[11px] text-muted-foreground tabular-nums">
            {formatBytes(size)}
          </span>
        )}
      </span>
      {busy ? (
        <Loader2
          className="h-4 w-4 shrink-0 animate-spin text-muted-foreground"
          aria-label="Downloading"
        />
      ) : (
        <Download className="h-4 w-4 shrink-0 text-muted-foreground" />
      )}
    </button>
  );
}

/**
 * An external link, opened in a new tab that cannot reach back to this one
 * (noopener noreferrer). Only http(s) links are links: anything else is
 * shown as text, never followed.
 */
export function SafeLink({
  url,
  label,
  className,
}: {
  url: string;
  label?: string;
  className?: string;
}) {
  const text = label || url;
  if (!isWebUrl(url))
    return (
      <span
        className={cn("break-all text-sm text-muted-foreground", className)}
      >
        {text}
      </span>
    );
  return (
    <a
      href={url}
      target="_blank"
      rel="noopener noreferrer"
      className={cn(
        "flex w-full min-w-0 items-center gap-3 rounded-xl border bg-card px-3 py-2 text-sm transition-colors hover:border-primary/40 hover:bg-primary/5 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring",
        className,
      )}
    >
      <Link2 className="h-4 w-4 shrink-0 text-muted-foreground" />
      <span className="min-w-0 flex-1">
        <span className="block truncate font-medium">{text}</span>
        {label && (
          <span className="block truncate text-[11px] text-muted-foreground">
            {url}
          </span>
        )}
      </span>
      <ExternalLink className="h-4 w-4 shrink-0 text-muted-foreground" />
    </a>
  );
}

/** An item's attachments, to download or follow. */
export function AttachmentList({
  attachments,
  emptyText,
}: {
  attachments: readonly HomeworkAttachment[];
  emptyText?: string;
}) {
  if (attachments.length === 0)
    return emptyText ? (
      <p className="text-sm text-muted-foreground">{emptyText}</p>
    ) : null;
  return (
    <ul className="grid gap-2 sm:grid-cols-2" aria-label="Attachments">
      {attachments.map((a) => (
        <li key={a.id} className="min-w-0">
          {a.attachment_type === "file" && a.file_object_id ? (
            <FileDownloadButton
              fileId={a.file_object_id}
              name={a.label || a.file_name}
              size={a.byte_size}
            />
          ) : (
            <SafeLink url={a.external_url} label={a.label} />
          )}
        </li>
      ))}
    </ul>
  );
}

let uploadSeq = 0;

/**
 * A form's attachments: files uploaded as they are chosen (each checked
 * first for size, type and how many), and links. A file is the uploader's
 * alone until the form is saved with it. While any upload is under way the
 * form is told (onBusyChange), so it is not saved without it.
 */
export function AttachmentEditor({
  value,
  onChange,
  allowFiles = true,
  allowLinks = true,
  max = MAX_ATTACHMENTS,
  maxBytes = MAX_UPLOAD_BYTES,
  allowed = ALLOWED_EXTENSIONS,
  disabled,
  label = "Attachments",
}: {
  value: DraftAttachment[];
  onChange: (next: (prev: DraftAttachment[]) => DraftAttachment[]) => void;
  allowFiles?: boolean;
  allowLinks?: boolean;
  max?: number;
  maxBytes?: number;
  allowed?: readonly string[];
  disabled?: boolean;
  label?: string;
}) {
  const input = useRef<HTMLInputElement>(null);
  const [link, setLink] = useState("");
  const [linkError, setLinkError] = useState<string | null>(null);
  const full = value.length >= max;

  const upload = async (files: File[]) => {
    const room = max - value.length;
    if (files.length > room) {
      toast.error(`At most ${max} attachments`, {
        description:
          room > 0
            ? `Only ${room} more can be added.`
            : "Remove one to add another.",
      });
      files = files.slice(0, Math.max(0, room));
    }
    for (const file of files) {
      const problem = fileProblem(file, maxBytes, allowed);
      if (problem) {
        toast.error("That file cannot be added", { description: problem });
        continue;
      }
      const key = `u${++uploadSeq}`;
      onChange((prev) => [
        ...prev,
        { key, kind: "uploading", name: file.name, size: file.size },
      ]);
      try {
        const up = await api.uploadHomeworkFile(file);
        onChange((prev) =>
          prev.map((d) =>
            d.key === key
              ? {
                  key: `f${up.id}`,
                  kind: "file",
                  fileId: up.id,
                  name: up.name,
                  size: up.byte_size,
                  label: "",
                }
              : d,
          ),
        );
      } catch (err) {
        onChange((prev) => prev.filter((d) => d.key !== key));
        toast.error(`${file.name} could not be uploaded`, {
          description: apiErrorMessage(err),
        });
      }
    }
  };

  const addLink = () => {
    const url = link.trim();
    if (!isWebUrl(url)) {
      setLinkError("Enter a full http:// or https:// address.");
      return;
    }
    if (full) {
      setLinkError(`At most ${max} attachments.`);
      return;
    }
    setLinkError(null);
    setLink("");
    onChange((prev) => [
      ...prev,
      { key: `n${++uploadSeq}`, kind: "link", url, label: "" },
    ]);
  };

  return (
    <fieldset className="space-y-2" disabled={disabled}>
      <legend className="flex w-full items-center justify-between text-sm font-medium">
        <span>{label}</span>
        <span className="text-xs font-normal text-muted-foreground tabular-nums">
          {value.length} / {max}
        </span>
      </legend>
      {value.length > 0 && (
        <ul className="space-y-1.5" aria-label={`${label} added`}>
          {value.map((d) => (
            <li
              key={d.key}
              className="flex items-center gap-2 rounded-lg border bg-muted/30 px-3 py-1.5 text-sm"
            >
              {d.kind === "uploading" ? (
                <Loader2
                  className="h-4 w-4 shrink-0 animate-spin text-muted-foreground"
                  aria-label="Uploading"
                />
              ) : d.kind === "file" ? (
                <Paperclip className="h-4 w-4 shrink-0 text-muted-foreground" />
              ) : (
                <Link2 className="h-4 w-4 shrink-0 text-muted-foreground" />
              )}
              <span className="min-w-0 flex-1 truncate">
                {d.kind === "link" ? d.url : d.name}
              </span>
              {d.kind !== "link" && (
                <span className="shrink-0 text-[11px] text-muted-foreground tabular-nums">
                  {d.kind === "uploading" ? "Uploading…" : formatBytes(d.size)}
                </span>
              )}
              {d.kind !== "uploading" && (
                <button
                  type="button"
                  className="rounded-sm p-0.5 text-muted-foreground hover:bg-muted-foreground/20 hover:text-foreground disabled:opacity-50"
                  aria-label={`Remove ${d.kind === "link" ? d.url : d.name}`}
                  disabled={disabled}
                  onClick={() =>
                    onChange((prev) => prev.filter((x) => x.key !== d.key))
                  }
                >
                  <X className="h-3.5 w-3.5" />
                </button>
              )}
            </li>
          ))}
        </ul>
      )}
      <div className="flex flex-col gap-2 sm:flex-row">
        {allowFiles && (
          <>
            <input
              ref={input}
              type="file"
              multiple
              hidden
              accept={allowed.join(",")}
              data-testid="attachment-input"
              onChange={(e) => {
                const files = Array.from(e.target.files ?? []);
                e.target.value = "";
                if (files.length) void upload(files);
              }}
            />
            <Button
              type="button"
              variant="outline"
              size="sm"
              className="gap-1.5"
              disabled={disabled || full}
              onClick={() => input.current?.click()}
            >
              <Upload className="h-4 w-4" /> Upload files
            </Button>
          </>
        )}
        {allowLinks && (
          <div className="flex flex-1 gap-2">
            <Input
              value={link}
              onChange={(e) => {
                setLink(e.target.value);
                setLinkError(null);
              }}
              onKeyDown={(e) => {
                if (e.key === "Enter") {
                  e.preventDefault();
                  addLink();
                }
              }}
              placeholder="https://…"
              aria-label="Link address"
              aria-invalid={linkError ? true : undefined}
              maxLength={MAX_URL}
              className="h-9"
              disabled={disabled || full}
            />
            <Button
              type="button"
              variant="outline"
              size="sm"
              className="gap-1"
              disabled={disabled || full || !link.trim()}
              onClick={addLink}
            >
              <Plus className="h-4 w-4" /> Link
            </Button>
          </div>
        )}
      </div>
      {linkError && (
        <p className="text-xs text-destructive" role="alert">
          {linkError}
        </p>
      )}
      {allowFiles && (
        <p className="text-[11px] text-muted-foreground">
          Up to {max} items, {formatBytes(maxBytes)} a file:{" "}
          {allowed.map((e) => e.slice(1).toUpperCase()).join(", ")}.
        </p>
      )}
    </fieldset>
  );
}
