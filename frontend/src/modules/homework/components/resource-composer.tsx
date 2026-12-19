import { useState } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { Link2, Loader2, Paperclip } from "lucide-react";
import { toast } from "sonner";

import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Textarea } from "@/components/ui/textarea";
import {
  RESOURCE_TYPES,
  api,
  apiErrorMessage,
  type HomeworkAudience,
  type HomeworkTarget,
  type ResourceInput,
  type ResourceItem,
  type ResourceType,
} from "@/lib/api";
import { cn } from "@/lib/utils";
import { NOTIFICATIONS_KEY } from "@/modules/announcements/lib";
import {
  HOMEWORK_KEY,
  MAX_DESCRIPTION,
  MAX_TITLE,
  MAX_UPLOAD_BYTES,
  MAX_URL,
  RESOURCE_TYPE_LABELS,
  type DraftAttachment,
} from "../lib";
import { NONE, resourceProblem, type Source } from "../forms";
import { AttachmentEditor } from "./attachments";
import { audiencesFor, useHomeworkOptions } from "../options";
import { TargetPicker } from "./target-picker";

/**
 * Shares or edits a learning resource: a file (one upload) or a link, its
 * type and course, and who it is for (the whole school, grades, sections
 * or students, as the account's options allow). Published at once, with
 * an alert unless asked not to, or kept as a draft; pinned to the top of
 * the library if asked.
 */
export function ResourceComposer({
  editing,
  onClose,
}: {
  editing: ResourceItem | null;
  onClose: () => void;
}) {
  const client = useQueryClient();
  const options = useHomeworkOptions();
  const audiences = audiencesFor(options.data, true);
  const [title, setTitle] = useState(editing?.title ?? "");
  const [type, setType] = useState<ResourceType>(
    editing?.resource_type ?? "notes",
  );
  const [courseId, setCourseId] = useState(
    editing?.course_id ? String(editing.course_id) : NONE,
  );
  const [audience, setAudience] = useState<HomeworkAudience>(
    editing?.audience_type ?? "sections",
  );
  const [targets, setTargets] = useState<HomeworkTarget[]>(
    editing?.targets.map((t) => ({ ...t })) ?? [],
  );
  const [source, setSource] = useState<Source>(
    editing && !editing.file && editing.external_url ? "link" : "file",
  );
  const [file, setFile] = useState<DraftAttachment[]>(
    editing?.file
      ? [
          {
            key: `f${editing.file.id}`,
            kind: "file",
            fileId: editing.file.id,
            name: editing.file.name,
            size: editing.file.byte_size,
            label: "",
          },
        ]
      : [],
  );
  const [url, setUrl] = useState(editing?.external_url ?? "");
  const [description, setDescription] = useState(editing?.description ?? "");
  const [pinned, setPinned] = useState(editing?.pinned ?? false);
  const [publish, setPublish] = useState(!editing);
  const [notify, setNotify] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const isDraft = !editing || editing.status === "draft";
  const willPublish = isDraft ? publish : editing.status === "published";
  const uploading = file.some((d) => d.kind === "uploading");

  const save = useMutation({
    mutationFn: (input: ResourceInput) =>
      editing
        ? api.updateResource(editing.id, input)
        : api.createResource(input),
    onSuccess: (item) => {
      toast.success(
        editing
          ? "Resource updated"
          : item.status === "published"
            ? "Resource shared"
            : "Draft saved",
      );
      void client.invalidateQueries({ queryKey: HOMEWORK_KEY });
      void client.invalidateQueries({ queryKey: NOTIFICATIONS_KEY });
      onClose();
    },
    onError: (err) => setError(apiErrorMessage(err)),
  });

  const submit = () => {
    const problem = resourceProblem({
      title,
      audience,
      targets,
      source,
      file,
      url,
    });
    if (problem) {
      setError(problem);
      return;
    }
    setError(null);
    const uploaded = file.find((d) => d.kind === "file");
    save.mutate({
      title: title.trim(),
      description,
      resource_type: type,
      course_id: courseId === NONE ? null : Number(courseId),
      academic_term_id: editing?.academic_term_id ?? null,
      audience_type: audience,
      targets:
        audience === "school"
          ? []
          : targets.map((t) => ({ type: t.type, id: t.id })),
      file_object_id:
        source === "file" && uploaded?.kind === "file" ? uploaded.fileId : null,
      external_url: source === "link" ? url.trim() : "",
      pinned,
      ...(isDraft ? { status: publish ? "published" : "draft" } : {}),
      notify_recipients: willPublish && notify,
    });
  };

  const courses = options.data?.courses ?? [];

  return (
    <Dialog open onOpenChange={(o) => !o && !save.isPending && onClose()}>
      <DialogContent className="max-h-[92vh] w-[calc(100vw-2rem)] max-w-2xl overflow-y-auto">
        <DialogHeader>
          <DialogTitle>
            {editing ? "Edit resource" : "Share a learning resource"}
          </DialogTitle>
          <DialogDescription>
            Notes, slides, worksheets or a link, for the classes and students
            you choose.
          </DialogDescription>
        </DialogHeader>

        <div className="space-y-5">
          <div className="grid gap-4 sm:grid-cols-[1fr_11rem]">
            <div className="space-y-1.5">
              <Label htmlFor="res-title">Title</Label>
              <Input
                id="res-title"
                value={title}
                onChange={(e) => setTitle(e.target.value)}
                maxLength={MAX_TITLE}
                placeholder="Photosynthesis revision notes"
                autoFocus
              />
            </div>
            <div className="space-y-1.5">
              <Label>Type</Label>
              <Select
                value={type}
                onValueChange={(v) => setType(v as ResourceType)}
              >
                <SelectTrigger aria-label="Type">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {RESOURCE_TYPES.map((t) => (
                    <SelectItem key={t} value={t}>
                      {RESOURCE_TYPE_LABELS[t]}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
          </div>

          <div className="space-y-1.5">
            <Label>Course (optional)</Label>
            <Select value={courseId} onValueChange={setCourseId}>
              <SelectTrigger aria-label="Course">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value={NONE}>No course</SelectItem>
                {courses.map((c) => (
                  <SelectItem key={c.id} value={String(c.id)}>
                    {c.label}
                  </SelectItem>
                ))}
                {editing?.course_id &&
                  !courses.some((c) => c.id === editing.course_id) && (
                    <SelectItem value={String(editing.course_id)}>
                      {editing.course_name}
                    </SelectItem>
                  )}
              </SelectContent>
            </Select>
          </div>

          <TargetPicker
            audiences={audiences}
            audience={audience}
            onAudienceChange={setAudience}
            selected={targets}
            onChange={setTargets}
            disabled={save.isPending}
          />

          <fieldset className="space-y-3">
            <legend className="text-sm font-medium">The resource</legend>
            <div
              role="radiogroup"
              aria-label="Source"
              className="inline-flex gap-1 rounded-xl bg-muted p-1"
            >
              {(
                [
                  ["file", "A file", Paperclip],
                  ["link", "A link", Link2],
                ] as const
              ).map(([value, label, Icon]) => (
                <button
                  key={value}
                  type="button"
                  role="radio"
                  aria-checked={source === value}
                  onClick={() => setSource(value)}
                  className={cn(
                    "inline-flex items-center gap-1.5 rounded-lg px-3 py-1 text-sm font-medium transition-colors",
                    source === value
                      ? "bg-card text-foreground shadow-sm"
                      : "text-muted-foreground hover:text-foreground",
                  )}
                >
                  <Icon className="h-4 w-4" /> {label}
                </button>
              ))}
            </div>
            {source === "file" ? (
              <AttachmentEditor
                value={file}
                onChange={setFile}
                max={1}
                maxBytes={options.data?.max_upload_bytes ?? MAX_UPLOAD_BYTES}
                allowed={options.data?.allowed_extensions}
                allowLinks={false}
                disabled={save.isPending}
                label="File"
              />
            ) : (
              <div className="space-y-1.5">
                <Label htmlFor="res-url">Link</Label>
                <Input
                  id="res-url"
                  value={url}
                  onChange={(e) => setUrl(e.target.value)}
                  maxLength={MAX_URL}
                  placeholder="https://…"
                />
              </div>
            )}
          </fieldset>

          <div className="space-y-1.5">
            <Label htmlFor="res-description">Description (optional)</Label>
            <Textarea
              id="res-description"
              value={description}
              onChange={(e) => setDescription(e.target.value)}
              maxLength={MAX_DESCRIPTION}
              rows={3}
            />
          </div>

          <div className="space-y-2 rounded-xl border bg-muted/30 p-3">
            <label className="flex items-center gap-2 text-sm">
              <Checkbox
                checked={pinned}
                onCheckedChange={(v) => setPinned(v === true)}
              />
              Pin to the top of the library
            </label>
            {isDraft && (
              <label className="flex items-center gap-2 text-sm">
                <Checkbox
                  checked={publish}
                  onCheckedChange={(v) => setPublish(v === true)}
                />
                Publish now (otherwise kept as a draft)
              </label>
            )}
            {willPublish && (
              <label className="flex items-center gap-2 text-sm">
                <Checkbox
                  checked={notify}
                  onCheckedChange={(v) => setNotify(v === true)}
                />
                Notify students and their parents
              </label>
            )}
          </div>

          {error && (
            <p className="text-sm text-destructive" role="alert">
              {error}
            </p>
          )}
        </div>

        <DialogFooter className="gap-2 sm:gap-2">
          <Button variant="outline" onClick={onClose} disabled={save.isPending}>
            Cancel
          </Button>
          <Button onClick={submit} disabled={save.isPending || uploading}>
            {save.isPending && (
              <Loader2 className="mr-1.5 h-4 w-4 animate-spin" />
            )}
            {editing ? "Save changes" : publish ? "Share" : "Save draft"}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
